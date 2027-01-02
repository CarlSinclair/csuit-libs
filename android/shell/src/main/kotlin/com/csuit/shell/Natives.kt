package com.csuit.shell

import android.content.Context
import android.graphics.Canvas
import android.graphics.pdf.PdfDocument
import android.os.Bundle
import android.os.CancellationSignal
import android.os.ParcelFileDescriptor
import android.print.PageRange
import android.print.PrintAttributes
import android.print.PrintDocumentAdapter
import android.print.PrintDocumentInfo
import android.print.PrintManager
import android.util.Log
import android.view.View
import android.widget.EditText
import android.widget.LinearLayout
import androidx.appcompat.app.AlertDialog
import androidx.credentials.CreatePublicKeyCredentialRequest
import androidx.credentials.CreatePublicKeyCredentialResponse
import androidx.credentials.CredentialManager
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetPublicKeyCredentialOption
import androidx.credentials.PublicKeyCredential
import androidx.credentials.exceptions.CreateCredentialCancellationException
import androidx.credentials.exceptions.CreateCredentialException
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import java.io.FileOutputStream
import java.io.IOException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONObject

/** What the buttons of the shared pages do on the phone. */
internal object Natives {
    private const val TAG = "ShellNatives"
    private const val POLL_MS = 2000L

    val ALL: Map<String, (PageHost, Surface, JSONObject?, Map<String, String>) -> Unit> = mapOf(
        "passkey" to { host, from, _, fill -> passkey(host, from, fill) },
        "passkey-add" to { host, _, _, fill -> passkeyAdd(host, fill) },
        "telegram" to { host, from, _, fill -> approve(host, from, fill) },
        "send-code" to { host, from, _, fill -> sendCode(host, from, fill) },
        "demo" to { host, from, form, fill -> demo(host, from, form, fill) },
        "print" to { host, _, _, _ -> print(host) },
    )

    /** Signs in with the first demonstration account's data. */
    private fun demo(host: PageHost, from: Surface, form: JSONObject?, fill: Map<String, String>) {
        val target = from.formOf("password") ?: form
        if (target == null) {
            Log.e(TAG, "the page has no sign-in form for the demonstration")
            host.notice("error", host.activity.getString(R.string.shell_action_failed))
            return
        }
        from.set("email", fill["email"].orEmpty())
        from.set("password", fill["password"].orEmpty())
        host.submit(from, target, JSONObject().put("do", "submit").put("name", "action").put("value", "password"))
    }

    private fun stay(from: Surface): Map<String, String> = from.value("stay")?.takeIf { it.isNotEmpty() }?.let { mapOf("X-Stay" to it) }.orEmpty()

    private suspend fun post(host: PageHost, path: String, body: String, head: Map<String, String>): JSONObject {
        val r = host.client.call("POST", path, "application/json", { it.write(body.toByteArray()) }, head, "application/json")
        val j = r.json() ?: JSONObject()
        if (!r.ok) throw ApiException(r.status, j.optString("error"), r.problem())
        return j
    }

    private fun publicKey(j: JSONObject): String = j.optJSONObject("options")?.optJSONObject("publicKey")?.toString() ?: throw ApiException(200, "no_options", "")

    /** Asks for a passkey of this phone and sends it, and returns the server's answer. */
    private suspend fun givePasskey(host: PageHost, begin: String, finish: String, head: Map<String, String>): JSONObject {
        val started = post(host, begin, "{}", head)
        val got = CredentialManager.create(host.activity).getCredential(host.activity, GetCredentialRequest(listOf(GetPublicKeyCredentialOption(publicKey(started)))))
        val key = got.credential as? PublicKeyCredential ?: throw ApiException(200, "not_a_passkey", "")
        val glue = if (finish.contains('?')) "&" else "?"
        return post(host, "$finish${glue}t=${PageClient.enc(started.optString("token"))}", key.authenticationResponseJson, head)
    }

    /** Signs in, or proves a second step, with a passkey of this phone. */
    private fun passkey(host: PageHost, from: Surface, fill: Map<String, String>) {
        host.work {
            try {
                val head = stay(from)
                val done = givePasskey(host, fill["begin"] ?: "/auth/passkey/begin", fill["finish"] ?: "/auth/passkey/finish", head)
                val said = fill["done"].orEmpty()
                if (said.isNotEmpty() && done.optString("redirect").isEmpty()) {
                    host.notice("success", said)
                    return@work
                }
                host.go(done.optString("redirect").ifEmpty { "/" })
            } catch (e: GetCredentialCancellationException) {
                Log.i(TAG, "the passkey was not chosen")
                host.notice("info", fill["cancelled"].orEmpty())
            } catch (e: GetCredentialException) {
                Log.w(TAG, "the passkey could not be read type=${e.type}", e)
                host.notice("error", fill["error"].orEmpty())
            }
        }
    }

