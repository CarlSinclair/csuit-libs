package com.csuit.shell

import android.util.Log
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import org.json.JSONArray
import org.json.JSONObject

/** The account's API keys and webhooks, drawn from what the product says about them. */
internal class ApiKeys(private val at: Surface.PartScope, n: JSONObject) {
    private val host = at.host
    private val look = at.look
    private val base = n.optString("url")
    private val bot = n.optString("value")
    private val texts = n.strings("labels")
    private val body = look.column()
    val root: View get() = body

    init {
        load()
    }

    private fun msg(key: String): String = texts[key].orEmpty()

    private fun url(path: String): String = base + path + if (bot.isEmpty()) "" else (if (path.contains('?')) "&" else "?") + "bot_id=" + PageClient.enc(bot)

    private fun run(task: suspend () -> Unit) {
        at.run {
            try {
                task()
            } catch (e: ApiException) {
                Log.w(TAG, "refused status=${e.status} code=${e.code}")
                val code = if (e.status == 429) "rate_limited" else if (e.status == 403 && e.code.isEmpty()) "forbidden" else e.code
                host.notice("error", msg("err-$code").ifEmpty { msg("err-generic") })
            } catch (e: ApiUnreachable) {
                host.notice("error", host.activity.getString(R.string.shell_action_unknown))
            }
        }
    }

    private fun load(fresh: Pair<String, String>? = null) = run {
        val j = host.client.get(url("/overview"))
        body.removeAllViews()
        if (fresh != null && fresh.second.isNotEmpty()) put(secret(fresh.first, fresh.second))
        put(look.label(msg("base-label") + " " + j.optString("base_url"), 14f, look.muted).apply { setTextIsSelectable(true) })
        put(wrap(look.button(msg("spec"), "link", "soft") { host.outside(host.absolute(j.optString("base_url") + "/openapi.json")) }))
        keys(j)
        hooks(j)
    }

