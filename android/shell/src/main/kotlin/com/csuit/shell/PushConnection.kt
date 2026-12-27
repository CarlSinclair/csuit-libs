package com.csuit.shell

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Keeps one waiting request open to the push gateway. The gateway answers when
 * a message exists, so an idle phone sends about one request per wait period.
 * After a failure it waits longer each time, and without a network it sleeps
 * until Android reports one instead of retrying.
 */
object PushConnection {
    private const val FIRST_RETRY_MS = 15_000L
    private const val MAX_RETRY_MS = 5 * 60_000L
    private const val BETWEEN_MS = 500L

    /** Returns when the gateway no longer knows this device. */
    suspend fun run(context: Context, waitSeconds: Int) {
        var retry = FIRST_RETRY_MS
        while (currentCoroutineContext().isActive) {
            val started = System.currentTimeMillis()
            when (OwnPush.pull(context, waitSeconds)) {
                OwnPush.GONE -> return
                OwnPush.BUSY -> delay(FIRST_RETRY_MS)
                OwnPush.FAILED -> {
                    awaitRetry(context, retry)
                    retry = minOf(retry * 2, MAX_RETRY_MS)
                }
                0 -> {
                    retry = FIRST_RETRY_MS
                    delay(if (System.currentTimeMillis() - started < 5000) FIRST_RETRY_MS else BETWEEN_MS)
                }
                else -> retry = FIRST_RETRY_MS
            }
        }
    }

    private suspend fun awaitRetry(context: Context, waitMs: Long) {
        val manager = context.getSystemService(ConnectivityManager::class.java)
        if (manager == null || manager.activeNetwork != null) {
            delay(waitMs)
            return
        }
        val back = CompletableDeferred<Unit>()
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                back.complete(Unit)
            }
        }
        try {
            manager.registerDefaultNetworkCallback(callback)
        } catch (e: RuntimeException) {
            android.util.Log.w("Shell", "could not watch for a network, retrying on a timer", e)
            delay(waitMs)
            return
        }
        try {
            withTimeoutOrNull(MAX_RETRY_MS) { back.await() }
        } finally {
            manager.unregisterNetworkCallback(callback)
        }
    }
}
