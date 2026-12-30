package com.csuit.shell

import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.text.TextUtils
import android.util.Log
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import androidx.core.view.GravityCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.drawerlayout.widget.DrawerLayout
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import org.json.JSONObject

/** What surrounds a page: the menu drawer, the account drawer and the bottom bar. */
class PageFrame(private val host: PageHost) {
    private class Link(val label: String, val href: String, val icon: String, val active: Boolean)

    private val activity = host.activity
    private val prefs = PageHost.prefs(activity)
    private val look: Look get() = host.look

    val root = DrawerLayout(activity)
    val content = LinearLayout(activity)
    var topInset = 0
        private set

    private val bottomBar = LinearLayout(activity)
    private val changeLink = look.label(activity.getString(R.string.shell_change_instance), 13f, look.muted)
    private val leftPanel = ScrollView(activity)
    private val rightPanel = ScrollView(activity)
    private var page = JSONObject()
    private var unread = 0
    private var counting: Job? = null

    /** Called once the host has put its body in [content]. */
    fun attach() {
        content.orientation = LinearLayout.VERTICAL
        content.addView(bottomBar, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        changeLink.gravity = Gravity.CENTER
        changeLink.setOnClickListener { activity.changeInstance() }
        content.addView(changeLink, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        root.addView(content, DrawerLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        root.addView(leftPanel, DrawerLayout.LayoutParams(look.dp(300), ViewGroup.LayoutParams.MATCH_PARENT).apply { gravity = GravityCompat.START })
        root.addView(rightPanel, DrawerLayout.LayoutParams(look.dp(300), ViewGroup.LayoutParams.MATCH_PARENT).apply { gravity = GravityCompat.END })
        rightPanel.isFillViewport = true
        bars(false)
        WindowCompat.setDecorFitsSystemWindows(activity.window, false)
        ViewCompat.setOnApplyWindowInsetsListener(root) { _, insets ->
            val b = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
            val keys = insets.getInsets(WindowInsetsCompat.Type.ime()).bottom
            topInset = b.top
            content.setPadding(b.left, b.top, b.right, maxOf(0, keys - bottomBar.height))
            bottomBar.setPadding(0, 0, 0, b.bottom)
            changeLink.setPadding(look.dp(16), look.dp(10), look.dp(16), look.dp(10) + b.bottom)
            leftPanel.setPadding(b.left, b.top, 0, b.bottom)
            rightPanel.setPadding(0, b.top, b.right, b.bottom)
            WindowInsetsCompat.CONSUMED
        }
        restyle()
    }

    /** Closes an open drawer; false when none was open. */
    fun close(): Boolean {
        val was = root.isDrawerOpen(GravityCompat.START) || root.isDrawerOpen(GravityCompat.END)
        if (was) root.closeDrawers()
        return was
    }

    fun restyle() {
        root.setBackgroundColor(look.bg)
        content.setBackgroundColor(look.bg)
        prefs.edit().putInt(KEY_BG, look.bg).apply()
        val c = WindowCompat.getInsetsController(activity.window, root)
        c.isAppearanceLightStatusBars = !look.dark
        c.isAppearanceLightNavigationBars = !look.dark
    }

    fun show(j: JSONObject) {
        // A page of someone signed in that brings no menu, a receipt for one, keeps the last one.
        val had = page
        page = j
        if (!j.optBoolean("public") && links().isEmpty() && j.nodes("menu").isEmpty() && !had.optBoolean("public")) {
            page = JSONObject(j.toString())
            for (k in listOf("nav", "menu", "bell", "brand", "logo", "person", "nodrawer")) if (had.has(k)) page.put(k, had.opt(k))
        }
        val signedIn = !j.optBoolean("public") && (links().isNotEmpty() || page.nodes("menu").isNotEmpty())
        bars(signedIn)
        if (!signedIn) {
            unread = 0
            return
        }
        bottom()
        left()
        right()
        refreshBell()
    }

    fun refreshBell() {
        val url = page.optJSONObject("bell")?.optString("url").orEmpty()
        if (url.isEmpty()) return
        counting?.cancel()
        counting = host.scope.launch {
            try {
                val n = host.client.get("$url/summary").optInt("unread")
                if (n != unread) {
                    unread = n
                    bottom()
                    right()
                }
            } catch (e: ApiException) {
                Log.w(TAG, "unread notifications could not be counted status=${e.status}", e)
            } catch (e: ApiUnreachable) {
                Log.w(TAG, "unread notifications could not be counted", e)
            }
        }
    }

    private fun bars(on: Boolean) {
        bottomBar.visibility = if (on) View.VISIBLE else View.GONE
        changeLink.visibility = if (on || !Shell.config.chooses) View.GONE else View.VISIBLE
        val mode = if (on) DrawerLayout.LOCK_MODE_UNLOCKED else DrawerLayout.LOCK_MODE_LOCKED_CLOSED
        root.setDrawerLockMode(if (page.optBoolean("nodrawer")) DrawerLayout.LOCK_MODE_LOCKED_CLOSED else mode, GravityCompat.START)
        root.setDrawerLockMode(mode, GravityCompat.END)
        if (!on) close()
    }

    private fun groups(): List<Pair<String, List<Link>>> = page.nodes("nav").map { g ->
        g.optString("label") to g.nodes("items").map { Link(it.optString("label"), it.optString("href"), it.optString("icon"), it.optBoolean("active")) }
    }

    private fun links(): List<Link> = groups().flatMap { it.second }

    private fun pathOf(href: String): String = href.substringBefore('?').substringBefore('#')

    private fun bottom() {
        bottomBar.removeAllViews()
        bottomBar.setBackgroundColor(look.card)
        bottomBar.elevation = look.dp(8).toFloat()
        val all = links()
        val picked = pins().mapNotNull { p -> all.firstOrNull { pathOf(it.href) == p } }.take(MAX_PINS)
        if (all.isNotEmpty() && !page.optBoolean("nodrawer")) bottomBar.addView(barButton("menu", activity.getString(R.string.shell_menu), false) { root.openDrawer(GravityCompat.START) })
        for (l in picked.ifEmpty { all.take(3) }) bottomBar.addView(barButton(l.icon, l.label, l.active) { host.go(l.href) })
        val account = activity.getString(R.string.shell_account)
        bottomBar.addView(barButton("user", if (unread > 0) "$account ($unread)" else account, false) {
            refreshBell()
            root.openDrawer(GravityCompat.END)
        })
    }

    private fun barButton(icon: String, label: String, active: Boolean, onClick: () -> Unit): View {
        val tint = if (active) look.primary else look.text
        val box = LinearLayout(activity)
        box.orientation = LinearLayout.VERTICAL
        box.gravity = Gravity.CENTER
        box.setPadding(look.dp(4), look.dp(8), look.dp(4), look.dp(8))
        box.layoutParams = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f)
        box.addView(look.icon(icon, tint, 24))
        box.addView(look.label(label, 11f, tint).apply {
            maxLines = 1
            gravity = Gravity.CENTER
            ellipsize = TextUtils.TruncateAt.END
        })
        box.setOnClickListener { onClick() }
        return box
    }

    private fun left() {
        val col = look.column(14)
        leftPanel.removeAllViews()
        leftPanel.setBackgroundColor(look.side)
        leftPanel.addView(col)
        val head = look.row()
        head.setPadding(look.dp(14), 0, look.dp(14), look.dp(14))
        head.addView(look.label(page.optString("brand").ifEmpty { Shell.config.appName }, 22f, look.sideText, true), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        head.addView(darkSwitch())
        col.addView(head)
        for ((name, items) in groups()) {
            if (name.isNotEmpty()) col.addView(section(name))
            for (l in items) col.addView(row(l.icon, l.label, l.active) { host.go(l.href) })
        }
    }

    fun darkSwitch(): View {
        val on = look.dark
        val box = FrameLayout(activity)
        box.contentDescription = activity.getString(R.string.shell_dark)
        box.background = GradientDrawable().apply {
            cornerRadius = look.dp(40).toFloat()
            setColor(0xFF334155.toInt())
        }
        box.addView(look.icon("moon", 0xFFF1C40F.toInt(), 17), FrameLayout.LayoutParams(look.dp(17), look.dp(17), Gravity.START or Gravity.CENTER_VERTICAL).apply { marginStart = look.dp(11) })
        box.addView(look.icon("sun", 0xFFF39C12.toInt(), 17), FrameLayout.LayoutParams(look.dp(17), look.dp(17), Gravity.END or Gravity.CENTER_VERTICAL).apply { marginEnd = look.dp(11) })
        val ball = View(activity)
        ball.background = GradientDrawable().apply {
            shape = GradientDrawable.OVAL
            setColor(Color.WHITE)
        }
        ball.translationX = if (on) look.dp(25).toFloat() else 0f
        box.addView(ball, FrameLayout.LayoutParams(look.dp(30), look.dp(30), Gravity.START or Gravity.CENTER_VERTICAL).apply { marginStart = look.dp(5) })
        box.setOnClickListener {
            Look.setDark(activity, !on)
            ball.animate().translationX(if (on) 0f else look.dp(25).toFloat()).setDuration(200).withEndAction { host.restyle() }.start()
        }
        box.layoutParams = LinearLayout.LayoutParams(look.dp(65), look.dp(40))
        return box
    }

    private fun right() {
        val col = look.column(14)
        rightPanel.removeAllViews()
        rightPanel.setBackgroundColor(look.side)
        rightPanel.addView(col)
        val person = page.optString("person")
        val head = look.row()
        head.setPadding(look.dp(14), 0, look.dp(14), look.dp(14))
        head.addView(look.label(person.trim().take(1).uppercase(), 16f, look.onPrimary, true).apply {
            gravity = Gravity.CENTER
            background = GradientDrawable().apply {
                shape = GradientDrawable.OVAL
                setColor(look.primary)
            }
        }, LinearLayout.LayoutParams(look.dp(40), look.dp(40)))
        head.addView(look.label(person, 16f, look.sideText).apply { setPadding(look.dp(12), 0, 0, 0) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        col.addView(head)
        page.optJSONObject("bell")?.let { bell ->
            val title = bell.optJSONObject("labels")?.optString("title").orEmpty().ifEmpty { activity.getString(R.string.shell_notifications_label) }
            col.addView(row("bell", if (unread > 0) "$title ($unread)" else title, false) {
                close()
                Bell(host, bell) { refreshBell() }.open()
            })
        }
        val from = Surface(host, look)
        val rest = mutableListOf<JSONObject>()
        for (n in page.nodes("menu")) {
            val act = n.optJSONObject("do")
            if (n.optString("t") != "button" || act == null) {
                rest.add(n)
                continue
            }
            col.addView(row(n.optString("icon"), n.optString("label"), false) {
                close()
                host.act(from, act, null)
            })
        }
        if (rest.isNotEmpty()) {
            val box = look.column(10)
            box.background = look.box(look.card)
            box.addView(from.root)
            from.draw(rest)
            col.addView(box)
        }
        col.addView(View(activity), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        col.addView(View(activity).apply { setBackgroundColor(look.faint(look.sideText)) }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, look.dp(1)).apply {
            topMargin = look.dp(24)
            bottomMargin = look.dp(8)
        })
        col.addView(row("gear", activity.getString(R.string.shell_app_settings), false) { settings() })
    }

    private fun section(text: String): View = look.label(text, 12f, look.faint(look.sideText, 160), true).apply {
        setPadding(look.dp(14), look.dp(16), look.dp(14), look.dp(6))
    }

    private fun row(icon: String, label: String, active: Boolean, ink: Int = look.sideText, onClick: () -> Unit): LinearLayout {
        val tint = if (active) look.primary else ink
        val r = look.row()
        r.setPadding(look.dp(14), look.dp(12), look.dp(14), look.dp(12))
        look.touch(r, look.box(if (active) look.faint(look.primary) else Color.TRANSPARENT, 0, 8))
        r.addView(look.icon(icon, tint, 22))
        r.addView(look.label(label, 15f, tint).apply { setPadding(look.dp(14), 0, 0, 0) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        r.setOnClickListener { onClick() }
        r.layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
            topMargin = look.dp(2)
            bottomMargin = look.dp(2)
        }
        return r
    }

    // The settings of the app itself.

    private fun pins(): List<String> = prefs.getString(KEY_PINS, null)?.split('\n')?.filter { it.isNotEmpty() } ?: Shell.config.bottomNavPaths

    private fun settings() {
        close()
        val all = look.column(14)
        var col = part(all, activity.getString(R.string.shell_settings_pins))
        col.addView(note(activity.getString(R.string.shell_settings_pins_hint, MAX_PINS)))
        val pinned = pins().toMutableList()
        for (l in links()) {
            val path = pathOf(l.href)
            col.addView(ticked(l.icon, l.label, path in pinned) { mark ->
                if (!pinned.remove(path)) {
                    if (pinned.size >= MAX_PINS) {
                        Toast.makeText(activity, activity.getString(R.string.shell_settings_pins_max, MAX_PINS), Toast.LENGTH_SHORT).show()
                        return@ticked
                    }
                    pinned.add(path)
                }
                mark.visibility = if (path in pinned) View.VISIBLE else View.INVISIBLE
                prefs.edit().putString(KEY_PINS, pinned.joinToString("\n")).apply()
                bottom()
            })
        }
        col = part(all, activity.getString(R.string.shell_notifications_label))
        col.addView(ticked("bolt", activity.getString(R.string.shell_notifications_channel), NotificationsMode.enabled(activity)) { mark ->
            if (!PushState.snapshot(activity).optBoolean("registered")) {
                Toast.makeText(activity, R.string.shell_notifications_not_ready, Toast.LENGTH_SHORT).show()
                return@ticked
            }
            val on = !NotificationsMode.enabled(activity)
            if (on) activity.ensureNotificationPermission()
            NotificationsMode.set(activity, on)
            activity.restartOwnPushLoop()
            mark.visibility = if (on) View.VISIBLE else View.INVISIBLE
        })
        col.addView(note(activity.getString(R.string.shell_notifications_hint)))
        val push = page.optJSONObject("push")
        if (push != null && push.optString("test").isNotEmpty()) {
            col.addView(row("bell", activity.getString(R.string.shell_test_label), false, look.text) { PushRegistration.test(host, push) })
        }
        col.addView(ticked("gear", activity.getString(R.string.shell_battery_label), NotificationsMode.batteryAllowed(activity)) { mark ->
            if (NotificationsMode.batteryAllowed(activity)) mark.visibility = View.VISIBLE else NotificationsMode.requestBatteryExemption(activity)
        })
        col.addView(note(activity.getString(R.string.shell_battery_hint)))
        Shell.config.appSettings?.invoke(host, look)?.let { part(all).addView(it) }
        if (Shell.config.chooses) {
            val own = Shell.config.fullDomain
            col = part(all, if (own) "" else activity.getString(R.string.shell_settings_account))
            col.addView(row(if (own) "globe" else "store", activity.getString(if (own) R.string.shell_change_instance else R.string.shell_change_business), false, look.text) {
                host.dismiss()
                activity.changeInstance()
            })
        }
        host.show(activity.getString(R.string.shell_app_settings), all)
    }

    /** A card of the settings, under a title of its own. */
    private fun part(all: LinearLayout, title: String = ""): LinearLayout {
        val card = look.column(4)
        card.background = look.box(look.card, look.border)
        if (title.isNotEmpty()) card.addView(look.label(title, 16f, look.text, true).apply { setPadding(look.dp(14), look.dp(12), look.dp(14), look.dp(4)) })
        all.addView(card, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply {
            if (all.childCount > 0) topMargin = look.dp(12)
        })
        return card
    }

    private fun note(text: String): View = look.label(text, 13f, look.muted).apply { setPadding(look.dp(14), 0, look.dp(14), look.dp(8)) }

    private fun ticked(icon: String, label: String, on: Boolean, onClick: (View) -> Unit): View {
        val mark = look.icon("check", look.primary)
        mark.visibility = if (on) View.VISIBLE else View.INVISIBLE
        return row(icon, label, false, look.text) { onClick(mark) }.apply { addView(mark) }
    }

    companion object {
        private const val TAG = "ShellFrame"
        const val KEY_BG = "bg"
        private const val KEY_PINS = "pins"
        private const val MAX_PINS = 4
    }
}
