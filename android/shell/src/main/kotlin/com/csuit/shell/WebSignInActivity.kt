package com.csuit.shell

import android.annotation.SuppressLint
import android.graphics.Color
import android.os.Bundle
import android.util.Log
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.appcompat.app.AppCompatActivity
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Shows a service's own sign-in until the person is through it. */
class WebSignInActivity : AppCompatActivity() {
    private var webView: WebView? = null
    private var finished = false

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setTitle(R.string.shell_signin_title)
        val account = account
        if (account == null) {
            // The app was restarted under this screen, so nobody waits for the answer.
            Log.w("Shell", "sign-in screen without an account, closing it")
            finish()
            return
        }
        val view = WebView(this)
        view.setBackgroundColor(Color.WHITE)
        view.layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        view.settings.javaScriptEnabled = true
        view.settings.domStorageEnabled = true
        view.settings.userAgentString = account.userAgent(view.settings.userAgentString)
        CookieManager.getInstance().setAcceptCookie(true)
        CookieManager.getInstance().setAcceptThirdPartyCookies(view, true)
        view.webViewClient = object : WebViewClient() {
            // A site that offers its own app would leave this screen on an error page.
            override fun shouldOverrideUrlLoading(v: WebView, request: WebResourceRequest) = !isWeb(request.url)
        }
        setContentView(view)
        webView = view
        view.loadUrl(account.signInUrl)
        // Some sites change pages without loading one, so the page is asked again and again.
        lifecycleScope.launch {
            while (!finished) {
                delay(1500)
                if (account.arrived(view)) {
                    CookieManager.getInstance().flush()
                    finish(true)
                }
            }
        }
    }

    private fun finish(success: Boolean) {
        if (finished) return
        answer(success)
        finish()
    }

    private fun answer(success: Boolean) {
        finished = true
        pending?.complete(success)
        pending = null
        account = null
    }

    override fun onDestroy() {
        if (!finished) answer(false)
        webView?.destroy()
        webView = null
        super.onDestroy()
    }

    companion object {
        var pending: CompletableDeferred<Boolean>? = null
        var account: WebAccount? = null
    }
}
