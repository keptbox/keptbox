package app.keptbox.folders;

import android.content.Context;
import androidx.annotation.NonNull;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

/** Looks after a run that was begun, until it has ended in order (BackupRun). No Flutter in this. */
public class ContinueWorker extends Worker {
    public ContinueWorker(@NonNull Context context, @NonNull WorkerParameters params) {
        super(context, params);
    }

    @NonNull
    @Override
    public Result doWork() {
        BackupRun.check(getApplicationContext());
        return Result.success();
    }
}
