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
import android.os.HandlerThread;
import android.os.IBinder;
import android.os.PowerManager;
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
    private static final long SETTLE_MS = 4000, SETTLE_AT_MOST_MS = 10_000, ASKING_MS = 3000, AT_MOST_EVERY_MS = 60_000;

    // What is asked of the gallery is asked here: while it takes in a long film an answer can take seconds, and on the main thread
    // the app's window would wait with it.
    private HandlerThread watching;
    private Handler ear;
    private final Map<String, Long> last = new HashMap<>();
    private long newestImage = -1, newestVideo = -1, changing; // since when it changes without a rest; 0: it does not
    private ContentObserver photos;
    private BroadcastReceiver charger;
    private ConnectivityManager.NetworkCallback wifi;
    private PowerManager.WakeLock awake;
    private final Runnable settled = this::photosSettled;

    /** Android's page for this one notification. */
    static Intent hideIntent(Context c) {
        return new Intent(android.provider.Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)
                .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, c.getPackageName())
                .putExtra(android.provider.Settings.EXTRA_CHANNEL_ID, CHANNEL)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
    }

    private static final WatchTurn turn = new WatchTurn();

    static void start(Context c) {
        if (Build.VERSION.SDK_INT < 26) return; // the jobs do the work there
        synchronized (turn) {
            try {
                c.startForegroundService(new Intent(c, BackupWatchService.class));
                turn.asked();
            } catch (Exception e) {
                // Android 12 and up may not allow this from the background: the jobs still do the work,
                // and the next time the app is opened this starts.
                BackupTriggers.note(c, "the instant service could not start now: " + e.getClass().getSimpleName());
            }
        }
    }

    static void stop(Context c) {
        synchronized (turn) {
            if (turn.ends()) c.stopService(new Intent(c, BackupWatchService.class));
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
            turn.came();
            turn.went();
            stopSelf();
            return;
        }
        if (!turn.came()) {
            turn.went();
            stopSelf();
            return;
        }
        watching = new HandlerThread("keptbox-photos");
        watching.start();
        ear = new Handler(watching.getLooper());
        ear.post(() -> {
            newestImage = BackupTriggers.newestImage(this);
            newestVideo = BackupTriggers.newestVideo(this);
        });
        PowerManager screen = getSystemService(PowerManager.class);
        awake = screen.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "keptbox:photo");
        awake.setReferenceCounted(false);
        photos = new ContentObserver(ear) {
            @Override
            public void onChange(boolean self) {
                // Taken, and the phone locked at once: it fell asleep before the few seconds were over. Not for what comes with the
                // screen off, as pictures in a chat do: that can wait until it wakes.
                if (screen.isInteractive()) awake.acquire(SETTLE_AT_MOST_MS + ASKING_MS);
                long now = android.os.SystemClock.uptimeMillis();
                if (changing == 0) changing = now;
                ear.removeCallbacks(settled);
                // A burst of changes is one; but some phones write on in the gallery, and it never came to rest.
                ear.postAtTime(settled, Math.min(now + SETTLE_MS, changing + SETTLE_AT_MOST_MS));
            }
        };
        ContentResolver resolver = getContentResolver();
        resolver.registerContentObserver(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true, photos);
        resolver.registerContentObserver(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true, photos);
        // And what came while this was set up, or was not there. Not by the name of a photo: after a run that brought the app down
        // this comes again each time Android brings the service back (SendRules.takesOver).
        ear.post(() -> {
            if (BackupTriggers.watching(this) && BackupTriggers.newPhotos(this)) ask("restart");
        });
        charger = new BroadcastReceiver() {
            @Override
            public void onReceive(Context c, Intent i) {
                BackupTriggers.note(c, "heard the charger");
                ask("charger");
            }
        };
        registerReceiver(charger, new IntentFilter(Intent.ACTION_POWER_CONNECTED), null, ear);
        wifi = new ConnectivityManager.NetworkCallback() {
            @Override
            public void onAvailable(Network network) {
                // On a thread of its own: Android tells the whole app of its networks on this one.
                new Thread(() -> {
                    boolean there = BackupTriggers.comesOnWifi(BackupWatchService.this);
                    BackupTriggers.note(BackupWatchService.this, there ? "heard Wi-Fi" : "a Wi-Fi came that the phone does not use");
                    if (there) ask("wifi"); // else Android's job says it, should it come into use later
                }, "keptbox-wifi").start();
            }
        };
        getSystemService(ConnectivityManager.class).registerNetworkCallback(new NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).build(), wifi);
        BackupTriggers.note(this, "instant service on");
    }

    /** Deleting a photo also says "changed": only a new one matters, or one that no run has seen as it is now. */
    private void photosSettled() {
        changing = 0;
        if (!BackupTriggers.watching(this)) return;
        long image = BackupTriggers.newestImage(this), video = BackupTriggers.newestVideo(this);
        boolean fresh = SendRules.newer(image, video, newestImage, newestVideo) || BackupTriggers.newPhotos(this);
        newestImage = Math.max(image, newestImage);
        newestVideo = Math.max(video, newestVideo);
        if (fresh) {
            BackupTriggers.heard(this, false); // the service itself: this says nothing of the jobs
            BackupTriggers.note(this, "heard a new photo");
            ask("photo");
            if (awake.isHeld()) awake.acquire(ASKING_MS); // no longer than the asking takes: from there on Android's job holds the phone awake
        } else if (awake.isHeld()) {
            awake.release();
        }
    }

    private void ask(String source) {
        long now = android.os.SystemClock.elapsedRealtime(); // not the clock, which can be set back
        synchronized (last) {
            Long before = last.get(source);
            if (before != null && now - before < AT_MOST_EVERY_MS && !source.equals("photo")) return;
            last.put(source, now);
        }
        BackupTriggers.sendIfWaiting(this, source);
    }

    @Override
    public int onStartCommand(Intent intent, int flags, int startId) {
        return START_STICKY;
    }

    @Override
    public void onDestroy() {
        if (photos != null) turn.went(); // else it said so as it came
        if (watching != null) watching.quit();
        if (awake != null && awake.isHeld()) awake.release();
        if (photos != null) getContentResolver().unregisterContentObserver(photos);
        if (charger != null) unregisterReceiver(charger);
        if (wifi != null) getSystemService(ConnectivityManager.class).unregisterNetworkCallback(wifi);
        if (photos != null) BackupTriggers.note(this, "instant service off");
        super.onDestroy();
    }

    @Override
    public IBinder onBind(Intent intent) {
        return null;
    }
}
