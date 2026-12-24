package app.keptbox.folders;

import android.annotation.SuppressLint;
import android.app.Notification;
import android.app.job.JobInfo;
import android.app.job.JobParameters;
import android.app.job.JobScheduler;
import android.app.job.JobService;
import android.content.ComponentName;
import android.content.Context;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.os.Build;

import androidx.annotation.RequiresApi;

/**
 * A backup started by hand goes as the job Android has for that since 14 (a user-initiated data transfer): not ended
 * after six hours a day as a data sync service is. {@link BackupRunService} is there from the first moment and hands
 * over when Android starts the job; where the job is refused, it stays.
 */
@SuppressLint("SpecifyJobSchedulerIdRange") // far above what WorkManager counts up from 0
@RequiresApi(34)
public class BackupJob extends JobService {
    static final int ID = 0x4b424250;
    private static BackupJob now;
    private JobParameters running;

    /** Android says yes only while the app is on the screen. */
    static void ask(Context c) {
        if (Build.VERSION.SDK_INT < 34) return;
        try {
            NetworkRequest net = new NetworkRequest.Builder().addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN).removeCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED).build();
            c.getSystemService(JobScheduler.class).schedule(new JobInfo.Builder(ID, new ComponentName(c, BackupJob.class))
                .setUserInitiated(true).setRequiredNetwork(net).setEstimatedNetworkBytes(JobInfo.NETWORK_BYTES_UNKNOWN, JobInfo.NETWORK_BYTES_UNKNOWN).build());
        } catch (Exception e) {
            BackupTriggers.note(c, "no job for the backup: " + e.getClass().getSimpleName());
        }
    }

    static void end(Context c) {
        if (Build.VERSION.SDK_INT < 34) return;
        BackupJob job = now;
        now = null;
        if (job != null && job.running != null) job.jobFinished(job.running, false);
        c.getSystemService(JobScheduler.class).cancel(ID);
    }

    @Override
    public boolean onStartJob(JobParameters params) {
        if (!BackupRunService.wanted()) return false; // started again in a new process: the run goes on in its own way
        now = this;
        running = params;
        Notification n = SendWorker.notification(this);
        setNotification(params, SendWorker.NOTIFICATION, n, JOB_END_NOTIFICATION_POLICY_REMOVE);
        BackupRunService.handOver();
        return true;
    }

    @Override
    public boolean onStopJob(JobParameters params) {
        now = null;
        running = null;
        if (!BackupRunService.wanted()) return false;
        BackupTriggers.note(this, "Android stopped the job of the backup: " + params.getStopReason());
        BackupRunService.begin(this);
        return params.getStopReason() != JobParameters.STOP_REASON_USER;
    }

    @Override
    public void onNetworkChanged(JobParameters params) {
        // The run notices itself.
    }
}
