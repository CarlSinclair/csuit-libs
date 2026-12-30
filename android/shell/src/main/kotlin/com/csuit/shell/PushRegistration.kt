package com.csuit.shell

import android.content.Context
import android.util.Log
import android.widget.Toast
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import org.unifiedpush.android.connector.UnifiedPush

/** Something the phone could not do. [code] names it. */
class PhoneException(val code: String) : Exception(code)

/** Tells the product where this phone receives notifications. */
object PushRegistration {
    private const val TAG = "ShellPush"
    private const val PREFS = "shell_push_owner"
    private var running = false

    /** Registers the phone for the person signed in, once, and again when its address changes. */
    fun sync(host: PageHost, push: JSONObject?) {
        val prefix = push?.optString("prefix").orEmpty()
        if (prefix.isEmpty() || running) return
        val activity = host.activity
        val owner = host.client.origin + prefix + "#" + host.page.optString("person")
        val prefs = activity.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val state = PushState.snapshot(activity)
        if (state.optBoolean("registered") && !state.optBoolean("pending") && prefs.getString("owner", null) == owner) return
        running = true
        host.scope.launch {
            try {
                now(host, prefix)
            } catch (e: ApiException) {
                Log.e(TAG, "the server did not take this phone status=${e.status} code=${e.code}", e)
            } catch (e: ApiUnreachable) {
                Log.w(TAG, "the phone could not be registered now", e)
            } catch (e: PhoneException) {
                Log.e(TAG, "the phone has no address for notifications code=${e.code}", e)
            } catch (e: java.io.IOException) {
                Log.w(TAG, "the notification service could not be reached", e)
            } finally {
                running = false
            }
        }
    }

    /** Registers the phone at [prefix] for the person signed in, whatever was sent before. */
    suspend fun now(host: PageHost, prefix: String) {
        val activity = host.activity
        val state = PushState.snapshot(activity)
        val at = if (state.optBoolean("registered") && state.has("p256dh")) state else register(activity)
        val keys = JSONObject().put("p256dh", at.optString("p256dh")).put("auth", at.optString("auth"))
        host.client.json("POST", "$prefix/device", JSONObject().put("endpoint", at.optString("endpoint")).put("keys", keys))
        PushState.markSent(activity)
        activity.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString("owner", host.client.origin + prefix + "#" + host.page.optString("person")).apply()
    }

    fun test(host: PageHost, push: JSONObject) {
        host.scope.launch {
            val sent = try {
                val prefix = push.optString("prefix")
                val state = PushState.snapshot(host.activity)
                if (prefix.isNotEmpty() && (!state.optBoolean("registered") || state.optBoolean("pending"))) now(host, prefix)
                host.client.form(push.optString("test"), mapOf(push.optString("field").ifEmpty { "channel" } to "push")).optBoolean("ok")
            } catch (e: ApiException) {
                Log.w(TAG, "the test notification was refused status=${e.status}", e)
                false
            } catch (e: ApiUnreachable) {
                Log.w(TAG, "the test notification could not be sent", e)
                false
            } catch (e: PhoneException) {
                Log.e(TAG, "the phone has no address for a test notification code=${e.code}", e)
                false
            } catch (e: java.io.IOException) {
                Log.w(TAG, "the notification service could not be reached for a test", e)
                false
            }
            Toast.makeText(host.activity, if (sent) R.string.shell_test_sent else R.string.shell_test_failed, Toast.LENGTH_LONG).show()
        }
    }

    private suspend fun register(activity: MainActivity): JSONObject {
        activity.ensureNotificationPermission()
        if (FcmPush.available(activity)) {
            val keys = OwnPush.ensureKeys(activity)
            PushState.onEndpoint(activity, "fcm:" + FcmPush.token(), keys.getString("p256dh"), keys.getString("auth"))
            return PushState.snapshot(activity)
        }
        if (UnifiedPush.getSavedDistributor(activity) == null) {
            val base = OwnPush.baseUrl(activity) ?: throw PhoneException("no_instance")
            val own = OwnPush.register(activity, base)
            PushState.onEndpoint(activity, own.getString("endpoint"), own.getString("p256dh"), own.getString("auth"))
            OwnPush.schedule(activity)
            activity.restartOwnPushLoop()
            if (NotificationsMode.enabled(activity)) NotificationsMode.start(activity)
            val first = activity.getSharedPreferences("shell_first_run", Context.MODE_PRIVATE)
            if (!first.getBoolean("battery_asked", false) && !NotificationsMode.batteryAllowed(activity)) {
                first.edit().putBoolean("battery_asked", true).apply()
                NotificationsMode.requestBatteryExemption(activity)
            }
            return own
        }
        val waiting = PushState.begin()
        UnifiedPush.register(activity, PushState.INSTANCE)
        val endpoint = withTimeoutOrNull(20_000) { waiting.await() } ?: throw PhoneException("timeout")
        if (!endpoint.has("p256dh")) throw PhoneException("no_keys")
        return endpoint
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
        waiting?.completeExceptionally(PhoneException("registration_failed"))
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