    private fun passkeyAdd(host: PageHost, fill: Map<String, String>) {
        ask(host, fill["name"].orEmpty(), fill["default-name"].orEmpty()) { name ->
            host.work {
                try {
                    val started = post(host, fill["begin"].orEmpty(), "{}", emptyMap())
                    val made = CredentialManager.create(host.activity).createCredential(host.activity, CreatePublicKeyCredentialRequest(publicKey(started)))
                    val key = made as? CreatePublicKeyCredentialResponse ?: throw ApiException(200, "not_a_passkey", "")
                    post(host, "${fill["finish"].orEmpty()}?name=${PageClient.enc(name.trim().take(60))}", key.registrationResponseJson, emptyMap())
                    host.reload()
                } catch (e: CreateCredentialCancellationException) {
                    Log.i(TAG, "no passkey was made")
                    host.notice("info", fill["cancelled"].orEmpty())
                } catch (e: CreateCredentialException) {
                    Log.w(TAG, "the passkey could not be made type=${e.type}", e)
                    host.notice("error", fill["error"].orEmpty())
                }
            }
        }
    }

    fun ask(host: PageHost, title: String, value: String, done: (String) -> Unit) {
        val look = host.look
        val e = EditText(host.activity)
        e.setText(value)
        val col = look.column(20)
        col.addView(e)
        AlertDialog.Builder(host.activity).setTitle(title).setView(col).setNegativeButton(R.string.shell_cancel, null)
            .setPositiveButton(android.R.string.ok) { _, _ -> done(e.text.toString()) }.show()
    }

    /** Starts a sign-in or a second step the person approves elsewhere, and waits for it. */
    private fun approve(host: PageHost, from: Surface, fill: Map<String, String>) {
        val words = { key: String -> fill[key].orEmpty() }
        val text = host.look.label(words("waiting"), 16f)
        val col = host.look.column(20)
        col.addView(text)
        var job: Job? = null
        val d = AlertDialog.Builder(host.activity).setView(col).setNegativeButton(R.string.shell_cancel, null).setOnDismissListener { job?.cancel() }.show()
        fun ended(key: String) {
            text.text = words(key).ifEmpty { words("error") }
        }
        job = host.scope.launch {
            try {
                val start = fill["start"] ?: "/auth/telegram/start"
                val s = if (fill["method"]?.uppercase() == "POST") post(host, start, "{}", emptyMap()) else host.client.get(start)
                val token = s.optString("token")
                if (token.isEmpty()) throw ApiException(200, "no_token", "")
                val app = s.optString("app").ifEmpty { s.optString("web") }
                if (app.isNotEmpty()) host.outside(app)
                val poll = fill["poll"] ?: "/auth/telegram/poll"
                val at = poll + (if (poll.contains('?')) "&" else "?") + "t=" + PageClient.enc(token)
                val head = mapOf("X-Login-Secret" to s.optString("secret")) + stay(from)
                val until = System.currentTimeMillis() + 5 * 60_000
                while (System.currentTimeMillis() < until) {
                    delay(POLL_MS)
                    val r = try {
                        host.client.call("GET", at, null, null, head, "application/json")
                    } catch (e: ApiUnreachable) {
                        continue
                    }
                    val p = r.json() ?: JSONObject()
                    if (!r.ok) {
                        Log.w(TAG, "the approval could not be checked status=${r.status}")
                        ended(if (r.status == 401 || r.status == 410) "expired" else "error")
                        return@launch
                    }
                    when (p.optString("status")) {
                        "approved" -> {
                            job = null
                            d.dismiss()
                            host.go(p.optString("next").ifEmpty { "/" })
                            return@launch
                        }
                        "more" -> {
                            job = null
                            d.dismiss()
                            host.reload()
                            return@launch
                        }
                        "awaiting" -> if (words("awaiting").isNotEmpty()) text.text = words("awaiting")
                        "rejected", "denied", "expired" -> {
                            ended(p.optString("status"))
                            return@launch
                        }
                    }
                }
                ended("expired")
            } catch (e: ApiException) {
                Log.w(TAG, "the approval could not be started status=${e.status} code=${e.code}", e)
                ended("error")
            } catch (e: ApiUnreachable) {
                ended("error")
            }
        }
    }

