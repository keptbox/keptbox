package app.keptbox.folders;

import android.content.Context;
import android.content.SharedPreferences;
import android.os.Handler;
import android.os.Looper;
import android.os.SystemClock;
import androidx.work.ExistingWorkPolicy;
import androidx.work.OneTimeWorkRequest;
import androidx.work.WorkManager;
import java.io.File;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.concurrent.TimeUnit;

/**
 * The run going on, as Android's side knows it, so that one that is cut off goes on. The app's own run lives in
 * the app's Dart engine, which ends when the app is closed, with Back too, while the process goes on; a run in
 * the background ends when Android stops its job; and some makers end the whole process. None of these says
 * anything, so it is written down when a run begins, and looked at (ADR 0031).
 */
final class BackupRun {
    private BackupRun() {}

    static final String CONTINUE = "keptbox-continue";
    /** As RunLock in the app: not heard of for this long, a run of this process is dead. */
    static final long STALE_MS = 20_000;
    /** How soon a run is looked at, and then how often: twice as long after each that was cut off, up to an hour. */
    private static final long LOOK_MINUTES = 2, LOOK_AT_MOST = 60;
    /** A run that has nothing to send ends before this: no notification comes and goes for it. */
    private static final long KEEP_AFTER_MS = 1500;
    private static final long HAND_OVER_MS = 60_000;
    static final RunKeep keep = new RunKeep(); // whom the service of this process is for

    private static File lock(Context c) {
        return new File(c.getFilesDir(), "backup.lock");
    }

    /** This process, as the lock names it: its number, and when it started. */
    private static String process() {
        try {
            String stat = new String(Files.readAllBytes(new File("/proc/self/stat").toPath()), StandardCharsets.UTF_8);
            return android.os.Process.myPid() + " " + started(stat);
        } catch (Exception e) {
            return android.os.Process.myPid() + " 0";
        }
    }

    /** The 22nd field; the second is the name in brackets, which may hold anything. */
    static String started(String stat) {
        return stat.substring(stat.lastIndexOf(')') + 2).split(" ")[19];
    }

    /** Whether the run that wrote [who] in the lock lives, for this process. */
    static boolean alive(String who, String process, long untouchedMs) {
        String w = who.trim();
        return (w.isEmpty() || w.startsWith(process + " ")) && Math.abs(untouchedMs) < STALE_MS;
    }

    private static long aheadAt, aheadSince;

    /**
     * How long a lock with this time has not been touched. A time after now says that the clock was set back, and nothing more: it
     * counts from when it was first seen so.
     */
    static synchronized long untouched(long at, long now, long uptime) {
        if (at <= now + 5000) return now - at;
        if (at != aheadAt) {
            aheadAt = at;
            aheadSince = uptime;
        }
        return uptime - aheadSince;
    }

    private static String holder(Context c) {
        try {
            return new String(Files.readAllBytes(lock(c).toPath()), StandardCharsets.UTF_8);
        } catch (Exception e) {
            return null; // no run
        }
    }

    /** Whether one goes on now, in this process or another. */
    static boolean going(Context c) {
        String who = BackupTriggers.prefs(c).getString("run", null) == null ? null : holder(c);
        long at = lock(c).lastModified();
        return who != null && alive(who, process(), untouched(at, System.currentTimeMillis(), SystemClock.elapsedRealtime()));
    }

    static void begins(Context c, String token, boolean byHand, boolean onScreen) {
        BackupTriggers.prefs(c).edit().putString("run", token).putBoolean("byHand", byHand).putBoolean("pending", true).remove("away").apply();
        if (onScreen) BackupTriggers.prefs(c).edit().remove(SendWorker.DIED).apply(); // the app is open and works
        else SendWorker.begun(c);
        BackupTile.refresh(c);
        look(c, LOOK_MINUTES, ExistingWorkPolicy.REPLACE);
        if (!keep.begins(token, onScreen)) return;
        new Handler(Looper.getMainLooper()).postDelayed(() -> {
            if (keep.still(token)) BackupRunService.keep(c, byHand);
        }, KEEP_AFTER_MS);
    }

