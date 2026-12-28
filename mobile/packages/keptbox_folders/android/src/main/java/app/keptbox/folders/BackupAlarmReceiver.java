package app.keptbox.folders;

import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;

/** The set time came. Not exported: only the alarm this app set reaches it (K1789, audit A16). */
public class BackupAlarmReceiver extends BroadcastReceiver {
    @Override
    public void onReceive(Context context, Intent intent) {
        if (!BackupTriggers.ACTION_ALARM.equals(intent.getAction())) return;
        BackupTriggers.note(context, "the set time came");
        PendingResult until = goAsync(); // the server is asked first, and the phone stays awake for that
        new Thread(() -> {
            try {
                BackupTriggers.send(context.getApplicationContext(), "time");
            } finally {
                until.finish();
            }
        }, "keptbox-time").start();
    }
}
