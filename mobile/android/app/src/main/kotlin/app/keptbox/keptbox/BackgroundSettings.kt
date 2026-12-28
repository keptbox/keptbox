package app.keptbox.keptbox

import android.app.Activity
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings

/** Takes people to the page that decides whether backups run, so that nobody has to search for it. */
object BackgroundSettings {
    fun free(context: Context): Boolean =
        (context.getSystemService(Context.POWER_SERVICE) as PowerManager).isIgnoringBatteryOptimizations(context.packageName)

    /** Android's own one-tap question, and its settings page where a phone refuses that. */
    fun ask(activity: Activity) {
        val direct = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:${activity.packageName}"))
        if (!open(activity, direct)) open(activity, Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
    }

    /** Makers that stop apps on top of what Android does. These pages move between versions. SendRules has the same names: there the backup listens for new photos itself. */
    private val pages = mapOf(
        "xiaomi" to listOf("com.miui.securitycenter" to "com.miui.permcenter.autostart.AutoStartManagementActivity"),
        "huawei" to listOf(
            "com.huawei.systemmanager" to "com.huawei.systemmanager.startupmgr.ui.StartupNormalAppListActivity",
            "com.huawei.systemmanager" to "com.huawei.systemmanager.optimize.process.ProtectActivity",
        ),
        "oppo" to listOf(
            "com.coloros.safecenter" to "com.coloros.safecenter.permission.startup.StartupAppListActivity",
            "com.coloros.safecenter" to "com.coloros.safecenter.startupapp.StartupAppListActivity",
            "com.oppo.safe" to "com.oppo.safe.permission.startup.StartupAppListActivity",
        ),
        "vivo" to listOf(
            "com.vivo.permissionmanager" to "com.vivo.permissionmanager.activity.BgStartUpManagerActivity",
            "com.iqoo.secure" to "com.iqoo.secure.ui.phoneoptimize.BgStartUpManager",
        ),
        "samsung" to listOf("com.samsung.android.lool" to "com.samsung.android.sm.battery.ui.BatteryActivity"),
        "oneplus" to listOf("com.oneplus.security" to "com.oneplus.security.chainlaunch.view.ChainLaunchAppListActivity"),
    )

    private val sameAs = mapOf("redmi" to "xiaomi", "poco" to "xiaomi", "honor" to "huawei", "realme" to "oppo", "iqoo" to "vivo")

    private fun maker(): String {
        val name = Build.MANUFACTURER.lowercase()
        return sameAs[name] ?: name
    }

    fun hasMakerPage(): Boolean = pages.containsKey(maker())

    /** The maker's page, or the app's own page in Android's settings if that one moved. */
    fun openMakerPage(activity: Activity) {
        for ((pkg, cls) in pages[maker()].orEmpty()) {
            if (open(activity, Intent().setComponent(ComponentName(pkg, cls)))) return
        }
        openAppPage(activity)
    }

    /** The app's own page in Android's settings: from there it can be removed. */
    fun openAppPage(activity: Activity) {
        open(activity, Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:${activity.packageName}")))
    }

    private fun open(activity: Activity, intent: Intent): Boolean = try {
        activity.startActivity(intent)
        true
    } catch (_: Exception) {
        false // not on this phone, or not open to others
    }
}
