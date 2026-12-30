package com.csuit.shell

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Log
import android.webkit.CookieManager
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.OutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import org.json.JSONTokener

/** The server answered, but refused or failed the request. [code] is its own error code or text. */
class ApiException(val status: Int, val code: String, message: String) : Exception(message)

/** The answer could not be reached or read at all. */
class ApiUnreachable(cause: Throwable) : Exception(cause)

/** One value of a form. */
sealed class Part(val name: String) {
    class Text(name: String, val value: String) : Part(name)
    class File(name: String, val uri: Uri) : Part(name)

    /** A file field nothing was chosen for, which a browser sends too. Servers count on it in rows. */
    class NoFile(name: String) : Part(name)
}

class Reply(val status: Int, val type: String, private val headers: Map<String, String>, val body: ByteArray) {
    fun header(name: String): String = headers[name.lowercase()].orEmpty()

    /** The same answer, to be kept as long as the one that led to it. */
    fun keptAs(from: Reply): Reply = Reply(status, type, headers + ("cache-control" to from.header("Cache-Control")), body)

    val text: String get() = body.toString(Charsets.UTF_8)
    val isPage: Boolean get() = type.startsWith(PageClient.PAGE)
    val isJson: Boolean get() = isPage || type.startsWith("application/json")
    val ok: Boolean get() = status in 200..299

    /** The https address the answer sends to, or nothing. */
    val elsewhere: String get() = if (status in 300..399) header("Location").takeIf { it.startsWith("https://") }.orEmpty() else ""

    fun json(): JSONObject? = try {
        JSONObject(PageClient.weekdays(text))
    } catch (e: JSONException) {
        null
    }

    /** What the server says went wrong, in its own words, or "". */
    fun problem(): String {
        val j = json() ?: return ""
        j.optJSONObject("flash")?.let { f -> listOf(f.optString("title"), f.optString("message")).filter { it.isNotEmpty() }.joinToString(" ").let { if (it.isNotEmpty()) return it } }
        return when (val e = j.opt("error")) {
            is JSONObject -> e.optString("message").ifEmpty { e.optString("code") }
            is String -> j.optString("message").ifEmpty { e }
            else -> j.optString("message")
        }
    }
}

/**
 * Talks to the product's server with the session of the person signed in. The
 * session lives in the phone's cookie store, which the server renews as it does
 * for a browser.
 */
class PageClient(private val context: Context, val origin: String) {
    /** The token of the page shown last, which every change is sent with. */
    @Volatile
    var csrf: String = ""

    suspend fun page(path: String): Reply = call("GET", path, null, null, emptyMap(), "$PAGE, application/json;q=0.5, */*;q=0.1")

    suspend fun submit(method: String, path: String, parts: List<Part>, enc: String, returnTo: String): Reply {
        val head = mutableMapOf("X-UI-Swap" to "1", "X-Requested-With" to "XMLHttpRequest")
        if (returnTo.isNotEmpty()) head["X-UI-Return"] = returnTo
        val accept = "$PAGE, application/json;q=0.9, */*;q=0.1"
        if (enc == "json") {
            return call(method, path, "application/json", { it.write(asJson(parts).toString().toByteArray()) }, head, accept)
        }
        if (enc != "multipart") {
            val body = parts.filterIsInstance<Part.Text>().joinToString("&") { enc(it.name) + "=" + enc(it.value) }
            return call(method, path, "application/x-www-form-urlencoded", { it.write(body.toByteArray()) }, head, accept)
        }
        return multipart(method, path, parts, head, accept)
    }

    private suspend fun multipart(method: String, path: String, parts: List<Part>, head: Map<String, String>, accept: String): Reply {
        val edge = "----shell" + UUID.randomUUID().toString().replace("-", "")
        return call(method, path, "multipart/form-data; boundary=$edge", { writeParts(it, edge, parts) }, head, accept)
    }

    /** Sends files and gives the JSON answer, a refusal too. Throws only when nothing readable comes back. */
    suspend fun upload(path: String, parts: List<Part>): JSONObject =
        said(multipart("POST", path, parts, mapOf("X-Requested-With" to "XMLHttpRequest"), "application/json"), path)

