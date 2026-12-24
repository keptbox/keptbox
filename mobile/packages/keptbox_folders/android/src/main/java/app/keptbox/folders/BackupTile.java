package app.keptbox.folders;

import android.app.PendingIntent;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.os.Build;
import android.service.quicksettings.Tile;
import android.service.quicksettings.TileService;

/**
 * "Back up now" among the phone's quick settings, without opening the app. Where there is nothing to start (no backup
 * set up, one going on already, the phone too hot) it opens the Backup page, which says so.
 */
public class BackupTile extends TileService {
    static final String ACTION = "app.keptbox.keptbox.DO";

    @Override
    public void onStartListening() {
        show(BackupRun.going(this));
    }

    @Override
    public void onClick() {
        if (BackupRun.going(this) || !BackupTriggers.pressed(this)) open();
        else show(true);
    }

    private void show(boolean going) {
        Tile tile = getQsTile();
        if (tile == null) return;
        tile.setLabel(BackupTriggers.tileName(this));
        tile.setState(going ? Tile.STATE_ACTIVE : Tile.STATE_INACTIVE);
        tile.updateTile();
    }

    @SuppressWarnings("deprecation") // the other way is there from Android 14 only
    private void open() {
        Intent app = new Intent(ACTION).setComponent(new ComponentName(this, "app.keptbox.keptbox.MainActivity")).putExtra("do", "backup").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 0, app, PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT));
        else startActivityAndCollapse(app);
    }

    /** The app says a run began or ended: the tile, if it is there, looks again. */
    static void refresh(Context c) {
        try {
            requestListeningState(c, new ComponentName(c, BackupTile.class));
        } catch (Exception e) {
            // Not among the quick settings.
        }
    }
}
