package app.keptbox.keptbox

import android.content.ContentResolver
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.media.ExifInterface
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import android.util.Size
import io.flutter.plugin.common.MethodCall
import java.io.ByteArrayOutputStream
import java.io.File
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

// Only public photos and videos. No walks of storage or access to private app files.
// The queries use the same visibility rules, including the album covers.
internal class PhoneLibrary(context: Context) {
    private val context = context.applicationContext
    private val resolver = context.contentResolver

    companion object {
        val thumbnails = Executors.newFixedThreadPool(3)
    }

    fun hasAccess(): Boolean {
        fun granted(permission: String) =
            context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED
        return if (Build.VERSION.SDK_INT < 33) granted("android.permission.READ_EXTERNAL_STORAGE")
        else granted("android.permission.READ_MEDIA_IMAGES") ||
            granted("android.permission.READ_MEDIA_VIDEO") ||
            (Build.VERSION.SDK_INT >= 34 && granted("android.permission.READ_MEDIA_VISUAL_USER_SELECTED"))
    }

    private val uri = MediaStore.Files.getContentUri("external")

    /** Up to Android 10: photos and videos deleted for good. Those that are really gone from the phone: Android 10 took one off
     *  its list, said yes, and left the file where it was (the trial on Android 10, 2026-12-26). "now": those that could not
     *  go and are listed under another number since. */
    fun delete(ids: List<String>): Map<String, Any> {
        val stays = mutableMapOf<String, String>() // where it is, and the number it had
        val gone = ids.filter { id ->
            val one = ContentUris.withAppendedId(uri, id.toLongOrNull() ?: return@filter false)
            try {
                @Suppress("DEPRECATION")
                val path = resolver.query(one, arrayOf(MediaStore.MediaColumns.DATA), null, null, null)
                    ?.use { if (it.moveToFirst()) it.getString(0) else null } ?: return@filter false
                val file = File(path)
                if (resolver.delete(one, null, null) == 0) return@filter !file.exists() // not on the list any more: what lies there now is not ours to take
                (!file.exists() || file.delete()).also { if (!it) stays[path] = id }
            } catch (e: Exception) {
                Diagnostics.note(context, "phone: could not delete", e)
                false
            }
        }
        val now = ConcurrentHashMap<String, String>()
        if (stays.isNotEmpty()) { // back on the phone's list before anyone looks there
            val listed = CountDownLatch(stays.size)
            MediaScannerConnection.scanFile(context, stays.keys.toTypedArray(), null) { path, at ->
                val old = stays[path]
                if (old != null && at != null) now[old] = ContentUris.parseId(at).toString()
                listed.countDown()
            }
            listed.await(10, TimeUnit.SECONDS)
        }
        return mapOf("gone" to gone, "now" to now.toMap())
    }

    private val visible = buildString {
        append("media_type IN (1,3)")
        if (Build.VERSION.SDK_INT >= 29) append(" AND is_pending=0")
        if (Build.VERSION.SDK_INT >= 30) append(" AND is_trashed=0")
    }

    private data class Cover(val id: Long, val kind: Int, val date: Long)
    private data class Folder(val name: String, var count: Int = 0, val covers: MutableList<Cover> = mutableListOf())

    fun thumbnail(call: MethodCall): ByteArray? {
        if (Build.VERSION.SDK_INT < 29) return null
        val id = call.argument<String>("id")?.toLongOrNull() ?: return null
        val collection = if (call.argument<Boolean>("video") == true)
            MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
        val bitmap = resolver.loadThumbnail(ContentUris.withAppendedId(collection, id), Size(320, 320), null)
        return try {
            ByteArrayOutputStream().use {
                bitmap.compress(Bitmap.CompressFormat.JPEG, 88, it)
                it.toByteArray()
            }
        } finally {
            bitmap.recycle()
        }
    }

    // A file KeptBox put into the gallery gets the date it had before (an app may not write the gallery's own date
    // columns), and the gallery reads it again. False where the phone does not let it.
    fun dated(asset: String, mtime: Long): Boolean = try {
        val path = resolver.query(uri, arrayOf("_data"), "_id=?", arrayOf(asset), null)?.use { if (it.moveToFirst()) it.getString(0) else null }
        val set = path != null && mtime > 0 && File(path).setLastModified(mtime)
        if (set) MediaScannerConnection.scanFile(context, arrayOf(path), null, null)
        set
    } catch (e: Exception) {
        Diagnostics.note(context, "gallery: could not date a file", e)
        false
    }