    /** Sends [body] and gives the JSON answer, a refusal too, for parts that read the reasons themselves. */
    suspend fun post(path: String, body: JSONObject): JSONObject =
        said(call("POST", path, "application/json", { it.write(body.toString().toByteArray()) }, mapOf("X-Requested-With" to "XMLHttpRequest"), "application/json"), path)

    private fun said(r: Reply, path: String): JSONObject {
        if (!r.ok) Log.w(TAG, "POST ${path.substringBefore('?')} refused status=${r.status}")
        return r.json() ?: run {
            Log.e(TAG, "POST ${path.substringBefore('?')} did not answer with JSON status=${r.status} type=${r.type}")
            throw ApiUnreachable(IOException("not JSON"))
        }
    }

    /** Sends [body] as JSON; null sends no body. A refusal is thrown. */
    suspend fun json(method: String, path: String, body: JSONObject?, key: String? = null): JSONObject {
        val head = mutableMapOf("X-Requested-With" to "XMLHttpRequest")
        if (key != null) head["Idempotency-Key"] = key
        val writer: ((OutputStream) -> Unit)? = body?.let { b -> { out -> out.write(b.toString().toByteArray()) } }
        val r = call(method, path, body?.let { "application/json" }, writer, head, "application/json")
        return answer(r, method, path)
    }

    suspend fun form(path: String, fields: Map<String, String>): JSONObject {
        val body = fields.entries.joinToString("&") { enc(it.key) + "=" + enc(it.value) }
        val r = call("POST", path, "application/x-www-form-urlencoded", { it.write(body.toByteArray()) }, mapOf("X-Requested-With" to "XMLHttpRequest"), "application/json")
        return answer(r, "POST", path)
    }

    suspend fun get(path: String, query: Map<String, String> = emptyMap()): JSONObject {
        val filled = query.filterValues { it.isNotEmpty() }
        val glue = if (path.contains('?')) "&" else "?"
        val suffix = if (filled.isEmpty()) "" else filled.entries.joinToString("&", glue) { enc(it.key) + "=" + enc(it.value) }
        return json("GET", path + suffix, null)
    }

    /** A file of the server, also when the server keeps it at another address. */
    suspend fun file(path: String): Reply {
        val r = call("GET", path, null, null, emptyMap(), "*/*")
        val at = r.elsewhere
        if (at.isEmpty()) return r
        val there = call("GET", at, null, null, emptyMap(), "*/*")
        return if (there.header("Cache-Control").isEmpty()) there.keptAs(r) else there
    }

    private fun answer(r: Reply, method: String, path: String): JSONObject {
        val j = r.json()
        if (!r.ok) {
            Log.w(TAG, "$method ${path.substringBefore('?')} refused status=${r.status}")
            throw ApiException(r.status, (j?.opt("error") as? String).orEmpty().ifEmpty { "http_${r.status}" }, r.problem())
        }
        if (j != null) return j
        val text = r.text.trim()
        if (text.isEmpty() || text == "null") return JSONObject()
        if (text.startsWith("[")) return JSONObject().put("items", org.json.JSONArray(text))
        Log.e(TAG, "$method ${path.substringBefore('?')} did not answer with JSON, type=${r.type}")
        throw ApiUnreachable(IOException("not JSON"))
    }

    suspend fun call(method: String, path: String, contentType: String?, write: ((OutputStream) -> Unit)?, extra: Map<String, String>, accept: String): Reply =
        withContext(Dispatchers.IO) {
            val first = send(method, path, contentType, write, extra, accept)
            val fresh = first.header("X-CSRF-Token")
            if (method != "GET" && (first.status == 403 || first.status == 419) && fresh.isNotEmpty() && fresh != csrf) {
                csrf = fresh
                send(method, path, contentType, write, extra, accept)
            } else {
                first
            }
        }

