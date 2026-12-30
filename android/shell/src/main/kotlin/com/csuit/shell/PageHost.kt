package com.csuit.shell

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.media.RingtoneManager
import android.net.Uri
import android.os.Bundle
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.method.LinkMovementMethod
import android.text.style.ClickableSpan
import android.text.style.ImageSpan
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatDialog
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.lifecycleScope
import androidx.swiperefreshlayout.widget.SwipeRefreshLayout
import java.io.File
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** A screen a product draws itself. The server names it in the page and sends its data with it. */
interface NativePage {
    val view: View

    /** New data for the same screen; false draws the screen again. */
    fun update(page: JSONObject): Boolean = false

    /** The back button; true when the screen used it. */
    fun back(): Boolean = false

    fun close() {}
}

/**
 * Shows the product's pages. It loads them as data, draws them, sends their
 * forms, and keeps the way back.
 */
class PageHost(val activity: MainActivity, val client: PageClient) {
    private class Entry(var path: String) {
        var scroll = 0

        /** How many rows of the page's long tables were drawn. */
        var rows = 0
        val tabs = mutableMapOf<String, String>()
    }

    val scope: CoroutineScope get() = activity.lifecycleScope
    val images = Images(client, activity.lifecycleScope, Pictures(activity))
    var look = Look(activity)
        private set
    var page: JSONObject = JSONObject()
        private set
    val zone: String get() = page.optString("zone")
    val lang: String get() = page.optString("lang")

    private val stack = ArrayDeque<Entry>()
    private val sheets = mutableMapOf<String, JSONObject>()
    private var native: NativePage? = null
    private var surface: Surface? = null

    /** The entry of the page on the screen, which is not the last one while another loads. */
    private var shown: Entry? = null
    private var loading: Job? = null
    private var poll: Job? = null
    private var open: AppCompatDialog? = null
    private var openSurface: Surface? = null

    /** The help text on the screen, which stands over the open sheet too. */
    private var asking: AppCompatDialog? = null

    private val scroll = ScrollView(activity).apply { isFillViewport = true }
    private val swipe = SwipeRefreshLayout(activity)
    private val body = FrameLayout(activity)
    private val frame = PageFrame(this)
    private val busy = LoadingOverlay(activity)
    private val offline = OfflineScreen(activity, { reload() }, { activity.changeInstance() })
    private val banner = look.column()
    private val holder = FrameLayout(activity)

    val root: View get() = holder
    val path: String get() = stack.lastOrNull()?.path ?: "/"

