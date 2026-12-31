package app.keptbox.keptbox

import android.Manifest
import android.app.PictureInPictureParams
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ComponentName
import android.graphics.Canvas
import android.content.ContentValues
import android.content.Intent
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.pdf.PdfDocument
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.CancellationSignal
import android.os.Environment
import android.os.ParcelFileDescriptor
import android.os.PersistableBundle
import android.print.PageRange
import android.print.PrintAttributes
import android.print.PrintDocumentAdapter
import android.print.PrintDocumentInfo
import android.print.PrintManager
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.util.Rational
import android.util.Size
import android.view.WindowManager
import androidx.annotation.RequiresApi
import androidx.core.content.FileProvider
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import com.ryanheise.audioservice.AudioServiceFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.nio.ByteBuffer
import kotlin.concurrent.thread

/**
 * Receives files from Android's share menu. Any app on the phone can call this activity, so
 * what it sends is not trusted. A file is copied under a random name of ours: the name
 * the sender gives never reaches the file system, only the screen and the upload's metadata.
 */
class MainActivity : AudioServiceFragmentActivity() {
    private var channel: MethodChannel? = null
    private var pendingSave: Pair<String, MethodChannel.Result>? = null // a file waiting for where it goes
    private var pendingPick: MethodChannel.Result? = null
    private var pendingSaveAll: Pair<List<Map<String, String?>>, MethodChannel.Result>? = null // several, for a folder
    private val shared = mutableListOf<Uri>()
    private var sharedText = false
    private var signInLink: String? = null
    private var pipOn = false // a film plays on screen and the small window was chosen (K722)
    private var pipRatio = Rational(16, 9)

