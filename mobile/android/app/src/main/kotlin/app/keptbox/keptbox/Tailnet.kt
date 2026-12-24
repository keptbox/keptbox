package app.keptbox.keptbox

import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import androidx.lifecycle.Lifecycle
import io.flutter.plugin.common.MethodChannel

private const val PACKAGE = "com.tailscale.ipn"
private const val RECEIVER = "$PACKAGE.IPNReceiver"

class Tailnet(private val activity: MainActivity) {
    private val networks = activity.getSystemService(ConnectivityManager::class.java)
    private var callback: ConnectivityManager.NetworkCallback? = null
    private val foreground get() = activity.lifecycle.currentState == Lifecycle.State.RESUMED

    fun attach(channel: MethodChannel) {
        channel.setMethodCallHandler { call, result ->
            try {
                when (call.method) {
                    "available" -> result.success(receiver() != null)
                    "watch" -> {
                        if (foreground) watch(channel)
                        result.success(null)
                    }
                    "stop" -> {
                        stop()
                        result.success(null)
                    }
                    "network" -> result.success(if (foreground) network() else null)
                    "connect" -> {
                        val intent = receiver()
                        val now = network()
                        val send = foreground && intent != null && now != null &&
                            now["vpn"] == false && now == call.arguments
                        if (send) activity.sendBroadcast(intent!!)
                        result.success(send)
                    }
                    else -> result.notImplemented()
                }
            } catch (_: RuntimeException) {
                result.success(null)
            }
        }
    }

    // Query by action first. An explicit component would bypass the intent filter.
    private fun receiver(): Intent? {
        val intent = Intent("$PACKAGE.CONNECT_VPN").setPackage(PACKAGE)
        val found = activity.packageManager.queryBroadcastReceivers(intent, 0).any {
            it.activityInfo.run { exported && packageName == PACKAGE && name == RECEIVER }
        }
        return if (found) intent.setClassName(PACKAGE, RECEIVER) else null
    }

    private fun network(): Map<String, Any?>? {
        val active = networks?.activeNetwork ?: return null
        val caps = networks.getNetworkCapabilities(active) ?: return null
        val wifi = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
        val vpn = caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
        return mapOf(
            "id" to active.networkHandle, "vpn" to vpn, "wifi" to wifi,
            "mobile" to caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)
        )
    }

    private fun watch(channel: MethodChannel) {
        if (callback != null || networks == null) return
        val observer = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) = changed()
            override fun onLost(network: Network) = changed()
            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = changed()
            private fun changed() = activity.runOnUiThread {
                if (callback === this && foreground) channel.invokeMethod("changed", null)
            }
        }
        networks.registerDefaultNetworkCallback(observer)
        callback = observer
    }

    fun stop() {
        val old = callback ?: return
        callback = null
        runCatching { networks?.unregisterNetworkCallback(old) }
    }
}