    /**
     * [soon]: it ended for the connection. It is tried again in a few minutes, and then less and less often, quietly
     * ([SendRules]) until one begins.
     */
    static void ends(Context c, String token, boolean soon) {
        SharedPreferences p = BackupTriggers.prefs(c);
        boolean current = token == null || token.equals(p.getString("run", null));
        if (keep.ends(token, current)) BackupRunService.done();
        if (!current) return; // another has taken over
        int cutOff = p.getInt("cutOff", 0);
        SharedPreferences.Editor e = p.edit().remove("run").putBoolean("again", soon).putBoolean("away", soon);
        if (soon) e.putInt("cutOff", cutOff + 1);
        else e.remove("cutOff").remove("byHand");
        e.apply();
        BackupTile.refresh(c);
        if (soon) {
            look(c, nextLook(cutOff), ExistingWorkPolicy.REPLACE);
            BackupTriggers.listen(c, ExistingWorkPolicy.REPLACE);
        } else {
            WorkManager.getInstance(c).cancelUniqueWork(CONTINUE);
        }
    }

    /**
     * The server was asked without a run, and did not answer: as after a run that could not reach it. [anew]: on a new Wi-Fi the
     * tries begin from the first. [next]: this was the one whose turn it was, and the one after it waits longer. Else what is
     * set already stays.
     */
    static void stillAway(Context c, boolean anew, boolean next) {
        SharedPreferences p = BackupTriggers.prefs(c);
        int cutOff = anew ? 0 : p.getInt("cutOff", 0);
        p.edit().putBoolean("again", true).putInt("cutOff", anew || next ? cutOff + 1 : cutOff).apply();
        ExistingWorkPolicy policy = anew || next ? ExistingWorkPolicy.REPLACE : ExistingWorkPolicy.KEEP;
        look(c, nextLook(cutOff), policy);
        BackupTriggers.listen(c, policy);
    }

    /** The engine a run was in is gone, and the run with it. Its lock goes too, or it would look alive for a while. */
    static void died(Context c, String token, boolean onScreen) {
        SharedPreferences p = BackupTriggers.prefs(c);
        if (!token.equals(p.getString("run", null))) {
            if (keep.died(token, onScreen)) BackupRunService.done();
            return;
        }
        String who = holder(c);
        if (who != null && who.trim().endsWith(" " + token)) lock(c).delete();
        if (!p.getBoolean("on", false)) { // signed out, or all turned off
            ends(c, token, false);
            return;
        }
        BackupTriggers.note(c, onScreen ? "the app was closed in the middle of a backup: it goes on in the background" : "a backup in the background was ended in the middle");
        // Closed by the person: at once. Ended by Android: it had its reasons, and the look comes later.
        if (!onScreen) {
            // Nothing will end the service of a hand-over now: the run that went on is gone (2026-12-20).
            if (keep.died(token, false)) BackupRunService.done();
            return;
        }
        keep.handsOver();
        if (!BackupTriggers.send(c, "continue", true)) {
            BackupRunService.done();
            return;
        }
        // Kept alive until that run has begun, whose end ends this too. Not for ever: there may be no network.
        new Handler(Looper.getMainLooper()).postDelayed(() -> {
            if (token.equals(BackupTriggers.prefs(c).getString("run", null))) BackupRunService.done();
        }, HAND_OVER_MS);
    }

    private static void look(Context c, long minutes, ExistingWorkPolicy policy) {
        WorkManager.getInstance(c).enqueueUniqueWork(CONTINUE, policy, new OneTimeWorkRequest.Builder(ContinueWorker.class).setInitialDelay(minutes, TimeUnit.MINUTES).build());
    }

    static long nextLook(int cutOff) {
        return Math.min(LOOK_AT_MOST, LOOK_MINUTES << Math.min(cutOff, 5));
    }

    /** Looks whether the run lives, and goes on with it if not. */
    static void check(Context c) {
        SharedPreferences p = BackupTriggers.prefs(c);
        if (!p.getBoolean("on", false)) return;
        if (p.getString("run", null) == null) {
            if (!p.getBoolean("again", false)) return; // it ended in order
            p.edit().remove("again").apply();
            BackupTriggers.note(c, "the connection went in the middle of a backup: it is tried again");
            BackupTriggers.send(c, "continue");
            return;
        }
        String who = holder(c);
        int cutOff = p.getInt("cutOff", 0);
        if (who != null && alive(who, process(), System.currentTimeMillis() - lock(c).lastModified())) {
            look(c, nextLook(cutOff), ExistingWorkPolicy.REPLACE);
            return;
        }
        // Each time it is cut off it waits longer: a run that brings the app down must not do so all day.
        p.edit().putInt("cutOff", cutOff + 1).apply();
        BackupTriggers.note(c, "a backup was cut off: it goes on");
        BackupTriggers.send(c, "continue");
        look(c, nextLook(cutOff + 1), ExistingWorkPolicy.REPLACE);
    }
}
