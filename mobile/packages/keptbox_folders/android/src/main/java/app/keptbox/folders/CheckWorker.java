package app.keptbox.folders;

import android.content.Context;
import androidx.annotation.NonNull;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

/**
 * The net under the triggers, in case Android missed one. It looks at a few numbers and in nearly every
 * case stops there, without Flutter and without a notification: this is what makes it cheap enough to keep.
 */
public class CheckWorker extends Worker {
    public CheckWorker(@NonNull Context context, @NonNull WorkerParameters params) {
        super(context, params);
    }

    @NonNull
    @Override
    public Result doWork() {
        BackupTriggers.heard(getApplicationContext(), true); // one that nothing else said: this phone's jobs do not come
        BackupTriggers.sendIfWaiting(getApplicationContext(), "check");
        return Result.success();
    }
}
