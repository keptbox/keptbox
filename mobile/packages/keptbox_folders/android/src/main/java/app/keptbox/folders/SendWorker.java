package app.keptbox.folders;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.content.Context;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.PowerManager;
import androidx.annotation.NonNull;
import androidx.concurrent.futures.CallbackToFutureAdapter;
import androidx.work.ForegroundInfo;
import androidx.work.ListenableWorker;
import androidx.work.WorkerParameters;
import com.google.common.util.concurrent.ListenableFuture;

/**
 * The run itself, in the Flutter worker it always was. Around it what urgent work needs: below
 * Android 12 urgent work must say what notification it shows, or it fails, and there and where the app
 * may start one from the background it runs in the foreground, so Android does not end it at ten minutes.
 */
public class SendWorker extends ListenableWorker {
    /** The same one the app updates with how far it is, so there is one notification, not two. */
    static final int NOTIFICATION = 1;

    /** Asked for while the server was out of reach: it shows itself only once its run has begun. */
    static final String QUIET = "quiet";
    private static volatile SendWorker going; // the one of this process, for [begun]

    private final ListenableWorker inner;

    public SendWorker(@NonNull Context context, @NonNull WorkerParameters params) {
        super(context, params);
        try {
            inner = (ListenableWorker) Class.forName("dev.fluttercommunity.workmanager.BackgroundWorker").getConstructor(Context.class, WorkerParameters.class).newInstance(context, params);
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    static Notification notification(Context c) {
        NotificationManager manager = c.getSystemService(NotificationManager.class);
        Notification.Builder builder;
        if (Build.VERSION.SDK_INT >= 26) {
            if (manager.getNotificationChannel(BackupTriggers.PROGRESS_CHANNEL) == null) {
                NotificationChannel channel = new NotificationChannel(BackupTriggers.PROGRESS_CHANNEL, BackupTriggers.progressName(c), NotificationManager.IMPORTANCE_LOW);
                channel.enableLights(false);
                channel.enableVibration(false);
                channel.setSound(null, null);
                manager.createNotificationChannel(channel);
            }
            builder = new Notification.Builder(c, BackupTriggers.PROGRESS_CHANNEL);
        } else {
            builder = new Notification.Builder(c);
        }
        return builder
                .setSmallIcon(c.getResources().getIdentifier("ic_stat_keptbox", "drawable", c.getPackageName()))
                .setContentTitle(BackupTriggers.sending(c))
                .setOnlyAlertOnce(true)
                .setOngoing(true)
                .build();
    }

    private ForegroundInfo info() {
        Notification notification = notification(getApplicationContext());
        return Build.VERSION.SDK_INT >= 34 ? new ForegroundInfo(NOTIFICATION, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC) : new ForegroundInfo(NOTIFICATION, notification);
    }

    @NonNull
    @Override
    public ListenableFuture<ForegroundInfo> getForegroundInfoAsync() {
        return CallbackToFutureAdapter.getFuture(done -> {
            done.set(info());
            return "foreground info";
        });
    }

    @NonNull
    @Override
    public ListenableFuture<Result> startWork() {
        Context c = getApplicationContext();
        BackupTriggers.note(c, "sending started by Android");
        boolean free = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(c.getPackageName());
        String task = getInputData().getString("dev.fluttercommunity.workmanager.DART_TASK");
        boolean check = task != null && BackupTriggers.isCheck(task.substring(task.indexOf(':') + 1));
        going = this;
        if (SendRules.showsAtOnce(check, quiet(), Build.VERSION.SDK_INT, free)) show();
        return inner.startWork();
    }

    private boolean quiet() {
        return getInputData().getBoolean(QUIET, false);
    }

    private void show() {
        try {
            setForegroundAsync(info());
        } catch (Throwable e) {
            BackupTriggers.note(getApplicationContext(), "no foreground: " + e.getClass().getSimpleName());
        }
    }

    /** Its run has begun, so the server answered: a quiet one shows itself now. */
    static void begun(Context c) {
        SendWorker worker = going;
        if (worker == null || worker.isStopped()) return;
        boolean free = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(c.getPackageName());
        if (SendRules.showsWhenItBegins(worker.quiet(), Build.VERSION.SDK_INT, free)) worker.show();
    }

    @Override
    public void onStopped() {
        BackupTriggers.note(getApplicationContext(), "Android stopped the sending" + (Build.VERSION.SDK_INT >= 31 ? ", reason " + getStopReason() : ""));
        inner.onStopped();
        if (going == this) going = null;
        // Its notification goes with it, unless the app's own run has it now: a stopped send has nothing to say.
        if (!BackupRun.keep.ownRun()) getApplicationContext().getSystemService(NotificationManager.class).cancel(NOTIFICATION);
    }
}
