package app.keptbox.folders;

import android.Manifest;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.provider.MediaStore;
import android.provider.MediaStore.Files.FileColumns;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collection;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Set;

/**
 * What changed among the phone's photos since a look (ADR 0089). From Android 11 the gallery counts its changes, each of its
 * volumes for itself, and a photo has the count at its last change: taken, edited, moved. Before that, a new one has a higher
 * number than all before it, and an edited one says when. A mark is that, written down.
 */
final class PhotoNews {
    private PhotoNews() {}

    /** More than this at once, as after a new card or a big copy: a look through all is as good. */
    private static final int MOST = 2000;
    /** A net under all this: once a week, on the charger, all photos are looked through. */
    static final long WEEK_MS = 7 * 24 * 60 * 60 * 1000L;
    private static final String KINDS = FileColumns.MEDIA_TYPE + " IN (" + FileColumns.MEDIA_TYPE_IMAGE + "," + FileColumns.MEDIA_TYPE_VIDEO + ")";
    private static final String NOTICED = "photosNoticed", DONE = "photosDone", DONE_FOR = "photosDoneFor", WHOLE_AT = "photosWholeAt", WHOLE_NEXT = "photosWholeNext", ALBUMS = "albums";

    /** The photos as they are now, or null: the phone cannot say, or shows the app only some of them (Android 14). */
    static String mark(Context c) {
        try {
            String may = may(c);
            if (may == null) return null;
            JSONObject m = new JSONObject().put("version", MediaStore.getVersion(c)).put("may", may);
            if (Build.VERSION.SDK_INT >= 30) {
                JSONObject counts = new JSONObject();
                for (String volume : MediaStore.getExternalVolumeNames(c)) counts.put(volume, MediaStore.getGeneration(c, volume));
                return m.put("counts", counts).toString();
            }
            long newest = Math.max(BackupTriggers.newestImage(c), BackupTriggers.newestVideo(c));
            return newest < 0 ? null : m.put("newest", newest).put("at", System.currentTimeMillis() / 1000).toString();
        } catch (Exception e) {
            return null;
        }
    }

    // Which of them the app may read. Null: only what was picked by hand, and picking others is no change of a photo.
    private static String may(Context c) {
        if (Build.VERSION.SDK_INT < 33) return has(c, Manifest.permission.READ_EXTERNAL_STORAGE) ? "all" : null;
        boolean images = has(c, Manifest.permission.READ_MEDIA_IMAGES), videos = has(c, Manifest.permission.READ_MEDIA_VIDEO);
        return images && videos ? "all" : null;
    }

    private static boolean has(Context c, String permission) {
        return c.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
    }

    /** The photos and films changed after [mark], by album; null when that cannot be told, or is too many. */
    static Map<String, List<String>> since(Context c, String mark) {
        try {
            String now = mark(c);
            if (mark == null || now == null) return null;
            JSONObject then = new JSONObject(mark), is = new JSONObject(now);
            // Another version: the gallery was made anew, with other numbers.
            if (!then.optString("version").equals(is.optString("version")) || !then.optString("may").equals(is.optString("may"))) return null;
            Map<String, List<String>> out = new HashMap<>();
            if (Build.VERSION.SDK_INT >= 30) {
                JSONObject before = then.getJSONObject("counts"), counts = is.getJSONObject("counts");
                for (java.util.Iterator<String> i = counts.keys(); i.hasNext(); ) {
                    String volume = i.next();
                    if (!before.has(volume)) return null; // a card that was not there
                    long count = before.getLong(volume);
                    if (counts.getLong(volume) == count) continue;
                    if (!read(c, volume, MediaStore.MediaColumns.GENERATION_MODIFIED + " > ?", new String[] {String.valueOf(count)}, out)) return null;
                }
                return out;
            }
            // A file's own time can be anything, also years ahead: only what falls between the two looks counts.
            String[] args = {String.valueOf(then.getLong("newest")), String.valueOf(then.getLong("at") - 5), String.valueOf(is.getLong("at") + 5)};
            return read(c, "external", MediaStore.MediaColumns._ID + " > ? OR (" + MediaStore.MediaColumns.DATE_MODIFIED + " >= ? AND " + MediaStore.MediaColumns.DATE_MODIFIED + " <= ?)", args, out) ? out : null;
        } catch (Exception e) {
            return null;
        }
    }

