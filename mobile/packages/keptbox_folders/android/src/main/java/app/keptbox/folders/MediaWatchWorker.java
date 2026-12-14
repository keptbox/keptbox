package app.keptbox.folders;

import android.content.Context;
import androidx.annotation.NonNull;
import androidx.work.Worker;
import androidx.work.WorkerParameters;

/** The phone's photos changed. Costs next to nothing: no Flutter here, it only asks for a run. */
public class MediaWatchWorker extends Worker {
    public MediaWatchWorker(@NonNull Context context, @NonNull WorkerParameters params) {
        super(context, params);
    }

    @NonNull
    @Override
    public Result doWork() {
        Context c = getApplicationContext();
        if (!getTriggeredContentUris().isEmpty()) {
            BackupTriggers.note(c, "Android says the photos changed");
            BackupTriggers.send(c, "photo");
        }
        if (BackupTriggers.watching(c)) BackupTriggers.watchPhotos(c); // the next change
        return Result.success();
    }
}
