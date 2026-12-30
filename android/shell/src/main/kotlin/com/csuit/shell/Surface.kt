package com.csuit.shell

import android.annotation.SuppressLint
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.SystemClock
import android.text.InputFilter
import android.text.InputType
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.TextPaint
import android.text.method.LinkMovementMethod
import android.text.style.BackgroundColorSpan
import android.text.style.ClickableSpan
import android.text.style.ForegroundColorSpan
import android.text.style.ImageSpan
import android.text.style.StyleSpan
import android.text.style.TypefaceSpan
import android.util.TypedValue
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.SoundEffectConstants
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.view.ViewTreeObserver
import android.view.View.MeasureSpec
import android.view.accessibility.AccessibilityNodeInfo
import android.view.inputmethod.EditorInfo
import android.widget.CheckBox
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ProgressBar
import android.widget.TextView
import androidx.appcompat.widget.SwitchCompat
import androidx.core.content.ContextCompat
import androidx.core.graphics.ColorUtils
import androidx.core.view.ViewCompat
import androidx.core.widget.doAfterTextChanged
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject
import kotlin.math.abs

fun JSONArray?.objects(): List<JSONObject> = if (this == null) emptyList() else (0 until length()).mapNotNull { optJSONObject(it) }

fun JSONObject.nodes(key: String): List<JSONObject> = optJSONArray(key).objects()

fun JSONObject.strings(key: String): Map<String, String> {
    val o = optJSONObject(key) ?: return emptyMap()
    return o.keys().asSequence().associateWith { o.optString(it) }
}

/**
 * Draws the nodes of a page or of a sheet and keeps what is typed in them. A
 * surface knows its fields; the [host] knows where a button leads.
 */
class Surface(val host: PageHost, private val look: Look) {
    /** A field on the surface. [form] is the form it is sent with. */
    class Bound(
        val name: String,
        val id: String,
        val form: JSONObject?,
        val formId: String,
        val gates: List<JSONObject>,
        val read: () -> List<Part>,
        val write: (String) -> Unit,
        val check: () -> Boolean = { true },
        /** The rows of repeats the field is in. */
        val rows: List<Any> = emptyList(),
    )

    private class Gate(val view: View, val rule: JSONObject, val form: JSONObject?, val rows: List<Any>)

    private val context = host.activity
    private val bounds = mutableListOf<Bound>()
    private val gates = mutableListOf<Gate>()
    private val watchers = mutableListOf<Pair<JSONObject?, () -> Unit>>()
    private val shared = mutableMapOf<Pair<JSONObject?, String>, Any>()
    private val refusals = mutableListOf<Triple<JSONObject?, String, (JSONObject, (Map<String, String>) -> Unit) -> Unit>>()
    private val jobs = mutableListOf<Job>()
    private val waiting = mutableListOf<Later>()
    private var ready = 0
    private var picks: Picks? = null
    val root: LinearLayout = look.column()

    /** How many rows of a long table have been drawn. */
    var reached = 0
        private set

    /** Where the drawing is: the form around it and the conditions it hangs on. */
    internal class Place(val form: JSONObject?, val gates: List<JSONObject>, val rows: List<Any> = emptyList())

    /** [ready] is how many rows of a long table are drawn at once, instead of when they come near the screen. */
    fun draw(nodes: List<JSONObject>, ready: Int = 0) {
        jobs.forEach { it.cancel() }
        jobs.clear()
        bounds.clear()
        gates.clear()
        watchers.clear()
        shared.clear()
        refusals.clear()
        waiting.clear()
        picks = null
        reached = 0
        this.ready = ready
        root.removeAllViews()
        fill(root, nodes, Place(null, emptyList()))
        sync()
    }

    fun close() {
        jobs.forEach { it.cancel() }
        jobs.clear()
    }

    /** A form may stand on the page while some of its fields are on a sheet, which knows it by its id. */
    private fun Bound.of(form: JSONObject): Boolean {
        val key = form.optString("id")
        return if (formId.isEmpty()) this.form === form || key.isNotEmpty() && this.form?.optString("id") == key else formId == key
    }

    /** The fields of [form] as they are sent, without those a condition hides. */
    fun parts(form: JSONObject): List<Part> {
        val now = Values()
        return bounds.filter { it.of(form) && it.gates.all { g -> now.open(g, it.form) } }.flatMap { it.read() }
    }

    /** Checks the fields of [form] and marks the ones that are wrong. */
    fun valid(form: JSONObject): Boolean {
        var ok = true
        val now = Values()
        for (b in bounds.toList()) {
            if (!b.of(form) || !b.gates.all { now.open(it, b.form) }) continue
            if (!b.check()) ok = false
        }
        return ok
    }

    fun value(key: String): String? {
        val hits = bounds.filter { it.id == key }.ifEmpty { bounds.filter { it.name == key } }
        if (hits.isEmpty()) return null
        return hits.flatMap { it.read() }.filterIsInstance<Part.Text>().firstOrNull { it.value.isNotEmpty() }?.value.orEmpty()
    }

    /** Every value sent under [name]. */
    fun all(name: String): List<String> {
        val now = Values()
        return bounds.filter { it.name == name && it.gates.all { g -> now.open(g, it.form) } }.flatMap { it.read() }.filterIsInstance<Part.Text>().map { it.value }
    }

    /** Checks every field on the surface. */
    fun fits(): Boolean {
        val now = Values()
        return bounds.filter { it.gates.all { g -> now.open(g, it.form) } }.map { it.check() }.all { it }
    }

    fun set(key: String, value: String): Boolean {
        val hit = bounds.firstOrNull { it.id == key } ?: bounds.firstOrNull { it.name == key } ?: return false
        hit.write(value)
        return true
    }

    /** What a part does with the refusal [code] of [form], instead of the notice. */
    internal fun refusal(form: JSONObject?, code: String) = refusals.lastOrNull { it.first === form && it.second == code }?.third

    fun form(id: String): JSONObject? = bounds.firstOrNull { it.form?.optString("id") == id }?.form

    fun formOf(field: String): JSONObject? = bounds.firstOrNull { it.name == field }?.form

    /**
     * What the conditions on the surface look at, read once for all of them.
     * A condition looks at the fields of its own form first: a page may have the same form twice.
     */
    private inner class Values {
        private val ids = bounds.groupBy { it.id }
        private val names = bounds.groupBy { it.name }
        private val read = HashMap<Pair<JSONObject?, String>, Set<String>>()

        private fun of(key: String, form: JSONObject?): Set<String> = read.getOrPut(form to key) {
            val named = names[key].orEmpty()
            val hits = ids[key] ?: named.filter { it.form === form }.ifEmpty { named }
            hits.flatMap { it.read() }.filterIsInstance<Part.Text>().map { it.value }.filter { it.isNotEmpty() }.toSet().ifEmpty { setOf("") }
        }

        fun open(rule: JSONObject, form: JSONObject?): Boolean {
            val got = of(rule.optString("field"), form)
            val wanted = rule.optJSONArray("in") ?: JSONArray()
            val fits = (0 until wanted.length()).any { wanted.optString(it) in got }
            return fits != rule.optBoolean("not")
        }
    }

    private fun sync(some: List<Gate> = gates) {
        if (some.isEmpty()) return
        val now = Values()
        for (g in some) {
            val to = if (now.open(g.rule, g.form)) View.VISIBLE else View.GONE
            if (g.view.visibility != to) g.view.visibility = to
        }
    }

    // Drawing later.

    /**
     * Nodes drawn when they are needed: [draw] puts them in [box]. Until then their fields
     * stand in the surface with the values the page came with.
     */
    private inner class Later(val box: LinearLayout, nodes: List<JSONObject>, private val place: Place, private val into: (LinearLayout) -> Unit) {
        private val given = mutableListOf<Bound>()
        private var real = emptyList<Bound>()
        var drawn = false
            private set

        init {
            fields(nodes, place) { n, at ->
                val i = given.size
                val parts = initial(n)
                given.add(Bound(n.optString("name"), n.optString("id"), at.form, n.optString("form"), at.gates, { if (drawn) real.getOrNull(i)?.read().orEmpty() else parts }, {
                    draw()
                    real.getOrNull(i)?.write?.invoke(it)
                }, {
                    if (!drawn && !sound(n, parts)) draw()
                    !drawn || real.getOrNull(i)?.check?.invoke() != false
                }, at.rows))
            }
            bounds.addAll(given)
            waiting.add(this)
        }

        fun within(mark: Any): Boolean = mark in place.rows

        fun draw() {
            if (drawn) return
            val from = bounds.size
            val gated = gates.size
            box.minimumHeight = 0
            into(box)
            val fresh = bounds.subList(from, bounds.size).toList()
            if (fresh.size != given.size) android.util.Log.e(TAG, "a part drawn later has ${fresh.size} fields instead of ${given.size}")
            repeat(fresh.size) { bounds.removeAt(bounds.lastIndex) }
            real = fresh
            drawn = true
            waiting.remove(this)
            val at = if (given.isEmpty()) -1 else bounds.indexOf(given.first())
            if (at >= 0) {
                bounds.subList(at, at + given.size).clear()
                bounds.addAll(at, fresh)
            }
            sync(gates.subList(gated, gates.size).toList())
        }
    }

    /** Draws [nodes] in [box] once [Later.draw] is called, or null when they have a part that has to be there from the start. */
    private fun later(box: LinearLayout, nodes: List<JSONObject>, place: Place, into: (LinearLayout) -> Unit = { fill(it, nodes, place) }): Later? =
        if (nodes.all { waits(it) }) Later(box, nodes, place, into) else null

    /** Draws everything that is still waiting. False when nothing was. */
    fun finish(): Boolean {
        if (waiting.isEmpty()) return false
        while (waiting.isNotEmpty()) waiting.first().draw()
        return true
    }

    private fun inside(n: JSONObject): List<JSONObject> = when (n.optString("t")) {
        "table" -> n.nodes("rows").flatMap { r -> cells(r).flatten() }
        "tabs" -> n.nodes("tabs").flatMap { it.nodes("c") }
        in BOXES -> n.nodes("c")
        else -> emptyList()
    }

    private fun waits(n: JSONObject): Boolean = n.optString("t") in WAITING && inside(n).all { waits(it) }

