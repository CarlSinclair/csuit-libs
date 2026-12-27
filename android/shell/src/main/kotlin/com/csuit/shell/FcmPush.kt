package com.csuit.shell

import android.app.Application
import android.content.Context
import android.util.Base64
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

object FcmPush {
    private var ready = false

    fun init(application: Application, config: FcmConfig?) {
        if (config == null) return
        try {
            if (FirebaseApp.getApps(application).isEmpty()) {
                FirebaseApp.initializeApp(
                    application,
                    FirebaseOptions.Builder()
                        .setApplicationId(config.applicationId)
                        .setApiKey(config.apiKey)
                        .setProjectId(config.projectId)
                        .setGcmSenderId(config.senderId)
                        .build(),
                )
            }
            ready = true
        } catch (e: Exception) {
            android.util.Log.e("Shell", "Firebase could not be initialised, push falls back to the gateway", e)
        }
    }

    fun available(context: Context): Boolean =
        ready && GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(context) == ConnectionResult.SUCCESS

    suspend fun token(): String = suspendCancellableCoroutine { cont ->
        FirebaseMessaging.getInstance().token.addOnCompleteListener { task ->
            val value = if (task.isSuccessful) task.result else null
            if (!value.isNullOrEmpty()) {
                cont.resume(value)
            } else {
                android.util.Log.e("Shell", "FCM token request failed", task.exception)
                cont.resumeWithException(PhoneException("fcm_token_failed"))
            }
        }
    }
}

class ShellFcmService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        val keys = try {
            OwnPush.ensureKeys(this)
        } catch (e: Exception) {
            android.util.Log.e("Shell", "FCM token refreshed but the device keys are unavailable", e)
            return
        }
        PushState.onEndpoint(this, "fcm:$token", keys.getString("p256dh"), keys.getString("auth"))
    }

    override fun onMessageReceived(message: RemoteMessage) {
        val encoded = message.data["m"]
        if (encoded.isNullOrEmpty()) {
            android.util.Log.w("Shell", "FCM message without a payload ignored")
            return
        }
        try {
            val plain = OwnPush.readMessage(this, Base64.decode(encoded, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP))
            Notifier.show(this, plain)
        } catch (e: Exception) {
            android.util.Log.e("Shell", "FCM message could not be read", e)
        }
    }
}
