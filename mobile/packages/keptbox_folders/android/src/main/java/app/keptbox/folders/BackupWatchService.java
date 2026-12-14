package app.keptbox.folders;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.Service;
import android.content.BroadcastReceiver;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.pm.ServiceInfo;
import android.database.ContentObserver;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.NetworkCapabilities;
import android.net.NetworkRequest;
import android.os.Build;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.provider.MediaStore;
import java.util.HashMap;
import java.util.Map;

/**
 * Stays around while backup is on, with the quietest notification Android has, so that a new photo, the
 * charger or Wi-Fi are heard at once whatever the phone's maker does with background work. It does
 * nothing at all until one of those happens.
 */
public class BackupWatchService extends Service {
    private static final int NOTIFICATION = 7302;
    private static final String CHANNEL = "backup-ready";
    private static final long SETTLE_MS = 4000, AT_MOST_EVERY_MS = 60_000;

    private final Handler main = new Handler(Looper.getMainLooper());
    private final Map<String, Long> last = new HashMap<>();
    private long newestImage = -1, newestVideo = -1;
    private ContentObserver photos;
    private BroadcastReceiver charger;
    private ConnectivityManager.NetworkCallback wifi;
    private final Runnable settled = this::photosSettled;

    /** Android's page for this one notification. */
    static Intent hideIntent(Context c) {
        return new Intent(android.provider.Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)
                .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, c.getPackageName())
                .putExtra(android.provider.Settings.EXTRA_CHANNEL_ID, CHANNEL)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
    }

    static void start(Context c) {
        if (Build.VERSION.SDK_INT < 26) return; // the jobs do the work there
        try {
            c.startForegroundService(new Intent(c, BackupWatchService.class));
        } catch (Exception e) {
            // Android 12 and up may not allow this from the background: the jobs still do the work,
            // and the next time the app is opened this starts.
            BackupTriggers.note(c, "the instant service could not start now: " + e.getClass().getSimpleName());
        }
    }

    private Notification notification() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        NotificationChannel channel = new NotificationChannel(CHANNEL, BackupTriggers.readyName(this), NotificationManager.IMPORTANCE_MIN);
        channel.setShowBadge(false);
        manager.createNotificationChannel(channel);
        Notification.Builder b = new Notification.Builder(this, CHANNEL)
                .setSmallIcon(getResources().getIdentifier("ic_stat_keptbox", "drawable", getPackageName()))
                .setContentTitle(BackupTriggers.text(this))
                .setOngoing(true)
                .setVisibility(Notification.VISIBILITY_SECRET);
        // Android 13 and up let people swipe this away. Below that only its own page can turn it off, so
        // that is where a tap leads, and the backups go on without it.
        Intent open = Build.VERSION.SDK_INT < 33 ? hideIntent(this) : getPackageManager().getLaunchIntentForPackage(getPackageName());
        if (Build.VERSION.SDK_INT < 33 && BackupTriggers.hint(this) != null) b.setContentText(BackupTriggers.hint(this));
        if (open != null) b.setContentIntent(android.app.PendingIntent.getActivity(this, 7302, open, android.app.PendingIntent.FLAG_IMMUTABLE));
        return b.build();
    }

    @Override
    public void onCreate() {
        super.onCreate();
        try {
            if (Build.VERSION.SDK_INT >= 34) startForeground(NOTIFICATION, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE);
            else startForeground(NOTIFICATION, notification());
        } catch (Exception e) {
            BackupTriggers.note(this, "the instant service was refused: " + e.getClass().getSimpleName());
            stopSelf();
            return;
        }
        newestImage = BackupTriggers.newestImage(this);
        newestVideo = BackupTriggers.newestVideo(this);
        photos = new ContentObserver(main) {
            @Override
            public void onChange(boolean self) {
                main.removeCallbacks(settled);
                main.postDelayed(settled, SETTLE_MS); // a burst of changes is one
            }
        };
        ContentResolver resolver = getContentResolver();
        resolver.registerContentObserver(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true, photos);
        resolver.registerContentObserver(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true, photos);
        charger = new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                BackupTriggers.note(c, "heard the charger");
                ask("charger");
            }
        };
        registerReceiver(charger, new IntentFilter(Intent.ACTION_POWER_CONNECTED));
        wifi = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network network) {
                BackupTriggers.note(BackupWatchService.this, "heard Wi-Fi");
                ask("wifi");
            }
        };
        getSystemService(ConnectivityManager.class).registerNetworkCallback(new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).build(), wifi);
        BackupTriggers.note(this, "instant service on");
    }

    /** Deleting or editing a photo also says "changed": only a new one matters. */
    private void photosSettled() {
        if (!BackupTriggers.watching(this)) return;
        long image = BackupTriggers.newestImage(this), video = BackupTriggers.newestVideo(this);
        boolean fresh = image > newestImage || video > newestVideo;
        newestImage = Math.max(image, newestImage);
        newestVideo = Math.max(video, newestVideo);
        if (fresh) {
            BackupTriggers.note(this, "heard a new photo");
            ask("photo");
        }
    }

    private void ask(String source) {
        long now = System.currentTimeMillis();
        Long before = last.get(source);
        if (before != null && now - before < AT_MOST_EVERY_MS && !source.equals("photo")) return;
        last.put(source, now);
        if (source.equals("photo")) BackupTriggers.send(this, source);
        else BackupTriggers.sendIfWaiting(this, source);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        main.removeCallbacks(settled);
        if (photos != null) getContentResolver().unregisterContentObserver(photos);
        if (charger != null) unregisterReceiver(charger);
        if (wifi != null) getSystemService(ConnectivityManager.class).unregisterNetworkCallback(wifi);
        BackupTriggers.note(this, "instant service off");
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
