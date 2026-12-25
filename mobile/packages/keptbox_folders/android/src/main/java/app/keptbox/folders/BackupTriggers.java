package app.keptbox.folders;

import android.app.AlarmManager;
import android.app.PendingIntent;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.ContentResolver;
import android.database.Cursor;
import android.net.ConnectivityManager;
import android.net.Uri;
import android.os.BatteryManager;
import android.os.Build;
import android.os.Bundle;
import android.os.PowerManager;
import android.provider.MediaStore;
import androidx.work.Constraints;
import androidx.work.Data;
import androidx.work.ExistingPeriodicWorkPolicy;
import androidx.work.ExistingWorkPolicy;
import androidx.work.NetworkType;
import androidx.work.OneTimeWorkRequest;
import androidx.work.OutOfQuotaPolicy;
import androidx.work.PeriodicWorkRequest;
import androidx.work.WorkManager;
import java.io.File;
import java.io.FileWriter;
import java.io.RandomAccessFile;
import java.text.SimpleDateFormat;
import java.time.Duration;
import java.util.Date;
import java.util.Locale;
import java.util.concurrent.TimeUnit;

/**
 * What makes a backup start: a new photo, a set time, the charger, Wi-Fi, a restart. Noticing is apart
 * from sending, so a condition on sending never delays noticing, and sending is asked for as urgent
 * work. All of it writes down what happened in the same file the app shows on the Backup page.
 */
public final class BackupTriggers {
    private BackupTriggers() {}

    static final String SEND_TASK = "keptbox-send";
    static final String ACTION_ALARM = "app.keptbox.folders.BACKUP_TIME";
    private static final String PREFS = "keptbox_triggers", NEW = "new photos";
    private static final String WATCH = "keptbox-watch", CHARGER = "keptbox-charger", WIFI = "keptbox-wifi", LEFT = "keptbox-wifi-left", COOL = "keptbox-cool", SEND = "keptbox-send", CHECK = "keptbox-check";
    /** The channel of what is going on now. The app's notifications use the same one. */
    static final String PROGRESS_CHANNEL = "backup-progress";
    /**
     * A backstop, in degrees of the battery: what counts first is Android's own thermal status, which the
     * maker sets for that phone (from Android 10). Fast charging alone can reach 40 to 44, so these are
     * high: above HOT a backup that started by itself waits until COOLED; above CRITICAL everything stops.
     */
    static final double HOT = 44, COOLED = 40, CRITICAL = 50;
    /** How often a phone that is too hot is looked at again. */
    static final long COOL_MINUTES = 15;
    /** With no run for this long the server is asked for what it has to tell; the photos are left alone. */
    private static final long ASK_MS = 6 * 60 * 60 * 1000L;
    /** The two that start something else than a look at what changed: all the photos, and only the server. */
    static final String WEEK = "week", SERVER = "server";
    /** The regular check found a photo nothing else had said. */
    static final String FOUND = "found";
    private static final String DART_TASK = "dev.fluttercommunity.workmanager.DART_TASK";
    private static final long LOG_LIMIT = 64 * 1024, LOG_KEEP = 32 * 1024;
    /** A charger or Wi-Fi that stays is looked at again this often, not all the time. */
    static final long AGAIN_MINUTES = 20;

    static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    static void arm(Context c, boolean watch, boolean waitWifi, long alarmAt, boolean instant, boolean chargerOnly, boolean wantsCharger, boolean pending, boolean paused, boolean hot, long checkMinutes, String title, String text, String hint, String sending, String progressName, String readyName, String tileName) {
        SharedPreferences.Editor e = prefs(c).edit().putBoolean("on", true).putBoolean("watch", watch).putBoolean("wifi", waitWifi).putLong("alarm", alarmAt).putBoolean("instant", instant)
                .putBoolean("chargerOnly", chargerOnly).putBoolean("wantsCharger", wantsCharger || chargerOnly).putBoolean("pending", pending).putBoolean("paused", paused).putBoolean("waitsCool", hot).putLong("checkMinutes", checkMinutes);
        if (title != null) e.putString("title", title);
        if (text != null) e.putString("text", text);
        if (hint != null) e.putString("hint", hint);
        if (sending != null) e.putString("sending", sending);
        if (progressName != null) e.putString("progressName", progressName);
        if (readyName != null) e.putString("readyName", readyName);
        if (tileName != null) e.putString("tileName", tileName);
        e.apply();
        apply(c, false);
    }