    // Written down on the disk, not only in memory: a file read back right after it was written is read from memory, and
    // the copy in the locked folder goes after it. Power cut before the phone writes it out, the gallery would keep an
    // empty file and the locked folder nothing (2026-12-21).
    fun synced(asset: String, video: Boolean): Boolean = try {
        val collection = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
        resolver.openFileDescriptor(ContentUris.withAppendedId(collection, asset.toLong()), "r")?.use { it.fileDescriptor.sync(); true } ?: false
    } catch (e: Exception) {
        Diagnostics.note(context, "gallery: could not write a file out to the disk", e)
        false
    }

    fun details(call: MethodCall): Map<String, Any> {
        val id = call.argument<String>("id")?.toLongOrNull() ?: return emptyMap()
        val video = call.argument<Boolean>("video") == true
        val details = mutableMapOf<String, Any>()
        val columns = arrayOf("datetaken", "width", "height", "orientation", "bucket_display_name",
            if (video) "duration" else "_id")
        val dimensions = resolver.query(uri, columns, "$visible AND media_type=? AND _id=?",
            arrayOf(if (video) "3" else "1", id.toString()), null)?.use { c ->
            if (!c.moveToFirst()) return emptyMap()
            val taken = c.getLong(0)
            if (taken > 0) details["taken_at"] = taken + TimeZone.getDefault().getOffset(taken)
            c.getString(4)?.takeIf { it.isNotBlank() }?.let { details["folder"] = it }
            if (video && c.getLong(5) > 0) details["duration_ms"] = c.getLong(5)
            Triple(c.getInt(1), c.getInt(2), c.getInt(3) in listOf(90, 270))
        } ?: return emptyMap()
        var (width, height, turned) = dimensions

        if (!video) {
            val item = ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id)
            val original = if (Build.VERSION.SDK_INT >= 29 &&
                context.checkSelfPermission("android.permission.ACCESS_MEDIA_LOCATION") == PackageManager.PERMISSION_GRANTED
            ) MediaStore.setRequireOriginal(item) else item
            val exif = readExif(original) ?: if (original != item) readExif(item) else null
            if (exif != null) {
                val rotation = exif.getAttributeInt(ExifInterface.TAG_ORIENTATION, 0)
                if (rotation in 1..8) turned = rotation in 5..8
                if (width <= 0) width = exif.getAttributeInt("PixelXDimension", 0)
                if (height <= 0) height = exif.getAttributeInt("PixelYDimension", 0)
                exifDetails(exif, details)
            }
        }