    private static boolean read(Context c, String volume, String where, String[] args, Map<String, List<String>> out) {
        Uri files = MediaStore.Files.getContentUri(volume);
        String bucket = "bucket_id"; // a name of its own only from Android 10
        try (Cursor cursor = c.getContentResolver().query(files, new String[] {MediaStore.MediaColumns._ID, bucket}, KINDS + " AND (" + where + ")", args, null)) {
            if (cursor == null || cursor.getCount() > MOST) return false;
            while (cursor.moveToNext()) out.computeIfAbsent(String.valueOf(cursor.getString(1)), k -> new ArrayList<>()).add(cursor.getString(0));
            return true;
        }
    }

    /** Whether one of these is in an album that is backed up. Null albums: all are. */
    static boolean touches(Map<String, List<String>> changed, Collection<String> albums) {
        if (changed == null) return true;
        if (albums == null) return !changed.isEmpty();
        for (String album : changed.keySet()) if (albums.contains(album)) return true;
        return false;
    }

    /** The albums that are backed up. Null: all of them. */
    static void choose(Context c, List<String> albums) {
        SharedPreferences.Editor e = BackupTriggers.prefs(c).edit();
        if (albums == null) e.remove(ALBUMS).apply();
        else e.putStringSet(ALBUMS, new HashSet<>(albums)).apply();
    }

    /** Whether it is a week since all of them were looked at. */
    static boolean weekOver(long wholeAt, long now) {
        return wholeAt > now || now - wholeAt >= WEEK_MS;
    }

    /** The next run in the background looks at all of them: that one, and not every one until nothing is left. */
    static void weekBegins(Context c, long now) {
        BackupTriggers.prefs(c).edit().putBoolean(WHOLE_NEXT, true).putLong(WHOLE_AT, now).apply();
    }

    /** For a run: the mark of now, and what came after the last look that left nothing. [week]: it is one in the background. */
    static Map<String, Object> news(Context c, String key, boolean whole, boolean week) {
        SharedPreferences p = BackupTriggers.prefs(c);
        Map<String, Object> out = new HashMap<>();
        String now = mark(c); // before the look: what comes meanwhile is for the next one
        if (now == null) return out;
        out.put("mark", now);
        boolean all = whole || !Objects.equals(key, p.getString(DONE_FOR, null))
                || week && p.getBoolean(WHOLE_NEXT, false);
        if (all) p.edit().remove(WHOLE_NEXT).apply();
        Map<String, List<String>> changed = all ? null : since(c, p.getString(DONE, null));
        if (changed != null) out.put("changed", changed);
        BackupTriggers.note(c, changed == null ? "looks at all photos" : "looks at " + count(changed) + " changed photos");
        return out;
    }

    private static int count(Map<String, List<String>> changed) {
        int n = 0;
        for (List<String> ids : changed.values()) n += ids.size();
        return n;
    }

    static void looked(Context c, String mark, String key, boolean whole) {
        SharedPreferences.Editor e = BackupTriggers.prefs(c).edit().putString(DONE, mark).putString(DONE_FOR, key);
        if (whole) e.putLong(WHOLE_AT, System.currentTimeMillis());
        e.apply();
    }

    /** A run begins, and sees all there is until now. */
    static void noticed(Context c) {
        BackupTriggers.prefs(c).edit().putString(NOTICED, mark(c)).apply();
    }

    /**
     * Whether a photo of an album that is backed up changed since a run last began. What changed elsewhere is passed over,
     * and not asked about again. Null: the phone cannot say.
     */
    static Boolean changed(Context c, Set<String> albums) {
        String now = mark(c);
        if (now == null) return null;
        String before = BackupTriggers.prefs(c).getString(NOTICED, null);
        if (now.equals(before)) return false;
        Map<String, List<String>> changed = since(c, before);
        if (touches(changed, albums)) return true;
        BackupTriggers.prefs(c).edit().putString(NOTICED, now).apply();
        return false;
    }

    /** For opening the app: also yes when what is chosen is not what was looked at. */
    static Boolean changedFor(Context c, String key, Set<String> albums) {
        if (!Objects.equals(key, BackupTriggers.prefs(c).getString(DONE_FOR, null))) return true;
        return changed(c, albums);
    }

    static boolean weekOver(Context c) {
        return weekOver(BackupTriggers.prefs(c).getLong(WHOLE_AT, 0), System.currentTimeMillis());
    }
}