    private fun send(method: String, path: String, contentType: String?, write: ((OutputStream) -> Unit)?, extra: Map<String, String>, accept: String): Reply {
        val own = path.startsWith("/") && !path.startsWith("//") && !path.contains("\\")
        require(own || path.startsWith("https://")) { "not an address that can be opened" }
        var conn: HttpURLConnection? = null
        try {
            conn = URL(if (own) origin + path else path).openConnection() as HttpURLConnection
            conn.requestMethod = method
            conn.connectTimeout = CONNECT_MS
            conn.readTimeout = READ_MS
            conn.instanceFollowRedirects = !own
            conn.useCaches = false
            conn.setRequestProperty("Accept", accept)
            conn.setRequestProperty("Accept-Language", context.resources.configuration.locales.toLanguageTags())
            conn.setRequestProperty("User-Agent", agent)
            if (own) {
                conn.setRequestProperty(APP_HEADER, "1")
                CookieManager.getInstance().getCookie(origin)?.let { conn.setRequestProperty("Cookie", it) }
                if (method != "GET" && csrf.isNotEmpty()) conn.setRequestProperty("X-CSRF-Token", csrf)
                if (method != "GET") conn.setRequestProperty("Origin", origin)
                for ((k, v) in extra) conn.setRequestProperty(k, v)
            }
            if (write != null) {
                conn.doOutput = true
                if (contentType != null) conn.setRequestProperty("Content-Type", contentType)
                if (contentType?.startsWith("multipart/") == true) conn.setChunkedStreamingMode(0)
                conn.outputStream.use { write(it) }
            }
            val status = conn.responseCode
            if (own) keepCookies(conn)
            val stream = if (status >= 400) conn.errorStream else conn.inputStream
            val body = stream?.use { it.readBytes() } ?: ByteArray(0)
            val headers = conn.headerFields.filterKeys { it != null }.entries.associate { it.key.lowercase() to it.value.last() }
            return Reply(status, conn.contentType.orEmpty().lowercase(), headers, body)
        } catch (e: IOException) {
            Log.w(TAG, "$method ${path.substringBefore('?')} could not reach the server", e)
            throw ApiUnreachable(e)
        } finally {
            conn?.disconnect()
        }
    }

    private fun writeParts(out: OutputStream, edge: String, parts: List<Part>) {
        for (p in parts) {
            when (p) {
                is Part.Text -> out.write("--$edge\r\nContent-Disposition: form-data; name=\"${quoted(p.name)}\"\r\n\r\n${p.value}\r\n".toByteArray())
                is Part.File -> {
                    val type = context.contentResolver.getType(p.uri) ?: "application/octet-stream"
                    out.write("--$edge\r\nContent-Disposition: form-data; name=\"${quoted(p.name)}\"; filename=\"${quoted(fileName(context, p.uri))}\"\r\nContent-Type: $type\r\n\r\n".toByteArray())
                    val source = context.contentResolver.openInputStream(p.uri) ?: throw IOException("the chosen file cannot be read")
                    source.use { it.copyTo(out) }
                    out.write("\r\n".toByteArray())
                }
                is Part.NoFile -> out.write("--$edge\r\nContent-Disposition: form-data; name=\"${quoted(p.name)}\"; filename=\"\"\r\nContent-Type: application/octet-stream\r\n\r\n\r\n".toByteArray())
            }
        }
        out.write("--$edge--\r\n".toByteArray())
    }

    private fun quoted(s: String): String = s.replace("\"", "%22").replace("\r", "").replace("\n", "")

