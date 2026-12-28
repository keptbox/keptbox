package app.keptbox.folders;

import android.content.Context;
import androidx.annotation.NonNull;
import androidx.work.ExistingWorkPolicy;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

/** The charger or Wi-Fi came, or it is time to see whether the phone cooled. Android holds this until then. */
public class WaitWorker extends Worker {
    public WaitWorker(@NonNull Context context, @NonNull WorkerParameters params) {
        super(context, params);
    }

    @NonNull
    @Override
    public Result doWork() {
        Context c = getApplicationContext();
        String name = getInputData().getString("name");
        if (BackupTriggers.isCool(name)) {
            if (BackupTriggers.heat(c) > 0) BackupTriggers.waitFor(c, name, BackupTriggers.COOL_MINUTES, ExistingWorkPolicy.REPLACE);
            else BackupTriggers.sendIfWaiting(c, "cool");
            return Result.success();
        }
        if (BackupTriggers.isLeft(name)) {
            BackupTriggers.note(c, "Android says that Wi-Fi was left: the next one is listened for");
            BackupTriggers.listen(c, ExistingWorkPolicy.REPLACE);
            return Result.success();
        }
        boolean charger = BackupTriggers.isCharger(name);
        // A run that goes on may have begun before this Wi-Fi, and stop for want of it: looked at when it is over.
        if (!charger && BackupRun.going(c)) {
            BackupTriggers.waitFor(c, name, BackupTriggers.SOON_MINUTES, ExistingWorkPolicy.REPLACE);
            return Result.success();
        }
        BackupTriggers.note(c, charger ? "Android says the charger is on" : "Android says Wi-Fi is on");
        BackupTriggers.sendIfWaiting(c, charger ? "charger" : "wifi");
        // Still plugged in, the same would fire at once: not for a while. A Wi-Fi that does not lead to the server is listened to for its end.
        if (charger || BackupTriggers.stillWaitingForWifi(c) && !BackupTriggers.away(c)) BackupTriggers.waitFor(c, name, BackupTriggers.instant(c) ? 60 : BackupTriggers.AGAIN_MINUTES, ExistingWorkPolicy.REPLACE);
        return Result.success();
    }
}