    private fun cells(row: JSONObject): List<List<JSONObject>> = row.optJSONArray("cells").let { a -> if (a == null) emptyList() else (0 until a.length()).map { a.optJSONArray(it).objects() } }

    /** The fields in [nodes], in the order they are bound in when they are drawn. */
    private fun fields(nodes: List<JSONObject>, place: Place, found: (JSONObject, Place) -> Unit) {
        for (n in nodes) {
            val at = behind(n.optJSONObject("when"), place)
            when (n.optString("t")) {
                in FIELDS -> found(n, at)
                "form" -> fields(n.nodes("c"), Place(n, at.gates, at.rows), found)
                "table" -> for (r in n.nodes("rows")) fields(cells(r).flatten(), behind(r.optJSONObject("when"), at), found)
                else -> fields(inside(n), at, found)
            }
        }
    }

    private fun behind(rule: JSONObject?, place: Place): Place = if (rule == null || rule.optBoolean("keep")) place else Place(place.form, place.gates + rule, place.rows)

    /** What a field sends before anyone touches it. */
    private fun initial(n: JSONObject): List<Part> {
        val name = n.optString("name")
        val off = n.optBoolean("off")
        return when (n.optString("t")) {
            "hidden" -> listOf(Part.Text(name, n.optString("value")))
            "file" -> listOf(Part.NoFile(name))
            "select" -> chosen(n).let { on ->
                when {
                    off -> emptyList()
                    on.isEmpty() && !n.optBoolean("multi") -> listOf(Part.Text(name, ""))
                    else -> on.map { Part.Text(name, it) }
                }
            }
            "radio" -> n.nodes("opts").filter { it.optBoolean("on") }.let { on -> if (n.optBoolean("multi")) on.filter { !it.optBoolean("off") } else on.take(1) }.map { Part.Text(name, it.optString("v")) }
            "check", "switch" -> ticked(n, n.optBoolean("on"))
            "lookup" -> if (n.optBoolean("multi")) n.nodes("opts").filter { it.optBoolean("on") }.map { Part.Text(name, it.optString("v")) } else listOf(Part.Text(name, n.optString("value")))
            else -> {
                val kind = n.optString("kind")
                val value = n.optString("value")
                when {
                    n.optString("t") == "input" && kind in PICKED && !n.optBoolean("ro") -> listOf(Part.Text(name, value))
                    off || name.isEmpty() && n.optString("id").isEmpty() -> emptyList()
                    else -> listOf(Part.Text(name, if (kind == "phone") international(value) else value))
                }
            }
        }
    }

    /** Whether a field that sends [parts] needs no closer look before it is sent. */
    private fun sound(n: JSONObject, parts: List<Part>): Boolean {
        val value = n.optString("value").trim()
        if (n.optBoolean("req") && parts.none { it is Part.Text && it.value.trim().isNotEmpty() }) return false
        if (n.optBoolean("req") && n.optString("t") in setOf("check", "switch") && !n.optBoolean("on")) return false
        if (n.optString("t") != "input" || value.isEmpty()) return true
        return when (n.optString("kind")) {
            "email" -> android.util.Patterns.EMAIL_ADDRESS.matcher(value).matches()
            "number" -> value.toDoubleOrNull() != null
            else -> true
        }
    }

    private fun chosen(n: JSONObject): List<String> {
        val opts = n.nodes("opts")
        val on = opts.filter { it.optBoolean("on") }.map { it.optString("v") }
        if (on.isNotEmpty() || n.optBoolean("multi") || n.optString("kind") == "search") return on
        return opts.firstOrNull { !it.optBoolean("off") }?.let { listOf(it.optString("v")) }.orEmpty()
    }

    private fun ticked(n: JSONObject, on: Boolean): List<Part> = when {
        n.optBoolean("off") -> emptyList()
        on -> listOf(Part.Text(n.optString("name"), n.optString("value").ifEmpty { "on" }))
        n.has("else") -> listOf(Part.Text(n.optString("name"), n.optString("else")))
        else -> emptyList()
    }

    /** Draws the rows of a long table as they come near the screen. */
    private inner class Rows(private val table: View) : ViewTreeObserver.OnPreDrawListener, View.OnAttachStateChangeListener {
        private val rows = mutableListOf<Pair<Int, Later>>()
        private var tall = 0L
        private var seen = 0
        private val at = IntArray(2)

        fun add(number: Int, row: Later) {
            row.box.minimumHeight = look.dp(FIRST_GUESS)
            rows.add(number to row)
        }

        fun watch() {
            if (rows.isNotEmpty()) table.addOnAttachStateChangeListener(this)
        }

        override fun onViewAttachedToWindow(v: View) = table.viewTreeObserver.addOnPreDrawListener(this)

        override fun onViewDetachedFromWindow(v: View) = table.viewTreeObserver.removeOnPreDrawListener(this)

        override fun onPreDraw(): Boolean {
            if (rows.isEmpty() || !table.isShown) return true
            table.getLocationInWindow(at)
            val screen = table.rootView.height
            var spare = ROWS_AHEAD
            var more = false
            val done = mutableListOf<Pair<Int, Later>>()
            for (one in rows) {
                val box = one.second.box
                if (one.second.drawn) {
                    done.add(one)
                    continue
                }
                if (box.visibility == View.GONE) continue
                val top = at[1] + box.top
                if (top > screen * 2) break
                if (at[1] + box.bottom < -screen) continue
                val visible = top < screen && at[1] + box.bottom > 0
                if (!visible && spare-- <= 0) {
                    more = true
                    continue
                }
                one.second.draw()
                reached = maxOf(reached, one.first + 1)
                box.measure(View.MeasureSpec.makeMeasureSpec(table.width, View.MeasureSpec.EXACTLY), View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
                tall += box.measuredHeight
                seen++
                done.add(one)
            }
            if (done.isEmpty()) return true
            rows.removeAll(done.toSet())
            if (seen > 0 && seen <= GUESSES) for (one in rows) one.second.box.minimumHeight = (tall / seen).toInt()
            if (more) table.postInvalidateOnAnimation()
            return true
        }
    }

    /** On a page to sign in with, buttons stand in the middle. */
    private val centred = host.page.optBoolean("public") && host.page.optBoolean("center")

    /** Rows of every repeat are numbered together, so that no two fields have one name. */
    private var rowCount = 0

    private var autoJob: Job? = null

    private fun changed(place: Place, typed: Boolean) {
        sync()
        val form = place.form
        for (w in watchers.toList()) if (w.first === form || w.first === ANY) w.second()
        if (form == null || !form.optBoolean("auto")) return
        autoJob?.cancel()
        autoJob = host.scope.launch {
            delay(if (typed) 600 else 60)
            host.submit(this@Surface, form, null, quiet = true)
        }
    }

    private fun bind(n: JSONObject, place: Place, read: () -> List<Part>, write: (String) -> Unit, check: () -> Boolean = { true }) {
        bounds.add(Bound(n.optString("name"), n.optString("id"), place.form, n.optString("form"), place.gates, read, write, check, place.rows))
    }

    private fun fill(into: LinearLayout, nodes: List<JSONObject>, place: Place) {
        var banner = false
        for (n in nodes) {
            val v = view(n, place) ?: continue
            val p = (v.layoutParams as? LinearLayout.LayoutParams) ?: LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            if (into.childCount > 0) {
                if (into.orientation == LinearLayout.VERTICAL) p.topMargin = maxOf(p.topMargin, look.dp(8)) else p.marginStart = maxOf(p.marginStart, look.dp(8))
                if (banner && (listOf(n) + n.nodes("c")).any { it.optString("kind") == "round" }) p.topMargin = -look.dp(20)
            }
            banner = n.optString("kind") == "cover"
            if (centred && into.orientation == LinearLayout.VERTICAL && n.optString("t") in setOf("button", "menu", "image")) p.gravity = Gravity.CENTER_HORIZONTAL
            into.addView(v, p)
        }
    }

    private fun view(n: JSONObject, place: Place): View? {
        val rule = n.optJSONObject("when")
        if (rule == null) return plain(n, place)
        val inner = plain(n, behind(rule, place)) ?: return null
        gates.add(Gate(inner, rule, place.form, place.rows))
        return inner
    }

    private fun plain(n: JSONObject, place: Place): View? = when (n.optString("t")) {
        "heading" -> text(n, when (n.optInt("level")) { 1 -> 22f; 2 -> 18f; else -> 16f }, true)
        "text" -> text(n, 15f, false)
        "button" -> button(n, place)
        "menu" -> menu(n, place)
        "image" -> image(n)
        "card" -> card(n, place)
        "line" -> line(n, place)
        "group" -> look.column().also { fill(it, n.nodes("c"), place) }
        "alert" -> alert(n, place)
        "table" -> table(n, place)
        "picks" -> picks(n, place)
        "tabs" -> tabs(n, place)
        "fold" -> fold(n, place)
        "form" -> look.column().also { fill(it, n.nodes("c"), Place(n, place.gates, place.rows)) }
        "input" -> input(n, place, false)
        "textarea" -> input(n, place, true)
        "select" -> select(n, place)
        "radio" -> radio(n, place)
        "check", "switch" -> tick(n, place)
        "file" -> if (n.optString("kind") in setOf("banner", "photo")) picture(n, place) else file(n, place)
        "portrait" -> portrait(n, place)
        "hidden" -> {
            var value = n.optString("value")
            bind(n, place, { listOf(Part.Text(n.optString("name"), value)) }, { value = it })
            null
        }
        "lookup" -> lookup(n, place)
        "repeat" -> repeat(n, place)
        "progress" -> progress(n)
        "rule" -> View(context).apply {
            setBackgroundColor(look.border)
            layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, look.dp(1))
        }
        "video" -> if (n.optString("kind") == "loop") Clip(context, host, n.optString("src"), n.optString("value")) else look.button(n.optString("label").ifEmpty { context.getString(R.string.shell_play) }, "play", "soft") { host.outside(host.absolute(n.optString("src"))) }.wrap()
        "captcha" -> CaptchaView(host, look, n).also { v ->
            bounds.add(Bound("captcha_id", "", place.form, "", place.gates, { v.parts() }, {}, { v.check() }, place.rows))
            jobs.add(host.scope.launch { v.start() })
        }.root
        "countdown" -> countdown(n)
        "frame" -> frame(n, place)
        "total" -> total(n, place)
        "apikeys" -> ApiKeys(PartScope(place), n).root
        "map" -> StreetMap(host, look, n)
        else -> {
            val custom = Shell.config.nodes[n.optString("t")]
            if (custom == null) android.util.Log.e(TAG, "the app does not know the page part '${n.optString("t")}'")
            custom?.invoke(PartScope(place), n)
        }
    }