    override fun onCreate(savedInstanceState: Bundle?) {
        Diagnostics.watch(this)
        super.onCreate(savedInstanceState)
        // A viewer hides the phone's bars. Android would otherwise take the strip around a camera hole
        // away from the app just then, which moves the picture.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            window.attributes = window.attributes.apply { layoutInDisplayCutoutMode = WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES }
        }
        // From the recent apps list Android hands back the old intent: that was sent already.
        if (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY == 0 && savedInstanceState == null) collect(intent)
    }

    // Android takes a small window only between 1:2.39 and 2.39:1.
    private fun pipShape(w: Int, h: Int): Rational {
        if (w <= 0 || h <= 0) return Rational(16, 9)
        val r = (w.toDouble() / h).coerceIn(0.42, 2.38)
        return Rational((r * 1000).toInt(), 1000)
    }

    @RequiresApi(Build.VERSION_CODES.O)
    private fun pipParams(): PictureInPictureParams? {
        if (!packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)) return null
        val b = PictureInPictureParams.Builder().setAspectRatio(pipRatio)
        // From Android 12 the phone makes the window itself on going home, smoothly.
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) b.setAutoEnterEnabled(pipOn).setSeamlessResizeEnabled(true)
        return b.build()
    }

    // Before Android 12 the window is asked for here, as one leaves for home.
    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (pipOn && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && Build.VERSION.SDK_INT < Build.VERSION_CODES.S) pipParams()?.let { runCatching { enterPictureInPictureMode(it) } }
    }

    override fun onPictureInPictureModeChanged(isInPictureInPictureMode: Boolean, newConfig: Configuration) {
        super.onPictureInPictureModeChanged(isInPictureInPictureMode, newConfig)
        if (!isInPictureInPictureMode) pipLeftAt = android.os.SystemClock.elapsedRealtime()
        guardScreen(isInPictureInPictureMode)
        channel?.invokeMethod("pipChanged", isInPictureInPictureMode)
    }

    // What is in the locked folder and the vault is kept out of screenshots and the recent apps list. Some phones
    // draw a window kept out of screenshots black as soon as it is small (the owner, 2026-12-23): the small window of
    // a film, which was chosen, goes without that; the recent apps list still shows nothing of it.
    private var secret = false
    private var hiddenInRecents = false // the app's lock

    private fun guardScreen(small: Boolean) {
        if (secret && !small) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        else window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
        if (Build.VERSION.SDK_INT >= 33) setRecentsScreenshotEnabled(!secret && !hiddenInRecents)
    }

    // The small window closed with its X (K1105): it leaves the small window and the app stops at once; made
    // big again, the app comes back instead. The film stops then, rather than going on unheard behind.
    private var pipLeftAt = 0L

    // Before the app is told that it is away: a film would hand its sound on then, and go on unheard behind.
    override fun onStop() {
        if (pipLeftAt != 0L && android.os.SystemClock.elapsedRealtime() - pipLeftAt < 1500) channel?.invokeMethod("pipClosed", null)
        pipLeftAt = 0L
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        collect(intent)
        channel?.invokeMethod(if (intent.action == OPEN_NODE || intent.action == DO) "openNode" else if (intent.action == Intent.ACTION_VIEW) "signInLink" else "shared", null)
    }

    // What another app sends must never be able to take this app down: whatever goes wrong
    // while reading it, it counts as nothing usable, and is written down.
    private fun collect(intent: Intent) {
        if (intent.action == DO) {
            openNode = ShareRules.todo(intent.getStringExtra("do"))?.let { mapOf("do" to it) }
            return
        }
        if (intent.action == OPEN_NODE) {
            // What it opens, with its name and kind: a folder's shortcut needs no server to open (K1305).
            openNode = ShareRules.nodeId(intent.getStringExtra("node"))?.let { mapOf("id" to it, "name" to intent.getStringExtra("name"), "dir" to (if (intent.hasExtra("dir")) intent.getBooleanExtra("dir", false) else null)) }
            return
        }
        if (intent.action == Intent.ACTION_VIEW) {
            signInLink = intent.dataString
            return
        }
        val uris = try {
            when (intent.action) {
                Intent.ACTION_SEND -> listOfNotNull(stream(intent))
                Intent.ACTION_SEND_MULTIPLE -> streams(intent)
                else -> return
            }
        } catch (e: Exception) {
            Diagnostics.note(this, "share: could not read the intent", e)
            emptyList()
        }
        shared.addAll(uris)
        if (uris.isEmpty()) sharedText = true
    }

    // The older calls on purpose: the typed ones of Android 13 can throw on what other apps
    // send, which is why AndroidX only uses them from Android 14 on.
    private fun stream(intent: Intent): Uri? =
        if (Build.VERSION.SDK_INT >= 34) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
        else @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_STREAM)

    private fun streams(intent: Intent): List<Uri> =
        (if (Build.VERSION.SDK_INT >= 34) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
        else @Suppress("DEPRECATION") intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)) ?: emptyList()

    private val tailnet by lazy { Tailnet(this) }

    override fun onPause() {
        tailnet.stop()
        super.onPause()
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        // The app may have been started long before this window (lib/window_opens.dart). Flutter hears of the phone's language as it
        // starts and while there is a window, but not of a change in between.
        flutterEngine.localizationPlugin.sendLocalesToFlutter(resources.configuration)
        tailnet.attach(MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "keptbox/tailnet"))
        channel = MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "keptbox/platform").apply {
            setMethodCallHandler { call, result ->
                when (call.method) {
                    "mediaAccess" -> result.success(PhoneLibrary(this@MainActivity).hasAccess())
                    "mediaThumb" -> PhoneLibrary.thumbnails.execute {
                        try {
                            val picture = PhoneLibrary(this@MainActivity).thumbnail(call)
                            runOnUiThread { result.success(picture) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error("media", "Cannot load this thumbnail", null) }
                        }
                    }
                    "mediaDetails" -> thread {
                        try {
                            val details = PhoneLibrary(this@MainActivity).details(call)
                            runOnUiThread { result.success(details) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error("media", "Cannot read photo details", null) }
                        }
                    }
                    "mediaPage", "mediaFolders", "mediaFolderCounts", "mediaPresent", "mediaTouched", "mediaAlbums" -> thread {
                        try {
                            val rows = PhoneLibrary(this@MainActivity).read(call)
                            runOnUiThread { result.success(rows) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error("media", "Cannot read the media library", null) }
                        }
                    }
                    "mediaDated" -> thread {
                        val done = PhoneLibrary(this@MainActivity).dated(call.argument<String>("asset")!!, call.argument<Number>("mtime")!!.toLong())
                        runOnUiThread { result.success(done) }
                    }
                    "mediaSynced" -> thread {
                        val done = PhoneLibrary(this@MainActivity).synced(call.argument<String>("asset")!!, call.argument<Boolean>("video") == true)
                        runOnUiThread { result.success(done) }
                    }
                    "takeShared" -> takeShared(result)
                    "launcherActions" -> launcherActions(call.arguments<Map<String, String>>() ?: emptyMap(), result)
                    // A film, a slideshow: nobody touches the phone meanwhile.
                    "keepAwake" -> {
                        if (call.arguments == true) window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) else window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                        result.success(null)
                    }
                    // As dark as the screen goes, or as the phone has it.
                    "dim" -> {
                        window.attributes = window.attributes.apply { screenBrightness = if (call.arguments == true) 0.01f else WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE }
                        result.success(null)
                    }
                    "takeOpenNode" -> {
                        result.success(openNode)
                        openNode = null
                    }
                    "addShortcut" -> addShortcut(call.argument<String>("id")!!, call.argument<String>("name")!!, call.argument<Boolean>("dir") == true, result)
                    "namelessShortcuts" -> {
                        namelessShortcuts(call.arguments as List<String>?)
                        result.success(null)
                    }
                    "printFile" -> printFile(call.argument<String>("path")!!, call.argument<String>("name")!!, call.argument<Boolean>("pdf") == true, result)
                    "sharedOpen" -> sharedOpen(Uri.parse(call.argument<String>("uri")), result)
                    "sharedRead" -> sharedRead(call.argument<Int>("key")!!, call.argument<Number>("offset")!!.toLong(), call.argument<Int>("count")!!, result)
                    "sharedClose" -> {
                        sharedClose(call.argument<Int>("key")!!)
                        result.success(null)
                    }
                    "copySecret" -> {
                        // The mark by its name, which has a constant only from Android 13 on; keyboards on older ones heed it too.
                        val clip = ClipData.newPlainText("", call.argument<String>("text")!!)
                        clip.description.extras = PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
                        getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
                        result.success(null)
                    }
                    "secureScreen" -> {
                        secret = call.arguments == true
                        guardScreen(Build.VERSION.SDK_INT >= Build.VERSION_CODES.N && isInPictureInPictureMode)
                        result.success(null)
                    }
                    "hideInRecents" -> {
                        // The app's lock: what was open does not show in the list of recent apps. Before Android 13
                        // only FLAG_SECURE could do that, which takes every screenshot away too.
                        hiddenInRecents = call.arguments == true
                        guardScreen(Build.VERSION.SDK_INT >= Build.VERSION_CODES.N && isInPictureInPictureMode)
                        result.success(null)
                    }
                    "takeSignInLink" -> {
                        result.success(signInLink)
                        signInLink = null
                    }
                    "openBrowser" -> {
                        val opened = try {
                            startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(call.arguments as String)))
                            true
                        } catch (e: Exception) {
                            false
                        }
                        result.success(opened)
                    }
                    "openStream" -> result.success(try {
                        val view = Intent(Intent.ACTION_VIEW).setDataAndType(Uri.parse(call.argument<String>("url")), call.argument<String>("type"))
                        startActivity(Intent.createChooser(view, null))
                        true
                    } catch (e: Exception) {
                        false
                    })
                    // The phone's own SHA-256, which has hardware help: a sealed file is checked against
                    // the server's hash of what it stored, instead of being read back.
                    "sha256File" -> thread {
                        try {
                            val digest = java.security.MessageDigest.getInstance("SHA-256")
                            File(call.argument<String>("path")!!).inputStream().use { input ->
                                val buffer = ByteArray(1 shl 20)
                                while (true) {
                                    val n = input.read(buffer)
                                    if (n < 0) break
                                    digest.update(buffer, 0, n)
                                }
                            }
                            val hex = digest.digest().joinToString("") { "%02x".format(it) }
                            runOnUiThread { result.success(hex) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error(e.javaClass.simpleName, null, null) }
                        }
                    }
                    "copySavedForShare" -> thread {
                        try {
                            val hash = copySavedForShare(call)
                            runOnUiThread { result.success(hash) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error(e.javaClass.simpleName, null, null) }
                        }
                    }
                    "vaultSeal", "vaultOpen" -> thread {
                        val key = call.argument<ByteArray>("key")!!
                        val id = call.argument<ByteArray>("id")!!
                        val size = call.argument<Number>("size")!!.toLong()
                        val from = call.argument<String>("from")!!
                        val to = call.argument<String>("to")!!
                        try {
                            if (call.method == "vaultSeal") VaultCipher.seal(from, to, key, id, size, call.argument<Number>("padded")?.toLong() ?: size)
                            else VaultCipher.open(from, to, key, id, size, call.argument<Number>("skip")!!.toLong())
                            runOnUiThread { result.success(null) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error(e.javaClass.simpleName, null, null) }
                        } finally {
                            key.fill(0)
                        }
                    }
                    "toJpeg" -> thread {
                        val png = call.argument<ByteArray>("png")!!
                        val picture = BitmapFactory.decodeByteArray(png, 0, png.size)
                        val out = ByteArrayOutputStream()
                        picture?.compress(Bitmap.CompressFormat.JPEG, 82, out)
                        runOnUiThread { result.success(if (picture == null) null else out.toByteArray()) }
                    }
                    "videoFrame" -> VideoFrame.take(call.argument("url")!!, call.argument("headers")!!) { frame ->
                        runOnUiThread { result.success(frame) }
                    }
                    "videoFrameFile" -> VideoFrame.takeFile(call.argument("path")!!) { frame ->
                        runOnUiThread { result.success(frame) }
                    }
                    "homeProof" -> {
                        HomeProof.install(call.argument("key"), call.argument("at") ?: emptyList())
                        result.success(null)
                    }
                    "deviceName" -> result.success("KeptBox Android (${Build.MANUFACTURER.replaceFirstChar { it.uppercase() }} ${Build.MODEL}; Android ${Build.VERSION.RELEASE})")
                    // The player's own lines about decoders, from this app's log only: why a film stays
                    // black on one phone and not on another (K537). No file names are in them.
                    "pip" -> {
                        pipOn = call.argument<Boolean>("on") == true
                        pipRatio = pipShape(call.argument<Int>("w") ?: 0, call.argument<Int>("h") ?: 0)
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) pipParams()?.let { runCatching { setPictureInPictureParams(it) } }
                        result.success(null)
                    }
                    "videoLog" -> thread {
                        val lines = try {
                            // Far back: the line naming the decoder comes at the start, before thousands of others.
                            val p = Runtime.getRuntime().exec(arrayOf("logcat", "-d", "-v", "time", "--pid=${android.os.Process.myPid()}", "-t", "30000"))
                            VideoDecoders.keep(p.inputStream.bufferedReader().readLines())
                        } catch (e: Exception) {
                            listOf("no log: ${e.javaClass.simpleName}")
                        }
                        val all = VideoDecoders.list() + lines
                        runOnUiThread { result.success(all.joinToString("\n")) }
                    }
                    "hasVideo" -> VideoFrame.hasVideo(call.argument("url"), call.argument("path"), call.argument("headers")) { answer ->
                        runOnUiThread { result.success(answer) }
                    }
                    "backgroundFree" -> result.success(BackgroundSettings.free(this@MainActivity))
                    "askBackgroundFree" -> { BackgroundSettings.ask(this@MainActivity); result.success(null) }
                    "hasMakerPage" -> result.success(BackgroundSettings.hasMakerPage())
                    "openAppPage" -> { BackgroundSettings.openAppPage(this@MainActivity); result.success(null) }
                    "openMakerPage" -> { BackgroundSettings.openMakerPage(this@MainActivity); result.success(null) }
                    "askIdentity" -> guarded(result) { lock.confirm(texts(call), overtaken = { result.error("lock", VaultLock.OVERTAKEN, null) }) { result.success(it) } }
                    "lockAvailable" -> result.success(lock.available())
                    "lockSeal" -> guarded(result) {
                        lock.seal(call.argument("key")!!, texts(call), { result.success(it) }, { result.error("lock", it, null) })
                    }
                    "lockOpen" -> guarded(result) {
                        lock.open(call.argument("iv")!!, call.argument("sealed")!!, texts(call), { result.success(it) }, { result.error("lock", it, null) })
                    }
                    "lockForget" -> guarded(result) {
                        lock.forget()
                        result.success(null)
                    }
                    "hasScreenLock" -> result.success(locked.hasScreenLock())
                    "openLockSettings" -> {
                        runCatching { startActivity(Intent(android.provider.Settings.ACTION_SECURITY_SETTINGS)) }
                        result.success(null)
                    }
                    "lockedSeal" -> guarded(result) {
                        locked.seal(call.argument("key")!!, texts(call), { result.success(it) }, { result.error("lock", it, null) })
                    }
                    "lockedOpen" -> guarded(result) {
                        locked.open(call.argument("iv")!!, call.argument("sealed")!!, call.argument<Boolean>("passed") == true, texts(call), { result.success(it) }, { result.error("lock", it, null) })
                    }
                    "savedThumbnail" -> savedThumbnail(call.argument("at")!!, result)
                    "shareTargets" -> thread {
                        try {
                            val targets = shareTargets(shareIntent(call))
                            runOnUiThread { result.success(targets) }
                        } catch (e: Exception) {
                            runOnUiThread { result.error("targets", "Could not list apps", null) }
                        }
                    }
                    "shareFiles" -> try {
                        shareFiles(call)
                        result.success(null)
                    } catch (e: Exception) {
                        result.error("share", "Could not open app", null)
                    }
                    "openSaved" -> result.success(openSaved(call.argument("at")!!, call.argument("mime")))
                    "savedFile" -> savedFile(call.argument("at")!!, result)
                    "openFile" -> result.success(openFile(call.argument("path")!!, call.argument("mime"), call.argument("allowText")))
                    "keepWorking" -> {
                        WorkService.keep(this@MainActivity, call.argument<Boolean>("on") ?: false, call.argument("title"), call.argument("text"))
                        result.success(null)
                    }
                    // Off the main thread: a big file in Downloads takes a while to go, and the app must not stop.
                    "deleteSaved" -> {
                        val at = call.argument<String>("at")!!
                        val size = call.argument<Number>("size")?.toLong() ?: 0
                        val saved = call.argument<Number>("when")?.toLong() ?: 0
                        thread {
                            val said = deleteSaved(at, size, saved)
                            runOnUiThread { result.success(said) }
                        }
                    }
                    // Android's own save dialog: the person chooses the folder and the name.
                    "saveAs" -> {
                        pendingSave?.second?.success(null) // an earlier one that never came back
                        pendingSave = Pair(call.argument<String>("path")!!, result)
                        val ask = Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                            .setType(FileType.toSave(call.argument("mime")))
                            .putExtra(Intent.EXTRA_TITLE, call.argument<String>("name"))
                        @Suppress("DEPRECATION")
                        startActivityForResult(ask, SAVE_AS)
                    }
                    // Asked first; what comes later goes there by itself.
                    "pickSaveTarget" -> {
                        pendingPick?.success(null)
                        pendingPick = result
                        val ask = Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                            .setType(FileType.toSave(call.argument("mime")))
                            .putExtra(Intent.EXTRA_TITLE, call.argument<String>("name"))
                        @Suppress("DEPRECATION")
                        startActivityForResult(ask, PICK_TARGET)
                    }
                    "pickSaveFolder" -> {
                        pendingPick?.success(null)
                        pendingPick = result
                        @Suppress("DEPRECATION")
                        startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT_TREE), PICK_FOLDER)
                    }
                    "copyToTarget" -> {
                        val path = call.argument<String>("path")!!
                        val target = android.net.Uri.parse(call.argument<String>("target")!!)
                        thread {
                            try {
                                contentResolver.openOutputStream(target)!!.use { out -> File(path).inputStream().use { it.copyTo(out, 1 shl 20) } }
                                runOnUiThread { result.success(null) }
                            } catch (e: Exception) {
                                runOnUiThread { result.error("save", e.javaClass.simpleName, null) }
                            }
                        }
                    }
                    // A folder is a document address from here on, tree or not.
                    "makeFolderIn" -> {
                        val folder = android.net.Uri.parse(call.argument<String>("folder")!!)
                        thread {
                            try {
                                val made = android.provider.DocumentsContract.createDocument(contentResolver, documentOf(folder), android.provider.DocumentsContract.Document.MIME_TYPE_DIR, call.argument<String>("name")!!)
                                runOnUiThread { result.success(made.toString()) }
                            } catch (e: Exception) {
                                runOnUiThread { result.error("save", e.javaClass.simpleName, null) }
                            }
                        }
                    }
                    "copyInto" -> {
                        val folder = android.net.Uri.parse(call.argument<String>("folder")!!)
                        val path = call.argument<String>("path")!!
                        thread {
                            try {
                                val target = android.provider.DocumentsContract.createDocument(contentResolver, documentOf(folder), FileType.toSave(call.argument("mime")), call.argument<String>("name")!!)
                                contentResolver.openOutputStream(target!!)!!.use { out -> File(path).inputStream().use { it.copyTo(out, 1 shl 20) } }
                                val address = if (android.provider.DocumentsContract.isTreeUri(folder))
                                    android.provider.DocumentsContract.buildDocumentUriUsingTree(folder, android.provider.DocumentsContract.getDocumentId(target))
                                else target
                                runOnUiThread { result.success(address.toString()) }
                            } catch (e: Exception) {
                                runOnUiThread { result.error("save", e.javaClass.simpleName, null) }
                            }
                        }
                    }
                    // Several files: Android asks for a folder, and each goes in under its own name.
                    "saveAllTo" -> {
                        pendingSaveAll?.second?.success(null)
                        pendingSaveAll = Pair(call.argument<List<Map<String, String?>>>("files")!!, result)
                        @Suppress("DEPRECATION")
                        startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT_TREE), SAVE_ALL)
                    }
                    // Up to Android 10 the app deletes photos itself. Asked on its own: what is to go is looked at again after the answer.
                    "mayDeleteMedia" -> withStorage(29) { result.success(mayWrite()) }
                    // From the phone for good: which are gone, and which stayed under another number.
                    "deleteMedia" -> {
                        val ids = call.argument<List<String>>("ids")!!
                        thread {
                            val said = if (mayWrite()) PhoneLibrary(this@MainActivity).delete(ids) else null
                            runOnUiThread { result.success(said) }
                        }
                    }
                    // Up to Android 9 a photo comes into the gallery only with the permission.
                    "mayAddMedia" -> withStorage(28) { result.success(Build.VERSION.SDK_INT > 28 || mayWrite()) }
                    "saveToDownloads" -> saveToDownloads(call.argument("path")!!, call.argument("name")!!, call.argument("mime"), result)
                    "lastCrash" -> result.success(Diagnostics.read(this@MainActivity))
                    "note" -> {
                        Diagnostics.noteText(this@MainActivity, call.arguments as String)
                        result.success(null)
                    }
                    "clearCrash" -> {
                        Diagnostics.clear(this@MainActivity)
                        result.success(null)
                    }
                    else -> result.notImplemented()
                }
            }
        }
    }

    private val lock by lazy { VaultLock(this) }
    private val locked by lazy { LockedLock(this, lock) }

    private fun texts(call: MethodCall) = VaultLock.Texts(call.argument("title")!!, call.argument("subtitle")!!, call.argument("cancel")!!)

    private fun guarded(result: MethodChannel.Result, work: () -> Unit) {
        try {
            work()
        } catch (e: Exception) {
            Diagnostics.note(this, "vault lock", e)
            result.error("lock", "failed", null)
        }
    }

    // Says at once what was shared: nothing is read yet, so a big file shows no less quickly than a small one.
    private fun takeShared(result: MethodChannel.Result) {
        val uris = shared.toList()
        val text = sharedText
        shared.clear()
        sharedText = false
        thread {
            // An exception on a thread of our own would end the app.
            val files = try {
                uris.mapNotNull(::describe)
            } catch (e: Throwable) {
                Diagnostics.note(this, "share: could not look at it", e)
                emptyList()
            }
            runOnUiThread { result.success(mapOf("files" to files, "text" to text, "refused" to uris.size - files.size)) }
        }
    }

    // By the name, and by whose it really is: a provider's name need not begin with the app's.
    private fun othersOwn(uri: Uri): Boolean {
        if (!ShareRules.acceptable(uri.scheme, uri.authority, packageName)) return false
        return packageManager.resolveContentProvider(uri.authority!!.substringAfterLast('@'), 0)?.packageName != packageName
    }

    private fun describe(uri: Uri): Map<String, Any?>? {
        if (!othersOwn(uri)) return null
        return mapOf("uri" to uri.toString(), "name" to (displayName(uri) ?: "shared file"), "size" to column(uri, OpenableColumns.SIZE), "mtime" to dateOf(uri))
    }

    // Each app answers its own columns, and may throw at one it does not know.
    private fun column(uri: Uri, name: String): Long? = try {
        contentResolver.query(uri, arrayOf(name), null, null, null)?.use { c ->
            val at = c.getColumnIndex(name)
            if (at >= 0 && c.moveToFirst() && !c.isNull(at)) c.getLong(at) else null
        }
    } catch (e: Exception) {
        null
    }

    /** When it was taken or last changed, in milliseconds, as far as the sending app says. */
    private fun dateOf(uri: Uri): Long? =
        column(uri, "datetaken")?.takeIf { it > 0 }
            ?: column(uri, "last_modified")?.takeIf { it > 0 }
            ?: column(uri, "date_modified")?.takeIf { it > 0 }?.let { it * 1000 }

    private var openNode: Map<String, Any?>? = null

    // Through Android, with the app's own icon: asks the launcher, and needs nothing of the file.
    private fun addShortcut(id: String, name: String, dir: Boolean, result: MethodChannel.Result) {
        if (!ShortcutManagerCompat.isRequestPinShortcutSupported(this)) return result.error("unsupported", "This phone's home screen does not take shortcuts.", null)
        val open = Intent(this, MainActivity::class.java).setAction(OPEN_NODE).putExtra("node", id).putExtra("name", name).putExtra("dir", dir)
        val shortcut = ShortcutInfoCompat.Builder(this, "node-$id")
            .setShortLabel(name.ifEmpty { "KeptBox" })
            .setIcon(IconCompat.createWithResource(this, R.mipmap.ic_launcher))
            .setIntent(open)
            .build()
        ShortcutManagerCompat.requestPinShortcut(this, shortcut, null)
        result.success(true)
    }

    // A shortcut the person put on the home screen carries a file's name, and an app cannot take one away from there: it stays, says KeptBox
    // and opens what it did, for who may. Of these files, or of all.
    private fun namelessShortcuts(nodes: List<String>?) {
        val pinned = ShortcutManagerCompat.getShortcuts(this, ShortcutManagerCompat.FLAG_MATCH_PINNED)
            .filter { it.id.startsWith("node-") && (nodes == null || it.id.removePrefix("node-") in nodes) }
        if (pinned.isEmpty()) return
        ShortcutManagerCompat.updateShortcuts(this, pinned.map {
            ShortcutInfoCompat.Builder(this, it.id)
                .setShortLabel("KeptBox")
                .setIcon(IconCompat.createWithResource(this, R.mipmap.ic_launcher))
                .setIntent(Intent(this, MainActivity::class.java).setAction(OPEN_NODE).putExtra("node", it.id.removePrefix("node-")).putExtra("name", "").putExtra("dir", it.intent.getBooleanExtra("dir", false)))
                .build()
        })
    }

    // What a long press on the app's icon offers, in the language of the app.
    private fun launcherActions(names: Map<String, String>, result: MethodChannel.Result) {
        val icons = mapOf("upload" to R.drawable.ic_do_upload, "search" to R.drawable.ic_do_search, "text" to R.drawable.ic_do_text)
        val list = names.entries.filter { it.key in icons }.mapIndexed { i, (what, name) ->
            ShortcutInfoCompat.Builder(this, "do-$what")
                .setShortLabel(name)
                .setIcon(IconCompat.createWithResource(this, icons.getValue(what)))
                .setIntent(Intent(this, MainActivity::class.java).setAction(DO).putExtra("do", what))
                .setRank(i)
                .build()
        }
        ShortcutManagerCompat.setDynamicShortcuts(this, list)
        result.success(null)
    }

    // Android's own print screen, with no library: it takes a PDF, so a picture becomes one page first.
    private fun printFile(path: String, name: String, pdf: Boolean, result: MethodChannel.Result) {
        thread {
            try {
                val file = if (pdf) File(path) else pictureAsPdf(path)
                runOnUiThread {
                    val printing = getSystemService(PRINT_SERVICE) as PrintManager
                    printing.print(name, FileToPrint(file, name), null)
                    result.success(true)
                }
            } catch (e: Exception) {
                Diagnostics.note(this, "print", e)
                runOnUiThread { result.error("print", e.message, null) }
            }
        }
    }

    private fun pictureAsPdf(path: String): File {
        val probe = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(path, probe)
        var sample = 1
        while (maxOf(probe.outWidth, probe.outHeight) / sample > 3000) sample *= 2
        val picture = BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample }) ?: throw IllegalStateException("not a picture")
        val page = if (picture.width > picture.height) 842 to 595 else 595 to 842 // A4, turned with the picture
        val scale = minOf(page.first.toFloat() / picture.width, page.second.toFloat() / picture.height)
        val document = PdfDocument()
        val sheet = document.startPage(PdfDocument.PageInfo.Builder(page.first, page.second, 1).create())
        sheet.canvas.translate((page.first - picture.width * scale) / 2, (page.second - picture.height * scale) / 2)
        sheet.canvas.scale(scale, scale)
        sheet.canvas.drawBitmap(picture, 0f, 0f, null)
        document.finishPage(sheet)
        val out = File(cacheDir, "print.pdf")
        out.outputStream().use { document.writeTo(it) }
        document.close()
        picture.recycle()
        return out
    }

    private class FileToPrint(val file: File, val name: String) : PrintDocumentAdapter() {
        override fun onLayout(oldAttributes: PrintAttributes?, newAttributes: PrintAttributes?, cancellation: CancellationSignal?, callback: LayoutResultCallback, extras: Bundle?) {
            callback.onLayoutFinished(PrintDocumentInfo.Builder(name).setContentType(PrintDocumentInfo.CONTENT_TYPE_DOCUMENT).build(), true)
        }

        override fun onWrite(pages: Array<out PageRange>?, destination: ParcelFileDescriptor, cancellation: CancellationSignal?, callback: WriteResultCallback) {
            try {
                file.inputStream().use { from -> FileOutputStream(destination.fileDescriptor).use { to -> from.copyTo(to) } }
                callback.onWriteFinished(arrayOf(PageRange.ALL_PAGES))
            } catch (e: Exception) {
                callback.onWriteFailed(e.message)
            }
        }
    }

    private class Opened(val descriptor: ParcelFileDescriptor?, val stream: FileInputStream, val size: Long, val copy: File?)

    private val opened = HashMap<Int, Opened>()
    private var nextOpened = 1

    // Read where it lies, not copied first: no waiting, and no second copy on a phone that is short of
    // room. Only what cannot say its size or be read at any place is copied (a pipe from another app).
    private fun sharedOpen(uri: Uri, result: MethodChannel.Result) {
        thread {
            try {
                if (!othersOwn(uri)) throw IllegalStateException("refused")
                val descriptor = contentResolver.openFileDescriptor(uri, "r") ?: throw IllegalStateException("no file")
                val entry = if (descriptor.statSize >= 0) {
                    Opened(descriptor, FileInputStream(descriptor.fileDescriptor), descriptor.statSize, null)
                } else {
                    descriptor.close()
                    val folder = File(cacheDir, "shared-in").apply { mkdirs() }
                    val copy = File.createTempFile("shared", null, folder) // the prefix needs three letters, or this throws
                    try {
                        val input = contentResolver.openInputStream(uri) ?: throw IllegalStateException("no stream")
                        input.use { from -> copy.outputStream().use { to -> from.copyTo(to) } }
                        Opened(null, FileInputStream(copy), copy.length(), copy)
                    } catch (e: Exception) {
                        copy.delete() // it may be what filled the phone
                        throw e
                    }
                }
                val key = synchronized(opened) { (nextOpened++).also { opened[it] = entry } }
                runOnUiThread { result.success(mapOf("key" to key, "size" to entry.size)) }
            } catch (e: Exception) {
                Diagnostics.note(this, "share: could not open a file", e)
                runOnUiThread { result.error("unreadable", e.message, null) }
            }
        }
    }

    private fun sharedRead(key: Int, offset: Long, count: Int, result: MethodChannel.Result) {
        thread {
            try {
                val entry = synchronized(opened) { opened[key] } ?: throw IllegalStateException("closed")
                val buffer = ByteBuffer.allocate(count)
                val channel = entry.stream.channel
                while (buffer.hasRemaining()) {
                    if (channel.read(buffer, offset + buffer.position()) < 0) break
                }
                val bytes = buffer.array().copyOf(buffer.position())
                runOnUiThread { result.success(bytes) }
            } catch (e: Exception) {
                Diagnostics.note(this, "share: could not read a file", e)
                runOnUiThread { result.error("unreadable", e.message, null) }
            }
        }
    }

    private fun sharedClose(key: Int) {
        val entry = synchronized(opened) { opened.remove(key) } ?: return
        try {
            entry.stream.close()
            entry.descriptor?.close()
        } catch (e: Exception) {
            // Closed already.
        }
        entry.copy?.delete()
    }

    // Who waits for the answer about the phone's storage.
    private val storageAsked = mutableListOf<() -> Unit>()

    /** Up to Android [last] this needs the storage permission: asked for the first time it does. [then] runs whatever the answer is. */
    private fun withStorage(last: Int, then: () -> Unit) {
        if (Build.VERSION.SDK_INT > last || mayWrite()) return then()
        storageAsked += then
        if (storageAsked.size == 1) requestPermissions(arrayOf(Manifest.permission.WRITE_EXTERNAL_STORAGE), ASK_STORAGE)
    }

    private fun mayWrite() = checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) == PackageManager.PERMISSION_GRANTED

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode != ASK_STORAGE) return
        val waiting = storageAsked.toList()
        storageAsked.clear()
        waiting.forEach { it() }
    }

    /** Before Android 10: a plain file in Downloads/KeptBox, or in the app's own Download folder when the person said no. */
    private fun saveAsFile(from: File, name: String): String {
        fun into(downloads: File?): File {
            val dir = File(downloads, "KeptBox").apply { mkdirs() }
            var file = uniqueIn(dir, name)
            while (!file.createNewFile()) file = uniqueIn(dir, name) // another of that name came in this moment: it is not ours
            try {
                from.inputStream().use { i -> file.outputStream().use { o -> i.copyTo(o) } } // into the one just made: never deleted and made anew
                return file
            } catch (e: Exception) {
                file.delete() // no half file left behind
                throw e
            }
        }
        if (mayWrite()) {
            try {
                @Suppress("DEPRECATION")
                val file = into(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS))
                MediaScannerConnection.scanFile(this, arrayOf(file.path), null, null) // the gallery and the file apps hear of it
                return file.path
            } catch (e: Exception) {
                Diagnostics.note(this, "download: not into Downloads", e)
            }
        }
        return into(getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS)).path
    }

    /** Into Downloads/KeptBox, where the phone's file manager finds it. */
    private fun saveToDownloads(path: String, name: String, mime: String?, result: MethodChannel.Result) = withStorage(28) {
        thread {
            val saved: String? = try {
                if (Build.VERSION.SDK_INT < 29) {
                    saveAsFile(File(path), name)
                } else {
                    val values = ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                        put(MediaStore.MediaColumns.MIME_TYPE, FileType.toSave(mime))
                        put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/KeptBox")
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    }
                    val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: throw IllegalStateException("no place in Downloads")
                    try {
                        contentResolver.openOutputStream(uri)!!.use { to -> File(path).inputStream().use { it.copyTo(to) } }
                        values.clear()
                        values.put(MediaStore.MediaColumns.IS_PENDING, 0)
                        contentResolver.update(uri, values, null, null)
                        uri.toString()
                    } catch (e: Exception) {
                        contentResolver.delete(uri, null, null) // no half file left behind
                        throw e
                    }
                }
            } catch (e: Exception) {
                Diagnostics.note(this, "download: could not save", e)
                null
            }
            runOnUiThread { result.success(saved) }
        }
    }

    private fun uniqueIn(dir: File, name: String): File {
        val base = name.substringBeforeLast('.')
        val ext = name.substringAfterLast('.', "")
        var file = File(dir, name)
        var n = 2
        while (file.exists()) {
            file = File(dir, if (ext.isEmpty()) "$base ($n)" else "$base ($n).$ext")
            n++
        }
        return file
    }

    private fun savedUri(at: String): Uri = if (at.startsWith("content:")) Uri.parse(at) else
        FileProvider.getUriForFile(this, "$packageName.saved", File(at))

    private fun copySavedForShare(call: MethodCall): String {
        val at = call.argument<String>("at")!!
        val target = File(call.argument<String>("path")!!).canonicalFile
        val root = File(cacheDir, "share-out").canonicalPath
        require(target.path.startsWith(root + File.separator) && target.name.endsWith(".part"))
        var left = call.argument<Number>("size")!!.toLong()
        val digest = java.security.MessageDigest.getInstance("SHA-256")
        val source = if (at.startsWith("content:")) {
            requireNotNull(contentResolver.openInputStream(Uri.parse(at)))
        } else File(at).inputStream()
        source.use { input ->
            target.outputStream().use { output ->
                val buffer = ByteArray(1 shl 20)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    left -= n
                    require(left >= 0)
                    output.write(buffer, 0, n)
                    digest.update(buffer, 0, n)
                }
                require(left == 0L)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    // A picture of a file in Downloads, by what Android knows. Null where it knows nothing.
    private fun savedThumbnail(at: String, result: MethodChannel.Result) {
        thread {
            val bytes = try {
                val bitmap = if (at.startsWith("content:") && Build.VERSION.SDK_INT >= 29) {
                    contentResolver.loadThumbnail(Uri.parse(at), Size(320, 320), null)
                } else {
                    BitmapFactory.decodeFile(at, BitmapFactory.Options().apply { inSampleSize = 4 })
                }
                bitmap?.let { b -> ByteArrayOutputStream().use { out -> b.compress(Bitmap.CompressFormat.JPEG, 80, out); out.toByteArray() } }
            } catch (e: Exception) {
                null
            }
            runOnUiThread { result.success(bytes) }
        }
    }

    private fun typeByEnding(ending: String): String? = android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(ending)

    private fun shareIntent(call: MethodCall): Intent {
        val names = call.argument<List<String>>("names")!!
        val types = call.argument<List<String?>>("types")!!
        val mimes = names.mapIndexed { i, name -> FileType.toOpen(types[i], name, ::typeByEnding) }
        return Intent(if (names.size == 1) Intent.ACTION_SEND else Intent.ACTION_SEND_MULTIPLE).setType(FileType.common(mimes))
    }

    private fun matching(send: Intent) =
        packageManager.queryIntentActivities(send, PackageManager.MATCH_DEFAULT_ONLY)
            .filter { it.activityInfo.exported && it.activityInfo.packageName != packageName }
            .distinctBy { ComponentName(it.activityInfo.packageName, it.activityInfo.name) }

    // Each app's icon drawn once while the app runs: drawing them all took most of a second (2026-12-20).
    private val shareIcons = HashMap<String, ByteArray>()

    private fun shareTargets(send: Intent) = matching(send).mapNotNull { info ->
        val activity = info.activityInfo
        val label = try {
            info.loadLabel(packageManager).toString()
        } catch (e: Exception) {
            return@mapNotNull null
        }
        val key = ComponentName(activity.packageName, activity.name).flattenToString()
        val icon = synchronized(shareIcons) { shareIcons[key] } ?: runCatching {
            val bitmap = Bitmap.createBitmap(96, 96, Bitmap.Config.ARGB_8888)
            info.loadIcon(packageManager).apply {
                setBounds(0, 0, 96, 96)
                draw(Canvas(bitmap))
            }
            ByteArrayOutputStream().apply { bitmap.compress(Bitmap.CompressFormat.PNG, 100, this) }.toByteArray()
        }.getOrNull()?.also { synchronized(shareIcons) { shareIcons[key] = it } }
        mapOf(
            "label" to label,
            "target" to ComponentName(activity.packageName, activity.name).flattenToString(),
            "icon" to icon
        )
    }

    private fun shareFiles(call: MethodCall) {
        val send = shareIntent(call)
        val items = call.argument<List<String>>("items")!!
        require(items.size == call.argument<List<String>>("names")!!.size)
        val target = call.argument<String>("target")
        if (target != null) {
            val component = requireNotNull(ComponentName.unflattenFromString(target))
            require(matching(send).any { it.activityInfo.packageName == component.packageName && it.activityInfo.name == component.className })
            send.component = component
        }
        val uris = ArrayList(items.map(::savedUri))
        if (uris.size == 1) send.putExtra(Intent.EXTRA_STREAM, uris.first())
        else send.putParcelableArrayListExtra(Intent.EXTRA_STREAM, uris)
        send.clipData = ClipData.newRawUri(null, uris.first()).apply {
            for (uri in uris.drop(1)) addItem(ClipData.Item(uri))
        }
        send.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        startActivity(if (target == null) Intent.createChooser(send, null) else send)
    }

    /**
     * A file of the app's own (fetched, kept, or out of the vault) to the app the person picks, through
     * Android's chooser. False when no app on the phone opens it.
     */
    private fun openFile(path: String, mime: String?, allowText: String?): Boolean = try {
        val file = File(path)
        val uri = FileProvider.getUriForFile(this, "$packageName.saved", file)
        val type = (if (file.extension.equals("apk", true)) APK else null)
            ?: FileType.toOpen(mime, file.name, ::typeByEnding)
        val view = Intent(Intent.ACTION_VIEW).setDataAndType(uri, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        if (type == APK) {
            installApk(view, allowText)
        } else if (view.resolveActivity(packageManager) == null && type != "*/*") {
            false
        } else {
            startActivity(Intent.createChooser(view, null))
            true
        }
    } catch (e: IllegalArgumentException) {
        Diagnostics.note(this, "open: not a file the app can hand over", e)
        false
    } catch (e: android.content.ActivityNotFoundException) {
        false
    }

    /**
     * An APK goes straight to Android's installer, which shows what it is and asks the person. The first
     * time Android asks whether KeptBox may offer apps to install: its page opens, and the person opens
     * the file again after allowing it.
     */
    private fun installApk(view: Intent, allowText: String?): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !packageManager.canRequestPackageInstalls()) {
            startActivity(Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:$packageName")))
            if (allowText != null) android.widget.Toast.makeText(this, allowText, android.widget.Toast.LENGTH_LONG).show()
            return true
        }
        startActivity(view)
        return true
    }

    /** False if the file is gone: the person deleted it, or the phone did. */
    private fun openSaved(at: String, mime: String?): Boolean = try {
        val uri = savedUri(at)
        contentResolver.openInputStream(uri)?.close() ?: throw IllegalStateException("gone")
        startActivity(Intent.createChooser(Intent(Intent.ACTION_VIEW).setDataAndType(uri, FileType.toOpen(mime, at, ::typeByEnding)).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION), null))
        true
    } catch (e: Exception) {
        false
    }

    /**
     * A path the app can read a saved file at, to show it itself. What it saved to Downloads is its own
     * and reads as a file; when Android will not give that (the app was installed again since), a copy
     * in the cache, cleared after a day. Null if the file is gone.
     */
    private fun savedFile(at: String, result: MethodChannel.Result) {
        thread {
            val path: String? = try {
                if (!at.startsWith("content:")) {
                    at.takeIf { File(it).canRead() }
                } else {
                    val uri = Uri.parse(at)
                    // A document provider can supply bytes, but only MediaStore supplies local paths.
                    val own = if (uri.authority == MediaStore.AUTHORITY) {
                        contentResolver.query(uri, arrayOf(MediaStore.MediaColumns.DATA), null, null, null)?.use { c ->
                            if (c.moveToFirst()) c.getString(0) else null
                        }
                    } else null
                    if (own != null && File(own).canRead()) {
                        own
                    } else {
                        contentResolver.openInputStream(uri)?.use { from ->
                            val dir = File(cacheDir, "opened").apply { mkdirs() }
                            val old = System.currentTimeMillis() - 24 * 3600 * 1000L
                            dir.listFiles()?.forEach { if (it.lastModified() < old) it.delete() }
                            val copy = File.createTempFile("saved-", null, dir)
                            try {
                                copy.outputStream().use { from.copyTo(it) }
                                copy.path
                            } catch (e: Exception) {
                                copy.delete()
                                throw e
                            }
                        }
                    }
                }
            } catch (e: Exception) {
                null
            }
            runOnUiThread { result.success(path) }
        }
    }

    /** "gone"; "stays": the phone did not let it go; "other": it is not KeptBox's any more, as another file in its place. A place
     *  in the phone's own list means that one file. A path means whatever lies there: it has to be as KeptBox left it. */
    private fun deleteSaved(at: String, size: Long, saved: Long): String {
        try {
            if (at.startsWith("content:")) {
                val uri = Uri.parse(at)
                if (android.provider.DocumentsContract.isDocumentUri(this, uri)) { // a place the person chose
                    return if (android.provider.DocumentsContract.deleteDocument(contentResolver, uri)) "gone" else "stays"
                }
                if (contentResolver.delete(uri, null, null) > 0) return "gone"
                val there = contentResolver.query(uri, null, null, null, null)?.use { it.count > 0 } ?: false
                return if (there) "stays" else "gone"
            }
            val file = File(at)
            if (!file.exists()) return "gone"
            if (size > 0 && file.length() != size || saved > 0 && Math.abs(file.lastModified() - saved) > 120_000) return "other"
            if (!file.delete()) return "stays"
            MediaScannerConnection.scanFile(this, arrayOf(at), null, null) // gone from the gallery too
            return "gone"
        } catch (e: java.io.FileNotFoundException) {
            return "gone"
        } catch (e: SecurityException) { // KeptBox was set up anew, or let out of that folder: it is the person's file now
            Diagnostics.note(this, "download: may not delete", e)
            return "other"
        } catch (e: Exception) {
            Diagnostics.note(this, "download: could not delete", e)
            return "stays"
        }
    }

    private fun displayName(uri: Uri): String? = try {
        contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        }
    } catch (e: Exception) {
        null
    }

    @Deprecated("The activity result API needs a ComponentActivity setup this one does not have.")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == SAVE_ALL) return savedAll(resultCode, data)
        if (requestCode == PICK_TARGET || requestCode == PICK_FOLDER) {
            val result = pendingPick ?: return
            pendingPick = null
            val picked = data?.data
            if (resultCode != RESULT_OK || picked == null) return result.success(null)
            // It may take long before the file has come.
            try {
                contentResolver.takePersistableUriPermission(picked, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
            } catch (_: Exception) {
                // Valid until the app ends, which is usually enough.
            }
            return result.success(picked.toString())
        }
        if (requestCode != SAVE_AS) return
        val (path, result) = pendingSave ?: return
        pendingSave = null
        val target = data?.data
        if (resultCode != RESULT_OK || target == null) return result.success(null)
        thread {
            try {
                contentResolver.openOutputStream(target)!!.use { out -> File(path).inputStream().use { it.copyTo(out, 1 shl 20) } }
                runOnUiThread { result.success(target.toString()) }
            } catch (e: Exception) {
                runOnUiThread { result.error("save", e.javaClass.simpleName, null) }
            }
        }
    }

    private fun documentOf(folder: android.net.Uri): android.net.Uri =
        if (android.provider.DocumentsContract.isTreeUri(folder) && !android.provider.DocumentsContract.isDocumentUri(this, folder))
            android.provider.DocumentsContract.buildDocumentUriUsingTree(folder, android.provider.DocumentsContract.getTreeDocumentId(folder))
        else folder

    private fun savedAll(resultCode: Int, data: Intent?) {
        val (files, result) = pendingSaveAll ?: return
        pendingSaveAll = null
        val tree = data?.data
        if (resultCode != RESULT_OK || tree == null) return result.success(null)
        thread {
            try {
                val folder = android.provider.DocumentsContract.buildDocumentUriUsingTree(tree, android.provider.DocumentsContract.getTreeDocumentId(tree))
                var done = 0
                for (f in files) {
                    val target = android.provider.DocumentsContract.createDocument(contentResolver, folder, FileType.toSave(f["mime"]), f["name"]!!) ?: continue
                    contentResolver.openOutputStream(target)!!.use { out -> File(f["path"]!!).inputStream().use { it.copyTo(out, 1 shl 20) } }
                    done++
                }
                runOnUiThread { result.success(done) }
            } catch (e: Exception) {
                runOnUiThread { result.error("save", e.javaClass.simpleName, null) }
            }
        }
    }

    companion object {
        private const val SAVE_AS = 7301
        private const val SAVE_ALL = 7302
        private const val PICK_TARGET = 7303
        private const val PICK_FOLDER = 7304
        private const val ASK_STORAGE = 7305
        private const val APK = "application/vnd.android.package-archive"
    }
}

private const val OPEN_NODE = "app.keptbox.keptbox.OPEN_NODE"
private const val DO = "app.keptbox.keptbox.DO" // a word of what to begin with; the quick settings tile sends it too
