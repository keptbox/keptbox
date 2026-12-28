package app.keptbox.folders;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/**
 * The phone restarted, the app was updated, or the clock changed. Exported, as the system needs, so any
 * app can address it: it acts only on what the system alone may send, and logs nothing else (K1789, audit
 * A16; the set time has its own receiver, which no other app reaches).
 */
public class BackupTriggerReceiver extends BroadcastReceiver {
    static final java.util.Set<String> FROM_THE_SYSTEM = new java.util.HashSet<>(java.util.Arrays.asList(
        Intent.ACTION_BOOT_COMPLETED,
        Intent.ACTION_MY_PACKAGE_REPLACED,
        Intent.ACTION_TIME_CHANGED,
        Intent.ACTION_TIMEZONE_CHANGED,
        "android.app.action.SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED"));

    @Override
    public void onReceive(Context context, Intent intent) {
        String action = intent.getAction();
        if (action == null || !FROM_THE_SYSTEM.contains(action)) return;
        BackupTriggers.note(context, "phone event: " + action);
        BackupTriggers.reapply(context);
        if (!Intent.ACTION_BOOT_COMPLETED.equals(action)) return;
        PendingResult until = goAsync();
        new Thread(() -> {
            try {
                BackupTriggers.sendIfWaiting(context.getApplicationContext(), "restart");
            } finally {
                until.finish();
            }
        }, "keptbox-restart").start();
    }
}
