package com.csuit.shell

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.util.Log
import android.webkit.CookieManager
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** The one window of the app. What it shows is the [PageHost]'s. */
class MainActivity : AppCompatActivity() {
    private var host: PageHost? = null
    private var pushLoop: Job? = null
    private var stopped = false
    private var picked: ((List<Uri>) -> Unit)? = null
    private var result: ((Int, Intent?) -> Unit)? = null
    private var allowed: ((Boolean) -> Unit)? = null

    val visible: Boolean get() = !stopped

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            runOnUiThread { host?.online() }
        }
    }

    private val one = registerForActivityResult(ActivityResultContracts.OpenDocument()) { got -> chosen(listOfNotNull(got)) }
    private val many = registerForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { got -> chosen(got) }
    private val other = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { got ->
        val done = result
        result = null
        done?.invoke(got.resultCode, got.data)
    }
    private val permission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { ok ->
        val done = allowed
        allowed = null
        done?.invoke(ok)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        installSplashScreen()
        super.onCreate(savedInstanceState)
        val subdomain = InstanceStore(this).subdomain()
        if (subdomain == null) {
            startActivity(Intent(this, InstanceActivity::class.java))
            finish()
            return
        }
        val made = PageHost(this, PageClient(this, Shell.config.baseUrl(subdomain)))
        host = made
        setContentView(made.root)
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (!made.back()) finish()
            }
        })
        made.start(link(intent), savedInstanceState)
        askNotificationsOnce()
        if (OwnPush.registered(this)) {
            OwnPush.schedule(this)
            restartOwnPushLoop()
            if (NotificationsMode.enabled(this)) NotificationsMode.start(this)
        }
    }

    private fun askNotificationsOnce() {
        val prefs = getSharedPreferences("shell_first_run", MODE_PRIVATE)
        if (prefs.getBoolean("notifications_asked", false)) return
        prefs.edit().putBoolean("notifications_asked", true).apply()
        ensureNotificationPermission()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        host?.save(outState)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val to = link(intent)
        if (to != "/" || intent.hasExtra(EXTRA_LINK) || intent.data != null) host?.go(to)
    }

    override fun onStart() {
        super.onStart()
        try {
            getSystemService(ConnectivityManager::class.java)?.registerDefaultNetworkCallback(networkCallback)
        } catch (e: RuntimeException) {
            Log.w(TAG, "could not watch connectivity", e)
        }
        if (stopped) {
            stopped = false
            host?.resume()
        }
    }

    override fun onStop() {
        stopped = true
        try {
            getSystemService(ConnectivityManager::class.java)?.unregisterNetworkCallback(networkCallback)
        } catch (e: IllegalArgumentException) {
            Log.w(TAG, "network callback was not registered", e)
        }
        super.onStop()
    }

    override fun onDestroy() {
        host?.close()
        host = null
        super.onDestroy()
    }

    private fun link(intent: Intent?): String {
        val to = intent?.getStringExtra(EXTRA_LINK) ?: webLink(intent?.data) ?: return "/"
        return if (to.startsWith("/") && !to.startsWith("//") && !to.contains("\\")) to else "/"
    }

    /** The path of a link to one of the product's own hosts, opened from outside the app. */
    private fun webLink(uri: Uri?): String? {
        if (uri == null) return null
        val own = host?.client?.origin?.removePrefix("https://")
        if (uri.scheme != "https" || uri.host == null || uri.host != own && uri.host !in Shell.config.linkHosts) {
            Log.w(TAG, "a link to another host was not opened, host=${uri.host}")
            return null
        }
        return uri.encodedPath.orEmpty().ifEmpty { "/" } + uri.encodedQuery?.let { "?$it" }.orEmpty()
    }

    /** Lets the person choose files. [accept] is a list as in a web form: types and endings. */
    fun pickFiles(accept: String, multi: Boolean, done: (List<Uri>) -> Unit) {
        picked = done
        val types = accept.split(',').map { it.trim() }.filter { it.isNotEmpty() }.map { a ->
            if (a.startsWith(".")) android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(a.drop(1).lowercase()) ?: "*/*" else a
        }.distinct().ifEmpty { listOf("*/*") }
        try {
            if (multi) many.launch(types.toTypedArray()) else one.launch(types.toTypedArray())
        } catch (e: ActivityNotFoundException) {
            Log.e(TAG, "no file picker available", e)
            picked = null
            host?.notice("error", getString(R.string.shell_no_app))
        }
    }

    private fun chosen(got: List<Uri>) {
        val done = picked
        picked = null
        done?.invoke(got)
    }

    /** Opens another screen of the app and hands over its answer. */
    fun ask(intent: Intent, done: (Int, Intent?) -> Unit) {
        result = done
        other.launch(intent)
    }

    fun askPermission(name: String, done: (Boolean) -> Unit) {
        if (ContextCompat.checkSelfPermission(this, name) == PackageManager.PERMISSION_GRANTED) {
            done(true)
            return
        }
        allowed = done
        permission.launch(name)
    }

    /**
     * Receives messages while the app is open and the background service is off.
     * Call it again whenever the notifications switch changes: with the service
     * on there is nothing to do here, so nothing wakes up to check.
     */
    fun restartOwnPushLoop() {
        pushLoop?.cancel()
        if (NotificationsMode.enabled(this)) return
        pushLoop = lifecycleScope.launch {
            repeatOnLifecycle(Lifecycle.State.STARTED) {
                PushConnection.run(this@MainActivity, 25)
            }
        }
    }

    fun changeInstance() {
        if (!Shell.config.chooses) return
        OwnPush.clear(this)
        InstanceStore(this).clear()
        Pictures(this).clear()
        CookieManager.getInstance().removeAllCookies(null)
        startActivity(Intent(this, InstanceActivity::class.java))
        finish()
    }

    fun ensureNotificationPermission() {
        if (Build.VERSION.SDK_INT >= 33) askPermission(Manifest.permission.POST_NOTIFICATIONS) { ok -> if (!ok) Log.i(TAG, "notifications are not allowed") }
    }

    companion object {
        const val EXTRA_LINK = "link"
        private const val TAG = "ShellActivity"
    }
}
