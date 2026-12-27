package com.csuit.shell

import android.util.Log
import android.view.ViewGroup
import android.widget.LinearLayout
import java.util.Locale
import kotlinx.coroutines.launch
import org.json.JSONObject

/** The person's notifications: a list per kind, and every notice of one kind. */
class Bell(private val host: PageHost, bell: JSONObject, private val changed: () -> Unit) {
    private val look = host.look
    private val url = bell.optString("url")
    private val labels = bell.strings("labels")
    private val col = look.column(14)

    fun open() {
        host.show(word("title"), col)
        overview()
    }

    private fun word(key: String): String = labels[key].orEmpty()

    private fun kind(category: String): String = labels["cat_$category"] ?: category.replace('_', ' ').replaceFirstChar { it.titlecase(Locale.getDefault()) }

    /** Runs [work] and writes on the sheet when the server does not answer it. */
    private fun ask(what: String, work: suspend () -> Unit) {
        host.scope.launch {
            try {
                work()
            } catch (e: ApiException) {
                Log.w(TAG, "$what refused status=${e.status}", e)
                host.notice("error", e.message.orEmpty().ifEmpty { word("error") })
            } catch (e: ApiUnreachable) {
                Log.w(TAG, "$what failed", e)
                host.notice("error", word("error").ifEmpty { host.activity.getString(R.string.shell_load_error_text) })
            }
        }
    }

    private fun overview() = ask("notification summary") {
        val s = host.client.get("$url/summary")
        col.removeAllViews()
        val groups = s.nodes("categories")
        if (groups.isEmpty()) {
            val items = s.nodes("items")
            if (items.isEmpty()) empty() else items.forEach { col.addView(notice(it), gap()) }
            return@ask
        }
        for (g in groups) {
            val name = g.optString("category")
            val n = g.optInt("unread")
            val box = look.column(12)
            look.touch(box, look.box(look.card, if (n > 0) look.primary else look.border))
            box.addView(look.label(if (n > 0) "${kind(name)} ($n)" else kind(name), 16f, look.text, n > 0))
            box.addView(look.label(g.optString("latest_title"), 14f, look.muted))
            When.show(host.activity, g.optString("latest_at"), "datetime", host.zone)?.let { box.addView(look.label(it, 12f, look.muted)) }
            box.setOnClickListener { list(name, 1) }
            col.addView(box, gap())
        }
    }

    private fun list(category: String, page: Int): Unit = ask("notification list") {
        val r = host.client.get("$url/list", mapOf("category" to category, "page" to page.toString()))
        col.removeAllViews()
        val head = look.row()
        head.addView(look.button(word("back"), "chevron-left", "soft") { overview() }, wrap())
        if (r.optInt("unread") > 0) {
            head.addView(look.button(word("markgroup"), "check", "soft") {
                ask("notifications marked as read") {
                    host.client.form("$url/read-category", mapOf("category" to category))
                    changed()
                    list(category, page)
                }
            }, wrap().apply { marginStart = look.dp(8) })
        }
        col.addView(head)
        val items = r.nodes("items")
        if (items.isEmpty()) empty()
        items.forEach { col.addView(notice(it), gap()) }
        val pages = r.optInt("pages", 1)
        if (pages > 1) {
            val foot = look.row()
            if (page > 1) foot.addView(look.button(word("prev"), "", "soft") { list(category, page - 1) }, wrap())
            foot.addView(look.label("$page / $pages", 14f, look.muted).apply { setPadding(look.dp(12), 0, look.dp(12), 0) })
            if (page < pages) foot.addView(look.button(word("next"), "", "soft") { list(category, page + 1) }, wrap())
            col.addView(foot, gap())
        }
    }

    private fun notice(n: JSONObject): LinearLayout {
        val fresh = !n.optBoolean("read")
        val box = look.column(12)
        look.touch(box, look.box(look.card, if (fresh) look.primary else look.border))
        box.addView(look.label(n.optString("title"), 15f, look.text, fresh))
        if (n.optString("body").isNotEmpty()) box.addView(look.label(n.optString("body"), 14f, look.text))
        When.show(host.activity, n.optString("created_at"), "datetime", host.zone)?.let { box.addView(look.label(it, 12f, look.muted)) }
        box.setOnClickListener {
            if (n.optBoolean("has_link")) {
                host.dismiss()
                host.go(n.optString("open_url"))
                return@setOnClickListener
            }
            if (n.optBoolean("read")) return@setOnClickListener
            ask("notification marked as read") {
                host.client.json("POST", "$url/read/${n.optString("id")}", null)
                n.put("read", true)
                look.touch(box, look.box(look.card, look.border))
                changed()
            }
        }
        return box
    }

    private fun empty() = col.addView(look.label(word("empty").ifEmpty { host.activity.getString(R.string.shell_empty) }, 15f, look.muted))

    private fun wrap() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT)

    private fun gap() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = look.dp(8) }

    companion object {
        private const val TAG = "ShellBell"
    }
}
