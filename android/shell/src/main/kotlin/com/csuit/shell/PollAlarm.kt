package com.csuit.shell

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.SystemClock
import kotlinx.coroutines.runBlocking

object PollAlarm {
    private const val INTERVAL_MS = 5 * 60 * 1000L

    private fun pending(context: Context): PendingIntent =
        PendingIntent.getBroadcast(
            context,
            0,
            Intent(context, PollAlarmReceiver::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

    fun schedule(context: Context) {
        val manager = context.getSystemService(AlarmManager::class.java)
        if (manager == null) {
            android.util.Log.w("Shell", "no alarm service, background push polling relies on the periodic job only")
            return
        }
        val at = SystemClock.elapsedRealtime() + INTERVAL_MS
        try {
            if (Build.VERSION.SDK_INT >= 31 && !manager.canScheduleExactAlarms()) {
                android.util.Log.w("Shell", "exact alarms not allowed, using an inexact idle alarm")
                manager.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pending(context))
            } else {
                manager.setExactAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, at, pending(context))
            }
        } catch (e: SecurityException) {
            android.util.Log.w("Shell", "alarm scheduling was refused", e)
        }
    }

    fun cancel(context: Context) {
        context.getSystemService(AlarmManager::class.java)?.cancel(pending(context))
    }
}

class PollAlarmReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (!OwnPush.registered(context)) return
        PollAlarm.schedule(context)
        if (NotificationsMode.enabled(context)) NotificationsMode.start(context)
        val result = goAsync()
        Thread {
            try {
                runBlocking { OwnPush.pull(context.applicationContext, 0) }
            } catch (e: Exception) {
                android.util.Log.w("Shell", "alarm push poll failed", e)
            } finally {
                result.finish()
            }
        }.start()
    }
}

class PollBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        if (!OwnPush.registered(context)) return
        PollAlarm.schedule(context)
        OwnPush.schedule(context)
        if (NotificationsMode.enabled(context)) NotificationsMode.start(context)
    }
}