    private fun sendCode(host: PageHost, from: Surface, fill: Map<String, String>) {
        host.work {
            val value = fill["field"]?.let { from.value(it) }
            val send = fill["send"].orEmpty()
            val at = if (value == null) send else send + (if (send.contains('?')) "&" else "?") + PageClient.enc(fill["query-name"] ?: "value") + "=" + PageClient.enc(value)
            val r = host.client.call("GET", at, null, null, emptyMap(), "application/json")
            if (!r.ok) Log.w(TAG, "a code could not be sent status=${r.status}")
            host.notice(if (r.ok) "success" else "error", fill[if (r.ok) "text-sent" else if (r.status == 429) "text-wait" else "text-failed"].orEmpty())
        }
    }

    /**
     * Asks for the second steps a change needs before it is sent. [done] runs
     * once they are given, or at once when the account has none to give here.
     * [code] is null when the form has no field for the authenticator's code,
     * which is then asked for here.
     */
    fun prove(host: PageHost, base: String, code: String?, done: () -> Unit) {
        host.work {
            val r = host.client.call("GET", "$base/config", null, null, emptyMap(), "application/json")
            val cfg = r.json()
            if (!r.ok || cfg == null) {
                Log.w(TAG, "the account's second steps could not be read status=${r.status}")
                done()
                return@work
            }
            val steps = listOf("totp", "telegram", "passkey", "email").filter { cfg.optBoolean(it) && (it != "totp" || code == null) }
            if (steps.isEmpty() || !cfg.optBoolean("all") && !code.isNullOrEmpty()) done() else Proof(host, base, cfg, steps, done).open()
        }
    }

    private class Proof(val host: PageHost, val base: String, val cfg: JSONObject, val steps: List<String>, val done: () -> Unit) {
        private val words = cfg.strings("t")
        private val text = host.look.label("", 16f)
        private val choices = host.look.column()
        private val left = steps.toMutableList()
        private var job: Job? = null
        private lateinit var dialog: AlertDialog

        fun open() {
            val col = host.look.column(20)
            col.addView(text)
            col.addView(choices)
            dialog = AlertDialog.Builder(host.activity).setTitle(words["title"]).setView(col).setNegativeButton(words["cancel"] ?: host.activity.getString(R.string.shell_cancel), null)
                .setOnDismissListener { job?.cancel() }.show()
            if (cfg.optBoolean("all") || steps.size == 1) {
                step(steps[0])
                return
            }
            for (s in steps) {
                choices.addView(host.look.button(words[if (s == "totp") "code_label" else "${s}_send"].orEmpty()) { step(s) }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT).apply { topMargin = host.look.dp(8) })
            }
        }

        private fun say(key: String) {
            text.text = words[key].orEmpty()
        }

        private fun step(name: String) {
            job?.cancel()
            choices.visibility = View.GONE
            if (name == "totp") {
                askCode()
                return
            }
            if (name == "passkey") {
                askPasskey()
                return
            }
            say(if (name == "email") "email_wait" else "waiting")
            job = host.scope.launch {
                try {
                    val s = host.client.get(base + if (name == "email") "/email/send" else "/start")
                    say(if (name == "email") "email_sent" else "waiting")
                    val at = "$base/poll?t=" + PageClient.enc(s.optString("token"))
                    val head = mapOf("X-Login-Secret" to s.optString("secret"))
                    val until = System.currentTimeMillis() + 5 * 60_000
                    while (System.currentTimeMillis() < until) {
                        delay(POLL_MS)
                        val r = try {
                            host.client.call("GET", at, null, null, head, "application/json")
                        } catch (e: ApiUnreachable) {
                            continue
                        }
                        if (!r.ok) {
                            Log.w(TAG, "the approval could not be checked status=${r.status}")
                            say("failed")
                            return@launch
                        }
                        when (val status = r.json()?.optString("status")) {
                            "approved" -> {
                                given(name)
                                return@launch
                            }
                            "denied", "expired" -> {
                                say(status)
                                return@launch
                            }
                        }
                    }
                    say("expired")
                } catch (e: ApiException) {
                    Log.w(TAG, "the approval could not be started step=$name status=${e.status}", e)
                    say(if (e.status == 429) "email_wait" else if (name == "email") "email_failed" else "failed")
                } catch (e: ApiUnreachable) {
                    say(if (name == "email") "email_failed" else "failed")
                }
            }
        }

        private fun askCode() {
            say("code_hint")
            val field = EditText(host.activity)
            field.hint = words["code_label"]
            field.isSingleLine = true
            val wide = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
            choices.removeAllViews()
            choices.addView(field, wide)
            choices.addView(host.look.button(words["code_send"].orEmpty()) { sendCode(field.text.toString().trim()) }, wide)
            choices.visibility = View.VISIBLE
            field.requestFocus()
        }

