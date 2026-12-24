package app.keptbox.keptbox

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder

/**
 * Keeps the app alive while files go up or down with the app in the background: a big move into the
 * vault takes many minutes, and phones such as Xiaomi's ended the app half way. Its notification is
 * the transfers' own (same id): the app's updates of how far it is replace its text. It starts with the
 * app's own words for it (what goes, how far), not the bare app name: a move into the vault spends its
 * first seconds locking the file, with nothing new to say, and the owner saw only "KeptBox" (2026-12-06).
 */
class WorkService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val n = notification(this)
        // Before anything else: Android ends an app whose service asked for the foreground and never came to it.
        if (Build.VERSION.SDK_INT >= 34) startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC) else startForeground(ID, n)
        on = this
        if (!wanted) {
            leave(false)
        } else if (handed) {
            leave(true)
        }
        return START_NOT_STICKY
    }

    private fun leave(stays: Boolean) {
        if (Build.VERSION.SDK_INT >= 24) stopForeground(if (stays) STOP_FOREGROUND_DETACH else STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onDestroy() {
        if (on == this) on = null
        super.onDestroy()
    }

    // Android 15 ends a data sync after six hours a day: stop rather than be stopped.
    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf()
    }

    companion object {
        const val ID = 3 // the transfers notification of lib/notify.dart
        private const val CHANNEL = "backup-progress"

        @Volatile var wanted = false // something goes, in this process
            private set
        private var handed = false // Android's own job is there instead ([TransferJob])
        private var on: WorkService? = null
        private var title: String? = null
        private var text: String? = null

        fun notification(c: Context): Notification {
            val builder = if (Build.VERSION.SDK_INT >= 26) {
                val manager = c.getSystemService(NotificationManager::class.java)
                if (manager.getNotificationChannel(CHANNEL) == null) {
                    manager.createNotificationChannel(NotificationChannel(CHANNEL, c.applicationInfo.loadLabel(c.packageManager).toString(), NotificationManager.IMPORTANCE_LOW).apply {
                        enableLights(false)
                        enableVibration(false)
                        setSound(null, null)
                    })
                }
                Notification.Builder(c, CHANNEL)
            } else {
                @Suppress("DEPRECATION")
                Notification.Builder(c)
            }
            val open = c.packageManager.getLaunchIntentForPackage(c.packageName)?.let {
                android.app.PendingIntent.getActivity(c, ID, it, android.app.PendingIntent.FLAG_IMMUTABLE)
            }
            return builder
                .setSmallIcon(c.resources.getIdentifier("ic_stat_keptbox", "drawable", c.packageName))
                .setContentTitle(title?.takeIf { it.isNotBlank() } ?: c.applicationInfo.loadLabel(c.packageManager).toString())
                .apply { if (!text.isNullOrBlank()) setContentText(text) }
                .setContentIntent(open)
                .setOnlyAlertOnce(true)
                .setOngoing(true)
                .build()
        }

        /** On while something goes, off when nothing does. Never a reason for a transfer to fail. */
        fun keep(c: Context, on: Boolean, title: String? = null, text: String? = null) {
            wanted = on
            if (on) {
                this.title = title
                this.text = text
                begin(c)
                quietly(c, "transfer job") { TransferJob.ask(c) }
                quietly(c, "keep the engine") { EngineHold.take(c) }
            } else {
                handed = false
                // One asked for and not started yet stops itself when it does.
                this.on?.leave(false)
                quietly(c, "transfer job") { TransferJob.end(c) }
                quietly(c, "keep the engine") { EngineHold.release(c) }
            }
        }

        /** Android's job shows the same notification from now on. */
        fun handOver() {
            handed = true
            on?.leave(true)
        }

        private fun quietly(c: Context, what: String, act: () -> Unit) {
            try {
                act()
            } catch (e: Exception) {
                Diagnostics.note(c, "$what: ${e.javaClass.simpleName}", e)
            }
        }

        fun begin(c: Context) {
            handed = false
            try {
                val intent = Intent(c, WorkService::class.java)
                if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(intent) else c.startService(intent)
            } catch (e: Exception) {
                // Not allowed from the background on newer Android: the transfer goes on as it can.
                Diagnostics.note(c, "keep working: ${e.javaClass.simpleName}", e)
            }
        }
    }
}