    /** As it was set last: after a restart or an update, which end alarms and services. */
    static void reapply(Context c) {
        if (prefs(c).getBoolean("on", false)) apply(c, true);
    }

    static void disarm(Context c) {
        prefs(c).edit().clear().apply();
        WorkManager m = WorkManager.getInstance(c);
        m.cancelUniqueWork(WATCH);
        m.cancelUniqueWork(CHARGER);
        m.cancelUniqueWork(WIFI);
        m.cancelUniqueWork(LEFT);
        m.cancelUniqueWork(COOL);
        m.cancelUniqueWork(CHECK);
        m.cancelUniqueWork(BackupRun.CONTINUE);
        BackupRunService.done();
        alarmManager(c).cancel(alarmIntent(c));
        c.stopService(new Intent(c, BackupWatchService.class));
    }

    private static void apply(Context c, boolean restart) {
        SharedPreferences p = prefs(c);
        WorkManager m = WorkManager.getInstance(c);
        // From before noticing was apart from sending.
        m.cancelUniqueWork("keptbox-media-watch");
        m.cancelUniqueWork("keptbox-media-watch-next");
        if (p.getBoolean("watch", false)) watchPhotos(c);
        else m.cancelUniqueWork(WATCH);
        waitFor(c, CHARGER, 0, ExistingWorkPolicy.KEEP);
        listen(c, ExistingWorkPolicy.KEEP);
        if (p.getBoolean("waitsCool", false)) waitFor(c, COOL, COOL_MINUTES, ExistingWorkPolicy.KEEP);
        else m.cancelUniqueWork(COOL);
        // No Flutter in this, so it costs next to nothing: it looks at a few numbers and mostly stops there.
        m.enqueueUniquePeriodicWork(CHECK, ExistingPeriodicWorkPolicy.UPDATE, new PeriodicWorkRequest.Builder(CheckWorker.class, Math.max(15, p.getLong("checkMinutes", 60)), TimeUnit.MINUTES).build());
        setAlarm(c, p.getLong("alarm", 0));
        if (p.getBoolean("instant", false) && serviceNeeded(c)) BackupWatchService.start(c);
        else c.stopService(new Intent(c, BackupWatchService.class));
        if (restart) note(c, "triggers set again");
    }

    /** For Wi-Fi, or for leaving the one there is ({@link SendRules#listens}). */
    static void listen(Context c, ExistingWorkPolicy policy) {
        SharedPreferences p = prefs(c);
        SendRules.Listen what = SendRules.listens(p.getBoolean("wifi", false), p.getBoolean("away", false), !c.getSystemService(ConnectivityManager.class).isActiveNetworkMetered());
        if (what == SendRules.Listen.WIFI) waitFor(c, WIFI, 0, policy);
        else WorkManager.getInstance(c).cancelUniqueWork(WIFI);
        if (what == SendRules.Listen.LEAVING_WIFI) waitFor(c, LEFT, 0, policy);
        else WorkManager.getInstance(c).cancelUniqueWork(LEFT);
    }

    /** Android holds this until the phone's photos change, a few seconds later. It works once at a time. */
    static void watchPhotos(Context c) {
        Constraints when = new Constraints.Builder()
                .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
                .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
                .setTriggerContentUpdateDelay(Duration.ofSeconds(5))
                .setTriggerContentMaxDelay(Duration.ofSeconds(30))
                .build();
        WorkManager.getInstance(c).enqueueUniqueWork(WATCH, ExistingWorkPolicy.REPLACE, new OneTimeWorkRequest.Builder(MediaWatchWorker.class).setConstraints(when).build());
    }

    /** Waits for the charger or for Wi-Fi, and says so when it comes. */
    static void waitFor(Context c, String name, long delayMinutes, ExistingWorkPolicy policy) {
        Constraints.Builder when = new Constraints.Builder();
        if (name.equals(CHARGER)) when.setRequiresCharging(true);
        else if (name.equals(WIFI)) when.setRequiredNetworkType(NetworkType.UNMETERED);
        else if (name.equals(LEFT)) when.setRequiredNetworkType(NetworkType.METERED);
        OneTimeWorkRequest.Builder work = new OneTimeWorkRequest.Builder(WaitWorker.class)
                .setConstraints(when.build())
                .setInputData(new Data.Builder().putString("name", name).build());
        if (delayMinutes > 0) work.setInitialDelay(delayMinutes, TimeUnit.MINUTES);
        WorkManager.getInstance(c).enqueueUniqueWork(name, policy, work.build());
    }

    static boolean isCharger(String name) {
        return CHARGER.equals(name);
    }

