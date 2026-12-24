package app.keptbox.keptbox

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.IBinder

/**
 * Keeps the app's engine, and with it what it is doing, while files go: with the window closed (swiped away) the audio
 * plugin lets go of its service, and that ends the engine (AudioServicePlugin.disposeFlutterEngine). Whoever is bound
 * to that service keeps both. Let go, the engine ends then if there is no window, as it would have.
 */
internal object EngineHold {
    private var held: ServiceConnection? = null

    @Synchronized
    fun take(c: Context) {
        if (held != null) return
        val hold = object : ServiceConnection {
            override fun onServiceConnected(name: ComponentName?, service: IBinder?) {}
            override fun onServiceDisconnected(name: ComponentName?) {}
        }
        val there = Intent("android.media.browse.MediaBrowserService").setClassName(c.applicationContext, "com.ryanheise.audioservice.AudioService")
        if (c.applicationContext.bindService(there, hold, Context.BIND_AUTO_CREATE)) held = hold
        else c.applicationContext.unbindService(hold) // Android asks for it also after a no
    }

    @Synchronized
    fun release(c: Context) {
        held?.let { c.applicationContext.unbindService(it) }
        held = null
    }
}
