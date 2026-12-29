package app.keptbox.folders;

import android.app.Activity;
import android.content.ContentResolver;
import android.content.Context;
import android.content.Intent;
import android.database.Cursor;
import android.net.Uri;
import android.os.Handler;
import android.os.Looper;
import android.os.ParcelFileDescriptor;
import android.content.pm.PackageManager;
import android.os.Build;
import android.provider.DocumentsContract;
import android.provider.MediaStore;
import androidx.annotation.NonNull;
import io.flutter.embedding.engine.plugins.FlutterPlugin;
import io.flutter.embedding.engine.plugins.activity.ActivityAware;
import io.flutter.embedding.engine.plugins.activity.ActivityPluginBinding;
import io.flutter.plugin.common.MethodCall;
import io.flutter.plugin.common.MethodChannel;
import io.flutter.plugin.common.PluginRegistry;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;

/**
 * Folders the person chose in Android's own picker. Permission lasts across restarts and needs
 * no storage permission, and it works in background work too, which is why this is a plugin: a
 * channel of MainActivity does not exist there. Only ever reads.
 */
public class FoldersPlugin implements FlutterPlugin, MethodChannel.MethodCallHandler, ActivityAware, PluginRegistry.ActivityResultListener {
    static final int PICK = 7311;
    private String pickingFor; // the folder that is to be allowed for deleting
    private Handler main; // made when attached: a JVM test makes the plugin with no Android behind it
    private final Map<String, ParcelFileDescriptor> opened = new ConcurrentHashMap<>();
    private final Map<String, File> copies = new ConcurrentHashMap<>();
    private final Map<String, FileChannel> channels = new ConcurrentHashMap<>();
    private MethodChannel channel;
    private Context context;
    private ActivityPluginBinding activity;
    private MethodChannel.Result picking;
    private String run; // the run this engine does, until it ends in order
    private boolean runOnScreen;

    @Override
    public void onAttachedToEngine(@NonNull FlutterPluginBinding binding) {
        context = binding.getApplicationContext();
        main = new Handler(Looper.getMainLooper());
        channel = new MethodChannel(binding.getBinaryMessenger(), "keptbox/folders");
        channel.setMethodCallHandler(this);
    }

    @Override
    public void onDetachedFromEngine(@NonNull FlutterPluginBinding binding) {
        channel.setMethodCallHandler(null);
        if (run != null) BackupRun.died(context, run, runOnScreen);
        run = null;
    }

    @Override
    public void onAttachedToActivity(@NonNull ActivityPluginBinding binding) {
        activity = binding;
        binding.addActivityResultListener(this);
    }

    @Override
    public void onDetachedFromActivityForConfigChanges() {
        onDetachedFromActivity();
    }

    @Override
    public void onReattachedToActivityForConfigChanges(@NonNull ActivityPluginBinding binding) {
        onAttachedToActivity(binding);
    }

    @Override
    public void onDetachedFromActivity() {
        if (activity != null) activity.removeActivityResultListener(this);
        activity = null;
    }

    private interface Work {
        Object run() throws Exception;
    }

    // On a thread of its own, and nothing that goes wrong there may end the app.
    private void off(MethodChannel.Result result, Work work) {
        new Thread(() -> {
            try {
                Object value = work.run();
                main.post(() -> result.success(value));
            } catch (java.util.concurrent.CancellationException e) {
                main.post(() -> result.error("stopped", "stopped", null));
            } catch (Throwable e) {
                main.post(() -> result.error("folders", String.valueOf(e), null));
            }
        }).start();
    }

