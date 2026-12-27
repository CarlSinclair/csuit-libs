package com.csuit.shell

import android.annotation.SuppressLint
import android.graphics.Color
import android.graphics.Typeface
import android.net.Uri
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
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.CheckBox
import android.widget.EditText
import android.widget.HorizontalScrollView
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ProgressBar
import android.widget.RadioButton
import android.widget.RadioGroup
import android.widget.TextView
import androidx.appcompat.widget.SwitchCompat
import androidx.core.content.ContextCompat
import androidx.core.widget.doAfterTextChanged
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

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

    private class Gate(val view: View, val rule: JSONObject, val form: JSONObject?)

    private val context = host.activity
    private val bounds = mutableListOf<Bound>()
    private val gates = mutableListOf<Gate>()
    private val watchers = mutableListOf<Pair<JSONObject?, () -> Unit>>()
    private val shared = mutableMapOf<Pair<JSONObject?, String>, Any>()
    private val refusals = mutableListOf<Triple<JSONObject?, String, (JSONObject, (Map<String, String>) -> Unit) -> Unit>>()
    private val jobs = mutableListOf<Job>()
    val root: LinearLayout = look.column()

    /** Where the drawing is: the form around it and the conditions it hangs on. */
    internal class Place(val form: JSONObject?, val gates: List<JSONObject>, val rows: List<Any> = emptyList())

    fun draw(nodes: List<JSONObject>) {
        jobs.forEach { it.cancel() }
        jobs.clear()
        bounds.clear()
        gates.clear()
        watchers.clear()
        shared.clear()
        refusals.clear()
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
    fun parts(form: JSONObject): List<Part> = bounds.filter { it.of(form) && it.gates.all { g -> open(g, it.form) } }.flatMap { it.read() }

    /** Checks the fields of [form] and marks the ones that are wrong. */
    fun valid(form: JSONObject): Boolean {
        var ok = true
        for (b in bounds) {
            if (!b.of(form) || !b.gates.all { open(it, b.form) }) continue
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
    fun all(name: String): List<String> = bounds.filter { it.name == name && it.gates.all { g -> open(g, it.form) } }.flatMap { it.read() }.filterIsInstance<Part.Text>().map { it.value }

    /** Checks every field on the surface. */
    fun fits(): Boolean = bounds.filter { it.gates.all { g -> open(g, it.form) } }.map { it.check() }.all { it }

    fun set(key: String, value: String): Boolean {
        val hit = bounds.firstOrNull { it.id == key } ?: bounds.firstOrNull { it.name == key } ?: return false
        hit.write(value)
        return true
    }

    /** What a part does with the refusal [code] of [form], instead of the notice. */
    internal fun refusal(form: JSONObject?, code: String) = refusals.lastOrNull { it.first === form && it.second == code }?.third

    fun form(id: String): JSONObject? = bounds.firstOrNull { it.form?.optString("id") == id }?.form

    fun formOf(field: String): JSONObject? = bounds.firstOrNull { it.name == field }?.form

    /** A condition looks at the fields of its own form first: a page may have the same form twice. */
    private fun open(rule: JSONObject, form: JSONObject?): Boolean {
        val key = rule.optString("field")
        val hits = bounds.filter { it.id == key }.ifEmpty { bounds.filter { it.name == key && it.form === form } }.ifEmpty { bounds.filter { it.name == key } }
        val got = hits.flatMap { it.read() }.filterIsInstance<Part.Text>().map { it.value }.filter { it.isNotEmpty() }.ifEmpty { listOf("") }
        val wanted = rule.optJSONArray("in") ?: JSONArray()
        val fits = (0 until wanted.length()).any { wanted.optString(it) in got }
        return fits != rule.optBoolean("not")
    }

    private fun sync() {
        for (g in gates) g.view.visibility = if (open(g.rule, g.form)) View.VISIBLE else View.GONE
    }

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
        for (n in nodes) {
            val v = view(n, place) ?: continue
            val p = (v.layoutParams as? LinearLayout.LayoutParams) ?: LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            if (into.childCount > 0) {
                if (into.orientation == LinearLayout.VERTICAL) p.topMargin = maxOf(p.topMargin, look.dp(8)) else p.marginStart = maxOf(p.marginStart, look.dp(8))
            }
            into.addView(v, p)
        }
    }

    private fun view(n: JSONObject, place: Place): View? {
        val rule = n.optJSONObject("when")
        if (rule == null) return plain(n, place)
        val inner = plain(n, if (rule.optBoolean("keep")) place else Place(place.form, place.gates + rule, place.rows)) ?: return null
        gates.add(Gate(inner, rule, place.form))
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
        "tabs" -> tabs(n, place)
        "fold" -> fold(n, place)
        "form" -> look.column().also { fill(it, n.nodes("c"), Place(n, place.gates, place.rows)) }
        "input" -> input(n, place, false)
        "textarea" -> input(n, place, true)
        "select" -> select(n, place)
        "radio" -> radio(n, place)
        "check", "switch" -> tick(n, place)
        "file" -> file(n, place)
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
        "video" -> look.button(n.optString("label").ifEmpty { context.getString(R.string.shell_play) }, "play", "soft") { host.outside(host.absolute(n.optString("src"))) }.wrap()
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
        if (n.nodes("s").any { it.optString("h").isNotEmpty() }) t.movementMethod = LinkMovementMethod.getInstance()
        if (n.nodes("s").any { it.optBoolean("c") }) t.setTextIsSelectable(true)
        if (n.optString("align") == "center") t.gravity = Gravity.CENTER
        return t
    }

    fun spans(list: List<JSONObject>): CharSequence {
        val out = SpannableStringBuilder()
        for (s in list) {
            val at = out.length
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
            out.append(if (tone.isNotEmpty()) " $body " else body)
            val end = out.length
            fun span(what: Any) = out.setSpan(what, at, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            if (s.optBoolean("b")) span(StyleSpan(Typeface.BOLD))
            if (s.optBoolean("m")) span(ForegroundColorSpan(look.muted))
            if (s.optBoolean("c")) span(TypefaceSpan("monospace"))
            if (tone.isNotEmpty()) {
                span(BackgroundColorSpan(look.faint(look.tone(tone))))
                span(ForegroundColorSpan(look.tone(tone)))
                span(StyleSpan(Typeface.BOLD))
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
        val base = look.box(look.card, look.border)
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
        val v = FlowLayout(context, look.dp(8))
        for (k in n.nodes("c")) {
            val c = view(k, place) ?: continue
            v.addView(c, ViewGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        }
        return v
    }

    private fun fold(n: JSONObject, place: Place): View {
        val v = look.column()
        val body = look.column()
        body.setPadding(0, look.dp(4), 0, look.dp(8))
        val head = look.row()
        val arrow = look.icon(if (n.optBoolean("open")) "chevron-up" else "chevron-down", look.muted, 16)
        head.addView(look.label(n.optString("label"), 16f, look.text, true), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        head.addView(arrow)
        head.minimumHeight = look.dp(48)
        body.visibility = if (n.optBoolean("open")) View.VISIBLE else View.GONE
        head.setOnClickListener {
            val show = body.visibility != View.VISIBLE
            body.visibility = if (show) View.VISIBLE else View.GONE
            arrow.setImageResource(look.iconRes(if (show) "chevron-up" else "chevron-down"))
        }
        fill(body, n.nodes("c"), place)
        v.addView(head)
        v.addView(body)
        return v
    }

    private fun tabs(n: JSONObject, place: Place): View {
        val v = look.column()
        val strip = LinearLayout(context)
        val scroll = HorizontalScrollView(context)
        scroll.isHorizontalScrollBarEnabled = false
        scroll.addView(strip)
        v.addView(scroll)
        val list = n.nodes("tabs")
        val keep = host.tabOf(n.optString("id"))
        var active = list.indexOfFirst { it.optString("key") == keep }
        if (active < 0) active = maxOf(0, list.indexOfFirst { it.optBoolean("active") })
        val bodies = list.map { t ->
            look.column().also { b ->
                fill(b, t.nodes("c"), place)
                v.addView(b, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = look.dp(12) })
            }
        }
        fun show(i: Int) {
            bodies.forEachIndexed { k, b -> b.visibility = if (k == i) View.VISIBLE else View.GONE }
            for (k in 0 until strip.childCount) {
                val t = strip.getChildAt(k) as TextView
                t.setTextColor(if (k == i) look.onPrimary else look.text)
                t.background = look.box(if (k == i) look.primary else Color.TRANSPARENT, if (k == i) 0 else look.border, 20)
            }
        }
        list.forEachIndexed { i, t ->
            val head = look.label(t.optString("label"), 14f)
            head.setPadding(look.dp(14), look.dp(9), look.dp(14), look.dp(9))
            head.setOnClickListener {
                if (t.optString("href").isNotEmpty()) {
                    host.go(t.optString("href"))
                } else {
                    host.keepTab(n.optString("id"), t.optString("key"))
                    show(i)
                }
            }
            strip.addView(head, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginEnd = look.dp(8) })
        }
        show(active)
        return v
    }

    /** A table is a list of cards on a phone: the first cell is the title, the rest have the column's name. */
    private fun table(n: JSONObject, place: Place): View {
        val v = look.column()
        val cols = n.optJSONArray("cols") ?: JSONArray()
        for (r in n.nodes("rows")) {
            val cells = r.optJSONArray("cells") ?: continue
            val box = look.column(12)
            val rule = r.optJSONObject("when")
            if (rule != null) gates.add(Gate(box, rule, place.form))
            val at = if (rule == null || rule.optBoolean("keep")) place else Place(place.form, place.gates + rule, place.rows)
            val base = look.box(look.card, look.border)
            val act = r.optJSONObject("do")
            if (act != null) {
                look.touch(box, base)
                box.setOnClickListener { host.act(this, act, place.form) }
            } else {
                box.background = base
            }
            var first = true
            for (i in 0 until cells.length()) {
                val kids = cells.optJSONArray(i).objects()
                if (kids.isEmpty()) continue
                val name = cols.optString(i)
                val controls = kids.all { it.optString("t") in CONTROLS }
                when {
                    controls || name.isEmpty() || kids.size > 1 && first -> {
                        val holder = if (controls) line(JSONObject().put("c", cells.optJSONArray(i)), at) else look.column().also { fill(it, kids, at) }
                        box.addView(holder, below(box))
                    }
                    first -> {
                        val t = look.column()
                        fill(t, kids, at)
                        ((t.getChildAt(0)) as? TextView)?.setTypeface(null, Typeface.BOLD)
                        box.addView(t, below(box))
                    }
                    else -> {
                        val row = look.row()
                        row.gravity = Gravity.TOP
                        row.addView(look.label(name, 13f, look.muted), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 2f))
                        row.addView(look.column().also { fill(it, kids, at) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 3f))
                        box.addView(row, below(box))
                    }
                }
                if (!controls) first = false
            }
            v.addView(box, below(v))
        }
        return v
    }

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
        val small = n.optString("kind") == "small"
        val v = ImageView(context)
        v.contentDescription = n.optString("label")
        v.adjustViewBounds = true
        v.scaleType = ImageView.ScaleType.FIT_CENTER
        if (small) {
            v.layoutParams = LinearLayout.LayoutParams(look.dp(56), look.dp(56))
        } else {
            v.maxHeight = look.dp(360)
            v.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        }
        host.images.into(v, n.optString("src"), look.dp(if (small) 56 else 480))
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
        var made = emptySet<Gate>()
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
                gates.removeAll(made)
                made = emptySet()
                if (page == null) {
                    v.addView(look.button(context.getString(R.string.shell_retry), "sync", "soft") { load(0) }.wrap())
                    return@launch
                }
                host.addSheets(page)
                val before = gates.toSet()
                fill(v, page.nodes("nodes"), inside)
                made = gates.toSet() - before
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
            return look.icon("question-mark", look.info, 22).apply {
                contentDescription = n.optString("label")
                setOnClickListener { host.hint(n) }
            }
        }
        val name = n.optString("label")
        val icon = n.optString("icon")
        val bare = kind == "icon" && icon.isNotEmpty() && look.iconRes(icon) != 0
        val act = n.optJSONObject("do") ?: JSONObject()
        val form = n.optString("form").let { id -> if (id.isEmpty()) null else form(id) ?: host.formOn(id) ?: JSONObject().put("id", id) } ?: place.form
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
        if (name.isNotEmpty()) v.addView(look.label(if (n.optBoolean("req") && !name.trimEnd().endsWith("*")) "$name *" else name, 14f, look.muted).apply { setPadding(0, 0, 0, look.dp(4)) })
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
        var on = opts.filter { it.optBoolean("on") }.map { it.optString("v") }
        val search = n.optString("kind") == "search"
        if (on.isEmpty() && !multi && !search) on = opts.firstOrNull { !it.optBoolean("off") }?.let { listOf(it.optString("v")) }.orEmpty()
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
        val g = RadioGroup(context)
        g.orientation = if (opts.size <= 3 && opts.sumOf { it.optString("x").length } < 28) RadioGroup.HORIZONTAL else RadioGroup.VERTICAL
        val buttons = opts.map { o ->
            RadioButton(context).apply {
                id = View.generateViewId()
                text = o.optString("d").let { if (it.isEmpty()) o.optString("x") else (o.optString("x") + " " + When.show(context, it, o.optString("f"), host.zone)).trim() }
                setTextColor(look.text)
                minimumHeight = look.dp(44)
                isEnabled = !o.optBoolean("off")
                buttonTintList = android.content.res.ColorStateList.valueOf(look.primary)
            }.also { g.addView(it, RadioGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginEnd = look.dp(12) }) }
        }
        opts.indexOfFirst { it.optBoolean("on") }.let { if (it >= 0) g.check(buttons[it].id) }
        g.setOnCheckedChangeListener { _, _ -> changed(place, false) }
        fun picked(): String? = buttons.indexOfFirst { it.isChecked }.let { if (it < 0) null else opts[it].optString("v") }
        bind(n, place, { picked()?.let { listOf(Part.Text(n.optString("name"), it)) }.orEmpty() }, { v -> opts.indexOfFirst { it.optString("v") == v }.let { if (it >= 0) g.check(buttons[it].id) } }) {
            val missing = n.optBoolean("req") && picked() == null
            buttons.lastOrNull()?.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        return labelled(n, g)
    }

    private fun tick(n: JSONObject, place: Place): View {
        val name = n.optString("label")
        val b = if (n.optString("t") == "switch") SwitchCompat(context) else CheckBox(context).apply { buttonTintList = android.content.res.ColorStateList.valueOf(look.primary) }
        b.text = if (n.optBoolean("req")) "$name *" else name
        b.setTextColor(look.text)
        b.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15f)
        b.minimumHeight = look.dp(46)
        b.isChecked = n.optBoolean("on")
        b.isEnabled = !n.optBoolean("off")
        val act = n.optJSONObject("do")
        var quiet = false
        if (n.optString("kind") == "all") {
            b.setOnCheckedChangeListener { _, on ->
                for (one in bounds) if (one.name == n.optString("value") && one.form === place.form) one.write(if (on) "1" else "")
                changed(place, false)
            }
            return b
        }
        b.setOnCheckedChangeListener { _, on ->
            if (quiet) return@setOnCheckedChangeListener
            changed(place, false)
            if (act != null) host.act(this, act, place.form, if (on) "1" else "0")
        }
        bind(n, place, { if (!b.isEnabled) emptyList() else if (b.isChecked) listOf(Part.Text(n.optString("name"), n.optString("value").ifEmpty { "on" })) else if (n.has("else")) listOf(Part.Text(n.optString("name"), n.optString("else"))) else emptyList() }, { v ->
            quiet = true
            b.isChecked = v.isNotEmpty() && v != "0" && v != "false"
            quiet = false
            sync()
        }) {
            val missing = n.optBoolean("req") && !b.isChecked
            b.error = if (missing) context.getString(R.string.shell_field_required) else null
            !missing
        }
        return b
    }

    private fun file(n: JSONObject, place: Place): View {
        var chosen = emptyList<Uri>()
        val v = look.column()
        val names = look.label("", 14f, look.muted)
        names.visibility = View.GONE
        v.addView(look.button(context.getString(R.string.shell_choose_file), "upload", "soft") {
            host.activity.pickFiles(n.optString("accept"), n.optBoolean("multi")) { got ->
                if (got.isEmpty()) return@pickFiles
                chosen = got
                names.text = got.joinToString("\n") { PageClient.fileName(context, it) }
                names.visibility = View.VISIBLE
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
        val plus = look.button("", "plus", "soft") {}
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
            bounds.filter { it.name == name && it.form === place.form && it.gates.all { g -> open(g, it.form) } }.flatMap { it.read() }.filterIsInstance<Part.Text>().filter { it.name == name || it.name.isEmpty() }.map { it.value }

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
        private val CONTROLS = setOf("button", "menu", "form")
        private val PHONE = Regex("\\+[1-9][0-9]{6,14}")

        // The number as the server keeps it: no spaces or punctuation.
        private fun international(s: String) = s.filterNot { it.isWhitespace() || it in "()-./" }.let { if (it.startsWith("00")) "+" + it.drop(2) else it }

        private val PICKED = setOf("date", "time", "datetime-local", "month", "color")
    }
}
