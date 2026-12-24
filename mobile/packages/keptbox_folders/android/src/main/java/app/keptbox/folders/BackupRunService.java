package app.keptbox.folders;

import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;

/**
 * Keeps the app alive and the phone awake while the app's own backup goes, also with the app in the background,
 * and while it is handed over to Android when the app is closed. Its notification is the backup's own.
 */
public class BackupRunService extends Service {
    private static boolean wanted, handed;
    private static Context app;
    private static BackupRunService on;
    private PowerManager.WakeLock awake;

    static void keep(Context c, boolean byHand) {
        wanted = true;
        app = c.getApplicationContext();
        begin(c);
        if (byHand) BackupJob.ask(c);
    }

    static boolean wanted() {
        return wanted;
    }

    /** Android's own job shows the same notification and keeps the phone awake from now on. */
    static void handOver() {
        handed = true;
        if (on != null) on.leave();
    }

    private void leave() {
        if (Build.VERSION.SDK_INT >= 24) stopForeground(STOP_FOREGROUND_DETACH);
        stopSelf();
    }

    static void begin(Context c) {
        handed = false;
        try {
            Intent i = new Intent(c, BackupRunService.class);
            if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(i);
            else c.startService(i);
        } catch (Exception e) {
            BackupTriggers.note(c, "the backup is not kept alive: " + e.getClass().getSimpleName()); // it goes on as it can
        }
    }

    /** Not stopService: one asked for and not yet started must start before it may stop, or Android ends the app. */
    static void done() {
        wanted = false;
        if (on != null) on.stopSelf();
        if (app != null) BackupJob.end(app);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        try {
            if (Build.VERSION.SDK_INT >= 34) startForeground(SendWorker.NOTIFICATION, SendWorker.notification(this), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC);
            else startForeground(SendWorker.NOTIFICATION, SendWorker.notification(this));
        } catch (Exception e) {
            BackupTriggers.note(this, "the backup is not kept alive: " + e.getClass().getSimpleName());
            stopSelf();
            return START_NOT_STICKY;
        }
        on = this;
        if (!wanted) {
            stopSelf();
            return START_NOT_STICKY;
        }
        if (handed) {
            leave();
            return START_NOT_STICKY;
        }
        if (awake == null) {
            awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "keptbox:backup");
            awake.setReferenceCounted(false);
            awake.acquire(6 * 60 * 60 * 1000L);
        }
        return START_NOT_STICKY;
    }

    // Android 15 ends a data sync after six hours a day: stop rather than be stopped. The run goes on as it can.
    public void onTimeout(int startId, int type) {
        stopSelf();
    }

    @Override
    public void onDestroy() {
        if (awake != null && awake.isHeld()) awake.release();
        if (on == this) on = null;
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