    /**
     * Whether the service, and its notification, are needed to start at once. For an app free of battery
     * limits Android runs the photo job within seconds by itself (8 s measured, the phone awake, as it is
     * when a photo is taken). What it cannot do is hear a charger at once: a job's charging condition comes
     * some twenty minutes late. So the service stays where the charger matters, and where the app is not free.
     */
    static boolean serviceNeeded(Context c) {
        SharedPreferences p = prefs(c);
        boolean free = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(c.getPackageName());
        // Something waits for a charger (the photos, or a folder): it must be heard when it comes.
        boolean need = !free || p.getBoolean("wantsCharger", p.getBoolean("chargerOnly", false)) || p.getBoolean("paused", false);
        if (p.contains("serviceNeeded") && p.getBoolean("serviceNeeded", true) == need) return need;
        p.edit().putBoolean("serviceNeeded", need).apply();
        note(c, need ? "instant service needed: " + (!free ? "battery limits apply" : "a charger is waited for") : "instant service not needed: free of battery limits, nothing waits for a charger");
        return need;
    }

    static boolean isLeft(String name) {
        return LEFT.equals(name);
    }

    static boolean isCool(String name) {
        return COOL.equals(name);
    }

    /**
     * Whether a charger is connected. Not BatteryManager.isCharging, nor what a job's charging condition
     * looks at: those follow Android's own idea of "charging", which only turns true once the level has
     * gone up, or at about 90%, some twenty minutes after the cable went in.
     */
    static boolean plugged(Context c) {
        Intent battery = c.registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        return battery == null || battery.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) != 0;
    }

    /** The battery's temperature, or a very low number if Android does not say. */
    static double celsius(Context c) {
        Intent battery = c.registerReceiver(null, new IntentFilter(Intent.ACTION_BATTERY_CHANGED));
        return battery == null ? -273 : battery.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, -2730) / 10.0;
    }

    /** Android's own word on it, on 10 and up: 0 is none, 3 severe, 4 critical. */
    private static int thermal(Context c) {
        return Build.VERSION.SDK_INT >= 29 ? c.getSystemService(PowerManager.class).getCurrentThermalStatus() : 0;
    }

    /**
     * 0: fine. 1: too hot for what starts by itself. 2: too hot for anything. Once hot it stays so
     * until well below, or a backup would stop and start around one degree.
     */
    static synchronized int heat(Context c) {
        double now = celsius(c);
        int android = thermal(c);
        SharedPreferences p = prefs(c);
        boolean was = p.getBoolean("hot", false);
        boolean hot = now >= HOT || android >= PowerManager.THERMAL_STATUS_SEVERE || (was && now > COOLED);
        if (hot != was) {
            p.edit().putBoolean("hot", hot).apply();
            note(c, hot ? "phone too hot: " + now + " C, Android says " + android : "phone cooled: " + now + " C");
        }
        if (now >= CRITICAL || android >= PowerManager.THERMAL_STATUS_CRITICAL) return 2;
        return hot ? 1 : 0;
    }

    /** The phone's own battery saver. */
    static boolean saver(Context c) {
        return c.getSystemService(PowerManager.class).isPowerSaveMode();
    }

    private static int battery(Context c) {
        return c.getSystemService(BatteryManager.class).getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY);
    }

    /** What stops any automatic run whatever there is to send, or null. */
    private static String heldBack(Context c) {
        boolean plugged = plugged(c);
        // One the person started goes on without it, as it began.
        if (prefs(c).getBoolean("chargerOnly", false) && !prefs(c).getBoolean("byHand", false) && !plugged) return "waits for the charger";
        String rests = SendRules.rests(plugged, battery(c), saver(c), prefs(c).getBoolean("byHand", false));
        if (rests != null) return rests;
        // The first time the run itself finds out, and tells the person. After that there is no need to wake it.
        if (heat(c) > 0 && prefs(c).getBoolean("waitsCool", false)) return "waits: too hot, " + celsius(c) + " C";
        return null;
    }

    private static long newest(Context c, Uri where) {
        Bundle args = new Bundle();
        args.putStringArray(ContentResolver.QUERY_ARG_SORT_COLUMNS, new String[] {MediaStore.MediaColumns._ID});
        args.putInt(ContentResolver.QUERY_ARG_SORT_DIRECTION, ContentResolver.QUERY_SORT_DIRECTION_DESCENDING);
        args.putInt(ContentResolver.QUERY_ARG_LIMIT, 1);
        try (Cursor cursor = c.getContentResolver().query(where, new String[] {MediaStore.MediaColumns._ID}, args, null)) {
            return cursor != null && cursor.moveToFirst() ? cursor.getLong(0) : 0;
        } catch (Exception e) {
            return -1; // cannot tell, and that says nothing new
        }
    }

    static long newestImage(Context c) {
        return newest(c, MediaStore.Images.Media.EXTERNAL_CONTENT_URI);
    }

    static long newestVideo(Context c) {
        return newest(c, MediaStore.Video.Media.EXTERNAL_CONTENT_URI);
    }

    /** A run begins: photos newer than these are for the next one, however this one ends. */
    static void runStarts(Context c) {
        prefs(c).edit().putLong("seenImage", newestImage(c)).putLong("seenVideo", newestVideo(c)).putLong("lookedAt", System.currentTimeMillis()).apply();
        PhotoNews.noticed(c);
    }

    /**
     * Why a run is worth starting, or null: all that a wake-up without a new photo has to know, without
     * waking Flutter or showing a notification. Whatever is said here, the run decides for itself again.
     */
    static String workWaiting(Context c) {
        SharedPreferences p = prefs(c);
        long now = System.currentTimeMillis(), alarm = p.getLong("alarm", 0);
        if (alarm > 0 && alarm <= now) return "the set time has passed";
        if (p.getBoolean("pending", false) || p.getBoolean("waitsCool", false)) return "something was left";
        if (p.getBoolean("paused", false) && plugged(c)) return "stopped until the charger came";
        if (!p.getBoolean("watch", false)) return null;
        return newPhotos(c) ? NEW : null;
    }

    /** In an album that is backed up. Where the phone cannot tell what changed, any with a number not seen yet. */
    static boolean newPhotos(Context c) {
        SharedPreferences p = prefs(c);
        Boolean changed = PhotoNews.changed(c, p.getStringSet("albums", null));
        return changed != null ? changed : newestImage(c) > p.getLong("seenImage", -1) || newestVideo(c) > p.getLong("seenVideo", -1);
    }

    /** The charger, Wi-Fi, the check, a restart or a cooler phone: a run only if something waits for it. */
    static void sendIfWaiting(Context c, String source) {
        String why = workWaiting(c);
        SharedPreferences p = prefs(c);
        // Another network: what the last one made wait longer and longer starts from the beginning.
        if (source.equals("wifi") && p.getBoolean("away", false)) p.edit().remove("cutOff").apply();
        long now = System.currentTimeMillis();
        if (why == null && p.getBoolean("watch", false) && plugged(c) && PhotoNews.weekOver(c)) {
            why = "all photos, once a week";
            source = WEEK;
            PhotoNews.weekBegins(c, now);
        } else if (why == null && now - p.getLong("lookedAt", 0) >= ASK_MS) {
            why = "the server was not asked for a while";
            source = SERVER;
            p.edit().putLong("lookedAt", now).apply(); // also when it cannot be reached
        } else if (NEW.equals(why) && isCheck(source)) {
            source = FOUND;
        }
        if (why == null) {
            if (!source.equals("check")) note(c, source + ": nothing waits");
            return;
        }
        note(c, source + ": " + why);
        send(c, source);
    }

    static boolean stillWaitingForWifi(Context c) {
        return prefs(c).getBoolean("wifi", false);
    }

    /**
     * Back up now, pressed outside the app: everything, as with its button. Written where the app looks for it, so that
     * the run knows it was asked for, also when it begins only later. False: nothing is set up, or not in this heat.
     */
    static boolean pressed(Context c) {
        if (!prefs(c).getBoolean("on", false) || heat(c) > 0) return false;
        c.getSharedPreferences("FlutterSharedPreferences", Context.MODE_PRIVATE).edit().putBoolean("flutter.backup-button-asked", true).apply();
        prefs(c).edit().remove("away").apply(); // someone waits for this one: it shows itself
        ask(c, "button");
        return true;
    }

    static String tileName(Context c) {
        return prefs(c).getString("tileName", "Back up now");
    }

    /** Asks for a run now. One already asked for or under way stays: it looks at everything anyway. False: not now. */
    static boolean send(Context c, String source) {
        String held = heldBack(c);
        if (held != null) {
            note(c, source + ": " + held);
            return false; // what it was for is still there when the charger, or the cold, comes
        }
        ask(c, source);
        return true;
    }

    private static void ask(Context c, String source) {
        Constraints net = new Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build();
        boolean away = prefs(c).getBoolean("away", false);
        OneTimeWorkRequest.Builder work = new OneTimeWorkRequest.Builder(SendWorker.class)
                .setConstraints(net)
                .setInputData(new Data.Builder().putString(DART_TASK, SEND_TASK + ":" + source).putBoolean(SendWorker.QUIET, away).build());
        // The check is a net: nobody waits on it, so it does not need the notification urgent work brings. Nor is one
        // shown while the server was out of reach the last time ([SendRules]).
        if (SendRules.urgent(isCheck(source), away)) work.setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST);
        WorkManager.getInstance(c).enqueueUniqueWork(SEND, ExistingWorkPolicy.KEEP, work.build());
        note(c, "asked to send: " + source + (away ? ", quietly: the server was out of reach" : ""));
    }

    private static AlarmManager alarmManager(Context c) {
        return c.getSystemService(AlarmManager.class);
    }

    private static PendingIntent alarmIntent(Context c) {
        return PendingIntent.getBroadcast(c, 7301, new Intent(c, BackupAlarmReceiver.class).setAction(ACTION_ALARM), PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
    }

    static boolean exactAlarms(Context c) {
        return Build.VERSION.SDK_INT < 31 || alarmManager(c).canScheduleExactAlarms();
    }

    /** On the minute if Android allows that; without the permission it may come some minutes late. */
    private static void setAlarm(Context c, long at) {
        AlarmManager alarms = alarmManager(c);
        PendingIntent intent = alarmIntent(c);
        if (at <= 0) {
            alarms.cancel(intent);
            return;
        }
        try {
            if (exactAlarms(c)) alarms.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, intent);
            else alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, intent);
            note(c, "next set time " + new SimpleDateFormat("yyyy-MM-dd HH:mm", Locale.ROOT).format(new Date(at)) + (exactAlarms(c) ? " (exact)" : " (may be late: no permission for exact times)"));
        } catch (SecurityException e) {
            alarms.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, at, intent);
        }
    }

    static boolean isCheck(String source) {
        return "check".equals(source) || FOUND.equals(source) || WEEK.equals(source) || SERVER.equals(source);
    }

    static String title(Context c) {
        return prefs(c).getString("title", "KeptBox");
    }

    /** What the notification says while a run gets going: it may turn out there is nothing to send. */
    static String sending(Context c) {
        return prefs(c).getString("sending", "Backing up");
    }

    static String progressName(Context c) {
        return prefs(c).getString("progressName", "Backups and transfers");
    }

    static String readyName(Context c) {
        return prefs(c).getString("readyName", "Ready to back up");
    }

    /** Old channels, under names that said nothing. Those in use cannot go, and go the next time. */
    static void tidyChannels(Context c) {
        if (Build.VERSION.SDK_INT < 26) return;
        android.app.NotificationManager manager = c.getSystemService(android.app.NotificationManager.class);
        for (String old : new String[] {"quiet-progress", "app.keptbox.keptbox.music"}) {
            try {
                manager.deleteNotificationChannel(old);
            } catch (SecurityException e) {
                // A service still shows it.
            }
        }
    }

    static String text(Context c) {
        return prefs(c).getString("text", "Ready to back up");
    }

    static String hint(Context c) {
        return prefs(c).getString("hint", null);
    }

    static boolean instant(Context c) {
        return prefs(c).getBoolean("instant", false);
    }

    static boolean watching(Context c) {
        return prefs(c).getBoolean("watch", false);
    }

    /** One line in the file the app shows. It holds no names of files. Never in the way of a backup. */
    static synchronized void note(Context c, String what) {
        try {
            File f = new File(c.getFilesDir(), "backup-log.txt");
            try (FileWriter out = new FileWriter(f, true)) {
                out.write(new SimpleDateFormat("yyyy-MM-dd HH:mm:ss", Locale.ROOT).format(new Date()) + " " + what + "\n");
            }
            if (f.length() > LOG_LIMIT) trim(f);
        } catch (Exception ignored) {
            // Only a note.
        }
    }

    private static void trim(File f) throws Exception {
        byte[] keep = new byte[(int) LOG_KEEP];
        try (RandomAccessFile in = new RandomAccessFile(f, "r")) {
            in.seek(in.length() - LOG_KEEP);
            in.readFully(keep);
        }
        int from = 0;
        while (from < keep.length && keep[from] != '\n') from++;
        try (java.io.FileOutputStream out = new java.io.FileOutputStream(f)) {
            out.write(keep, Math.min(from + 1, keep.length), keep.length - Math.min(from + 1, keep.length));
        }
    }
}
