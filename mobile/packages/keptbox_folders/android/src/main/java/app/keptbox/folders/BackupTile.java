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

    /** Asks the person to have the tile among their quick settings. Null: Android asks nobody before 13, or not now. */
    static void offer(Context c, java.util.function.Consumer<Boolean> said) {
        android.app.StatusBarManager bar = Build.VERSION.SDK_INT < 33 ? null : c.getSystemService(android.app.StatusBarManager.class);
        if (bar == null) {
            said.accept(null);
            return;
        }
        bar.requestAddTileService(new ComponentName(c, BackupTile.class), BackupTriggers.tileName(c), android.graphics.drawable.Icon.createWithResource(c, R.drawable.ic_tile_backup), c.getMainExecutor(), answer -> {
            if (answer == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED || answer == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED) said.accept(true);
            else said.accept(answer == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_NOT_ADDED ? Boolean.FALSE : null);
        });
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