    private fun put(v: View, into: LinearLayout = body) {
        into.addView(v, (v.layoutParams as? LinearLayout.LayoutParams ?: LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)).apply { topMargin = look.dp(8) })
    }

    private fun wrap(v: View): View = v.apply { layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT) }

    private fun card(): LinearLayout = look.column(12).apply { background = look.box(look.card, look.border) }

    private fun secret(note: String, value: String): View = card().also { c ->
        put(look.label(msg(note), 15f), c)
        put(look.label(value, 15f, look.text, true).apply { setTextIsSelectable(true) }, c)
        put(wrap(look.button(msg("copy"), "copy", "soft") { host.copy(value) }), c)
    }

    /** A heading with a button that opens the form below it. */
    private fun section(title: String, nodes: List<JSONObject>, label: String, extra: (Surface, LinearLayout) -> Unit, send: (Surface) -> Unit) {
        val head = look.row()
        head.addView(look.label(title, 18f, look.text, true), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        val form = card()
        form.visibility = View.GONE
        head.addView(look.button("", "plus", "") { form.visibility = if (form.visibility == View.VISIBLE) View.GONE else View.VISIBLE }.apply { contentDescription = msg("add") })
        val s = Surface(host, look)
        s.draw(nodes)
        extra(s, form)
        put(s.root, form)
        put(wrap(look.button(label, "") { if (s.fits()) send(s) }), form)
        put(head)
        put(form)
    }

    private fun field(kind: String, name: String, label: String) = JSONObject().put("t", "input").put("kind", kind).put("name", name).put("id", name).put("label", label).put("req", true)

    private fun ticks(name: String, list: JSONArray?): List<JSONObject> = (0 until (list?.length() ?: 0)).map { i ->
        val v = list!!.optString(i)
        JSONObject().put("t", "check").put("name", name).put("id", "$name $v").put("value", v).put("label", v)
    }

    private fun title(s: String) = JSONObject().put("t", "text").put("s", JSONArray().put(JSONObject().put("x", s).put("m", true)))

    private fun keys(j: JSONObject) {
        val scopes = j.optJSONArray("scopes")
        val days = JSONArray().put(JSONObject().put("v", "0").put("x", msg("expiry-never")))
        for (d in listOf(30, 90, 365)) days.put(JSONObject().put("v", "$d").put("x", "$d ${msg("days")}"))
        val nodes = listOf(field("", "label", msg("key-label")).put("maxlen", 100), title(msg("key-scopes"))) + ticks("scope", scopes) +
            JSONObject().put("t", "select").put("name", "days").put("label", msg("key-expiry")).put("opts", days)
        section(msg("keys-heading"), nodes, msg("create-key"), { s, form ->
            val row = FlowLayout(host.activity, look.dp(8))
            for (p in j.nodes("presets")) {
                val want = p.optJSONArray("scopes")
                val id = p.optString("id")
                row.addView(look.button(msg("preset-$id").ifEmpty { id }, "", "soft") {
                    val on = (0 until (want?.length() ?: 0)).map { want!!.optString(it) }
                    for (i in 0 until (scopes?.length() ?: 0)) scopes!!.optString(i).let { s.set("scope $it", if (it in on) "1" else "") }
                }, ViewGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            }
            if (row.childCount > 0) {
                put(look.label(msg("preset-label"), 14f, look.muted), form)
                put(row, form)
            }
        }) { s ->
            run {
                val body = JSONObject().put("label", s.value("label").orEmpty().trim()).put("scopes", JSONArray(s.all("scope"))).put("expires_days", s.value("days")?.toIntOrNull() ?: 0)
                val r = host.client.json("POST", url("/keys"), body)
                load("key-notice" to r.optString("token"))
            }
        }
        val list = j.nodes("keys")
        if (list.isEmpty()) put(look.label(msg("no-keys"), 14f, look.muted))
        for (k in list) {
            val c = card()
            put(look.label(k.optString("label"), 15f, look.text, true), c)
            val state = if (k.optBoolean("revoked")) msg("revoked") else if (k.optBoolean("expired")) msg("expired") else ""
            put(look.label(listOf(k.optString("prefix") + "...", state).filter { it.isNotEmpty() }.joinToString("  "), 14f), c)
            val used = date(k, "last_used_at")
            val end = date(k, "expires_at")
            put(look.label(listOf(join(k.optJSONArray("scopes")), if (used.isEmpty()) msg("never-used") else msg("last-used") + " " + used, if (end.isEmpty()) "" else msg("expires") + " " + end).filter { it.isNotEmpty() }.joinToString("\n"), 13f, look.muted), c)
            if (!k.optBoolean("revoked")) put(wrap(look.button(msg("revoke"), "", "bad") { ask(msg("confirm-revoke"), msg("revoke")) { change("/keys/revoke", JSONObject().put("id", k.opt("id"))) } }), c)
            put(c)
        }
    }

    private fun ask(text: String, label: String, done: () -> Unit) = host.confirm("", text, label) { done() }

    private fun change(path: String, body: JSONObject) = run {
        host.client.json("POST", url(path), body)
        load()
    }

    private fun join(list: JSONArray?): String = (0 until (list?.length() ?: 0)).joinToString(", ") { list!!.optString(it) }

    private fun date(j: JSONObject, key: String): String = if (j.isNull(key)) "" else When.show(host.activity, j.optString(key), "datetime", host.zone).orEmpty()

    private fun hooks(j: JSONObject) {
        val nodes = listOf(field("url", "url", msg("hook-url")), title(msg("hook-events"))) + ticks("event", j.optJSONArray("events"))
        section(msg("hooks-heading"), nodes, msg("create-hook"), { _, _ -> }) { s ->
            run {
                val r = host.client.json("POST", url("/webhooks"), JSONObject().put("url", s.value("url").orEmpty().trim()).put("events", JSONArray(s.all("event"))))
                load("hook-notice" to r.optString("secret"))
            }
        }
        val list = j.nodes("webhooks")
        if (list.isEmpty()) put(look.label(msg("no-hooks"), 14f, look.muted))
        for (h in list) {
            val c = card()
            val id = JSONObject().put("id", h.opt("id"))
            val on = h.optBoolean("enabled")
            put(look.label(h.optString("url") + if (on) "" else "  " + msg("disabled"), 15f, look.text, true), c)
            put(look.label(join(h.optJSONArray("events")), 13f, look.muted), c)
            val log = look.column()
            val tools = FlowLayout(host.activity, look.dp(8))
            fun tool(label: String, tone: String, go: () -> Unit) = tools.addView(look.button(label, "", tone, go), ViewGroup.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            tool(msg("test"), "soft") {
                run {
                    val d = host.client.json("POST", url("/webhooks/test"), id)
                    val ok = d.optBoolean("ok")
                    val why = if (d.isNull("error")) "" else d.optString("error")
                    host.notice(if (ok) "success" else "error", if (ok) msg("test-ok") else msg("test-failed") + if (why.isEmpty()) "" else ": $why")
                    deliveries(log, h)
                }
            }
            tool(msg("deliveries"), "soft") { run { deliveries(log, h) } }
            tool(if (on) msg("disable") else msg("enable"), "soft") { change("/webhooks/toggle", JSONObject().put("id", h.opt("id")).put("enabled", !on)) }
            tool(msg("delete"), "bad") { ask(msg("confirm-delete"), msg("delete")) { change("/webhooks/delete", id) } }
            put(tools, c)
            put(log, c)
            put(c)
        }
    }

    private suspend fun deliveries(into: LinearLayout, h: JSONObject) {
        val rows = host.client.get(url("/deliveries?webhook_id=" + PageClient.enc(h.optString("id")))).nodes("data")
        into.removeAllViews()
        if (rows.isEmpty()) put(look.label(msg("no-deliveries"), 13f, look.muted), into)
        for (d in rows) {
            val code = d.optInt("status_code")
            val line = listOf(date(d, "created_at"), d.optString("event_type"), if (d.optBoolean("ok")) msg("ok") else msg("failed"), if (code > 0) "$code" else "", if (d.isNull("error")) "" else d.optString("error"))
            put(look.label(line.filter { it.isNotEmpty() }.joinToString("  "), 13f, look.muted), into)
        }
    }

    private companion object {
        const val TAG = "ShellApiKeys"
    }
}