    /**
     * The fields as JSON. A dot in a name leads into an object, objects named after
     * the rows of a repeat become a list, and an ending such as ":int" gives the type.
     */
    private fun asJson(parts: List<Part>): JSONObject {
        val out = JSONObject()
        for (p in parts.filterIsInstance<Part.Text>()) {
            if (p.name == "csrf_token") continue
            val type = p.name.substringAfterLast(':', "")
            if (type.endsWith("?") && p.value.isBlank()) continue
            val steps = p.name.substringBeforeLast(':').split('.')
            var at = out
            for (step in steps.dropLast(1)) at = at.optJSONObject(step) ?: JSONObject().also { at.put(step, it) }
            val value = typed(p.value, type.removeSuffix("?"))
            val last = steps.last()
            when {
                !last.endsWith("[]") -> at.put(last, value)
                type == "csv" -> last.dropLast(2).let { at.put(it, listOf(at.optString(it), p.value).filter { x -> x.isNotEmpty() }.joinToString(",")) }
                value == "" -> if (!at.has(last.dropLast(2))) at.put(last.dropLast(2), JSONArray())
                else -> (at.optJSONArray(last.dropLast(2)) ?: JSONArray().also { at.put(last.dropLast(2), it) }).put(value)
            }
        }
        return listed(out) as? JSONObject ?: out
    }

    private fun typed(v: String, type: String): Any = when (type) {
        "int" -> v.trim().toLongOrNull() ?: 0L
        "num" -> decimal(v) ?: 0.0
        "minus" -> -(v.trim().toLongOrNull() ?: 0L)
        "cents" -> Math.round((decimal(v) ?: 0.0) * 100)
        "cents/60" -> Math.round((decimal(v) ?: 0.0) * 100 / 60)
        "not" -> v.isEmpty() || v == "0" || v == "false"
        "bool" -> v.isNotEmpty() && v != "0" && v != "false"
        "json" -> try {
            JSONTokener(v.ifEmpty { "null" }).nextValue()
        } catch (e: JSONException) {
            Log.e(TAG, "a field that is sent as JSON cannot be read", e)
            JSONObject.NULL
        }
        else -> v
    }

    private fun listed(v: Any): Any {
        if (v !is JSONObject) return v
        val keys = v.keys().asSequence().toList()
        if (keys.isNotEmpty() && keys.all { ROW.matches(it) }) return JSONArray(keys.map { listed(v.get(it)) })
        for (k in keys) v.put(k, listed(v.get(k)))
        return v
    }

    private fun keepCookies(conn: HttpURLConnection) {
        val manager = CookieManager.getInstance()
        var any = false
        for ((name, values) in conn.headerFields) {
            if (name == null || !name.equals("Set-Cookie", ignoreCase = true)) continue
            for (value in values) manager.setCookie(origin, value)
            any = true
        }
        if (any) manager.flush()
    }

    private val agent: String by lazy {
        "Mozilla/5.0 (Linux; Android ${android.os.Build.VERSION.RELEASE}; ${android.os.Build.MODEL}) ${Shell.config.appName.filter { it.isLetterOrDigit() }}Android/2"
    }

    companion object {
        /** The language of the page shown last. */
        @Volatile
        var lang: String = ""

        private val WEEKDAY = Regex("@weekday:([1-7])")

        /** Puts the names of the days, 1 being Monday, where a server without them left a mark. */
        fun weekdays(text: String): String = if (!text.contains("@weekday:")) text else WEEKDAY.replace(text) {
            val at = if (lang.isEmpty()) Locale.getDefault() else Locale.forLanguageTag(lang)
            java.time.DayOfWeek.of(it.groupValues[1].toInt()).getDisplayName(java.time.format.TextStyle.FULL_STANDALONE, at).replaceFirstChar { c -> c.titlecase(at) }
        }

        const val PAGE = "application/vnd.app-page+json"
        const val APP_HEADER = "X-App-Session"
        private const val TAG = "ShellClient"
        private const val CONNECT_MS = 15000
        private const val READ_MS = 60000
        private val ROW = Regex("n\\d+")

        /** A number as people type it, with a comma or a dot before the decimals. */
        fun decimal(s: String): Double? {
            val t = s.trim()
            return (if (t.contains(',')) t.replace(".", "").replace(',', '.') else t).toDoubleOrNull()
        }

        fun enc(s: String): String = URLEncoder.encode(s, "UTF-8")

        fun fileName(context: Context, uri: Uri): String {
            context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0)?.let { return it }
            }
            return uri.lastPathSegment ?: "file"
        }
    }
}