    init {
        val full = FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        swipe.addView(scroll, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        swipe.setOnRefreshListener { load(path, replace = true, keep = true) }
        body.addView(swipe, full)
        frame.content.addView(body, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        holder.addView(frame.root, full)
        holder.addView(banner, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP))
        holder.addView(busy, full)
        holder.addView(offline, full)
        frame.attach()
    }

    // Moving between pages.

    fun start(link: String, saved: Bundle?) {
        val had = saved?.getStringArrayList(KEY_STACK).orEmpty()
        if (had.isNotEmpty() && link == "/") {
            had.forEach { stack.addLast(Entry(it)) }
            load(had.last(), replace = true, keep = false)
        } else {
            go(link)
        }
    }

    fun save(out: Bundle) = out.putStringArrayList(KEY_STACK, ArrayList(stack.takeLast(20).map { it.path }))

    fun go(href: String) {
        frame.close()
        asking?.dismiss()
        val at = resolve(href)
        if (at == null) outside(href) else load(at, replace = false, keep = false, part = href.substringAfter('#', ""))
    }

    fun reload() = load(path, replace = true, keep = true)

    fun back(): Boolean {
        if (offline.showing() && stack.size > 1) offline.hideScreen()
        if (frame.close()) return true
        if (surface?.unpick() == true) return true
        if (native?.back() == true) return true
        if (stack.size <= 1) return false
        stack.removeLast()
        load(stack.last().path, replace = true, keep = true)
        return true
    }

    /** The path a link leads to on this site, or null when it leads elsewhere. */
    fun resolve(href: String): String? {
        val own = if (href.startsWith(client.origin + "/")) href.removePrefix(client.origin) else href
        if (own == client.origin) return "/"
        if (own.contains("\\") || own.startsWith("//")) return null
        val clean = own.substringBefore('#')
        if (clean.startsWith("/")) return clean
        if (clean.startsWith("?")) return path.substringBefore('?') + clean
        return if (clean.contains(":") || clean.isEmpty()) null else path.substringBefore('?').substringBeforeLast('/') + "/" + clean
    }

    fun absolute(src: String): String = if (src.startsWith("/")) client.origin + src else src

    /** Keeps how far the page on the screen is read, for when it is drawn again. */
    private fun remember() {
        val s = surface ?: return
        shown?.let {
            it.scroll = scroll.scrollY
            it.rows = s.reached
        }
    }

    /** [part] is the sheet the page opens with. */
    private fun load(path: String, replace: Boolean, keep: Boolean, part: String = "") {
        loading?.cancel()
        remember()
        loading = scope.launch {
            if (!swipe.isRefreshing) busy.show(LOADING_DELAY_MS)
            try {
                follow(client.page(path), path, replace, keep, 0, part)
            } catch (e: ApiUnreachable) {
                offline.showScreen()
            } finally {
                busy.hide()
                swipe.isRefreshing = false
            }
        }
    }

    private suspend fun follow(r: Reply, asked: String, replace: Boolean, keep: Boolean, hops: Int, part: String = "") {
        if (r.status in GATEWAY) {
            Log.w(TAG, "server unavailable status=${r.status} path=${asked.substringBefore('?')}")
            offline.showScreen()
            return
        }
        offline.hideScreen()
        if (!r.isPage) {
            // With no page behind it there is nothing to stay on, and the first page is never a file.
            if (page.length() == 0) {
                Log.e(TAG, "the server did not answer with a page, status=${r.status} type=${r.type} path=${asked.substringBefore('?')}")
                offline.showScreen(if (r.ok) activity.getString(R.string.shell_instance_none, Shell.config.appName) else r.problem())
                return
            }
            if (!r.ok) {
                notice("error", r.problem().ifEmpty { activity.getString(R.string.shell_load_error_title) })
                return
            }
            deliver(r, asked)
            return
        }
        val j = r.json()
        if (j == null) {
            Log.e(TAG, "a page could not be read path=${asked.substringBefore('?')} status=${r.status}")
            offline.showScreen()
            return
        }
        val away = j.optString("outside")
        if (away.isNotEmpty()) {
            outside(away)
            return
        }
        val next = j.optString("go")
        if (next.isNotEmpty()) {
            if (hops >= MAX_HOPS) {
                Log.e(TAG, "too many redirects from ${asked.substringBefore('?')}")
                offline.showScreen()
                return
            }
            j.optJSONObject("flash")?.let { notice(it.optString("kind"), it.optString("text")) }
            val to = next.substringBefore('#')
            follow(client.page(to), to, replace, keep, hops + 1, next.substringAfter('#', part))
            return
        }
        if (j.has("set") || j.has("init")) {
            fillFields(j)
            return
        }
        if (j.optBoolean("over")) {
            over(j)
            return
        }
        show(j, asked, replace, keep, part)
    }

    /** Puts what the server found in the fields on the screen. */
    private fun fillFields(j: JSONObject) {
        val s = openSurface ?: surface
        for ((k, v) in j.strings("set")) if (s?.set(k, v) != true) Log.w(TAG, "there is no field '$k' to fill")
        for ((k, v) in j.strings("init")) if (s?.value(k)?.isEmpty() == true) s.set(k, v)
        j.optJSONObject("flash")?.let { notice(it.optString("kind"), it.optString("text")) }
    }

    /** Opens a page over the one shown, and keeps it fresh while it is open. */
    private fun over(j: JSONObject) {
        addSheets(j)
        sheet(j.optString("title"), j.nodes("nodes"), head = j.nodes("head"), tools = j.nodes("tools"))
        j.optJSONObject("flash")?.let { notice(it.optString("kind"), it.optString("text")) }
        val mine = open
        val at = resolve(j.optString("url")) ?: return
        var every = j.optInt("refresh")
        if (every <= 0) return
        scope.launch {
            while (every > 0) {
                delay(every * 1000L)
                while (!activity.visible) delay(1000)
                if (open !== mine) return@launch
                val now = fetch(at) ?: continue
                if (open !== mine) return@launch
                val next = now.optString("go")
                if (next.isNotEmpty()) {
                    dismiss()
                    go(next)
                    return@launch
                }
                addSheets(now)
                openSurface?.draw(now.nodes("nodes"))
                every = now.optInt("refresh")
            }
        }
    }

    private fun show(j: JSONObject, at: String, replace: Boolean, keep: Boolean, part: String) {
        poll?.cancel()
        val was = page
        val same = keep && stack.lastOrNull()?.path?.substringBefore('?') == at.substringBefore('?')
        page = j
        if (j.optString("csrf").isNotEmpty()) client.csrf = j.optString("csrf")
        if (was.optBoolean("public") != j.optBoolean("public") && was.length() > 0) stack.clear()
        val top = stack.lastOrNull()
        if (top != null && (replace || top.path == at)) top.path = at else stack.addLast(Entry(at))
        while (stack.size > 40) stack.removeFirst()
        dismiss()
        sheets.clear()
        addSheets(j)
        draw(same)
        frame.show(j)
        if (part in sheets) openSheet(part) else if (!same && j.optString("open") in sheets) openSheet(j.optString("open"))
        if (j.optBoolean("alert")) RingtoneManager.getRingtone(activity, RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION))?.play()
        j.optJSONObject("flash")?.let { notice(it.optString("kind"), it.optString("text")) }
        val every = j.optInt("refresh")
        if (every > 0) {
            poll = scope.launch {
                delay(every * 1000L)
                while (open != null || !activity.visible) delay(1000)
                try {
                    val r = client.page(at)
                    if (r.isPage && r.ok) follow(r, at, replace = true, keep = true, hops = 0)
                } catch (e: ApiUnreachable) {
                    Log.w(TAG, "the page could not be refreshed", e)
                    offline.showScreen()
                }
            }
        }
        if (!j.optBoolean("public")) {
            PushRegistration.sync(this, j.optJSONObject("push"))
            Shell.config.onSignedIn(this)
        }
        PageClient.lang = j.optString("lang").ifEmpty { PageClient.lang }
        Shell.syncLocale(activity, j.optString("lang"))
    }

