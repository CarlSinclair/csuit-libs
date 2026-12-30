package com.csuit.shell

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import org.json.JSONTokener

/**
 * A service the person signs in to on its own site, inside the app. The sign-in stays on
 * the phone: only what [collect] found in the watch history is handed on.
 */
abstract class WebAccount(val key: String) {
    private val prefsName = "shell_$key"

    /** Where its cookies live. */
    protected abstract val home: String

    /** The page the watch history is read from. */
    protected abstract val history: String
    abstract val signInUrl: String

    /** The part of a host name all its pages share. */
    protected abstract fun owns(host: String): Boolean

    /** Says whether the page now open belongs to a person who is signed in. */
    abstract suspend fun arrived(view: WebView): Boolean

    open fun userAgent(default: String): String = default.replace("; wv", "").replace(Regex("Version/\\d+\\.\\d+ "), "")

    protected fun prefs(context: Context) = context.applicationContext.getSharedPreferences(prefsName, Context.MODE_PRIVATE)

    protected fun cookies(): String = CookieManager.getInstance().getCookie(home).orEmpty()

    open fun connected(context: Context): Boolean = prefs(context).getBoolean("connected", false) && cookies().isNotEmpty()

    fun setConnected(context: Context, value: Boolean) {
        prefs(context).edit().putBoolean("connected", value).apply()
    }

    /** Opens the service's own sign-in. False when the person left it. */
    suspend fun signIn(activity: MainActivity): Boolean {
        val done = CompletableDeferred<Boolean>()
        WebSignInActivity.pending = done
        WebSignInActivity.account = this
        activity.startActivity(Intent(activity, WebSignInActivity::class.java))
        if (!done.await()) return false
        setConnected(activity, true)
        return true
    }

    /** Forgets the sign-in on this phone. */
    open fun signOut(context: Context) {
        val jar = CookieManager.getInstance()
        val host = android.net.Uri.parse(home).host.orEmpty().removePrefix("www.")
        for (c in cookies().split(';')) {
            val name = c.substringBefore('=').trim()
            if (name.isEmpty()) continue
            jar.setCookie(home, "$name=; Max-Age=0; Path=/; Secure")
            jar.setCookie(home, "$name=; Max-Age=0; Path=/; Secure; Domain=.$host")
        }
        jar.flush()
        setConnected(context, false)
    }

    protected fun sent(context: Context): List<String> =
        prefs(context).getString("sent", "")!!.split('\n').filter { it.isNotEmpty() }

    fun markSent(context: Context, ids: List<String>) {
        val merged = (sent(context) + ids).distinct().takeLast(MAX_SENT)
        prefs(context).edit().putString("sent", merged.joinToString("\n")).apply()
    }

    /** Opens the history unseen and gives the page to [read] once it has loaded. All of it may take [limit]. */
    @SuppressLint("SetJavaScriptEnabled")
    protected suspend fun <T> onHistory(context: Context, limit: Long = WAIT_MS, read: suspend (WebView) -> T): T = withContext(Dispatchers.Main) {
        val loaded = CompletableDeferred<Unit>()
        val view = WebView(context.applicationContext)
        view.settings.javaScriptEnabled = true
        view.settings.domStorageEnabled = true
        view.settings.userAgentString = userAgent(view.settings.userAgentString)
        view.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(v: WebView, request: WebResourceRequest) = !isWeb(request.url)

            override fun onPageFinished(v: WebView, url: String?) {
                if (owns(android.net.Uri.parse(url ?: "").host.orEmpty())) loaded.complete(Unit)
                else loaded.completeExceptionally(PhoneException("not_signed_in"))
            }
        }
        view.loadUrl(history)
        try {
            withTimeoutOrNull(limit) {
                withTimeoutOrNull(WAIT_MS) { loaded.await() } ?: throw PhoneException("timeout")
                read(view)
            } ?: throw PhoneException("timeout")
        } catch (e: PhoneException) {
            if (e.code == "not_signed_in") setConnected(context, false)
            throw e
        } finally {
            view.destroy()
        }
    }

    protected companion object {
        const val MAX_SENT = 1000
        const val WAIT_MS = 90_000L
    }
}

internal fun isWeb(url: android.net.Uri): Boolean = url.scheme == "https" || url.scheme == "http"

/** The value a script gives back at once. */
internal suspend fun WebView.value(script: String): Any? {
    val done = CompletableDeferred<String?>()
    evaluateJavascript(script) { done.complete(it) }
    val raw = done.await() ?: return null
    return JSONTokener(raw).nextValue().takeIf { it != JSONObject.NULL }
}

/**
 * The object the body of an async function returns. A page cannot call back into the app,
 * so the answer is left in the page and looked for until it is there.
 */
internal suspend fun WebView.answer(body: String): JSONObject {
    val slot = "__shell${System.nanoTime()}"
    evaluateJavascript(
        "(function(){(async function(){$body})().then(function(v){window.$slot=JSON.stringify(v)},function(e){window.$slot=JSON.stringify({error:String(e&&e.message||e)})})})()",
        null,
    )
    while (true) {
        val text = value("window.$slot||null") as? String
        if (text != null) return JSONObject(text)
        delay(300)
    }
}
