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
import android.net.NetworkCapabilities;
import android.net.NetworkInfo;
import android.net.Uri;
import android.os.BatteryManager;
import android.os.Build;
import android.os.Bundle;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.MediaStore;
import androidx.work.BackoffPolicy;
import androidx.work.Constraints;
import androidx.work.Data;
import androidx.work.ExistingPeriodicWorkPolicy;
import androidx.work.ExistingWorkPolicy;
import androidx.work.NetworkType;
import androidx.work.OneTimeWorkRequest;
import androidx.work.OutOfQuotaPolicy;
import androidx.work.PeriodicWorkRequest;
import androidx.work.WorkInfo;
import androidx.work.WorkManager;
import androidx.work.WorkRequest;
import java.io.File;
import java.io.FileWriter;
import java.io.RandomAccessFile;
import com.google.common.util.concurrent.ListenableFuture;
import java.text.SimpleDateFormat;
import java.time.Duration;
import java.util.Arrays;
import java.util.Collections;
import java.util.Date;
import java.util.List;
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
    /** And while a run goes on, this soon. */
    static final long SOON_MINUTES = 2;
    private static final Object MEANWHILE = new Object();

    static SharedPreferences prefs(Context c) {
        return c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
    }

    /** Where the server is, as the app knows it, whether anything may go on mobile data, and whether the last run stopped for want of Wi-Fi. */
    static void knows(Context c, List<String> addresses, boolean dataToo, boolean leftForWifi) {
        prefs(c).edit().putString("addresses", addresses == null ? null : String.join("\n", addresses)).putBoolean("dataToo", dataToo).putBoolean("leftForWifi", leftForWifi).apply();
    }

    static void arm(Context c, boolean watch, boolean waitWifi, long alarmAt, boolean instant, boolean chargerOnly, boolean wantsCharger, boolean pending, long stoppedAt, boolean hot, long checkMinutes, String title, String text, String hint, String sending, String progressName, String readyName, String tileName) {
        SharedPreferences.Editor e = prefs(c).edit().putBoolean("on", true).putBoolean("watch", watch).putBoolean("wifi", waitWifi).putLong("alarm", alarmAt).putBoolean("instant", instant)
                .putBoolean("chargerOnly", chargerOnly).putBoolean("wantsCharger", wantsCharger || chargerOnly).putBoolean("pending", pending).putBoolean("paused", stoppedAt > 0).putLong("stoppedAt", stoppedAt).putBoolean("waitsCool", hot).putLong("checkMinutes", checkMinutes);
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
        dropWaitingSend(c);
        BackupRunService.done();
        alarmManager(c).cancel(alarmIntent(c));
        BackupWatchService.stop(c);
    }

    // One that still waits for a network would come for nothing, and show itself. One under way ends by itself: it may be this one that says so.
    private static void dropWaitingSend(Context c) {
        WorkManager m = WorkManager.getInstance(c);
        ListenableFuture<List<WorkInfo>> sends = m.getWorkInfosForUniqueWork(SEND);
        sends.addListener(() -> {
            try {
                for (WorkInfo i : sends.get()) if (i.getState() == WorkInfo.State.ENQUEUED || i.getState() == WorkInfo.State.BLOCKED) m.cancelWorkById(i.getId());
            } catch (Exception e) {
                note(c, "could not take back what was asked for: " + e.getClass().getSimpleName());
            }
        }, Runnable::run);
    }

    private static void apply(Context c, boolean restart) {
        SharedPreferences p = prefs(c);
        WorkManager m = WorkManager.getInstance(c);
        // From before noticing was apart from sending.
        m.cancelUniqueWork("keptbox-media-watch");
        m.cancelUniqueWork("keptbox-media-watch-next");
        if (p.getBoolean("watch", false)) {
            // After a restart the phone was off, or its jobs not set yet, which says nothing of them. Not on the main thread: the
            // gallery may take its time.
            new Thread(() -> heard(c, !restart), "keptbox-heard").start();
            watchPhotos(c);
        } else {
            p.edit().remove("heardPhoto").apply();
            m.cancelUniqueWork(WATCH);
        }
        waitFor(c, CHARGER, 0, ExistingWorkPolicy.KEEP);
        listen(c, ExistingWorkPolicy.KEEP);
        if (p.getBoolean("waitsCool", false)) waitFor(c, COOL, COOL_MINUTES, ExistingWorkPolicy.KEEP);
        else m.cancelUniqueWork(COOL);
        // No Flutter in this, so it costs next to nothing: it looks at a few numbers and mostly stops there.
        m.enqueueUniquePeriodicWork(CHECK, ExistingPeriodicWorkPolicy.UPDATE, new PeriodicWorkRequest.Builder(CheckWorker.class, Math.max(15, p.getLong("checkMinutes", 60)), TimeUnit.MINUTES).build());
        setAlarm(c, p.getLong("alarm", 0));
        if (p.getBoolean("instant", false) && serviceNeeded(c)) BackupWatchService.start(c);
        else BackupWatchService.stop(c);
        if (restart) note(c, "triggers set again");
    }

    /** For Wi-Fi, or for leaving the one there is ({@link SendRules#listens}). */
    static void listen(Context c, ExistingWorkPolicy policy) {
        SharedPreferences p = prefs(c);
        boolean onWifi = !c.getSystemService(ConnectivityManager.class).isActiveNetworkMetered();
        SendRules.Listen what = SendRules.listens(stillWaitingForWifi(c), p.getBoolean("away", false), onWifi);
        // Off Wi-Fi none can say it too soon: one that was put off while on it is not waited out.
        if (what == SendRules.Listen.WIFI) waitFor(c, WIFI, 0, onWifi ? policy : ExistingWorkPolicy.REPLACE);
        else WorkManager.getInstance(c).cancelUniqueWork(WIFI);
        if (what == SendRules.Listen.LEAVING_WIFI) waitFor(c, LEFT, 0, policy);
        else WorkManager.getInstance(c).cancelUniqueWork(LEFT);
    }

    /** Android holds this until the phone's photos change, a few seconds later. It works once at a time. */
    static void watchPhotos(Context c) {
        Constraints when = new Constraints.Builder()
                .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
                .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
                .setTriggerContentUpdateDelay(Duration.ofSeconds(4))
                .setTriggerContentMaxDelay(Duration.ofSeconds(10)) // some phones write on in the gallery for a while
                .build();
        WorkManager.getInstance(c).enqueueUniqueWork(WATCH, ExistingWorkPolicy.REPLACE, new OneTimeWorkRequest.Builder(MediaWatchWorker.class).setConstraints(when).setBackoffCriteria(BackoffPolicy.LINEAR, WorkRequest.MIN_BACKOFF_MILLIS, TimeUnit.MILLISECONDS).build());
    }

    /** Waits for the charger or for Wi-Fi, and says so when it comes. */
    static void waitFor(Context c, String name, long delayMinutes, ExistingWorkPolicy policy) {
        Constraints.Builder when = new Constraints.Builder();
        if (name.equals(CHARGER)) when.setRequiresCharging(true);
        else if (name.equals(WIFI)) when.setRequiredNetworkType(NetworkType.UNMETERED);
        else if (name.equals(LEFT)) when.setRequiredNetworkType(NetworkType.METERED);
        OneTimeWorkRequest.Builder work = new OneTimeWorkRequest.Builder(WaitWorker.class)
                .setConstraints(when.build())
                .setBackoffCriteria(BackoffPolicy.LINEAR, WorkRequest.MIN_BACKOFF_MILLIS, TimeUnit.MILLISECONDS) // stopped as the network went again: it costs nothing to be there soon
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
     * some twenty minutes late. So the service stays where the charger matters, and where the app is not free. And
     * where the maker holds the jobs back all the same, or they were seen to come late ({@link SendRules#listensItself}, {@link #heard}).
     */
    static boolean serviceNeeded(Context c) {
        SharedPreferences p = prefs(c);
        boolean free = c.getSystemService(PowerManager.class).isIgnoringBatteryOptimizations(c.getPackageName());
        // Something waits for a charger (the photos, or a folder): it must be heard when it comes.
        boolean late = p.getBoolean("late", false), itself = SendRules.listensItself(p.getBoolean("watch", false), free, Build.MANUFACTURER, late); // at set times nobody waits for a photo to be heard
        boolean need = itself || p.getBoolean("wantsCharger", p.getBoolean("chargerOnly", false)) || p.getBoolean("paused", false);
        if (p.contains("serviceNeeded") && p.getBoolean("serviceNeeded", true) == need) return need;
        p.edit().putBoolean("serviceNeeded", need).apply();
        note(c, need ? "instant service needed: " + (!free ? "battery limits apply" : !itself ? "a charger is waited for" : late ? "this phone's jobs come late" : "a " + Build.MANUFACTURER + " may hold jobs back") : "instant service not needed: free of battery limits, nothing waits for a charger");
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

    /**
     * The newest photo or film that the camera put here: its number, and when it was done, in seconds. Null: none, or not to be told.
     * A film is entered in the gallery as it begins, and only its file says when it ended.
     */
    private static long[] newestTaken(Context c) {
        boolean paths = Build.VERSION.SDK_INT >= 29;
        String where = MediaStore.Files.FileColumns.MEDIA_TYPE + " IN (" + MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE + "," + MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO + ") AND " + (paths ? MediaStore.MediaColumns.RELATIVE_PATH + " LIKE 'DCIM/%'" : MediaStore.MediaColumns.DATA + " LIKE '%/DCIM/%'");
        Bundle args = new Bundle();
        args.putString(ContentResolver.QUERY_ARG_SQL_SELECTION, where);
        args.putStringArray(ContentResolver.QUERY_ARG_SORT_COLUMNS, new String[] {MediaStore.MediaColumns._ID});
        args.putInt(ContentResolver.QUERY_ARG_SORT_DIRECTION, ContentResolver.QUERY_SORT_DIRECTION_DESCENDING);
        args.putInt(ContentResolver.QUERY_ARG_LIMIT, 1);
        try (Cursor cursor = c.getContentResolver().query(MediaStore.Files.getContentUri("external"), new String[] {MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DATE_ADDED, MediaStore.MediaColumns.DATE_MODIFIED}, args, null)) {
            return cursor != null && cursor.moveToFirst() ? new long[] {cursor.getLong(0), Math.max(cursor.getLong(1), cursor.getLong(2))} : null;
        } catch (Exception e) {
            return null;
        }
    }

    /**
     * A photo was heard of, or looked for. One taken a while ago says that this phone's jobs come late, though the app is free
     * of battery limits: taken with the camera, the phone was awake. From then on the service hears the photos. [judge]: false
     * where the time says nothing of the jobs.
     */
    static synchronized void heard(Context c, boolean judge) {
        SharedPreferences p = prefs(c);
        if (!p.getBoolean("watch", false)) return;
        long[] newest = newestTaken(c);
        long before = p.getLong("heardPhoto", -1);
        if (newest == null || newest[0] == before) return;
        p.edit().putLong("heardPhoto", newest[0]).apply();
        if (judge && before >= 0 && newest[0] > before) wasLate(c, System.currentTimeMillis() / 1000 - newest[1], "a new photo was heard of");
    }

    /** [seconds] went by until [what]. */
    static void wasLate(Context c, long seconds, String what) {
        SharedPreferences p = prefs(c);
        if (!p.getBoolean("watch", false) || p.getBoolean("late", false) || !SendRules.late(seconds, saver(c))) return;
        p.edit().putBoolean("late", true).apply();
        note(c, what + " after " + seconds + " s: this phone's jobs come late");
        if (p.getBoolean("instant", false) && serviceNeeded(c)) BackupWatchService.start(c);
    }

    /** A run begins: photos newer than these are for the next one, however this one ends. */
    static void runStarts(Context c) {
        prefs(c).edit().remove("newWaitsWifi").putLong("seenImage", newestImage(c)).putLong("seenVideo", newestVideo(c)).putLong("lookedAt", System.currentTimeMillis()).apply();
        PhotoNews.noticed(c);
    }

    /**
     * Why a run is worth starting, or null: all that a wake-up without a new photo has to know, without
     * waking Flutter or showing a notification. Whatever is said here, the run decides for itself again.
     */
    static String workWaiting(Context c) {
        SharedPreferences p = prefs(c);
        long now = System.currentTimeMillis(), alarm = p.getLong("alarm", 0);
        String why = SendRules.waits(alarm > 0 && alarm <= now, p.getBoolean("pending", false) || p.getBoolean("waitsCool", false), p.getBoolean("paused", false), plugged(c), p.getBoolean("leftForWifi", false), onWifi(c));
        if (why != null) return why;
        if (!p.getBoolean("watch", false) || SendRules.stopped(p.getLong("stoppedAt", 0), plugged(c), now)) return null;
        return newPhotos(c) ? NEW : null;
    }

    /** In an album that is backed up. Where the phone cannot tell what changed, any with a number not seen yet. */
    static boolean newPhotos(Context c) {
        SharedPreferences p = prefs(c);
        Boolean changed = PhotoNews.changed(c, p.getStringSet("albums", null));
        return changed != null ? changed : SendRules.newer(newestImage(c), newestVideo(c), p.getLong("seenImage", -1), p.getLong("seenVideo", -1));
    }

    /** The charger, Wi-Fi, the check, a restart or a cooler phone: a run only if something waits for it. */
    static void sendIfWaiting(Context c, String source) {
        String why = workWaiting(c);
        SharedPreferences p = prefs(c);
        if (NEW.equals(why) && newWaitForWifi(c, source)) {
            why = null; // the server may still have something to tell
        } else if (why == null && p.getBoolean("newWaitsWifi", false)) {
            p.edit().remove("newWaitsWifi").apply(); // deleted meanwhile
        }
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

    /** New photos that may go on Wi-Fi only, and there is none: it is listened for. */
    private static boolean newWaitForWifi(Context c, String source) {
        SharedPreferences p = prefs(c);
        if (!SendRules.waitsForWifi(true, p.getBoolean("dataToo", true), onWifi(c))) return false;
        note(c, source + ": " + NEW + ", for Wi-Fi only");
        if (!p.getBoolean("newWaitsWifi", false)) {
            p.edit().putBoolean("newWaitsWifi", true).apply();
            listen(c, ExistingWorkPolicy.KEEP);
        }
        return true;
    }

    /**
     * A run is over. A photo taken while it went on asked for one of its own in vain, as Android keeps no second beside the one
     * there is: and a run through a folder looks at no photo, one that only asks the server neither, and the app's own looked
     * before. With nobody asking again it waited for the next photo, or for the regular check, up to an hour (2026-12-27). Not
     * on the main thread.
     */
    static void meanwhile(Context c) {
        SharedPreferences p = prefs(c);
        if (!p.getBoolean("on", false) || !watching(c) || away(c) || SendRules.stopped(p.getLong("stoppedAt", 0), plugged(c), System.currentTimeMillis())) return;
        if (BackupRun.going(c)) return; // the app's own, and it asks here as it ends
        boolean came = newPhotos(c);
        String mark = PhotoNews.mark(c), now = mark != null ? mark : newestImage(c) + " " + newestVideo(c);
        synchronized (MEANWHILE) { // the app's own run and one of Android's may end in the same moment
            if (!SendRules.cameMeanwhile(came, now, p.getString("meanwhile", null))) return;
            p.edit().putString("meanwhile", now).apply();
        }
        if (newWaitForWifi(c, "after a run")) return;
        String held = heldBack(c);
        note(c, "after a run: " + NEW + (held == null ? "" : ", " + held));
        if (held == null) sendIfThere(c, "photo", true);
    }

    static boolean stillWaitingForWifi(Context c) {
        return prefs(c).getBoolean("wifi", false) || prefs(c).getBoolean("newWaitsWifi", false);
    }

    /** Whether the server was out of reach the last time: on a Wi-Fi, that this one does not lead to it. */
    static boolean away(Context c) {
        return prefs(c).getBoolean("away", false);
    }

    /**
     * A Wi-Fi came. For a moment the phone stays on mobile data, until it has seen that the new one carries: what starts before
     * that finds no Wi-Fi, and what has to wait for it waits on. True once it is in use. Not on the main thread.
     */
    static boolean comesOnWifi(Context c) {
        for (int i = 0; i < 40; i++) {
            if (onWifi(c)) return true;
            android.os.SystemClock.sleep(500);
        }
        return onWifi(c);
    }

    /**
     * Back up now, pressed outside the app: everything, as with its button. Written where the app looks for it, so that
     * the run knows it was asked for, also when it begins only later. False: nothing is set up, or not in this heat.
     */
    static boolean pressed(Context c) {
        if (!prefs(c).getBoolean("on", false) || heat(c) > 0) return false;
        c.getSharedPreferences("FlutterSharedPreferences", Context.MODE_PRIVATE).edit().putBoolean("flutter.backup-button-asked", true).apply();
        prefs(c).edit().remove("away").apply(); // someone waits for this one: it shows itself
        ask(c, "button", SendRules.How.SHOWN, null, false);
        return true;
    }

    static String tileName(Context c) {
        return prefs(c).getString("tileName", "Back up now");
    }

    /** Asks for a run now. One already asked for or under way stays: it looks at everything anyway. False: not now. */
    static boolean send(Context c, String source) {
        return send(c, source, false);
    }

    /** [there]: the server answered a moment ago, so it is not asked first. */
    static boolean send(Context c, String source, boolean there) {
        String held = heldBack(c);
        if (held != null) {
            note(c, source + ": " + held);
            return false; // what it was for is still there when the charger, or the cold, comes
        }
        if (there) ask(c, source, SendRules.How.SHOWN, null, false);
        else if (Looper.myLooper() != null) new Thread(() -> sendIfThere(c, source, false), "keptbox-send").start(); // nothing of the network where others wait their turn
        else sendIfThere(c, source, false);
        return true;
    }

    /** The server is asked first, in one small request: away from it nothing shows itself, and soon nothing is started ({@link SendRules#how}). */
    private static void sendIfThere(Context c, String source, boolean behind) {
        SharedPreferences p = prefs(c);
        boolean check = isCheck(source), away = p.getBoolean("away", false), wifi = source.equals("wifi");
        boolean overdue = Math.abs(System.currentTimeMillis() - p.getLong("askedAt", 0)) >= ASK_MS;
        ServerThere.Says says = check && !away ? ServerThere.Says.MAYBE : there(c, away ? 6000 : 2500);
        // A line that is only just up, or a tunnel over it, may carry nothing for a moment.
        for (int i = 0; i < 2 && wifi && says == ServerThere.Says.NO; i++) {
            android.os.SystemClock.sleep(4000);
            says = there(c, 6000);
        }
        SendRules.How how = SendRules.how(says, check, away, overdue);
        if (how == SendRules.How.NOT && !p.getBoolean("away", false)) how = SendRules.How.QUIET; // another run got through while this asked
        if (how == SendRules.How.NOT) {
            note(c, source + ": the server does not answer, nothing is started");
            BackupRun.stillAway(c, wifi, source.equals("continue"));
            return;
        }
        ask(c, source, how, says == ServerThere.Says.NO ? "the server did not answer" : "it is not known yet whether the server is there", behind);
    }

    @SuppressWarnings("deprecation") // the only one that says of a network that it is there and held back from the app
    private static ServerThere.Says there(Context c, long withinMs) {
        NetworkInfo net = c.getSystemService(ConnectivityManager.class).getActiveNetworkInfo();
        if (net == null) return ServerThere.Says.MAYBE; // Android holds the run back until there is a network
        if (net.getDetailedState() == NetworkInfo.DetailedState.BLOCKED) return ServerThere.Says.MAYBE; // the run may use it
        String addresses = prefs(c).getString("addresses", null);
        return ServerThere.ask(addresses == null ? Collections.emptyList() : Arrays.asList(addresses.split("\n")), withinMs);
    }

    /** As the app asks: a tunnel over Wi-Fi is Wi-Fi. */
    private static boolean onWifi(Context c) {
        ConnectivityManager m = c.getSystemService(ConnectivityManager.class);
        NetworkCapabilities on = m.getNetworkCapabilities(m.getActiveNetwork());
        return on != null && on.hasTransport(NetworkCapabilities.TRANSPORT_WIFI);
    }

    /** [behind]: after the one that is about to end, not dropped for it. */
    private static void ask(Context c, String source, SendRules.How how, String why, boolean behind) {
        if (Looper.myLooper() == Looper.getMainLooper()) { // what there is already is read from a file
            new Thread(() -> ask(c, source, how, why, behind), "keptbox-ask").start();
            return;
        }
        Constraints net = new Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build();
        boolean check = isCheck(source), away = prefs(c).getBoolean("away", false);
        // The check is a net: nobody waits on it, and it shows itself only if it goes on for something that waited for the server.
        boolean quiet = check ? away : how == SendRules.How.QUIET;
        long now = System.currentTimeMillis();
        prefs(c).edit().putLong("askedAt", now).apply();
        OneTimeWorkRequest.Builder work = new OneTimeWorkRequest.Builder(SendWorker.class)
                .setConstraints(net)
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, WorkRequest.MIN_BACKOFF_MILLIS, TimeUnit.MILLISECONDS)
                .setInputData(new Data.Builder().putString(DART_TASK, SEND_TASK + ":" + source).putBoolean(SendWorker.QUIET, quiet).putLong(SendWorker.AT, how == SendRules.How.SHOWN && !check ? now : 0).build());
        if (SendRules.urgent(check, how, away, Build.VERSION.SDK_INT)) work.setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST);
        boolean over = !behind && SendRules.takesOver(prefs(c).getBoolean(SendWorker.DIED, false), source) && pauses(c);
        WorkManager.getInstance(c).enqueueUniqueWork(SEND, behind ? ExistingWorkPolicy.APPEND_OR_REPLACE : over ? ExistingWorkPolicy.REPLACE : ExistingWorkPolicy.KEEP, work.build());
        note(c, "asked to send: " + source + (over ? ", in place of one that Android had stopped" : "") + (quiet ? ", quietly: " + why : ""));
    }

    /** Whether the run there is has begun before, and is to be tried again only after a pause. */
    private static boolean pauses(Context c) {
        try {
            for (WorkInfo i : WorkManager.getInstance(c).getWorkInfosForUniqueWork(SEND).get(5, TimeUnit.SECONDS)) if (i.getState() == WorkInfo.State.ENQUEUED && i.getRunAttemptCount() > 0) return true;
        } catch (Exception e) {
            note(c, "could not look for one that waits: " + e.getClass().getSimpleName());
        }
        return false;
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

    /** Those that look for new photos and nothing else: one that did not begin had its reasons, and the next would have the same. */
    static boolean forPhotos(String source) {
        return "photo".equals(source) || FOUND.equals(source);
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