        private fun sendCode(code: String) {
            if (code.isEmpty() || job?.isActive == true) return
            job = host.scope.launch {
                try {
                    val r = host.client.call("POST", "$base/code", "application/x-www-form-urlencoded", { it.write("code=${PageClient.enc(code)}".toByteArray()) }, emptyMap(), "application/json")
                    if (r.ok) {
                        choices.visibility = View.GONE
                        given("totp")
                        return@launch
                    }
                    Log.w(TAG, "the code was refused status=${r.status}")
                    say(if (r.status == 429) "code_wait" else if (r.status == 400) "code_invalid" else "failed")
                } catch (e: ApiUnreachable) {
                    Log.w(TAG, "the code could not be sent", e)
                    say("failed")
                }
            }
        }

        private fun askPasskey() {
            say("passkey_wait")
            job = host.scope.launch {
                try {
                    givePasskey(host, "$base/passkey/begin", "$base/passkey/finish", emptyMap())
                    given("passkey")
                } catch (e: GetCredentialCancellationException) {
                    Log.i(TAG, "the passkey was not chosen")
                    passkeyAgain("passkey_cancelled")
                } catch (e: GetCredentialException) {
                    Log.w(TAG, "the passkey could not be read type=${e.type}", e)
                    passkeyAgain("passkey_failed")
                } catch (e: ApiException) {
                    Log.w(TAG, "the passkey was refused status=${e.status}", e)
                    passkeyAgain("passkey_failed")
                } catch (e: ApiUnreachable) {
                    Log.w(TAG, "the passkey could not be sent", e)
                    passkeyAgain("passkey_failed")
                }
            }
        }

        private fun passkeyAgain(key: String) {
            say(key)
            choices.removeAllViews()
            choices.addView(host.look.button(words["passkey_send"].orEmpty()) { step("passkey") }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
            choices.visibility = View.VISIBLE
        }

        private fun given(name: String) {
            left.remove(name)
            if (cfg.optBoolean("all") && left.isNotEmpty()) {
                step(left[0])
                return
            }
            job = null
            dialog.dismiss()
            done()
        }
    }

    private fun print(host: PageHost) {
        val view = host.printed()
        val manager = host.activity.getSystemService(Context.PRINT_SERVICE) as? PrintManager
        if (view == null || manager == null || view.width == 0) {
            Log.e(TAG, "there is nothing to print")
            host.notice("error", host.activity.getString(R.string.shell_action_failed))
            return
        }
        val name = host.page.optString("title").ifEmpty { Shell.config.appName }
        manager.print(name, Sheets(view, name), null)
    }

    /** Prints a view, scaled to the width of the paper and cut into pages. */
    private class Sheets(private val view: View, private val name: String) : PrintDocumentAdapter() {
        private var paper = PrintAttributes.MediaSize.ISO_A4

        private val wide get() = paper.widthMils * 72 / 1000
        private val tall get() = paper.heightMils * 72 / 1000
        private val scale get() = (wide - 2 * EDGE).toFloat() / view.width
        private val pages get() = maxOf(1, Math.ceil((view.height * scale / (tall - 2 * EDGE)).toDouble()).toInt())

        override fun onLayout(old: PrintAttributes?, now: PrintAttributes, cancel: CancellationSignal?, callback: LayoutResultCallback, extras: Bundle?) {
            if (cancel?.isCanceled == true) {
                callback.onLayoutCancelled()
                return
            }
            now.mediaSize?.let { paper = it }
            callback.onLayoutFinished(PrintDocumentInfo.Builder("$name.pdf").setContentType(PrintDocumentInfo.CONTENT_TYPE_DOCUMENT).setPageCount(pages).build(), old != now)
        }

        override fun onWrite(ranges: Array<out PageRange>, out: ParcelFileDescriptor, cancel: CancellationSignal?, callback: WriteResultCallback) {
            val doc = PdfDocument()
            try {
                for (i in 0 until pages) {
                    val p = doc.startPage(PdfDocument.PageInfo.Builder(wide, tall, i + 1).create())
                    val c: Canvas = p.canvas
                    c.translate(EDGE.toFloat(), EDGE.toFloat())
                    c.clipRect(0, 0, wide - 2 * EDGE, tall - 2 * EDGE)
                    c.scale(scale, scale)
                    c.translate(0f, -i * (tall - 2 * EDGE) / scale)
                    view.draw(c)
                    doc.finishPage(p)
                }
                FileOutputStream(out.fileDescriptor).use { doc.writeTo(it) }
                callback.onWriteFinished(arrayOf(PageRange.ALL_PAGES))
            } catch (e: IOException) {
                Log.e(TAG, "the pages could not be written for printing", e)
                callback.onWriteFailed(null)
            } finally {
                doc.close()
            }
        }

        companion object {
            private const val EDGE = 24
        }
    }
}
