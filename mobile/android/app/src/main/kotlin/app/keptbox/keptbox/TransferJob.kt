package app.keptbox.keptbox

import android.Manifest
import android.annotation.SuppressLint
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.util.Log
import androidx.annotation.RequiresApi

/**
 * What the person sends or fetches by hand goes as the job Android has for it since 14 (a user-initiated data transfer):
 * it is not ended for taking long, as a data sync service is after six hours a day, and it is not held back when the
 * app is out of sight. [WorkService] is there from the first moment and hands over when Android starts the job; on an
 * older Android, and where the job is refused, it stays.
 */
@SuppressLint("SpecifyJobSchedulerIdRange") // WorkManager's IDs are kept clear of it (0 to 2^31, given by turns: see ID)
@RequiresApi(34)
class TransferJob : JobService() {
    override fun onStartJob(params: JobParameters): Boolean {
        // Started again in a new process: what it was for ended with the old one.
        if (!WorkService.wanted) return false
        now = this
        running = params
        show()
        WorkService.handOver()
        return true
    }

    /** The network went, or Android wants the room: the app's own service again, where that is allowed, and later once more. */
    override fun onStopJob(params: JobParameters): Boolean {
        now = null
        running = null
        if (!WorkService.wanted) return false
        Log.i("KeptBox", "the transfer job was stopped by Android: ${params.stopReason}")
        WorkService.begin(this)
        return params.stopReason != JobParameters.STOP_REASON_USER
    }

    override fun onNetworkChanged(params: JobParameters) {} // the transfers notice themselves

    private var running: JobParameters? = null

    private fun show() {
        running?.let { setNotification(it, WorkService.ID, WorkService.notification(this), JOB_END_NOTIFICATION_POLICY_REMOVE) }
    }

    companion object {
        const val ID = 0x4b425458 // of its own, far above what WorkManager counts up from 0
        private var now: TransferJob? = null

        /** Asks for it. Only while the app is on the screen does Android say yes. */
        fun ask(c: Context) {
            if (Build.VERSION.SDK_INT < 34) return
            val net = NetworkRequest.Builder().addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN).removeCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED).build()
            val job = JobInfo.Builder(ID, ComponentName(c, TransferJob::class.java))
                .setUserInitiated(true)
                .setRequiredNetwork(net) // also a home network with no internet
                .setEstimatedNetworkBytes(JobInfo.NETWORK_BYTES_UNKNOWN.toLong(), JobInfo.NETWORK_BYTES_UNKNOWN.toLong())
                .build()
            if (c.getSystemService(JobScheduler::class.java).schedule(job) != JobScheduler.RESULT_SUCCESS) Log.i("KeptBox", "no transfer job now")
        }

        fun end(c: Context) {
            if (Build.VERSION.SDK_INT < 34) return
            val job = now
            now = null
            job?.running?.let { job.jobFinished(it, false) }
            job?.running = null
            c.getSystemService(JobScheduler::class.java).cancel(ID)
        }
    }
}
