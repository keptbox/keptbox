package app.keptbox.keptbox

import android.content.Context
import android.os.Build
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter

/**
 * Keeps what went wrong, so that a crash on someone's phone can be read afterwards: the app
 * shows it under Account, to copy. It stays on the phone. Stack traces hold no file contents.
 */
object Diagnostics {
    private const val MAX = 16 * 1024
    private fun file(context: Context) = File(context.filesDir, "last-crash.txt")

    fun watch(context: Context) {
        val app = context.applicationContext
        val before = Thread.getDefaultUncaughtExceptionHandler()
        if (before is Watcher) return
        Thread.setDefaultUncaughtExceptionHandler(Watcher(app, before))
    }

    private class Watcher(val context: Context, val next: Thread.UncaughtExceptionHandler?) : Thread.UncaughtExceptionHandler {
        override fun uncaughtException(thread: Thread, e: Throwable) {
            note(context, "crash on ${thread.name}", e)
            next?.uncaughtException(thread, e)
        }
    }

    fun note(context: Context, what: String, e: Throwable) {
        try {
            val trace = StringWriter().also { e.printStackTrace(PrintWriter(it)) }.toString()
            val text = "$what\nAndroid ${Build.VERSION.RELEASE} (${Build.VERSION.SDK_INT}), ${Build.MANUFACTURER} ${Build.MODEL}\n$trace"
            file(context).writeText(text.take(MAX))
        } catch (ignored: Exception) {
            // Nothing more can be done here.
        }
    }

    fun noteText(context: Context, text: String) {
        try {
            file(context).writeText("Android ${Build.VERSION.RELEASE} (${Build.VERSION.SDK_INT}), ${Build.MANUFACTURER} ${Build.MODEL}\n$text".take(MAX))
        } catch (ignored: Exception) {
            // Nothing more can be done here.
        }
    }

    fun read(context: Context): String? = file(context).takeIf { it.exists() }?.readText()

    fun clear(context: Context) {
        file(context).delete()
    }
}