    @Override
    public void onMethodCall(@NonNull MethodCall call, @NonNull MethodChannel.Result result) {
        switch (call.method) {
            case "pick":
                pick(call.argument("at"), result);
                break;
            case "list":
                off(result, () -> list(Uri.parse(call.argument("uri"))));
                break;
            case "listed": {
                // How many a listing going on has seen so far: a folder of thousands takes minutes (K1701).
                java.util.concurrent.atomic.AtomicInteger n = listing.get(call.<String>argument("uri"));
                result.success(n == null ? -1 : n.get());
                break;
            }
            case "stopListing": {
                // Stop is heard inside one big folder too, not only between folders (K1701).
                String uri = call.argument("uri"); // not String.valueOf(), which takes it for a char[] and throws
                if (listing.containsKey(uri)) stopped.add(uri);
                result.success(null);
                break;
            }
            case "addTile":
                BackupTile.offer(context, result::success);
                break;
            case "inside":
                off(result, () -> inside(Uri.parse(call.argument("uri")), call.argument("id")));
                break;
            case "open":
                off(result, () -> open(Uri.parse(call.argument("uri")), call.argument("id")));
                break;
            case "sha256":
                off(result, () -> sha256(Uri.parse(call.argument("uri")), call.argument("id")));
                break;
            case "documentUri":
                result.success(DocumentsContract.buildDocumentUriUsingTree(Uri.parse(call.argument("uri")), call.argument("id")).toString());
                break;
            case "canDelete":
                result.success(canDelete(call.argument("uri")));
                break;
            case "allowDelete":
                allowDelete(call.argument("uri"), result);
                break;
            case "delete":
                off(result, () -> DocumentsContract.deleteDocument(context.getContentResolver(), DocumentsContract.buildDocumentUriUsingTree(Uri.parse(call.argument("uri")), call.argument("id"))));
                break;
            case "deleteAs":
                off(result, () -> deleteAs(Uri.parse(call.argument("uri")), call.argument("id"), ((Number) call.argument("size")).longValue(), ((Number) call.argument("mtime")).longValue()));
                break;
            case "read":
                off(result, () -> read(call.argument("key"), ((Number) call.argument("offset")).longValue(), call.argument("count")));
                break;
            case "arm": {
                Number alarm = call.argument("alarmAt"), stopped = call.argument("stoppedAt");
                Number check = call.argument("checkMinutes");
                PhotoNews.choose(context, call.argument("albums"));
                BackupTriggers.knows(context, call.argument("addresses"), !Boolean.FALSE.equals(call.argument("dataToo")), Boolean.TRUE.equals(call.argument("leftForWifi")));
                BackupTriggers.arm(context, Boolean.TRUE.equals(call.argument("watch")), Boolean.TRUE.equals(call.argument("waitWifi")), alarm == null ? 0 : alarm.longValue(), Boolean.TRUE.equals(call.argument("instant")), Boolean.TRUE.equals(call.argument("chargerOnly")), Boolean.TRUE.equals(call.argument("wantsCharger")), Boolean.TRUE.equals(call.argument("pending")), stopped == null ? 0 : stopped.longValue(), Boolean.TRUE.equals(call.argument("hot")), check == null ? 60 : check.longValue(), call.argument("title"), call.argument("text"), call.argument("hint"), call.argument("sending"), call.argument("progressName"), call.argument("readyName"), call.argument("tileName"));
                result.success(null);
                break;
            }
            case "disarm":
                BackupTriggers.disarm(context);
                result.success(null);
                break;
            case "phoneState": {
                Map<String, Object> state = new HashMap<>();
                state.put("sdk", Build.VERSION.SDK_INT);
                state.put("battery", context.getSystemService(android.os.BatteryManager.class).getIntProperty(android.os.BatteryManager.BATTERY_PROPERTY_CAPACITY));
                state.put("plugged", BackupTriggers.plugged(context));
                state.put("saver", BackupTriggers.saver(context));
                state.put("celsius", BackupTriggers.celsius(context));
                state.put("maker", Build.MANUFACTURER);
                state.put("exact", BackupTriggers.exactAlarms(context));
                state.put("free", context.getSystemService(android.os.PowerManager.class).isIgnoringBatteryOptimizations(context.getPackageName()));
                if (Build.VERSION.SDK_INT >= 28) {
                    state.put("bucket", context.getSystemService(android.app.usage.UsageStatsManager.class).getAppStandbyBucket());
                    state.put("restricted", context.getSystemService(android.app.ActivityManager.class).isBackgroundRestricted());
                }
                result.success(state);
                break;
            }
            case "hideReadyNotification":
                context.startActivity(BackupWatchService.hideIntent(context));
                result.success(null);
                break;
            case "askExactAlarms":
                if (Build.VERSION.SDK_INT >= 31) context.startActivity(new Intent(android.provider.Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM, Uri.parse("package:" + context.getPackageName())).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK));
                result.success(null);
                break;
            case "isCharging":
                result.success(BackupTriggers.plugged(context));
                break;
            case "heat": {
                Map<String, Object> heat = new HashMap<>();
                heat.put("level", BackupTriggers.heat(context));
                heat.put("celsius", BackupTriggers.celsius(context));
                result.success(heat);
                break;
            }
            case "runStarts":
                BackupTriggers.runStarts(context);
                result.success(null);
                break;
            case "runBegins":
                run = call.argument("token");
                runOnScreen = Boolean.TRUE.equals(call.argument("onScreen"));
                BackupRun.begins(context, run, Boolean.TRUE.equals(call.argument("byHand")), runOnScreen);
                result.success(null);
                break;
            case "runEnds": {
                String token = call.argument("token");
                if (token == null || token.equals(run)) run = null;
                BackupRun.ends(context, token, Boolean.TRUE.equals(call.argument("soon")));
                result.success(null);
                break;
            }
            case "meanwhile":
                off(result, () -> {
                    BackupTriggers.meanwhile(context);
                    return null;
                });
                break;
            case "photoNews": {
                String key = call.argument("key");
                boolean whole = Boolean.TRUE.equals(call.argument("whole")), week = Boolean.TRUE.equals(call.argument("week"));
                off(result, () -> PhotoNews.news(context, key, whole, week));
                break;
            }
            case "photosLooked":
                PhotoNews.looked(context, call.argument("mark"), call.argument("key"), Boolean.TRUE.equals(call.argument("whole")));
                result.success(null);
                break;
            case "photosChanged": {
                String key = call.argument("key");
                java.util.List<String> albums = call.argument("albums");
                off(result, () -> PhotoNews.changedFor(context, key, albums == null ? null : new java.util.HashSet<>(albums)));
                break;
            }
            case "tidyChannels":
                BackupTriggers.tidyChannels(context);
                result.success(null);
                break;
            case "findPhoto":
                off(result, () -> findPhoto(call.argument("name"), ((Number) call.argument("size")).longValue()));
                break;
            case "photoSizes":
                off(result, () -> photoSizes(call.argument("ids")));
                break;
            case "findPhotos": {
                java.util.List<String> names = call.argument("names");
                java.util.List<Number> sizes = call.argument("sizes");
                off(result, () -> findPhotos(names, sizes));
                break;
            }
            case "pictureClock":
                off(result, () -> pictureClock(call.argument("path")));
                break;
            case "photoPath":
                off(result, () -> photoPath(call.argument("id")));
                break;
            case "canReadPhotos":
                result.success(canReadPhotos());
                break;
            case "close":
                close(call.argument("key"));
                result.success(null);
                break;
            case "forget":
                off(result, () -> {
                    letGo(Uri.parse(call.argument("uri")));
                    return null;
                });
                break;
            case "forgetAll":
                off(result, () -> {
                    for (android.content.UriPermission held : context.getContentResolver().getPersistedUriPermissions()) letGo(held.getUri());
                    return null;
                });
                break;
            default:
                result.notImplemented();
        }
    }

    /** The phone's own photo or video of this name and size, by its number, or null. */
    private String findPhoto(String name, long size) {
        if (!canReadPhotos()) return null;
        android.net.Uri where = MediaStore.Files.getContentUri("external");
        String[] args = {name, String.valueOf(size)};
        try (android.database.Cursor c = context.getContentResolver().query(where, new String[] {MediaStore.MediaColumns._ID}, MediaStore.MediaColumns.DISPLAY_NAME + " = ? AND " + MediaStore.MediaColumns.SIZE + " = ?", args, null)) {
            return c != null && c.moveToFirst() ? String.valueOf(c.getLong(0)) : null;
        }
    }

    /**
     * How long each of these photos and videos is, as the phone's list has it, in one look: a backup asks the server
     * which lengths it has before it reads a single photo. Those the list does not know are left out.
     */
    private java.util.Map<String, Long> photoSizes(java.util.List<String> ids) {
        java.util.Map<String, Long> out = new java.util.HashMap<>();
        if (!canReadPhotos() || ids == null) return out;
        java.util.Set<String> wanted = new java.util.HashSet<>(ids);
        String[] cols = {MediaStore.MediaColumns._ID, MediaStore.MediaColumns.SIZE};
        String only = MediaStore.Files.FileColumns.MEDIA_TYPE + " IN (" + MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE + ", " + MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO + ")";
        // A few are asked for by themselves: the whole list of a big gallery is not read for one new photo.
        String[] few = null;
        if (ids.size() <= 500) {
            if (ids.isEmpty()) return out;
            only += " AND " + MediaStore.MediaColumns._ID + " IN (" + String.join(",", java.util.Collections.nCopies(ids.size(), "?")) + ")";
            few = ids.toArray(new String[0]);
        }
        try (android.database.Cursor c = context.getContentResolver().query(MediaStore.Files.getContentUri("external"), cols, only, few, null)) {
            while (c != null && c.moveToNext()) {
                String id = String.valueOf(c.getLong(0));
                if (c.getLong(1) > 0 && wanted.contains(id)) out.put(id, c.getLong(1));
            }
        }
        return out;
    }

    /**
     * The phone's own photos and videos of these names and sizes, by their numbers, in one look through
     * the phone's list (K1765): asking for each of thousands in turn took minutes. Only those found are
     * answered, keyed "name|size".
     */
    private java.util.Map<String, String> findPhotos(java.util.List<String> names, java.util.List<Number> sizes) {
        java.util.Map<String, String> out = new java.util.HashMap<>();
        if (!canReadPhotos() || names == null || sizes == null || names.size() != sizes.size()) return out;
        java.util.Set<String> wanted = new java.util.HashSet<>();
        for (int i = 0; i < names.size(); i++) wanted.add(names.get(i) + "|" + sizes.get(i).longValue());
        android.net.Uri where = MediaStore.Files.getContentUri("external");
        String[] cols = {MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DISPLAY_NAME, MediaStore.MediaColumns.SIZE};
        String only = MediaStore.Files.FileColumns.MEDIA_TYPE + " IN (" + MediaStore.Files.FileColumns.MEDIA_TYPE_IMAGE + ", " + MediaStore.Files.FileColumns.MEDIA_TYPE_VIDEO + ")";
        try (android.database.Cursor c = context.getContentResolver().query(where, cols, only, null, null)) {
            while (c != null && c.moveToNext()) {
                String key = c.getString(1) + "|" + c.getLong(2);
                if (wanted.contains(key) && !out.containsKey(key)) out.put(key, String.valueOf(c.getLong(0)));
            }
        }
        return out;
    }

    // In the server's order (photofacts.go), so that a photo's folder is of the month it is shown in there.
    private static String pictureClock(String path) {
        try {
            android.media.ExifInterface exif = new android.media.ExifInterface(path);
            for (String tag : new String[]{android.media.ExifInterface.TAG_DATETIME_ORIGINAL, android.media.ExifInterface.TAG_DATETIME_DIGITIZED, android.media.ExifInterface.TAG_DATETIME}) {
                String said = exif.getAttribute(tag);
                if (said != null && said.matches("(19|2[01])\\d\\d:(0[1-9]|1[0-2]):\\d\\d .*")) return said;
            }
        } catch (java.io.IOException | RuntimeException e) {
            // Not a picture that has such a thing, or one that is broken.
        }
        return null;
    }

    /**
     * Where the phone keeps that photo, if the app can read it there: Android 9 and below, and 11 and up
     * with the photos permission. Android 10 alone hides the path, and the server's copy is used there.
     */
    @SuppressWarnings("deprecation")
    private String photoPath(String id) {
        if (!canReadPhotos() || id == null) return null;
        android.net.Uri where = MediaStore.Files.getContentUri("external");
        try (android.database.Cursor c = context.getContentResolver().query(where, new String[] {MediaStore.MediaColumns.DATA}, MediaStore.MediaColumns._ID + " = ?", new String[] {id}, null)) {
            if (c == null || !c.moveToFirst() || c.getString(0) == null) return null;
            java.io.File f = new java.io.File(c.getString(0));
            return f.canRead() ? f.getPath() : null;
        }
    }

    /** Works with no screen, unlike photo_manager's own check, which needs an activity. */
    private boolean canReadPhotos() {
        if (Build.VERSION.SDK_INT < 33) return granted("android.permission.READ_EXTERNAL_STORAGE");
        return granted("android.permission.READ_MEDIA_IMAGES") || granted("android.permission.READ_MEDIA_VISUAL_USER_SELECTED");
    }

    private boolean granted(String permission) {
        return context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED;
    }

    private String sha256(Uri tree, String id) throws Exception {
        java.security.MessageDigest digest = java.security.MessageDigest.getInstance("SHA-256");
        try (java.io.InputStream in = context.getContentResolver().openInputStream(DocumentsContract.buildDocumentUriUsingTree(tree, id))) {
            if (in == null) throw new IllegalStateException("no file");
            byte[] buffer = new byte[1 << 20];
            for (int n = in.read(buffer); n >= 0; n = in.read(buffer)) digest.update(buffer, 0, n);
        }
        StringBuilder hex = new StringBuilder();
        for (byte b : digest.digest()) hex.append(String.format("%02x", b));
        return hex.toString();
    }

    // Each apart: deleting may have been allowed too, and letting go of one that was never given throws.
    private void letGo(Uri uri) {
        for (int kind : new int[] {Intent.FLAG_GRANT_READ_URI_PERMISSION, Intent.FLAG_GRANT_WRITE_URI_PERMISSION}) {
            try {
                context.getContentResolver().releasePersistableUriPermission(uri, kind);
            } catch (SecurityException e) {
                // Not held.
            }
        }
    }

    private boolean canDelete(String uri) {
        for (android.content.UriPermission held : context.getContentResolver().getPersistedUriPermissions()) {
            if (held.getUri().toString().equals(uri) && held.isWritePermission()) return true;
        }
        return false;
    }

    // Android's page for picking a folder is asked for. One asked for just before (the button pressed twice) is answered as
    // one that was left: its answer would come when nobody listens, and its page waited for good.
    void waits(MethodChannel.Result result, String deletingFrom) {
        MethodChannel.Result before = picking;
        boolean wasDelete = pickingFor != null;
        picking = result;
        pickingFor = deletingFrom;
        if (before != null) before.success(wasDelete ? (Object) false : null);
    }

    // A folder is picked for reading. Deleting from it is asked for when it is wanted, of this same
    // folder: anything else the person picks there is let go again.
    private void allowDelete(String uri, MethodChannel.Result result) {
        if (activity == null) {
            result.error("folders", "no screen to ask on", null);
            return;
        }
        waits(result, uri);
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_WRITE_URI_PERMISSION | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        if (Build.VERSION.SDK_INT >= 26) intent.putExtra(DocumentsContract.EXTRA_INITIAL_URI, Uri.parse(uri));
        activity.getActivity().startActivityForResult(intent, PICK);
    }

    private void pick(String at, MethodChannel.Result result) {
        if (activity == null) {
            result.error("folders", "no screen to ask on", null);
            return;
        }
        waits(result, null);
        Intent intent = new Intent(Intent.ACTION_OPEN_DOCUMENT_TREE);
        intent.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION);
        if (at != null && Build.VERSION.SDK_INT >= 26) {
            try {
                Uri tree = Uri.parse(at);
                intent.putExtra(DocumentsContract.EXTRA_INITIAL_URI, DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree)));
            } catch (IllegalArgumentException e) {
                // Not an address of Android's: it begins where it was last.
            }
        }
        activity.getActivity().startActivityForResult(intent, PICK);
    }

    @Override
    public boolean onActivityResult(int request, int code, Intent data) {
        if (request != PICK || picking == null) return false;
        MethodChannel.Result result = picking;
        String wanted = pickingFor;
        picking = null;
        pickingFor = null;
        if (code != Activity.RESULT_OK || data == null || data.getData() == null) {
            result.success(wanted == null ? null : (Object) false);
            return true;
        }
        if (wanted != null) {
            Uri tree = data.getData();
            boolean same = wanted.equals(tree.toString());
            try {
                if (same) context.getContentResolver().takePersistableUriPermission(tree, Intent.FLAG_GRANT_READ_URI_PERMISSION | Intent.FLAG_GRANT_WRITE_URI_PERMISSION);
                result.success(same);
            } catch (Exception e) {
                result.error("folders", String.valueOf(e), null);
            }
            return true;
        }
        try {
            Uri tree = data.getData();
            context.getContentResolver().takePersistableUriPermission(tree, Intent.FLAG_GRANT_READ_URI_PERMISSION);
            Map<String, Object> out = new HashMap<>();
            out.put("uri", tree.toString());
            out.put("name", name(tree));
            result.success(out);
        } catch (Exception e) {
            result.error("folders", String.valueOf(e), null);
        }
        return true;
    }

    private String name(Uri tree) {
        Uri doc = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree));
        try (Cursor c = context.getContentResolver().query(doc, new String[] {DocumentsContract.Document.COLUMN_DISPLAY_NAME}, null, null, null)) {
            if (c != null && c.moveToFirst()) return c.getString(0);
        }
        String id = DocumentsContract.getTreeDocumentId(tree);
        return id.substring(id.lastIndexOf(':') + 1);
    }

    private static final String[] COLUMNS = {
        DocumentsContract.Document.COLUMN_DOCUMENT_ID,
        DocumentsContract.Document.COLUMN_DISPLAY_NAME,
        DocumentsContract.Document.COLUMN_MIME_TYPE,
        DocumentsContract.Document.COLUMN_SIZE,
        DocumentsContract.Document.COLUMN_LAST_MODIFIED,
    };

    // Listings going on, by the folder's uri: how many seen so far, and those asked to stop.
    final Map<String, java.util.concurrent.atomic.AtomicInteger> listing = new java.util.concurrent.ConcurrentHashMap<>();
    final java.util.Set<String> stopped = java.util.concurrent.ConcurrentHashMap.newKeySet();

    /** Everything below the folder, however deep. */
    private List<Map<String, Object>> list(Uri tree) {
        String key = tree.toString();
        java.util.concurrent.atomic.AtomicInteger seen = new java.util.concurrent.atomic.AtomicInteger();
        listing.put(key, seen);
        stopped.remove(key);
        try {
            return list(tree, seen, key);
        } finally {
            listing.remove(key);
            stopped.remove(key);
        }
    }

    private List<Map<String, Object>> list(Uri tree, java.util.concurrent.atomic.AtomicInteger seen, String key) {
        ContentResolver resolver = context.getContentResolver();
        List<Map<String, Object>> out = new ArrayList<>();
        ArrayDeque<String[]> todo = new ArrayDeque<>(); // document id, path so far
        todo.add(new String[] {DocumentsContract.getTreeDocumentId(tree), ""});
        int rows = 0;
        while (!todo.isEmpty()) {
            if (stopped.contains(key)) throw new java.util.concurrent.CancellationException("stopped");
            String[] here = todo.poll();
            Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, here[0]);
            try (Cursor c = resolver.query(children, COLUMNS, null, null, null)) {
                if (c == null) continue;
                while (c.moveToNext()) {
                    if ((++rows & 255) == 0 && stopped.contains(key)) throw new java.util.concurrent.CancellationException("stopped");
                    String id = c.getString(0), name = c.getString(1), path = here[1] + name;
                    if (DocumentsContract.Document.MIME_TYPE_DIR.equals(c.getString(2))) {
                        todo.add(new String[] {id, path + "/"});
                    } else {
                        Map<String, Object> file = new HashMap<>();
                        file.put("id", id);
                        file.put("path", path);
                        file.put("size", c.getLong(3));
                        file.put("mtime", c.getLong(4));
                        out.add(file);
                        seen.incrementAndGet(); // files only, as the app counts them; folders are not (K1702)
                    }
                }
            }
        }
        return out;
    }

    /** Deletes a file if it still is the one that was listed: whoever changed it meanwhile keeps it. */
    private boolean deleteAs(Uri tree, String id, long size, long mtime) throws Exception {
        Uri doc = DocumentsContract.buildDocumentUriUsingTree(tree, id);
        try (Cursor c = context.getContentResolver().query(doc, COLUMNS, null, null, null)) {
            if (c == null || !c.moveToFirst() || c.isNull(3) || c.isNull(4) || c.getLong(3) != size || c.getLong(4) != mtime) return false;
        }
        return DocumentsContract.deleteDocument(context.getContentResolver(), doc);
    }

    /** The folders right in this one, by name; [id] null: in the chosen folder itself. */
    private List<Map<String, Object>> inside(Uri tree, String id) {
        List<Map<String, Object>> out = new ArrayList<>();
        Uri children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, id == null ? DocumentsContract.getTreeDocumentId(tree) : id);
        try (Cursor c = context.getContentResolver().query(children, COLUMNS, null, null, null)) {
            while (c != null && c.moveToNext()) {
                if (!DocumentsContract.Document.MIME_TYPE_DIR.equals(c.getString(2))) continue;
                Map<String, Object> folder = new HashMap<>();
                folder.put("id", c.getString(0));
                folder.put("name", c.getString(1));
                out.add(folder);
            }
        }
        return out;
    }

    /**
     * Opens a file for reading in parts. A multi-gigabyte backup is not copied first: Android does not
     * let a descriptor be reopened by a path, so the parts are read here. Only what cannot seek,
     * from a cloud provider, goes through a copy.
     */
    private Map<String, Object> open(Uri tree, String id) throws Exception {
        Uri doc = DocumentsContract.buildDocumentUriUsingTree(tree, id);
        ParcelFileDescriptor pfd = context.getContentResolver().openFileDescriptor(doc, "r");
        if (pfd == null) throw new IllegalStateException("no file");
        String key = java.util.UUID.randomUUID().toString();
        Map<String, Object> out = new HashMap<>();
        out.put("key", key);
        if (pfd.getStatSize() >= 0) {
            opened.put(key, pfd);
            channels.put(key, new FileInputStream(pfd.getFileDescriptor()).getChannel());
            out.put("size", pfd.getStatSize());
            return out;
        }
        pfd.close();
        File copy = File.createTempFile("folder", null, context.getCacheDir());
        try (InputStream from = context.getContentResolver().openInputStream(doc); OutputStream to = new FileOutputStream(copy)) {
            byte[] buffer = new byte[1 << 16];
            for (int n; (n = from.read(buffer)) > 0; ) to.write(buffer, 0, n);
        } catch (Exception e) {
            copy.delete();
            throw e;
        }
        copies.put(key, copy);
        channels.put(key, new FileInputStream(copy).getChannel());
        out.put("size", copy.length());
        return out;
    }

    private byte[] read(String key, long offset, int count) throws Exception {
        FileChannel channel = channels.get(key);
        if (channel == null) throw new IllegalStateException("not open");
        ByteBuffer buffer = ByteBuffer.allocate(count);
        long at = offset;
        while (buffer.hasRemaining()) {
            int n = channel.read(buffer, at);
            if (n < 0) break;
            at += n;
        }
        return java.util.Arrays.copyOf(buffer.array(), buffer.position());
    }

    private void close(String key) {
        FileChannel channel = channels.remove(key);
        if (channel != null) {
            try {
                channel.close();
            } catch (Exception ignored) {
                // Nothing to do about it.
            }
        }
        ParcelFileDescriptor pfd = opened.remove(key);
        if (pfd != null) {
            try {
                pfd.close();
            } catch (Exception ignored) {
                // Nothing to do about it.
            }
        }
        File copy = copies.remove(key);
        if (copy != null) copy.delete();
    }
}