        if (width > 0 && height > 0) {
            details["width"] = if (turned) height else width
            details["height"] = if (turned) width else height
        }
        return details
    }

    private fun readExif(item: Uri): ExifInterface? = try {
        resolver.openInputStream(item)?.use { ExifInterface(it) }
    } catch (_: Exception) {
        null // Android may redact the original or the file may have no readable EXIF.
    }

    @Suppress("DEPRECATION")
    private fun exifDetails(exif: ExifInterface, details: MutableMap<String, Any>) {
        for ((key, tag) in listOf("make" to ExifInterface.TAG_MAKE, "model" to ExifInterface.TAG_MODEL, "lens" to "LensModel")) {
            exif.getAttribute(tag)?.filter { !it.isISOControl() && Character.getType(it) != Character.FORMAT.toInt() }
                ?.trim()?.take(64)?.takeIf { it.isNotEmpty() }?.let { details[key] = it }
        }
        for ((key, tag) in listOf("iso" to ExifInterface.TAG_ISO_SPEED_RATINGS, "focal_length_35mm" to "FocalLengthIn35mmFilm")) {
            exif.getAttributeInt(tag, 0).takeIf { it > 0 }?.let { details[key] = it }
        }
        for ((key, tag) in listOf("f_number" to ExifInterface.TAG_F_NUMBER,
            "exposure_time" to ExifInterface.TAG_EXPOSURE_TIME, "focal_length" to ExifInterface.TAG_FOCAL_LENGTH)) {
            exif.getAttributeDouble(tag, 0.0).takeIf { it.isFinite() && it > 0 }?.let { details[key] = it }
        }
        val clock = exif.getAttribute(ExifInterface.TAG_DATETIME_ORIGINAL)
        if (clock != null && clock.length == 19 && (clock.take(4).toIntOrNull() ?: 0) in 1900..2199) {
            try {
                // Keep the camera clock as written, like the server.
                SimpleDateFormat("yyyy:MM:dd HH:mm:ss", Locale.ROOT).apply {
                    timeZone = TimeZone.getTimeZone("UTC")
                    isLenient = false
                }.parse(clock)?.let { details["taken_at"] = it.time }
            } catch (_: java.text.ParseException) {
                // Keep the MediaStore time.
            }
        }
        val point = FloatArray(2)
        if (exif.getLatLong(point) && point[0] in -90f..90f && point[1] in -180f..180f &&
            (point[0] != 0f || point[1] != 0f)) {
            details["lat"] = point[0].toDouble()
            details["lon"] = point[1].toDouble()
        }
    }

    fun read(call: MethodCall): Any {
        if (call.method == "mediaFolders") {
            val folders = linkedMapOf<String, Folder>()
            val newest = compareByDescending<Cover> { it.date }.thenByDescending { it.id }
            resolver.query(uri, arrayOf("_id", "bucket_id", "bucket_display_name", "media_type", "datetaken", "date_added"),
                visible, null, null)?.use { c ->
                while (c.moveToNext()) {
                    val bucket = c.getString(1) ?: ""
                    val folder = folders.getOrPut(bucket) { Folder(c.getString(2) ?: "") }
                    folder.count++
                    val date = c.getLong(4).takeIf { it > 0 } ?: c.getLong(5) * 1000L
                    val covers = folder.covers
                    if (covers.size < 4 || date >= covers.last().date) {
                        covers.add(Cover(c.getLong(0), c.getInt(3), date))
                        covers.sortWith(newest)
                        if (covers.size > 4) covers.removeAt(4)
                    }
                }
            }
            return folders.entries.sortedByDescending { it.value.covers.first().date }.map { (id, folder) ->
                listOf(id, folder.name, folder.count, folder.covers.map { listOf(it.id.toString(), it.kind == 3) })
            }
        }
        if (call.method == "mediaFolderCounts") return folderCounts(call)
        if (call.method == "mediaPresent") {
            val present = mutableMapOf<String, Long>()
            for (ids in call.argument<List<String>>("ids").orEmpty().chunked(400)) {
                val where = "$visible AND _id IN (" + ids.joinToString(",") { "?" } + ")"
                resolver.query(uri, arrayOf("_id", "_size"), where, ids.toTypedArray(), null)?.use { c ->
                    while (c.moveToNext()) present[c.getString(0)] = c.getLong(1)
                }
            }
            return present
        }
        // Which are in which album, all at once: asked for album by album, 9,000 photos took 25 seconds.
        if (call.method == "mediaAlbums") {
            val albums = mutableMapOf<String, MutableList<Long>>()
            resolver.query(uri, arrayOf("_id", "bucket_id"), visible, null, null)?.use { c ->
                while (c.moveToNext()) albums.getOrPut(c.getString(1) ?: "") { mutableListOf() }.add(c.getLong(0))
            }
            return albums.mapValues { it.value.toLongArray() }
        }
        // When each was last written to, by all that knows it: the gallery's own count of changes (Android 11 on), its
        // date in seconds, and the file itself, which a program may write to without the gallery hearing of it.
        if (call.method == "mediaTouched") {
            val touched = mutableMapOf<String, String>()
            val counted = Build.VERSION.SDK_INT >= 30
            for (ids in call.argument<List<String>>("ids").orEmpty().chunked(400)) {
                val where = "$visible AND _id IN (" + ids.joinToString(",") { "?" } + ")"
                resolver.query(uri, arrayOf("_id", "date_modified", "_data", if (counted) "generation_modified" else "_id"), where, ids.toTypedArray(), null)?.use { c ->
                    while (c.moveToNext()) {
                        val file = c.getString(2)?.let(::File)
                        touched[c.getString(0)] = "${c.getLong(1)}|${if (counted) c.getLong(3) else 0}|${file?.lastModified() ?: 0}|${file?.length() ?: 0}"
                    }
                }
            }
            return touched
        }

        val album = call.argument<String>("album")
        val video = call.argument<Boolean>("video")!!
        val limit = call.argument<Int>("limit")!!.coerceIn(1, 500)
        val before = call.argument<Number>("before")?.toLong()
        val last = call.argument<String>("last")
        // Some cameras omit the date taken. Merge two bounded queries so the fallback
        // date has the same order on every Android version, including across ties.
        val rows = mutableListOf<List<Any>>()
        for (taken in listOf(true, false)) {
            val date = if (taken) "datetaken" else "date_added"
            val unit = if (taken) 1L else 1000L
            val args = mutableListOf<String>()
            val where = buildString {
                append(visible)
                append(if (video) " AND media_type=3" else " AND media_type=1")
                append(if (taken) " AND datetaken>0" else " AND (datetaken IS NULL OR datetaken<=0)")
                if (album != null) {
                    if (album.isEmpty()) append(" AND bucket_id IS NULL")
                    else {
                        append(" AND bucket_id=?")
                        args.add(album)
                    }
                }
                if (before != null && last != null) {
                    if (before % unit == 0L) {
                        append(" AND ($date<? OR ($date=? AND _id<?))")
                        args.add((before / unit).toString())
                        args.add((before / unit).toString())
                        args.add(last)
                    } else {
                        append(" AND $date<=?")
                        args.add((before / unit).toString())
                    }
                }
            }
            val columns = arrayOf("_id", "_display_name", "_size", date, "mime_type", "bucket_id", "date_modified",
                if (video) "duration" else "_id")
            val order = "$date DESC, _id DESC"
            val cursor = if (Build.VERSION.SDK_INT >= 30) {
                resolver.query(uri, columns, Bundle().apply {
                    putString(ContentResolver.QUERY_ARG_SQL_SELECTION, where)
                    putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, args.toTypedArray())
                    putString(ContentResolver.QUERY_ARG_SQL_SORT_ORDER, order)
                    putInt(ContentResolver.QUERY_ARG_LIMIT, limit)
                }, null)
            } else {
                // Scoped storage on Android 10 rejects LIMIT in the sort string.
                val sort = if (Build.VERSION.SDK_INT == 29) order else "$order LIMIT $limit"
                resolver.query(uri, columns, where, args.toTypedArray(), sort)
            }
            cursor?.use { c ->
                var count = 0
                while (count++ < limit && c.moveToNext()) {
                    rows.add(listOf(c.getString(0), c.getString(1) ?: "", c.getLong(2), c.getLong(3) * unit,
                        c.getString(4) ?: "", c.getString(5) ?: "", c.getLong(6), if (video) c.getLong(7) else 0L))
                }
            }
        }
        return rows.sortedWith(compareByDescending<List<Any>> { it[3] as Long }
            .thenByDescending { (it[0] as String).toLong() }).take(limit)
    }

    // Count only assets whose receipt or queue state changed, on the same visible rows as the cards.
    private fun folderCounts(call: MethodCall): Map<String, List<Int>> {
        val counts = mutableMapOf<String, IntArray>()
        for (part in call.argument<List<List<Any?>>>("changes").orEmpty().chunked(400)) {
            val changes = part.associateBy { it[0] as String }
            val where = "$visible AND _id IN (" + part.joinToString(",") { "?" } + ")"
            resolver.query(uri, arrayOf("_id", "bucket_id", "_size"), where, changes.keys.toTypedArray(), null)?.use { c ->
                while (c.moveToNext()) {
                    val change = changes.getValue(c.getString(0))
                    val size = c.getLong(2)
                    val bucket = counts.getOrPut(c.getString(1) ?: "") { IntArray(2) }
                    for ((index, delta) in listOf(1 to -1, 3 to 1)) {
                        val receipt = (change[index] as? Number)?.toLong()
                        if (receipt != null && (receipt < 0 || receipt == size)) bucket[0] += delta
                        else if (change[index + 1] == true) bucket[1] += delta
                    }
                }
            }
        }
        return counts.mapValues { it.value.toList() }
    }
}