    private fun draw(keep: Boolean) {
        remember()
        shown = stack.lastOrNull()
        val name = page.optString("native")
        if (name.isNotEmpty()) {
            if (keep && native?.update(page) == true) return
            val make = Shell.config.pages[name]
            if (make != null) {
                clear()
                native = make(this, page).also { body.addView(it.view, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)) }
                swipe.visibility = View.GONE
                return
            }
            Log.e(TAG, "the app has no screen named '$name'")
        }
        clear()
        swipe.visibility = View.VISIBLE
        val s = Surface(this, look)
        surface = s
        val col = look.column(14)
        val title = page.optString("title")
        val nodes = page.nodes("nodes")
        val named = nodes.any { it.optString("t") == "line" && it.optString("kind") == "title" }
        val top = page.optJSONObject("top")
        if (top != null) col.addView(top(top)) else if (title.isNotEmpty() && !named) col.addView(look.label(title, 24f, look.text, true).apply { setPadding(0, 0, 0, look.dp(12)) })
        col.addView(s.root)
        scroll.removeAllViews()
        scroll.addView(col)
        s.draw(nodes, if (keep) stack.lastOrNull()?.rows ?: 0 else 0)
        val y = if (keep) stack.lastOrNull()?.scroll ?: 0 else 0
        scroll.post { scroll.scrollTo(0, y) }
    }

    /** The product's logo and name with the switch for the dark colours, over the search. */
    private fun top(n: JSONObject): View {
        val col = look.column()
        col.setPadding(0, 0, 0, look.dp(12))
        val row = look.row()
        val logo = page.optString("logo")
        if (logo.isNotEmpty()) {
            val pic = ImageView(activity)
            pic.scaleType = ImageView.ScaleType.FIT_CENTER
            pic.adjustViewBounds = true
            pic.maxWidth = look.dp(120)
            images.into(pic, logo, look.dp(36))
            row.addView(pic, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, look.dp(36)).apply { marginEnd = look.dp(10) })
        }
        row.addView(look.label(page.optString("brand").ifEmpty { Shell.config.appName }, 22f, look.text, true), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        row.addView(frame.darkSwitch())
        col.addView(row)
        val at = n.optString("search")
        if (at.isNotEmpty()) {
            val find = look.entry("", n.optString("label"))
            find.setSingleLine()
            find.imeOptions = EditorInfo.IME_ACTION_SEARCH
            find.setOnEditorActionListener { v, action, _ ->
                val asked = v.text.toString().trim()
                if (action == EditorInfo.IME_ACTION_SEARCH && asked.isNotEmpty()) go(at + "?q=" + Uri.encode(asked))
                action == EditorInfo.IME_ACTION_SEARCH
            }
            col.addView(find, look.below(12))
        }
        return col
    }

    private var float: View? = null

    /** Puts a bar over the foot of the page, which stays hidden until [floating] shows it. */
    fun float(bar: View) {
        float?.let { body.removeView(it) }
        float = bar
        bar.visibility = View.GONE
        body.addView(bar, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL).apply { bottomMargin = look.dp(14) })
    }

    fun floating(on: Boolean) {
        float?.visibility = if (on) View.VISIBLE else View.GONE
        scroll.clipToPadding = false
        scroll.setPadding(0, 0, 0, if (on) look.dp(90) else 0)
    }

    private fun clear() {
        floating(false)
        float?.let { body.removeView(it) }
        float = null
        surface?.close()
        surface = null
        native?.let {
            it.close()
            body.removeView(it.view)
        }
        native = null
    }

    /** Draws everything again, after the colours changed. */
    fun restyle() {
        look = Look(activity)
        frame.restyle()
        draw(true)
        frame.show(page)
    }

    /** The form on the page that a sheet's button or field names. */
    internal fun formOn(id: String): JSONObject? = surface?.form(id)

    /** The surfaces that hold fields of [form] while it is sent from [from]. */
    private fun holders(from: Surface, form: JSONObject): List<Surface> =
        if (form.optString("id").isEmpty()) listOf(from) else listOfNotNull(surface, openSurface, from).distinct()

    fun tabOf(id: String): String = stack.lastOrNull()?.tabs?.get(id).orEmpty()

    fun keepTab(id: String, key: String) {
        stack.lastOrNull()?.tabs?.set(id, key)
    }

    /** Loads a page without showing it. Null when it cannot be had; the reason is logged. */
    suspend fun fetch(path: String): JSONObject? = try {
        val r = client.page(path)
        if (r.isPage && r.ok) r.json() else null.also { Log.e(TAG, "part ${path.substringBefore('?')} status=${r.status} type=${r.type}") }
    } catch (e: ApiUnreachable) {
        null
    }

    // Sheets, hints and notices.

    fun addSheets(j: JSONObject) {
        val all = j.optJSONObject("sheets") ?: return
        for (k in all.keys()) all.optJSONObject(k)?.let { sheets[k] = it }
    }

    fun dismiss() {
        openSurface?.close()
        openSurface = null
        open?.dismiss()
        open = null
    }

    fun openSheet(id: String, fill: Map<String, String> = emptyMap()) {
        val s = sheets[id]
        if (s == null) {
            Log.e(TAG, "the page has no part named '$id'")
            notice("error", activity.getString(R.string.shell_load_error_title))
            return
        }
        sheet(s.optString("title"), s.nodes("nodes"), fill, s.optJSONObject("help"))
    }

    fun sheet(title: String, nodes: List<JSONObject>, fill: Map<String, String> = emptyMap(), help: JSONObject? = null, head: List<JSONObject> = emptyList(), tools: List<JSONObject> = emptyList()) {
        val s = Surface(this, look)
        val col = look.column(16)
        col.addView(s.root)
        s.draw(nodes)
        for ((k, v) in fill) if (!s.set(k, v)) Log.w(TAG, "the part has no field '$k'")
        val side = if (tools.isEmpty()) null else Surface(this, look).also { it.draw(tools) }
        show(title, col, help, if (head.isEmpty()) null else s.spans(head), side?.root)
        openSurface = s
    }

    /** Opens [content] over the page with a title and a close button. */
    fun show(title: String, content: View, help: JSONObject? = null, named: CharSequence? = null, tools: View? = null) {
        dismiss()
        val d = window(title, content, help, named = named, tools = tools)
        d.setOnDismissListener {
            if (open === d) {
                open = null
                openSurface?.close()
                openSurface = null
            }
        }
        open = d
        d.show()
    }

    /**
     * A window with a title and a close button, over whatever is open. The caller shows it.
     * It leaves the page around it to be seen, unless it is to take the [whole] screen.
     * [named] is shown in place of [title], and [tools] below the close button.
     */
    fun window(title: String, content: View, help: JSONObject? = null, whole: Boolean = false, named: CharSequence? = null, tools: View? = null): AppCompatDialog {
        val d = AppCompatDialog(activity, R.style.Theme_Shell)
        d.setTitle(title)
        val all = look.column()
        if (whole) all.setBackgroundColor(look.bg) else all.background = look.box(look.bg, look.border, 14)
        val head = look.row()
        head.setPadding(look.dp(16), look.dp(8), look.dp(8), look.dp(8))
        val name = look.label(title, 20f, look.text, true)
        head.addView(asked(name, help), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        if (named != null) name.text = named
        val close = look.icon("x", look.text, 44).apply {
            setPadding(look.dp(11), look.dp(11), look.dp(11), look.dp(11))
            contentDescription = activity.getString(R.string.shell_close)
            setOnClickListener { d.dismiss() }
        }
        if (tools == null) {
            head.addView(close)
        } else {
            val side = look.column()
            side.gravity = Gravity.CENTER_HORIZONTAL
            side.addView(close)
            side.addView(tools, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            // A column asks for the whole width by itself, which would leave none for the title.
            head.addView(side, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        }
        all.addView(head)
        val roll = ScrollView(activity)
        roll.addView(content)
        all.addView(roll, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, if (whole) 0 else ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        val around = FrameLayout(activity)
        val gap = if (whole) 0 else look.dp(12)
        if (!whole) {
            all.isClickable = true
            all.elevation = look.dp(12).toFloat()
            around.setBackgroundColor(0x99000000.toInt())
            around.setOnClickListener { d.dismiss() }
        }
        around.addView(all, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, if (whole) ViewGroup.LayoutParams.MATCH_PARENT else ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER).apply { setMargins(gap, gap, gap, gap) })
        d.setContentView(around, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        d.window?.let { w ->
            if (!whole) {
                w.setBackgroundDrawable(android.graphics.drawable.ColorDrawable(android.graphics.Color.TRANSPARENT))
                w.statusBarColor = android.graphics.Color.TRANSPARENT
                w.navigationBarColor = android.graphics.Color.TRANSPARENT
            }
            w.setLayout(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
            androidx.core.view.WindowCompat.setDecorFitsSystemWindows(w, false)
            ViewCompat.setOnApplyWindowInsetsListener(around) { v, insets ->
                val b = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout() or WindowInsetsCompat.Type.ime())
                v.setPadding(b.left, b.top, b.right, b.bottom)
                WindowInsetsCompat.CONSUMED
            }
        }
        return d
    }

    /** Puts the question mark that opens [help] at the end of [label]. */
    fun asked(label: TextView, help: JSONObject?): TextView {
        if (help == null) return label
        label.text = SpannableStringBuilder(label.text).also { mark(it, help) }
        label.movementMethod = LinkMovementMethod.getInstance()
        return label
    }

    /** Adds the question mark that opens [help] to [out]. */
    fun mark(out: SpannableStringBuilder, help: JSONObject) {
        val at = out.length
        val icon = ContextCompat.getDrawable(activity, look.iconRes("question-mark"))?.mutate() ?: return
        icon.setTint(look.info)
        icon.setBounds(0, 0, look.dp(17), look.dp(17))
        out.append("\u00a0\u00a0\ufffc\u00a0")
        out.setSpan(ImageSpan(icon, ImageSpan.ALIGN_BASELINE), at + 2, at + 3, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
        out.setSpan(object : ClickableSpan() {
            override fun onClick(widget: View) = hint(help)

            override fun updateDrawState(ds: android.text.TextPaint) {
                ds.isUnderlineText = false
            }
        }, at + 1, out.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
    }

    /** Opens a help text with its pictures and what it leads to, or the page that explains it. */
    fun hint(n: JSONObject) {
        val text = n.optString("hint")
        val link = n.optString("url")
        if (text.isEmpty() && link.isNotEmpty()) {
            go(link)
            return
        }
        val s = Surface(this, look)
        val col = look.column(16)
        val body = look.label(text.replace(Regex("\\[([^\\]]+)]\\((https://[^)\\s]+)\\)"), "$1 ($2)"), 16f, look.text)
        android.text.util.Linkify.addLinks(body, android.text.util.Linkify.WEB_URLS)
        body.setPadding(0, 0, 0, look.dp(12))
        col.addView(body)
        col.addView(s.root)
        s.draw(n.nodes("c"))
        val d = window(n.optString("label"), col)
        d.setOnDismissListener {
            s.close()
            if (asking === d) asking = null
        }
        asking = d
        d.show()
    }

    fun notice(kind: String, text: String) {
        if (text.isEmpty()) return
        val over = open
        if (over != null && over.isShowing) {
            Toast.makeText(activity, text, Toast.LENGTH_LONG).show()
            return
        }
        val v = look.label(text, 15f, look.text)
        v.background = look.box(look.card, look.tone(kind))
        v.elevation = look.dp(8).toFloat()
        v.setPadding(look.dp(16), look.dp(12), look.dp(16), look.dp(12))
        v.setOnClickListener { banner.removeView(v) }
        v.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        banner.addView(v, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
            setMargins(look.dp(12), frame.topInset + look.dp(8), look.dp(12), 0)
        })
        v.postDelayed({ banner.removeView(v) }, if (kind == "error") 9000L else 5000L)
    }

    fun confirm(title: String, text: String, ok: String, verify: List<JSONObject> = emptyList(), done: (Map<String, String>) -> Unit) {
        val fields = mutableMapOf<String, EditText>()
        val b = AlertDialog.Builder(activity).setMessage(text).setNegativeButton(R.string.shell_cancel, null)
        if (title.isNotEmpty()) b.setTitle(title)
        if (verify.isNotEmpty()) {
            val col = look.column(20)
            for (n in verify) {
                val e = EditText(activity)
                e.hint = n.optString("label")
                e.inputType = if (n.optString("kind") == "password") android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD else android.text.InputType.TYPE_CLASS_NUMBER
                fields[n.optString("name")] = e
                col.addView(e)
            }
            b.setView(col)
        }
        b.setPositiveButton(ok.ifEmpty { activity.getString(android.R.string.ok) }) { _, _ -> done(fields.mapValues { it.value.text.toString() }) }
        b.show()
    }

    // What buttons do.

    fun follow(from: Surface, href: String) {
        if (href.startsWith("#")) openSheet(href.drop(1)) else go(href)
        if (from === openSurface && !href.startsWith("#")) dismiss()
    }

    fun act(from: Surface, a: JSONObject, form: JSONObject?, value: String? = null) {
        when (a.optString("do")) {
            "go" -> {
                val confirm = a.optString("confirm")
                if (confirm.isNotEmpty()) confirm(a.optString("title"), confirm, a.optString("label")) { go(a.optString("href")) } else go(a.optString("href"))
            }
            "open" -> openSheet(a.optString("target"), a.strings("fill"))
            "close", "dismiss" -> dismiss()
            "submit" -> if (form == null) Log.e(TAG, "a button sends a form that is not there") else submit(from, form, a)
            "call" -> call(from, a, value)
            "fill" -> {
                dismiss()
                fillFields(JSONObject().put("set", a.optJSONObject("fill")))
            }
            "copy" -> copy(a.optString("text").ifEmpty { from.value(a.optString("target")) ?: surface?.value(a.optString("target")).orEmpty() })
            "download" -> download(a.optString("href"), a.optString("name"))
            "outside" -> outside(a.optString("href"))
            "reload" -> reload()
            "back" -> back()
            "native" -> native(from, a, form)
            else -> Log.w(TAG, "a button without a known action: ${a.optString("do")}")
        }
    }

    private var sending = false

    fun submit(from: Surface, form: JSONObject, a: JSONObject?, quiet: Boolean = false) {
        if (a?.optBoolean("loose") != true && !holders(from, form).map { it.valid(form) }.all { it }) return
        val proof = form.optString("proof")
        if (!quiet && proof.isNotEmpty()) {
            Natives.prove(this, proof, from.value("totp_code").orEmpty()) { confirmed(from, form, a, quiet) }
            return
        }
        confirmed(from, form, a, quiet)
    }

    private fun confirmed(from: Surface, form: JSONObject, a: JSONObject?, quiet: Boolean) {
        val text = a?.optString("confirm").orEmpty().ifEmpty { form.optString("confirm") }
        val verify = form.nodes("verify")
        if (!quiet && (text.isNotEmpty() || verify.isNotEmpty())) {
            confirm(a?.optString("title").orEmpty(), text, a?.optString("label").orEmpty(), verify) { more -> send(from, form, a, more) }
            return
        }
        send(from, form, a, emptyMap())
    }

    private fun send(from: Surface, form: JSONObject, a: JSONObject?, more: Map<String, String>) {
        val button = a?.optString("name").orEmpty()
        val parts = holders(from, form).flatMap { it.parts(form) }.filter { button.isEmpty() || it.name != button } + more.map { Part.Text(it.key, it.value) } +
            (if (button.isNotEmpty()) listOf(Part.Text(button, a?.optString("value").orEmpty())) else emptyList())
        val address = a?.optString("url").orEmpty().ifEmpty { form.optString("url") }.ifEmpty { path }
        val target = resolve(address) ?: run {
            Log.e(TAG, "a form is sent to another site")
            return
        }
        val method = a?.optString("method").orEmpty().ifEmpty { form.optString("method") }.ifEmpty { "GET" }.uppercase()
        if (method == "GET") {
            val q = parts.filterIsInstance<Part.Text>().filter { it.name.isNotEmpty() && it.name != "csrf_token" }.joinToString("&") { PageClient.enc(it.name) + "=" + PageClient.enc(it.value) }
            val to = target.substringBefore('?') + if (q.isEmpty()) "" else "?$q"
            if (from === openSurface) dismiss()
            load(to, replace = target.substringBefore('?') == path.substringBefore('?'), keep = form.optBoolean("auto"), part = address.substringAfter('#', ""))
            return
        }
        if (sending) return
        sending = true
        scope.launch {
            busy.show(LOADING_DELAY_MS)
            val enc = form.optString("enc")
            try {
                val r = client.submit(method, target, parts.filter { it.name.isNotEmpty() }, enc, path)
                val said = if (r.status == 409) r.json() else null
                val own = said?.let { j -> holders(from, form).firstNotNullOfOrNull { it.refusal(form, j.optString("error")) } }
                if (own != null) {
                    own(said) { extra -> send(from, form, a, more + extra) }
                } else {
                    answered(r, form.optString("then"), form.optJSONObject("after"), a?.optString("done").orEmpty().ifEmpty { form.optString("done") })
                }
            } catch (e: ApiUnreachable) {
                notice("error", activity.getString(R.string.shell_action_unknown))
            } finally {
                sending = false
                busy.hide()
            }
        }
    }

    /** Runs [task] with the waiting sign shown, and says so when it cannot be done. */
    fun work(task: suspend () -> Unit) {
        scope.launch {
            busy.show(LOADING_DELAY_MS)
            try {
                task()
            } catch (e: ApiException) {
                Log.w(TAG, "refused status=${e.status} code=${e.code}", e)
                notice("error", e.message.orEmpty().ifEmpty { activity.getString(R.string.shell_action_failed) })
            } catch (e: ApiUnreachable) {
                notice("error", activity.getString(R.string.shell_action_unknown))
            } finally {
                busy.hide()
            }
        }
    }

    /** Handles what the server says to a change. */
    private suspend fun answered(r: Reply, then: String, after: JSONObject?, text: String) {
        if (r.status == 401 && r.header("X-Session-Ended") == "1") {
            dismiss()
            follow(client.page(path), path, replace = true, keep = false, hops = 0)
            return
        }
        val away = r.header("X-UI-External")
        if (away.isNotEmpty()) {
            dismiss()
            outside(away)
            return
        }
        val to = r.header("X-UI-Location")
        if (to.isNotEmpty() && then != "stay") {
            val same = to.substringBefore('?').substringBefore('#') == path.substringBefore('?')
            dismiss()
            follow(client.page(to.substringBefore('#')), to.substringBefore('#'), replace = same, keep = same, hops = 0, part = to.substringAfter('#', ""))
            return
        }
        if (r.isPage) {
            val j = r.json()
            if (j != null && (j.optBoolean("over") || j.has("set") || j.has("init"))) {
                follow(r, path, replace = true, keep = true, hops = 0)
                return
            }
            if (j != null && (j.has("go") || j.has("outside") || j.has("nodes"))) {
                val same = !j.has("go") || j.optString("go").substringBefore('?') == path.substringBefore('?')
                dismiss()
                follow(r, path, replace = same, keep = same, hops = 0)
                return
            }
        }
        val j = r.json()
        if (!r.ok || j?.opt("ok") == false || j?.opt("success") == false || j?.has("error") == true && j.optString("error").isNotEmpty() && j.optString("error") != "null") {
            Log.w(TAG, "a change was refused status=${r.status}")
            notice("error", r.problem().ifEmpty { activity.getString(R.string.shell_action_failed) })
            return
        }
        if (!r.isJson && r.body.isNotEmpty()) {
            deliver(r, path)
            return
        }
        done(j ?: JSONObject(), then, after, text)
    }

    private suspend fun done(j: JSONObject, then: String, after: JSONObject?, text: String) {
        val said = j.optString("message").ifEmpty { text }
        j.optJSONObject("flash")?.let { notice(it.optString("type"), listOf(it.optString("title"), it.optString("message")).filter { s -> s.isNotEmpty() }.joinToString(" ")) }
        if (after != null) Shell.config.natives[after.optString("target")]?.invoke(this, after.strings("fill") + j.keys().asSequence().associateWith { j.optString(it) })
        val to = j.optString("redirect").ifEmpty { j.optString("redirect_url") }
        if (to.isNotEmpty() && then != "stay") {
            dismiss()
            go(to)
            if (said.isNotEmpty() && !j.has("flash")) notice("success", said)
            return
        }
        when {
            then == "stay" -> if (!j.has("flash")) notice("success", said.ifEmpty { activity.getString(R.string.shell_done) })
            then == "back" -> {
                dismiss()
                if (!back()) reload()
            }
            then.startsWith("/") -> {
                dismiss()
                go(then)
            }
            else -> {
                dismiss()
                val r = client.page(path)
                follow(r, path, replace = true, keep = true, hops = 0)
                if (!j.has("flash") && page.optJSONObject("flash") == null) notice("success", said.ifEmpty { activity.getString(R.string.shell_done) })
            }
        }
    }

    private fun call(from: Surface, a: JSONObject, value: String?) {
        val run = run@{
            val url = resolve(fillIn(a.optString("url"), from)) ?: return@run
            val body = a.optJSONObject("body")?.let { JSONObject(it.toString()) }
            if (body != null) for (k in body.keys().asSequence().toList()) {
                val v = body.opt(k)
                if (v is String) body.put(k, if (v == "\$value") value.orEmpty() else fillIn(v, from))
            }
            scope.launch {
                busy.show(LOADING_DELAY_MS)
                try {
                    val method = a.optString("method").ifEmpty { "POST" }
                    val r = if (a.optString("enc") == "form" && body != null) {
                        client.submit(method, url, body.keys().asSequence().map { Part.Text(it, body.optString(it)) }.toList(), "", "")
                    } else {
                        val writer: ((java.io.OutputStream) -> Unit)? = body?.let { b -> { out -> out.write(b.toString().toByteArray()) } }
                        client.call(method, url, body?.let { "application/json" }, writer, mapOf("X-Requested-With" to "XMLHttpRequest", "Idempotency-Key" to UUID.randomUUID().toString()), "${PageClient.PAGE}, application/json;q=0.9, */*;q=0.1")
                    }
                    answered(r, a.optString("then"), null, a.optString("done"))
                } catch (e: ApiUnreachable) {
                    notice("error", activity.getString(R.string.shell_action_unknown))
                } finally {
                    busy.hide()
                }
            }
        }
        val text = a.optString("confirm")
        if (text.isEmpty()) run() else confirm(a.optString("title"), text, a.optString("label")) { run() }
    }

    /** Puts the values of fields named {field} into [s]. */
    internal fun fillIn(s: String, from: Surface): String = Regex("\\{([\\w-]+)\\}").replace(s) { m -> from.value(m.groupValues[1]) ?: m.value }

    private fun native(from: Surface, a: JSONObject, form: JSONObject?) {
        val name = a.optString("target")
        val run = Natives.ALL[name]
        if (run != null) {
            run(this, from, form, a.strings("fill"))
            return
        }
        val own = Shell.config.natives[name]
        if (own != null) {
            own(this, a.strings("fill"))
            return
        }
        Log.e(TAG, "the app has no function named '$name'")
        notice("error", activity.getString(R.string.shell_action_failed))
    }

    fun copy(text: String) {
        if (text.isEmpty()) return
        activity.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText("", text))
        if (android.os.Build.VERSION.SDK_INT < 33) Toast.makeText(activity, R.string.shell_copied, Toast.LENGTH_SHORT).show()
    }

    /** Opens an address that is not a page of the product: another site, a mail or a phone number. */
    fun outside(address: String) {
        val uri = Uri.parse(address)
        if (uri.scheme !in OUTSIDE) {
            Log.w(TAG, "an address of the kind '${uri.scheme}' is not opened")
            return
        }
        try {
            activity.startActivity(Intent(Intent.ACTION_VIEW, uri))
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "no app to open ${uri.scheme}", e)
            notice("error", activity.getString(R.string.shell_no_app))
        }
    }

    // Files.

    fun download(href: String, name: String = "") {
        if (href.startsWith("data:")) {
            val head = href.substringBefore(',')
            val body = try {
                val data = href.substringAfter(',', "")
                if (head.endsWith(";base64")) android.util.Base64.decode(data, android.util.Base64.DEFAULT) else Uri.decode(data).toByteArray()
            } catch (e: IllegalArgumentException) {
                Log.e(TAG, "a file within the page could not be read", e)
                notice("error", activity.getString(R.string.shell_action_failed))
                return
            }
            scope.launch { save(body, name, head.removePrefix("data:").substringBefore(';')) }
            return
        }
        val at = resolve(href)
        if (at == null) {
            outside(href)
            return
        }
        scope.launch {
            busy.show(0)
            try {
                val r = client.file(at)
                if (!r.ok) notice("error", r.problem().ifEmpty { activity.getString(R.string.shell_load_error_title) }) else deliver(r, at)
            } catch (e: ApiUnreachable) {
                notice("error", activity.getString(R.string.shell_load_error_text))
            } finally {
                busy.hide()
            }
        }
    }

    private suspend fun deliver(r: Reply, from: String) {
        val named = Regex("filename\\*?=(?:UTF-8'')?\"?([^\";]+)").find(r.header("Content-Disposition"))?.groupValues?.get(1)
        save(r.body, Uri.decode(named ?: from.substringBefore('?').substringAfterLast('/')), r.type.substringBefore(';'))
    }

    private suspend fun save(body: ByteArray, wanted: String, kind: String) {
        val name = wanted.replace(Regex("[^\\p{L}\\p{N}._ -]"), "_").trimStart('.').ifEmpty { "file" }
        val type = kind.ifEmpty { "application/octet-stream" }
        val file = try {
            withContext(Dispatchers.IO) {
                val dir = File(activity.cacheDir, "files")
                dir.deleteRecursively()
                dir.mkdirs()
                File(dir, name).also { it.writeBytes(body) }
            }
        } catch (e: java.io.IOException) {
            Log.e(TAG, "a file could not be saved", e)
            notice("error", activity.getString(R.string.shell_action_failed))
            return
        }
        offer(file, type)
    }

    fun offer(file: File, type: String) {
        val uri = FileProvider.getUriForFile(activity, activity.packageName + ".files", file)
        val view = Intent(Intent.ACTION_VIEW).setDataAndType(uri, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        val send = Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM, uri).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        send.clipData = ClipData.newRawUri("", uri)
        val both = Intent.createChooser(send, file.name).putExtra(Intent.EXTRA_INITIAL_INTENTS, arrayOf(view))
        try {
            activity.startActivity(both)
        } catch (e: ActivityNotFoundException) {
            Log.w(TAG, "no app for a file of the type $type", e)
            notice("error", activity.getString(R.string.shell_no_app))
        }
    }

    fun resume() {
        if (page.length() == 0 || offline.showing()) reload() else if (page.optInt("refresh") > 0 && open == null) reload()
        frame.refreshBell()
    }

    /** The phone has a connection again. */
    fun online() {
        if (offline.showing()) reload()
    }

    fun close() {
        dismiss()
        clear()
    }

    /** The picture of what is on the screen, for printing. */
    fun printed(): View? {
        native?.let { return it.view }
        val all = scroll.getChildAt(0) ?: return null
        if (surface?.finish() == true) {
            all.measure(View.MeasureSpec.makeMeasureSpec(all.width, View.MeasureSpec.EXACTLY), View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
            all.layout(all.left, all.top, all.left + all.measuredWidth, all.top + all.measuredHeight)
        }
        return all
    }

    companion object {
        private const val TAG = "ShellHost"
        private const val KEY_STACK = "stack"
        private const val LOADING_DELAY_MS = 250L
        private const val MAX_HOPS = 10
        private val GATEWAY = setOf(502, 503, 504) + (520..530)
        private val OUTSIDE = setOf("https", "http", "mailto", "tel", "tg", "whatsapp", "geo", "market", "otpauth")

        fun prefs(context: Context) = context.getSharedPreferences("shell_nav", Context.MODE_PRIVATE)
    }
}