    private fun View.wrap(): View = apply { layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT) }

    // Text.

    private fun text(n: JSONObject, size: Float, bold: Boolean): View {
        val t = look.label(spans(n.nodes("s")), size, look.text, bold)
        if (n.nodes("s").any { it.optString("h").isNotEmpty() || it.has("q") }) t.movementMethod = LinkMovementMethod.getInstance()
        if (n.nodes("s").any { it.optBoolean("c") }) t.setTextIsSelectable(true)
        if (n.optString("align") == "center") t.gravity = Gravity.CENTER
        return t
    }

    fun spans(list: List<JSONObject>): CharSequence {
        val out = SpannableStringBuilder()
        for (s in list) {
            val at = out.length
            val help = s.optJSONObject("q")
            if (help != null) {
                host.mark(out, help)
                continue
            }
            val icon = s.optString("i")
            if (icon.isNotEmpty()) {
                val res = look.iconRes(icon)
                if (res != 0) {
                    ContextCompat.getDrawable(context, res)?.mutate()?.let { d ->
                        d.setTint(look.muted)
                        d.setBounds(0, 0, look.dp(17), look.dp(17))
                        out.append("￼")
                        out.setSpan(ImageSpan(d, ImageSpan.ALIGN_BOTTOM), at, out.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
                        out.append(" ")
                    }
                }
                continue
            }
            val time = s.optString("d")
            val tone = s.optString("k")
            val body = if (time.isNotEmpty()) When.show(context, time, s.optString("f"), host.zone) ?: s.optString("x") else s.optString("x")
            out.append(body)
            val end = out.length
            fun span(what: Any) = out.setSpan(what, at, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            if (s.optBoolean("b")) span(StyleSpan(Typeface.BOLD))
            if (s.optBoolean("m")) span(ForegroundColorSpan(look.muted))
            if (s.optBoolean("c")) span(TypefaceSpan("monospace"))
            if (tone.isNotEmpty()) {
                val fill = look.color(s.optString("bg")) ?: look.solid(tone)
                val ink = look.color(s.optString("fg")) ?: if (tone == "accent") look.onPrimary else look.inkOn(fill)
                // A pill is one piece, so a long text goes without it to be able to wrap.
                if (body.length <= 30) {
                    span(BadgeSpan(fill, ink, look.dp(8), look.dp(3)))
                } else {
                    span(BackgroundColorSpan(fill))
                    span(ForegroundColorSpan(ink))
                    span(StyleSpan(Typeface.BOLD))
                }
            }
            val href = s.optString("h")
            if (href.isNotEmpty()) {
                span(object : ClickableSpan() {
                    override fun onClick(widget: View) = host.follow(this@Surface, href)

                    override fun updateDrawState(ds: TextPaint) {
                        ds.color = look.info
                    }
                })
            }
        }
        return out
    }

    private fun countdown(n: JSONObject): View {
        val v = look.label("", 14f, look.muted)
        val end = android.os.SystemClock.elapsedRealtime() + n.optString("value").toLongOrNull().let { (it ?: 0) * 1000 }
        jobs.add(host.scope.launch {
            while (true) {
                val left = maxOf(0L, (end - android.os.SystemClock.elapsedRealtime()) / 1000)
                v.text = n.optString("label").ifEmpty { "%s" }.replace("%s", "%02d:%02d:%02d".format(left / 3600, left % 3600 / 60, left % 60))
                delay(1000)
            }
        })
        return v
    }

    // Blocks.

    private fun card(n: JSONObject, place: Place): View {
        val v = look.column(14)
        val base = look.box(look.card, if (n.optString("tone") == "bad") look.bad else look.border)
        val act = n.optJSONObject("do")
        if (act != null) {
            look.touch(v, base)
            v.setOnClickListener { host.act(this, act, place.form) }
        } else {
            v.background = base
        }
        fill(v, n.nodes("c"), place)
        return v
    }

    private fun alert(n: JSONObject, place: Place): View {
        val tone = look.tone(n.optString("tone"))
        val v = look.column(12)
        v.background = look.box(look.faint(tone, 30), look.faint(tone, 120))
        fill(v, n.nodes("c"), place)
        return v
    }

    private fun line(n: JSONObject, place: Place): View {
        val kids = n.nodes("c")
        if (n.optString("kind") == "strip" && kids.all { it.optString("t") == "button" }) {
            return look.strip(kids.map { k ->
                look.pill(k.optString("label"), k.optString("tone").isEmpty()).apply {
                    setOnClickListener { host.act(this@Surface, k.optJSONObject("do") ?: JSONObject(), place.form) }
                }
            })
        }
        val title = n.optString("kind") == "title"
        val v = FlowLayout(context, look.dp(8), if (title) "end" else n.optString("align").ifEmpty { if (centred && kids.all { control(it) || it.optString("t") == "text" }) "center" else "" }, kids.any { labelledField(it) })
        val wide = kids.filterNot { tiny(it) }.singleOrNull()?.takeIf { kids.size > 1 && wordy(it) }
        for (k in kids) {
            val c = view(k, place) ?: continue
            snug(c)
            val basis = if (title && k.optString("t") == "heading") 160 else basis(k)
            val own = c.layoutParams
            v.addView(c, FlowLayout.LP(if (own != null && own.width > 0) own.width else ViewGroup.LayoutParams.WRAP_CONTENT, if (own != null && own.height > 0) own.height else ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(basis), k === wide && basis == 0))
        }
        return v
    }

    /**
     * Lets the texts of a column in a line be as wide as they are. Asking for the whole
     * width, they would get no more than a picture above them has.
     */
    private fun snug(v: View) {
        val box = v as? LinearLayout ?: return
        if (box.orientation != LinearLayout.VERTICAL) return
        for (i in 0 until box.childCount) {
            val one = box.getChildAt(i)
            if (one is TextView && one !is EditText || one is FlowLayout) one.layoutParams.width = ViewGroup.LayoutParams.WRAP_CONTENT
            snug(one)
        }
    }

    /** A part that takes no more room than an icon, so it can stay beside a text that wraps. */
    private fun tiny(n: JSONObject): Boolean = when (n.optString("t")) {
        "hidden" -> true
        "button", "menu" -> bare(n)
        "image" -> n.optInt("size") in 1..48 || n.optInt("size") == 0 && n.optString("kind") in setOf("small", "round")
        "check", "switch" -> n.optString("label").isEmpty() || n.optString("kind") == "plain"
        "text" -> n.nodes("s").let { s -> s.isNotEmpty() && s.all { it.has("i") || it.optString("x").isBlank() } }
        "form", "line", "group" -> n.nodes("c").let { c -> c.isNotEmpty() && c.all { tiny(it) } }
        else -> false
    }

    private fun wordy(n: JSONObject): Boolean = when (n.optString("t")) {
        "text", "heading" -> true
        "line", "group" -> n.nodes("c").all { wordy(it) || tiny(it) }
        else -> false
    }

    /** The least width a part of a line asks for when it takes what is left of the line, or 0 when it is as wide as what it shows. */
    private fun basis(n: JSONObject): Int = when (n.optString("t")) {
        "input", "select", "file" -> if (n.optString("kind") == "search") 200 else 140
        "lookup" -> 200
        "text", "heading", "button", "menu", "image", "check", "switch", "countdown", "hidden", "total", "video" -> 0
        "radio" -> if (n.optString("kind") in setOf("strip", "grid")) WHOLE else 0
        "group", "form" -> n.nodes("c").maxOfOrNull { basis(it) } ?: 0
        "card" -> maxOf(140, n.nodes("c").maxOfOrNull { basis(it) } ?: 0)
        "line" -> if (n.nodes("c").any { basis(it) > 0 }) WHOLE else 0
        else -> WHOLE
    }

    private fun labelledField(n: JSONObject): Boolean = when (n.optString("t")) {
        "input", "select", "lookup", "file", "radio" -> n.optString("label").isNotEmpty()
        "group", "form" -> n.nodes("c").any { labelledField(it) }
        else -> false
    }

    private fun fold(n: JSONObject, place: Place): View {
        val v = look.column()
        val body = look.column()
        body.setPadding(0, look.dp(4), 0, look.dp(8))
        val open = n.optBoolean("open")
        val head = look.row()
        val arrow = look.icon(if (open) "chevron-up" else "chevron-down", look.muted, 16)
        head.addView(look.label(n.optString("label"), 16f, look.text, true), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        n.optJSONObject("help")?.let { head.addView(question(it), LinearLayout.LayoutParams(look.dp(32), look.dp(32)).apply { marginEnd = look.dp(8) }) }
        head.addView(arrow)
        head.minimumHeight = look.dp(48)
        body.visibility = if (open) View.VISIBLE else View.GONE
        val rest = if (open) null else later(body, n.nodes("c"), place)
        if (rest == null) fill(body, n.nodes("c"), place)
        head.setOnClickListener {
            val show = body.visibility != View.VISIBLE
            if (show) rest?.draw()
            body.visibility = if (show) View.VISIBLE else View.GONE
            arrow.setImageResource(look.iconRes(if (show) "chevron-up" else "chevron-down"))
        }
        v.addView(head)
        v.addView(body)
        return v
    }

    private fun question(n: JSONObject): View = look.icon("question-mark", look.info, 32).apply {
        setPadding(look.dp(7), look.dp(7), look.dp(7), look.dp(7))
        contentDescription = n.optString("label")
        setOnClickListener { host.hint(n) }
    }

    private fun tabs(n: JSONObject, place: Place): View {
        val v = look.column()
        val list = n.nodes("tabs")
        val keep = host.tabOf(n.optString("id"))
        // Tabs that lead to a page have no key, and the server says which one is open.
        var active = if (keep.isEmpty()) -1 else list.indexOfFirst { it.optString("key") == keep }
        if (active < 0) active = maxOf(0, list.indexOfFirst { it.optBoolean("active") })
        val heads = list.mapIndexed { i, t -> look.pill(t.optString("label"), i == active) }
        v.addView(look.strip(heads))
        val rest = arrayOfNulls<Later>(list.size)
        val bodies = list.mapIndexed { i, t ->
            look.column().also { b ->
                if (i != active) rest[i] = later(b, t.nodes("c"), place)
                if (rest[i] == null) fill(b, t.nodes("c"), place)
                v.addView(b, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = look.dp(12) })
            }
        }
        fun show(i: Int) {
            rest.getOrNull(i)?.draw()
            bodies.forEachIndexed { k, b -> b.visibility = if (k == i) View.VISIBLE else View.GONE }
            heads.forEachIndexed { k, h -> look.mark(h, k == i) }
        }
        list.forEachIndexed { i, t ->
            heads[i].setOnClickListener {
                if (t.optString("href").isNotEmpty()) {
                    host.go(t.optString("href"))
                } else {
                    host.keepTab(n.optString("id"), t.optString("key"))
                    show(i)
                }
            }
        }
        show(active)
        return v
    }

    /** A table is a list of cards on a phone. Those of a long one are drawn when they come near the screen. */
    private fun table(n: JSONObject, place: Place): View {
        val v = look.column()
        val cols = n.optJSONArray("cols") ?: JSONArray()
        val rows = n.nodes("rows")
        val near = Rows(v)
        rows.forEachIndexed { i, r ->
            if (!r.has("cells")) return@forEachIndexed
            val pick = cells(r).flatten().firstOrNull { picked(it) }
            val box = if (pick == null) look.column() else PickRow().apply { layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT) }
            val rule = r.optJSONObject("when")
            if (rule != null) gates.add(Gate(box, rule, place.form, place.rows))
            val at = behind(rule, place)
            val wait = if (rows.size > LONG && i >= maxOf(ready, FIRST_ROWS)) later(box, cells(r).flatten(), at) { row(it, r, cols, at) } else null
            if (wait == null) row(box, r, cols, at) else near.add(i, wait)
            v.addView(box, below(v))
        }
        if (rows.size > LONG) reached = maxOf(reached, minOf(rows.size, maxOf(ready, FIRST_ROWS)))
        near.watch()
        return v
    }

    /**
     * The first cell with words is the title, with the box to tick and the picture before it
     * and the buttons that are only icons after it. The rest have the column's name.
     */
    private fun row(box: LinearLayout, r: JSONObject, cols: JSONArray, at: Place) {
        box.setPadding(look.dp(12), look.dp(12), look.dp(12), look.dp(12))
        val base = look.box(look.card, look.border)
        val act = r.optJSONObject("do")
        if (act != null) {
            look.touch(box, base)
            box.setOnClickListener { host.act(this, act, at.form) }
        } else {
            box.background = base
        }
        val head = look.row()
        box.addView(head)
        val pick = cells(r).flatten().firstOrNull { picked(it) }
        if (pick != null && box is PickRow) pick(box, head, pick, base, at)
        var named = false
        var number: Pair<String, List<JSONObject>>? = null
        val pair = cols.length() == 0 && cells(r).size == 2 && cells(r).last().all { short(it) }
        cells(r).forEachIndexed { i, all ->
            val kids = all.filterNot { picked(it) }
            if (kids.isEmpty()) return@forEachIndexed
            val name = cols.optString(i)
            when {
                kids.all { bare(it) } -> head.addView(line(JSONObject().put("c", JSONArray(kids)), at), beside(head))
                !named && kids.all { it.optString("t") == "check" || it.optString("t") == "image" } ->
                    for (k in kids) (if (k.optString("t") == "check" && !k.has("when")) tick(k, at, true) else view(k, at))?.let { c ->
                        val own = c.layoutParams
                        head.addView(c, beside(head).apply {
                            if (own != null && own.width > 0) width = own.width
                            if (own != null && own.height > 0) height = own.height
                        })
                    }
                !named && kids.all { nothing(it) } -> Unit
                !named && name.isNotEmpty() && numbered(kids) && cells(r).drop(i + 1).any { rest -> rest.any { it.optString("t") == "text" && !nothing(it) } } -> number = name to kids
                kids.all { control(it) } -> box.addView(line(JSONObject().put("c", JSONArray(kids)), at), below(box))
                !named -> {
                    named = true
                    val t = look.column()
                    fill(t, kids, at)
                    (t.getChildAt(0) as? TextView)?.let { it.setTypeface(it.typeface, Typeface.BOLD) }
                    head.addView(t, beside(head).apply {
                        width = 0
                        weight = 1f
                    })
                }
                pair && i == 1 -> head.addView(look.column().also { fill(it, kids, at) }, beside(head))
                name.isEmpty() || kids.any { called(it, name) } -> box.addView(look.column().also { fill(it, kids, at) }, below(box))
                else -> {
                    val row = look.row()
                    row.addView(look.label(name, 13f, look.muted), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 2f))
                    row.addView(look.column().also { fill(it, kids, at) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 3f))
                    box.addView(row, below(box))
                }
            }
        }
        number?.let { (name, kids) ->
            val row = look.row()
            row.addView(look.label(name, 13f, look.muted), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 2f))
            row.addView(look.column().also { fill(it, kids, at) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 3f))
            box.addView(row, below(box))
        }
        if (head.childCount == 0) box.removeView(head)
    }

    // Picking rows.

    private fun picked(n: JSONObject): Boolean = n.optString("t") == "check" && n.optString("kind") == "pick"

    /** The bar that floats over the page while rows are picked. */
    private inner class Picks(val name: String, val place: Place) {
        fun boxes(): List<Bound> = bounds.filter { it.name == name && it.form === place.form }

        fun any(): Boolean = boxes().any { it.read().isNotEmpty() }

        fun all(on: Boolean) {
            for (b in boxes()) b.write(if (on) "1" else "")
            show()
        }

        fun show() {
            host.floating(any())
            changed(place, false)
        }
    }

    /** Lets go of the picked rows. False when there were none. */
    fun unpick(): Boolean {
        val p = picks ?: return false
        if (!p.any()) return false
        p.all(false)
        return true
    }

    private fun picks(n: JSONObject, place: Place): View? {
        val bar = look.row()
        bar.background = look.box(look.card, look.border, 28)
        bar.elevation = look.dp(8).toFloat()
        bar.setPadding(look.dp(8), look.dp(8), look.dp(8), look.dp(8))
        val p = Picks(n.optString("value"), place)
        bar.addView(look.button(n.optString("label"), tone = "soft") { p.all(p.boxes().any { it.read().isEmpty() }) }, beside(bar))
        for (k in n.nodes("c")) view(k, place)?.let { bar.addView(it, beside(bar)) }
        picks = p
        host.float(bar)
        return null
    }

    private fun pick(box: PickRow, head: LinearLayout, n: JSONObject, base: GradientDrawable, place: Place) {
        val mark = look.icon("check", look.primary)
        head.addView(mark, LinearLayout.LayoutParams(look.dp(20), look.dp(20)).apply { marginEnd = look.dp(10) })
        var on = n.optBoolean("on")
        fun style() {
            mark.visibility = if (on) View.VISIBLE else View.GONE
            base.setColor(if (on) ColorUtils.blendARGB(look.card, look.primary, 0.15f) else look.card)
            base.setStroke(maxOf(1, look.dp(if (on) 2 else 1)), if (on) look.primary else look.border)
            box.isSelected = on
        }
        style()
        bind(n, place, { ticked(n, on) }, { v ->
            on = v.isNotEmpty() && v != "0" && v != "false"
            style()
        })
        box.toggle = {
            on = !on
            style()
            picks?.show()
        }
        ViewCompat.addAccessibilityAction(box, n.optString("label")) { _, _ ->
            box.toggle()
            true
        }
    }

    /** A row that is picked by holding it down, and by a tap while others are picked. */
    @SuppressLint("ViewConstructor")
    private inner class PickRow : LinearLayout(context) {
        var toggle: () -> Unit = {}
        private val slop = ViewConfiguration.get(context).scaledTouchSlop
        private var x = 0f
        private var y = 0f
        private var mine = false
        private var spent = false
        private val hold = Runnable {
            mine = true
            spent = true
            val now = SystemClock.uptimeMillis()
            val stop = MotionEvent.obtain(now, now, MotionEvent.ACTION_CANCEL, x, y, 0)
            super.dispatchTouchEvent(stop)
            stop.recycle()
            performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
            toggle()
        }

        init {
            orientation = VERTICAL
        }

        override fun dispatchTouchEvent(e: MotionEvent): Boolean {
            when (e.actionMasked) {
                MotionEvent.ACTION_DOWN -> {
                    x = e.x
                    y = e.y
                    spent = false
                    mine = picks?.any() == true
                    if (!mine) postDelayed(hold, ViewConfiguration.getLongPressTimeout().toLong())
                }
                MotionEvent.ACTION_MOVE -> if (abs(e.x - x) > slop || abs(e.y - y) > slop) {
                    spent = true
                    removeCallbacks(hold)
                }
                MotionEvent.ACTION_UP -> {
                    removeCallbacks(hold)
                    if (mine && !spent) {
                        playSoundEffect(SoundEffectConstants.CLICK)
                        toggle()
                    }
                }
                MotionEvent.ACTION_CANCEL -> removeCallbacks(hold)
            }
            if (!mine) super.dispatchTouchEvent(e)
            return true
        }

        override fun onDetachedFromWindow() {
            removeCallbacks(hold)
            super.onDetachedFromWindow()
        }
    }

    /** A cell that only has the number of its row, which says less than the name after it. */
    private fun numbered(kids: List<JSONObject>): Boolean = kids.size == 1 && kids[0].optString("t") == "text" &&
        kids[0].nodes("s").let { s -> s.none { it.has("h") || it.has("k") || it.has("d") } && s.joinToString("") { it.optString("x") }.trim().let { x -> x.isNotEmpty() && x.all { it.isDigit() } } }

    private fun beside(row: LinearLayout) = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
        if (row.childCount > 0) marginStart = look.dp(10)
    }

    /** A text short enough to stand at the end of a line. */
    private fun short(n: JSONObject): Boolean = n.optString("t") == "text" && n.nodes("s").sumOf { it.optString("x").length } <= 24

    /** A button that is only an icon. */
    private fun bare(n: JSONObject): Boolean = n.optString("t") in setOf("button", "menu") && (n.optString("kind") == "icon" || n.optString("kind") == "hint")

    /** A button, or a form that shows nothing else. */
    private fun control(n: JSONObject): Boolean = when (n.optString("t")) {
        "button", "menu", "hidden" -> true
        "form", "line", "group" -> n.nodes("c").all { control(it) }
        else -> false
    }

    /** Whether a field in the part has the name itself. */
    private fun called(n: JSONObject, name: String): Boolean = n.optString("t") in FIELDS && n.optString("kind") != "plain" && n.optString("label") == name || inside(n).any { called(it, name) }

    /** A dash that says a cell is empty. */
    private fun nothing(n: JSONObject): Boolean = n.optString("t") == "text" && n.nodes("s").all { s -> !s.has("i") && !s.has("d") && s.optString("x").all { it.isWhitespace() || it in "-–—" } }

    private fun below(parent: LinearLayout) = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
        if (parent.childCount > 0) topMargin = look.dp(8)
    }

    private fun progress(n: JSONObject): View = ProgressBar(context, null, android.R.attr.progressBarStyleHorizontal).apply {
        val most = n.optString("max").toFloatOrNull() ?: 1f
        max = 1000
        progress = if (most > 0) ((n.optString("value").toFloatOrNull() ?: 0f) / most * 1000).toInt() else 0
        progressTintList = android.content.res.ColorStateList.valueOf(look.primary)
    }

    private fun image(n: JSONObject): View {
        val kind = n.optString("kind")
        val tall = n.optInt("size").let { if (it > 0) it else if (kind == "small" || kind == "round") 56 else 0 }
        val v = ImageView(context)
        v.contentDescription = n.optString("label")
        v.scaleType = ImageView.ScaleType.FIT_CENTER
        when {
            kind == "round" -> {
                look.round(v)
                if (tall >= 72) v.foreground = look.ring(look.card, 3)
                v.layoutParams = LinearLayout.LayoutParams(look.dp(tall), look.dp(tall))
            }
            kind == "cover" -> {
                look.rounded(v, 12)
                v.adjustViewBounds = true
                v.maxHeight = look.dp(260)
                v.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            }
            n.optInt("size") > 0 -> {
                v.adjustViewBounds = true
                v.maxWidth = look.dp(tall * 5)
                v.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(tall))
            }
            tall > 0 -> v.layoutParams = LinearLayout.LayoutParams(look.dp(tall), look.dp(tall))
            else -> {
                v.adjustViewBounds = true
                v.maxHeight = look.dp(360)
                v.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            }
        }
        host.images.into(v, n.optString("src"), look.dp(if (tall > 0) tall else 480))
        n.optJSONObject("do")?.let { a -> v.setOnClickListener { host.act(this, a, null) } }
        return v
    }

    /** An amount that follows what is ticked in the form around it. */
    private fun total(n: JSONObject, place: Place): View {
        val data = n.optJSONObject("data") ?: JSONObject()
        val adds = data.optJSONObject("adds") ?: JSONObject()
        val unit = data.optJSONObject("unit")
        val v = look.label("", 18f, look.text, true)
        val at = PartScope(place)
        fun count() {
            var sum = data.optLong("base") + at.values(data.optString("field")).sumOf { adds.optLong(it) }
            if (unit != null) {
                val had = unit.optString("included").toIntOrNull() ?: 0
                sum += (maxOf(had, at.value(unit.optString("field")).toIntOrNull() ?: had) - had) * (unit.optString("cents").toLongOrNull() ?: 0L)
            }
            v.text = listOf(n.optString("label"), Money.show(sum, data.optString("currency"), host.lang) + data.optString("per")).filter { it.isNotEmpty() }.joinToString(" ")
        }
        at.watch { count() }
        v.post { count() }
        return v
    }

    /**
     * A part loaded from its own address. With a form it follows that form's fields, and
     * the kind "more" waits for its button to be pressed.
     */
    private fun frame(n: JSONObject, place: Place): View {
        val v = look.column()
        val source = n.optString("form").let { if (it.isEmpty()) null else form(it) }
        val mark = Any()
        val inside = Place(place.form, place.gates, place.rows + mark)
        var job: Job? = null
        fun load(wait: Long, quiet: Boolean = false) {
            job?.cancel()
            job = host.scope.launch {
                delay(wait)
                val spinner = ProgressBar(context)
                if (!quiet) v.addView(spinner, 0, LinearLayout.LayoutParams(look.dp(32), look.dp(32)).apply { gravity = Gravity.CENTER_HORIZONTAL })
                val page = try {
                    host.fetch(framed(n.optString("url"), source))
                } finally {
                    v.removeView(spinner)
                }
                if (page == null && quiet) {
                    load(FRAME_AGAIN_MS, true)
                    return@launch
                }
                v.removeAllViews()
                bounds.removeAll { mark in it.rows }
                gates.removeAll { mark in it.rows }
                waiting.removeAll { it.within(mark) }
                if (page == null) {
                    v.addView(look.button(context.getString(R.string.shell_retry), "sync", "soft") { load(0) }.wrap())
                    return@launch
                }
                host.addSheets(page)
                fill(v, page.nodes("nodes"), inside)
                sync()
                val every = page.optInt("refresh")
                if (every > 0) load(every * 1000L, true)
            }.also { jobs.add(it) }
        }
        if (n.optString("kind") == "more") {
            v.addView(look.button(n.optString("label"), "", "soft") { load(0) }.wrap())
        } else {
            load(0)
            if (source != null) watchers.add(source to { load(300) })
        }
        return v
    }

    private fun framed(url: String, source: JSONObject?): String {
        val query = source?.let { parts(it) }.orEmpty().filterIsInstance<Part.Text>().filter { it.value.isNotEmpty() && it.name != "csrf_token" }
            .joinToString("&") { PageClient.enc(it.name) + "=" + PageClient.enc(it.value) }
        return if (query.isEmpty()) url else url + (if ('?' in url) "&" else "?") + query
    }

    // Buttons.

    private fun button(n: JSONObject, place: Place): View {
        val kind = n.optString("kind")
        if (kind == "hint") {
            return question(n)
        }
        val name = n.optString("label")
        val icon = n.optString("icon")
        val bare = kind == "icon" && icon.isNotEmpty() && look.iconRes(icon) != 0
        val act = n.optJSONObject("do") ?: JSONObject()
        val form = n.optString("form").let { id -> if (id.isEmpty()) null else form(id) ?: host.formOn(id) ?: JSONObject().put("id", id) } ?: place.form
        if (kind == "page") return page(name, n.optString("tone").isEmpty()) { if (!n.optBoolean("off")) host.act(this, act, form) }
        if (kind == "chip") return chip(n, name) { host.act(this, act, form) }
        if (kind == "link") return link(name, icon, n.optString("tone").isEmpty()) { host.act(this, act, form) }
        val b = look.button(if (bare) "" else name, icon, n.optString("tone")) { host.act(this, act, form) }
        if (bare) b.contentDescription = name
        val src = n.optString("src")
        if (src.isNotEmpty()) {
            val pic = ImageView(context)
            b.addView(pic, 0, LinearLayout.LayoutParams(look.dp(40), look.dp(40)).apply { marginEnd = look.dp(8) })
            host.images.into(pic, src, look.dp(40))
        }
        if (n.optBoolean("off")) {
            b.isEnabled = false
            b.alpha = 0.5f
            b.setOnClickListener(null)
        }
        return b.wrap()
    }

    /** The number of a page; the one shown stands on a disc. */
    private fun page(name: String, on: Boolean, onClick: () -> Unit): View {
        val v = look.label(name, 15f, if (on) look.onPrimary else look.primary, true)
        v.gravity = Gravity.CENTER
        v.minWidth = look.dp(36)
        v.setPadding(look.dp(6), 0, look.dp(6), 0)
        look.touch(v, look.box(if (on) look.primary else Color.TRANSPARENT, 0, 18))
        v.isFocusable = true
        v.isSelected = on
        v.setOnClickListener { onClick() }
        v.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(36))
        return v
    }

    /** An entry of a list, with the cross that takes it out. */
    private fun chip(n: JSONObject, name: String, onClick: () -> Unit): View {
        val v = look.row()
        v.setPadding(look.dp(14), look.dp(2), look.dp(4), look.dp(2))
        v.background = look.box(look.faint(look.primary, 50), look.primary, 20)
        v.addView(look.label(name, 14f))
        v.addView(look.icon("x", look.text, 36).apply {
            setPadding(look.dp(11), look.dp(11), look.dp(11), look.dp(11))
            contentDescription = n.optString("hint").ifEmpty { context.getString(R.string.shell_remove) } + ": " + name
            isFocusable = true
            setOnClickListener { onClick() }
        })
        return v.wrap()
    }

    /** An entry of a list of links; [on] is the one the page is at. */
    private fun link(name: String, icon: String, on: Boolean, onClick: () -> Unit): View {
        val ink = if (on) look.primary else look.info
        val v = look.row()
        v.setPadding(look.dp(4), look.dp(10), look.dp(4), look.dp(10))
        look.touch(v, look.box(Color.TRANSPARENT))
        if (icon.isNotEmpty() && look.iconRes(icon) != 0) v.addView(look.icon(icon, ink, 18), LinearLayout.LayoutParams(look.dp(18), look.dp(18)).apply { marginEnd = look.dp(8) })
        v.addView(look.label(name, 15f, ink, on))
        v.isFocusable = true
        v.setOnClickListener { onClick() }
        return v.wrap()
    }

    private fun menu(n: JSONObject, place: Place): View {
        val name = n.optString("label")
        val icon = n.optString("icon").ifEmpty { "menu" }
        lateinit var b: LinearLayout
        b = look.button(if (n.optString("kind") == "icon") "" else name, icon, n.optString("tone")) {
            val entries = n.nodes("c").filter { it.optString("t") == "button" }
            if (entries.size == n.nodes("c").size) {
                val m = PopupMenu(context, b)
                entries.forEachIndexed { i, e -> m.menu.add(0, i, i, e.optString("label")) }
                m.setOnMenuItemClickListener { item ->
                    host.act(this, entries[item.itemId].optJSONObject("do") ?: JSONObject(), place.form)
                    true
                }
                m.show()
            } else {
                host.sheet(name, n.nodes("c"))
            }
        }
        b.contentDescription = name
        return b.wrap()
    }

    // Fields.

    private fun labelled(n: JSONObject, field: View): LinearLayout {
        val v = look.column()
        val name = n.optString("label")
        val help = n.optJSONObject("help")
        if (name.isNotEmpty() || help != null) v.addView(host.asked(look.label(if (n.optBoolean("req") && !name.trimEnd().endsWith("*")) "$name *" else name, 14f, look.muted), help).apply { setPadding(0, 0, 0, look.dp(4)) })
        v.addView(field, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        val hint = n.optString("hint")
        if (hint.isNotEmpty()) v.addView(look.label(hint, 13f, look.muted))
        return v
    }

    private fun edit(n: JSONObject): EditText = EditText(context).apply {
        setText(n.optString("value"))
        hint = n.optString("ph")
        look.dress(this)
        isEnabled = !n.optBoolean("off")
        if (n.optInt("maxlen") > 0) filters = arrayOf(InputFilter.LengthFilter(n.optInt("maxlen")))
    }

    @SuppressLint("ClickableViewAccessibility")
    private fun input(n: JSONObject, place: Place, tall: Boolean): View {
        val kind = n.optString("kind")
        if (kind in PICKED && !n.optBoolean("ro")) return picked(n, place, kind)
        val e = edit(n)
        val base = InputType.TYPE_CLASS_TEXT
        e.inputType = when {
            tall -> base or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            kind == "password" -> base or InputType.TYPE_TEXT_VARIATION_PASSWORD
            kind == "email" -> base or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS
            kind == "url" -> base or InputType.TYPE_TEXT_VARIATION_URI
            kind == "tel" || kind == "phone" -> InputType.TYPE_CLASS_PHONE
            kind == "code" || kind == "numeric" -> InputType.TYPE_CLASS_NUMBER
            kind == "number" || kind == "decimal" || kind == "money" -> InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL or InputType.TYPE_NUMBER_FLAG_SIGNED
            else -> base
        }
        if (kind == "decimal" || kind == "money") e.keyListener = android.text.method.DigitsKeyListener.getInstance("0123456789.,-")
        if (tall) {
            e.minLines = 3
            e.gravity = Gravity.TOP
        } else {
            e.imeOptions = if (kind == "search") EditorInfo.IME_ACTION_SEARCH else EditorInfo.IME_ACTION_NEXT
            e.setOnEditorActionListener { _, action, _ ->
                val send = action == EditorInfo.IME_ACTION_SEARCH || action == EditorInfo.IME_ACTION_GO || action == EditorInfo.IME_ACTION_DONE
                if (send) place.form?.let { host.submit(this, it, null) }
                send
            }
        }
        when (kind) {
            "email" -> e.setAutofillHints(View.AUTOFILL_HINT_EMAIL_ADDRESS)
            "password" -> e.setAutofillHints(View.AUTOFILL_HINT_PASSWORD)
        }
        if (n.optBoolean("ro")) {
            e.keyListener = null
            e.setTextIsSelectable(true)
        }
        if (kind == "phone" && e.hint.isNullOrEmpty()) e.hint = "+"
        fun typed() = if (kind == "phone") international(e.text.toString()) else e.text.toString()
        bind(n, place, { if (n.optBoolean("off")) emptyList() else listOf(Part.Text(n.optString("name"), typed())).filter { it.name.isNotEmpty() || n.optString("id").isNotEmpty() } }, { e.setText(it) }) {
            val given = e.text.toString().trim()
            val wrong = when {
                n.optBoolean("req") && given.isEmpty() -> R.string.shell_field_required
                kind == "email" && given.isNotEmpty() && !android.util.Patterns.EMAIL_ADDRESS.matcher(given).matches() -> R.string.shell_field_invalid
                kind == "phone" && given.isNotEmpty() && given != n.optString("value").trim() && !PHONE.matches(international(given)) -> R.string.shell_phone_invalid
                kind == "number" && given.isNotEmpty() && given.toDoubleOrNull() == null -> R.string.shell_field_invalid
                else -> 0
            }
            e.error = if (wrong == 0) null else context.getString(wrong)
            if (wrong != 0) e.requestFocus()
            wrong == 0
        }
        var before = n.optString("value")
        val auto = place.form?.optBoolean("auto") == true
        e.doAfterTextChanged { if (!auto) changed(place, true) }
        if (auto) {
            if (kind == "search" || place.form?.optString("method") == "GET" && kind.isEmpty()) {
                e.doAfterTextChanged {
                    if (it.toString() != before) {
                        before = it.toString()
                        changed(place, true)
                    }
                }
            } else {
                e.setOnFocusChangeListener { _, has ->
                    if (!has && e.text.toString() != before) {
                        before = e.text.toString()
                        changed(place, false)
                    }
                }
            }
        }
        n.optJSONObject("find")?.let { return labelled(n, found(n, it, e, place)) }
        if (kind != "password") {
            val opts = n.nodes("opts")
            if (opts.isEmpty()) return labelled(n, e)
            return labelled(n, withButton(e, "chevron-down") { choose(n.optString("label"), opts, emptySet(), false) { got -> e.setText(got.firstOrNull().orEmpty()) } })
        }
        var shown = false
        return labelled(n, withButton(e, "eye") {
            shown = !shown
            val at = e.selectionEnd
            e.inputType = base or if (shown) InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD else InputType.TYPE_TEXT_VARIATION_PASSWORD
            e.setSelection(maxOf(0, at))
        })
    }

    /** A field whose text is looked up; the first hit is shown and fills the fields that are empty. */
    private fun found(n: JSONObject, find: JSONObject, e: EditText, place: Place): View {
        val v = look.column()
        val said = look.label("", 13f, look.muted)
        said.visibility = View.GONE
        fun say(text: String) {
            said.text = text
            said.visibility = if (text.isEmpty()) View.GONE else View.VISIBLE
        }
        v.addView(e, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        v.addView(said)
        fun member(o: JSONObject, names: String) = names.split(',').mapNotNull { k -> o.optString(k).takeIf { it.isNotEmpty() && it != "null" } }.joinToString(", ")
        var job: Job? = null
        e.doAfterTextChanged { typed ->
            job?.cancel()
            say("")
            val q = typed.toString().trim()
            if (q.length < find.optInt("min", 4)) return@doAfterTextChanged
            job = host.scope.launch {
                delay(700)
                try {
                    val hit = list(host.client.get(host.fillIn(find.optString("url"), this@Surface), mapOf(find.optString("param", "q") to q)), find.optString("path")).firstOrNull()
                    if (hit == null) {
                        say(n.strings("labels")["none"].orEmpty())
                        return@launch
                    }
                    say(member(hit, find.optString("label")))
                    for ((field, names) in find.strings("fill")) if (value(field).isNullOrEmpty()) set(field, member(hit, names))
                    changed(place, false)
                } catch (x: ApiException) {
                    android.util.Log.w(TAG, "the lookup was refused status=${x.status}")
                    say(if (x.status == 422) "" else n.strings("labels")[if (x.status == 400 || x.status == 404) "none" else "failed"].orEmpty())
                } catch (x: ApiUnreachable) {
                    say(n.strings("labels")["failed"].orEmpty())
                }
            }
        }
        return v
    }

    private fun withButton(field: View, icon: String, onClick: () -> Unit): View {
        val row = look.row()
        row.addView(field, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        row.addView(look.button("", icon, "soft", onClick), LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = look.dp(6) })
        return row
    }

    private fun picked(n: JSONObject, place: Place, kind: String): View {
        var value = n.optString("value")
        val t = look.label("", 16f)
        t.setPadding(look.dp(12), look.dp(12), look.dp(12), look.dp(12))
        look.touch(t, look.box(look.bg, look.border))
        fun show() {
            t.text = Pick.show(context, kind, value).ifEmpty { n.optString("ph").ifEmpty { "–" } }
            if (kind == "color") Pick.color(value)?.let { t.background = look.box(it, look.border) }
        }
        show()
        if (!n.optBoolean("off")) {
            t.setOnClickListener {
                Pick.ask(context, kind, value, !n.optBoolean("req")) { got ->
                    value = got
                    show()
                    changed(place, false)
                }
            }
        }
        bind(n, place, { listOf(Part.Text(n.optString("name"), value)) }, { value = it; show() }) {
            val missing = n.optBoolean("req") && value.isEmpty()
            t.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        return labelled(n, t)
    }

    private fun choose(title: String, opts: List<JSONObject>, on: Set<String>, multi: Boolean, done: (List<String>) -> Unit) =
        Chooser.show(context, look, title, opts, on, multi, done)

    private fun select(n: JSONObject, place: Place): View {
        val opts = n.nodes("opts")
        val multi = n.optBoolean("multi")
        var on = chosen(n)
        val t = look.label("", 16f)
        t.setPadding(look.dp(12), look.dp(12), look.dp(12), look.dp(12))
        look.touch(t, look.box(look.bg, look.border))
        fun show() {
            t.text = opts.filter { it.optString("v") in on }.joinToString(", ") { it.optString("x") }.ifEmpty { n.optString("ph").ifEmpty { "–" } }
        }
        show()
        t.setCompoundDrawablesRelativeWithIntrinsicBounds(0, 0, 0, 0)
        if (n.optBoolean("off")) {
            t.alpha = 0.5f
        } else {
            t.setOnClickListener {
                choose(n.optString("label"), opts.filter { !it.optBoolean("off") }, on.toSet(), multi) { got ->
                    if (got == on) return@choose
                    on = got
                    show()
                    changed(place, false)
                    n.optJSONObject("do")?.let { a -> host.act(this, a, place.form, on.firstOrNull().orEmpty()) }
                }
            }
        }
        bind(n, place, {
            when {
                n.optBoolean("off") -> emptyList()
                on.isEmpty() && !multi -> listOf(Part.Text(n.optString("name"), ""))
                else -> on.map { Part.Text(n.optString("name"), it) }
            }
        }, { v -> on = listOf(v); show() }) {
            val missing = n.optBoolean("req") && on.all { it.isEmpty() }
            t.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        return labelled(n, t)
    }

    private fun radio(n: JSONObject, place: Place): View {
        val opts = n.nodes("opts")
        val strip = n.optString("kind") == "strip"
        val grid = n.optString("kind") == "grid"
        val multi = n.optBoolean("multi")
        val on = opts.indices.filter { opts[it].optBoolean("on") }.let { if (multi) it else it.take(1) }.toMutableSet()
        val edge = strip || grid
        val off = n.optBoolean("off")
        val pills = opts.mapIndexed { i, o ->
            val name = o.optString("d").let { if (it.isEmpty()) o.optString("x") else (o.optString("x") + " " + When.show(context, it, o.optString("f"), host.zone)).trim() }
            look.pill(name, i in on, edge).apply {
                isEnabled = !off && !o.optBoolean("off")
                if (!isEnabled) alpha = 0.5f
                accessibilityDelegate = object : View.AccessibilityDelegate() {
                    override fun onInitializeAccessibilityNodeInfo(host: View, info: AccessibilityNodeInfo) {
                        super.onInitializeAccessibilityNodeInfo(host, info)
                        info.className = if (multi) "android.widget.CheckBox" else "android.widget.RadioButton"
                        info.isCheckable = true
                        info.isChecked = host.isSelected
                    }
                }
            }
        }
        val frame = look.box(look.bg, look.border)
        fun show() {
            pills.forEachIndexed { i, p -> look.mark(p, i in on, edge) }
            frame.setStroke(maxOf(1, look.dp(1)), look.border)
        }
        pills.forEachIndexed { i, p ->
            p.setOnClickListener {
                if (!multi && i in on) return@setOnClickListener
                if (!multi) on.clear()
                if (!on.remove(i)) on.add(i)
                show()
                changed(place, false)
            }
        }
        bind(n, place, { on.sorted().filter { !multi || !opts[it].optBoolean("off") }.map { Part.Text(n.optString("name"), opts[it].optString("v")) } }, { v ->
            val i = opts.indexOfFirst { it.optString("v") == v }
            if (i >= 0 && i !in on) {
                if (!multi) on.clear()
                on.add(i)
                show()
                changed(place, false)
            }
        }) {
            val missing = n.optBoolean("req") && on.isEmpty()
            if (missing) frame.setStroke(maxOf(1, look.dp(1)), look.bad)
            !missing
        }
        if (strip) return labelled(n, look.strip(pills))
        if (grid) return labelled(n, GridLayout(context, look.dp(8), look.dp(120)).apply { for (p in pills) addView(p) })
        val v = FlowLayout(context, look.dp(2))
        v.setPadding(look.dp(3), look.dp(3), look.dp(3), look.dp(3))
        v.background = frame
        for (p in pills) v.addView(p, FlowLayout.LP(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        return labelled(n, v).also { it.getChildAt(if (it.childCount > 1 && it.getChildAt(0) !== v) 1 else 0).layoutParams.width = ViewGroup.LayoutParams.WRAP_CONTENT }
    }

    /** [plain] leaves the words out, for a box beside what it is about. */
    private fun tick(n: JSONObject, place: Place, plain: Boolean = n.optString("kind") == "plain"): View {
        val name = n.optString("label")
        val b = if (n.optString("t") == "switch") SwitchCompat(context) else CheckBox(context).apply { buttonTintList = android.content.res.ColorStateList.valueOf(look.primary) }
        if (plain) b.contentDescription = name else b.text = if (n.optBoolean("req")) "$name *" else name
        b.setTextColor(look.text)
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
        b.minimumHeight = look.dp(if (plain) 36 else 46)
        b.isChecked = n.optBoolean("on")
        b.isEnabled = !n.optBoolean("off")
        val act = n.optJSONObject("do")
        var quiet = false
        b.setOnCheckedChangeListener { _, on ->
            if (quiet) return@setOnCheckedChangeListener
            changed(place, false)
            if (act != null) host.act(this, act, place.form, if (on) "1" else "0")
        }
        bind(n, place, { ticked(n, b.isChecked) }, { v ->
            quiet = true
            b.isChecked = v.isNotEmpty() && v != "0" && v != "false"
            quiet = false
            sync()
        }) {
            val missing = n.optBoolean("req") && !b.isChecked
            b.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        val help = n.optJSONObject("help") ?: return b
        val v = look.row()
        v.addView(b, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        v.addView(question(help))
        return v.wrap()
    }

    private fun file(n: JSONObject, place: Place): View {
        var chosen = emptyList<Uri>()
        val v = look.column()
        val names = look.label("", 14f, look.muted)
        names.visibility = View.GONE
        val src = n.optString("src")
        val now = ImageView(context)
        now.adjustViewBounds = true
        now.maxHeight = look.dp(140)
        now.scaleType = ImageView.ScaleType.FIT_START
        now.contentDescription = n.optString("label")
        now.visibility = if (src.isEmpty()) View.GONE else View.VISIBLE
        v.addView(now, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = look.dp(8) })
        if (src.isNotEmpty()) host.images.into(now, src, look.dp(480))
        v.addView(look.button(n.optString("ph").ifEmpty { context.getString(R.string.shell_choose_file) }, "upload", "soft") {
            host.activity.pickFiles(n.optString("accept"), n.optBoolean("multi")) { got ->
                if (got.isEmpty()) return@pickFiles
                chosen = got
                names.text = got.joinToString("\n") { PageClient.fileName(context, it) }
                names.setTextColor(look.muted)
                names.visibility = View.VISIBLE
                val one = got.singleOrNull()?.takeIf { context.contentResolver.getType(it)?.startsWith("image/") == true }
                if (one != null) host.images.chosen(now, one, look.dp(480)) else if (src.isEmpty()) now.visibility = View.GONE
                changed(place, false)
            }
        }.wrap())
        v.addView(names)
        bind(n, place, { if (chosen.isEmpty()) listOf(Part.NoFile(n.optString("name"))) else chosen.map { Part.File(n.optString("name"), it) } }, {}) {
            val missing = n.optBoolean("req") && chosen.isEmpty()
            if (missing) {
                names.setText(R.string.shell_field_required)
                names.setTextColor(look.bad)
                names.visibility = View.VISIBLE
            }
            !missing
        }
        return labelled(n, v)
    }

    /** The banner of a profile with the photo over its edge. */
    private fun portrait(n: JSONObject, place: Place): View = look.column().also { box ->
        for ((i, form) in n.nodes("c").withIndex()) {
            val v = view(form, place) ?: continue
            box.addView(v, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
                if (i > 0) {
                    topMargin = -look.dp(52)
                    marginStart = look.dp(12)
                }
            })
        }
    }

    /** One picture of a profile, with the buttons to replace and remove it on it. */
    private fun picture(n: JSONObject, place: Place): View {
        val banner = n.optString("kind") == "banner"
        val src = n.optString("src")
        var chosen: Uri? = null
        val v = if (banner) object : FrameLayout(context) {
            override fun onMeasure(w: Int, h: Int) = super.onMeasure(w, MeasureSpec.makeMeasureSpec(MeasureSpec.getSize(w) / 3, MeasureSpec.EXACTLY))
        } else FrameLayout(context)
        v.layoutParams = LinearLayout.LayoutParams(if (banner) ViewGroup.LayoutParams.MATCH_PARENT else look.dp(108), if (banner) ViewGroup.LayoutParams.WRAP_CONTENT else look.dp(104))
        val pic = ImageView(context)
        pic.scaleType = ImageView.ScaleType.CENTER_CROP
        if (banner) look.rounded(pic, 12) else {
            look.round(pic)
            pic.foreground = look.ring(look.card, 3)
        }
        pic.setBackgroundColor(look.primary)
        val fill = if (banner) FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT) else FrameLayout.LayoutParams(look.dp(96), look.dp(96), Gravity.CENTER_VERTICAL or Gravity.START)
        v.addView(pic, fill)
        if (src.isNotEmpty()) host.images.into(pic, src, look.dp(if (banner) 480 else 96))
        val letter = n.optString("ph")
        val initial = if (src.isEmpty() && letter.isNotEmpty()) look.label(letter, 34f, look.onPrimary, true).apply { gravity = Gravity.CENTER } else null
        if (initial != null) v.addView(initial, FrameLayout.LayoutParams(look.dp(96), look.dp(96), Gravity.CENTER_VERTICAL or Gravity.START))
        fun tool(icon: String, name: String, onClick: () -> Unit) = look.button("", icon, "soft", onClick).apply {
            contentDescription = name
            look.touch(this, look.box(0xCC0F172A.toInt(), 0, 18))
            (getChildAt(0) as ImageView).setColorFilter(android.graphics.Color.WHITE)
        }
        val pick = tool("upload", n.optString("label")) {
            host.activity.pickFiles(n.optString("accept"), false) { got ->
                val one = got.firstOrNull() ?: return@pickFiles
                chosen = one
                initial?.visibility = View.GONE
                host.images.chosen(pic, one, look.dp(if (banner) 480 else 96))
                changed(place, false)
            }
        }
        val remove = n.optJSONObject("do")?.let { act -> tool("trash", n.optString("hint")) { host.act(this, act, place.form) } }
        val side = look.dp(36)
        if (banner) {
            v.addView(look.row().apply {
                addView(pick, LinearLayout.LayoutParams(side, side))
                if (remove != null) addView(remove, LinearLayout.LayoutParams(side, side).apply { marginStart = look.dp(8) })
            }, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP or Gravity.END).apply { setMargins(look.dp(8), look.dp(8), look.dp(8), 0) })
        } else {
            v.addView(pick, FrameLayout.LayoutParams(side, side, Gravity.BOTTOM or Gravity.END))
            if (remove != null) v.addView(remove, FrameLayout.LayoutParams(side, side, Gravity.TOP or Gravity.END))
        }
        bind(n, place, { listOf(chosen?.let { Part.File(n.optString("name"), it) } ?: Part.NoFile(n.optString("name"))) }, {})
        return v
    }

    private fun lookup(n: JSONObject, place: Place): View {
        val find = n.optJSONObject("find") ?: JSONObject()
        val multi = n.optBoolean("multi")
        val opts = n.nodes("opts").filter { it.optBoolean("on") }.map { it.optString("v") to it.optString("x") }.toMutableList()
        var single = n.optString("value")
        val v = look.column()
        val chips = FlowLayout(context, look.dp(6))
        val e = edit(JSONObject().put("ph", n.optString("ph")).put("value", if (multi) "" else opts.firstOrNull()?.second.orEmpty()))
        e.inputType = InputType.TYPE_CLASS_TEXT
        val results = look.column()
        val spare = look.label("", 14f, look.muted)
        v.addView(chips)
        v.addView(e, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        v.addView(results)
        var writing = false
        fun chipsAgain() {
            chips.removeAllViews()
            if (multi) for (o in opts.toList()) {
                chips.addView(look.button(o.second, "x", "soft") {
                    opts.remove(o)
                    chipsAgain()
                    changed(place, false)
                }, ViewGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            }
        }
        chipsAgain()
        fun pick(o: JSONObject) {
            val id = o.opt(find.optString("value"))?.toString().orEmpty()
            val name = o.optString(find.optString("label"))
            writing = true
            if (multi) {
                if (opts.none { it.first == id }) opts.add(id to name)
                chipsAgain()
                e.setText("")
            } else {
                single = id
                e.setText(name)
                e.setSelection(name.length)
            }
            writing = false
            results.removeAllViews()
            for ((field, member) in find.strings("fill")) set(field, o.opt(member)?.takeIf { it != JSONObject.NULL }?.toString().orEmpty())
            changed(place, false)
        }
        var job: Job? = null
        e.doAfterTextChanged { typed ->
            if (writing) return@doAfterTextChanged
            if (!multi) single = ""
            job?.cancel()
            val q = typed.toString().trim()
            if (q.length < find.optInt("min", 1)) {
                results.removeAllViews()
                return@doAfterTextChanged
            }
            job = host.scope.launch {
                delay(300)
                val list = try {
                    val got = host.client.get(find.optString("url"), mapOf(find.optString("param", "q") to q))
                    list(got, find.optString("path"))
                } catch (x: ApiException) {
                    null
                } catch (x: ApiUnreachable) {
                    null
                }
                results.removeAllViews()
                if (list.isNullOrEmpty()) {
                    spare.setText(if (list == null) R.string.shell_load_error_text else R.string.shell_empty)
                    results.addView(spare)
                    return@launch
                }
                for (o in list.take(20)) {
                    val r = look.column(10)
                    r.addView(look.label(o.optString(find.optString("label")), 15f))
                    val sub = o.optString(find.optString("sub"))
                    if (sub.isNotEmpty() && sub != "null") r.addView(look.label(sub, 13f, look.muted))
                    look.touch(r, look.box(look.card, look.border, 6))
                    r.setOnClickListener { pick(o) }
                    results.addView(r)
                }
            }
        }
        bind(n, place, { if (multi) opts.map { Part.Text(n.optString("name"), it.first) } else listOf(Part.Text(n.optString("name"), single)) }, { value ->
            writing = true
            if (value.isEmpty()) {
                opts.clear()
                single = ""
                e.setText("")
                chipsAgain()
            } else {
                single = value
            }
            writing = false
        }) {
            val missing = n.optBoolean("req") && (if (multi) opts.isEmpty() else single.isEmpty())
            e.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        return labelled(n, v)
    }

    private fun list(got: JSONObject, path: String): List<JSONObject> {
        if (path.isEmpty()) {
            for (k in listOf("items", "results", "data")) got.optJSONArray(k)?.let { return it.objects() }
            return got.keys().asSequence().mapNotNull { got.optJSONArray(it) }.firstOrNull().objects()
        }
        return got.optJSONArray(path).objects()
    }

    private fun repeat(n: JSONObject, place: Place): View {
        class Row(val box: View) {
            fun mine(): List<Bound> = bounds.filter { this in it.rows }
        }
        val v = look.column()
        val rows = look.column()
        val list = mutableListOf<Row>()
        val mark = "{" + n.optString("name") + "}"
        val sorted = n.optString("kind") == "sort"
        val plus = look.button("", "plus", "") {}
        val most = n.optString("max").toIntOrNull() ?: Int.MAX_VALUE
        fun arrange() {
            // The fields are sent in the order they are bound in.
            val all = list.flatMap { it.mine() }
            val at = bounds.indexOfFirst { it in all }
            if (at >= 0) {
                bounds.removeAll(all.toSet())
                bounds.addAll(minOf(at, bounds.size), all)
            }
            rows.removeAllViews()
            for (r in list) rows.addView(r.box, below(rows))
        }
        fun add(nodes: String) {
            val at = rowCount++
            val box = look.column(10)
            box.background = look.box(Color.TRANSPARENT, look.border)
            val row = Row(box)
            fill(box, JSONArray(nodes.replace(mark, "n$at")).objects(), Place(place.form, place.gates, place.rows + row))
            val tools = look.row()
            if (sorted) for ((icon, step) in listOf("chevron-up" to -1, "chevron-down" to 1)) {
                tools.addView(look.button("", icon, "soft") {
                    val was = list.indexOf(row)
                    if (was + step in list.indices) {
                        list.removeAt(was)
                        list.add(was + step, row)
                        arrange()
                        changed(place, false)
                    }
                }.apply { contentDescription = context.getString(if (step < 0) R.string.shell_move_up else R.string.shell_move_down) }.wrap())
            }
            tools.addView(look.button("", "trash", "soft") {
                bounds.removeAll(row.mine().toSet())
                gates.removeAll { row in it.rows }
                waiting.removeAll { it.within(row) }
                list.remove(row)
                rows.removeView(box)
                plus.alpha = 1f
                changed(place, false)
            }.apply { contentDescription = context.getString(R.string.shell_remove) }.wrap())
            box.addView(tools)
            list.add(row)
            rows.addView(box, below(rows))
        }
        val had = n.optJSONArray("items") ?: JSONArray()
        for (i in 0 until had.length()) add(had.getJSONArray(i).toString())
        val label = n.optString("label")
        if (label.isNotEmpty()) v.addView(look.label(label, 14f, look.muted))
        v.addView(rows)
        plus.setOnClickListener {
            if (list.size >= most) return@setOnClickListener
            // New fields go next to those of the same rows, so that they are sent in order.
            val end = list.lastOrNull()?.mine()?.lastOrNull()?.let { bounds.indexOf(it) + 1 } ?: bounds.size
            val from = bounds.size
            add((n.optJSONArray("c") ?: JSONArray()).toString())
            val fresh = bounds.subList(from, bounds.size).toList()
            bounds.removeAll(fresh.toSet())
            bounds.addAll(minOf(end, bounds.size), fresh)
            if (list.size >= most) plus.alpha = 0.5f
            changed(place, false)
        }
        plus.contentDescription = label
        v.addView(plus.wrap(), below(v))
        return v
    }

    /** What a page part a product draws itself may use of the page around it. */
    inner class PartScope internal constructor(private val place: Place) {
        val host: PageHost get() = this@Surface.host
        val look: Look get() = this@Surface.look
        val surface: Surface get() = this@Surface

        /** Sends what [read] gives with the form around the part, once [check] agrees. */
        fun bind(name: String = "", check: () -> Boolean = { true }, write: (String) -> Unit = {}, read: () -> List<Part>) {
            bounds.add(Bound(name, name, place.form, "", place.gates, read, write, check, place.rows))
        }

        /** Says that what the part sends has changed. */
        fun changed() = changed(place, false)

        /** Runs [run] after every change in the form around the part. */
        fun watch(run: () -> Unit) {
            watchers.add(place.form to run)
        }

        /** Runs [run] after every change on the page, in whichever form. */
        fun watchPage(run: () -> Unit) {
            watchers.add(ANY to run)
        }

        /**
         * Takes over when the server refuses the form around the part with [code].
         * [run] gets the answer, and a function that sends the form again with more fields.
         */
        fun refused(code: String, run: (JSONObject, (Map<String, String>) -> Unit) -> Unit) {
            refusals.add(Triple(place.form, code, run))
        }

        fun values(name: String): List<String> =
            Values().let { now -> bounds.filter { it.name == name && it.form === place.form && it.gates.all { g -> now.open(g, it.form) } } }.flatMap { it.read() }.filterIsInstance<Part.Text>().filter { it.name == name || it.name.isEmpty() }.map { it.value }

        fun value(name: String): String = values(name).firstOrNull().orEmpty()

        fun set(name: String, value: String) {
            bounds.firstOrNull { it.name == name && it.form === place.form }?.write?.invoke(value)
        }

        /** Something the parts of one form have in common, made by the first that asks. */
        @Suppress("UNCHECKED_CAST")
        fun <T : Any> shared(key: String, make: () -> T): T = shared.getOrPut(place.form to key, make) as T

        /** Draws ordinary nodes inside the part. */
        fun draw(nodes: List<JSONObject>): View = look.column().also {
            fill(it, nodes, place)
            sync()
        }

        fun run(task: suspend () -> Unit): Job = host.scope.launch { task() }.also { jobs.add(it) }
    }

    companion object {
        private const val TAG = "ShellSurface"
        private const val FRAME_AGAIN_MS = 10_000L
        private val ANY = JSONObject()
        private const val WHOLE = 2000

        /** A table with more rows than this is drawn as it is scrolled. */
        private const val LONG = 20
        private const val FIRST_ROWS = 8
        private const val FIRST_GUESS = 110
        private const val GUESSES = 40
        private const val ROWS_AHEAD = 3
        private val FIELDS = setOf("input", "textarea", "select", "radio", "check", "switch", "file", "hidden", "lookup")
        private val BOXES = setOf("card", "line", "group", "alert", "fold", "form", "portrait")

        /** What may be drawn later: nothing in it works before it is seen. */
        private val WAITING = FIELDS + BOXES + setOf("table", "tabs", "heading", "text", "button", "menu", "image", "rule", "progress", "video")
        private val PHONE = Regex("\\+[1-9][0-9]{6,14}")

        // The number as the server keeps it: no spaces or punctuation.
        private fun international(s: String) = s.filterNot { it.isWhitespace() || it in "()-./" }.let { if (it.startsWith("00")) "+" + it.drop(2) else it }

        private val PICKED = setOf("date", "time", "datetime-local", "month", "color")
    }
}
