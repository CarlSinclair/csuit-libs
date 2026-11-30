package com.csuit.shell

import android.content.Context
import android.content.pm.PackageManager
import androidx.appcompat.app.AlertDialog
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import org.unifiedpush.android.connector.UnifiedPush
import kotlin.coroutines.resume

class PushPlugin : ShellPlugin {
    override val id = "push"

    override suspend fun handle(host: PluginHost, action: String, args: JSONObject): JSONObject = when (action) {
        "register" -> register(host)
        "state" -> PushState.snapshot(host.activity)
        "tested" -> {
            val ok = args.optBoolean("ok", false)
            host.activity.runOnUiThread {
                android.widget.Toast.makeText(
                    host.activity,
                    if (ok) R.string.shell_test_sent else R.string.shell_test_failed,
                    android.widget.Toast.LENGTH_LONG,
                ).show()
            }
            JSONObject()
        }
        "ack" -> {
            PushState.markSent(host.activity)
            JSONObject()
        }
        else -> throw PluginException("unknown_action")
    }

    private suspend fun register(host: PluginHost): JSONObject {
        val activity = host.activity
        activity.runOnUiThread { activity.ensureNotificationPermission() }
        if (FcmPush.available(activity)) {
            val keys = OwnPush.ensureKeys(activity)
            val token = FcmPush.token()
            val endpoint = "fcm:" + token
            PushState.onEndpoint(activity, endpoint, keys.getString("p256dh"), keys.getString("auth"))
            return JSONObject().put("endpoint", endpoint).put("p256dh", keys.getString("p256dh")).put("auth", keys.getString("auth"))
        }
        if (UnifiedPush.getSavedDistributor(activity) == null) {
            val base = OwnPush.baseUrl(activity) ?: throw PluginException("no_instance")
            val own = OwnPush.register(activity, base)
            PushState.onEndpoint(activity, own.getString("endpoint"), own.getString("p256dh"), own.getString("auth"))
            OwnPush.schedule(activity)
            activity.runOnUiThread {
                activity.startOwnPushLoop()
                if (NotificationsMode.enabled(activity)) NotificationsMode.start(activity)
                val first = activity.getSharedPreferences("shell_first_run", Context.MODE_PRIVATE)
                if (!first.getBoolean("battery_asked", false) && !NotificationsMode.batteryAllowed(activity)) {
                    first.edit().putBoolean("battery_asked", true).apply()
                    NotificationsMode.requestBatteryExemption(activity)
                }
            }
            return own
        }
        val waiting = PushState.begin()
        UnifiedPush.register(activity, PushState.INSTANCE)
        val endpoint = withTimeoutOrNull(20_000) { waiting.await() } ?: throw PluginException("timeout")
        if (!endpoint.has("p256dh")) throw PluginException("no_keys")
        PushState.markSent(activity)
        return endpoint
    }

    private suspend fun choose(activity: MainActivity, packages: List<String>): String? =
        suspendCancellableCoroutine { cont ->
            val labels = packages.map { label(activity, it) }.toTypedArray()
            activity.runOnUiThread {
                val dialog = AlertDialog.Builder(activity)
                    .setTitle(R.string.shell_choose_push_app)
                    .setItems(labels) { _, which -> if (cont.isActive) cont.resume(packages[which]) }
                    .setNegativeButton(R.string.shell_cancel) { _, _ -> if (cont.isActive) cont.resume(null) }
                    .setOnCancelListener { if (cont.isActive) cont.resume(null) }
                    .show()
                cont.invokeOnCancellation { dialog.dismiss() }
            }
        }

    private fun label(context: Context, pkg: String): String = try {
        val info = context.packageManager.getApplicationInfo(pkg, 0)
        context.packageManager.getApplicationLabel(info).toString()
    } catch (e: PackageManager.NameNotFoundException) {
        pkg
    }
}

object PushState {
    const val INSTANCE = "default"
    private const val PREFS = "shell_push"
    private var waiting: CompletableDeferred<JSONObject>? = null

    fun begin(): CompletableDeferred<JSONObject> {
        val d = CompletableDeferred<JSONObject>()
        waiting = d
        return d
    }

    private fun b64url(s: String): String = s.replace('+', '-').replace('/', '_').trimEnd('=')

    fun onEndpoint(context: Context, url: String, pubKey: String?, auth: String?) {
        val json = JSONObject().put("endpoint", url)
        if (pubKey != null && auth != null) {
            json.put("p256dh", b64url(pubKey)).put("auth", b64url(auth))
        }
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString("endpoint", json.toString())
            .putBoolean("pending", true)
            .apply()
        waiting?.complete(json)
        waiting = null
    }

    fun onFailed() {
        waiting?.completeExceptionally(PluginException("registration_failed"))
        waiting = null
    }

    fun onUnregistered(context: Context) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().clear().apply()
    }

    fun markSent(context: Context) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean("pending", false).apply()
    }

    fun snapshot(context: Context): JSONObject {
        val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val stored = prefs.getString("endpoint", null) ?: return JSONObject().put("registered", false).put("pending", false)
        val out = JSONObject(stored)
        return out.put("registered", true).put("pending", prefs.getBoolean("pending", false))
    }
}
