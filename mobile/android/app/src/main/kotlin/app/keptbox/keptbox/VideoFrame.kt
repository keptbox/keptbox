package app.keptbox.keptbox

import android.graphics.Bitmap
import android.media.MediaMetadataRetriever
import java.io.ByteArrayOutputStream
import kotlin.concurrent.thread
import kotlin.math.max

/** A picture of a video on the server. Android reads only the parts it needs, by byte ranges. */
object VideoFrame {
    private const val EDGE = 640

    fun take(url: String, headers: Map<String, String>, done: (ByteArray?) -> Unit) = grab(done) { it.setDataSource(url, headers) }

    /** The same of a file on this phone: a video being sealed into the vault. */
    fun takeFile(path: String, done: (ByteArray?) -> Unit) = grab(done) { it.setDataSource(path) }

    /**
     * Whether a file has pictures at all: a .webm or .mp4 can be sound alone, and the video player's
     * platform view crashes the app on one (it asks for the video format and gets none). Null when
     * Android cannot tell.
     */
    fun hasVideo(url: String?, path: String?, headers: Map<String, String>?, done: (Boolean?) -> Unit) {
        thread {
            val retriever = MediaMetadataRetriever()
            val answer = try {
                if (path != null) retriever.setDataSource(path) else retriever.setDataSource(url, headers ?: emptyMap())
                retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_HAS_VIDEO)?.let { it == "yes" } ?: false
            } catch (_: Exception) {
                null
            } finally {
                try {
                    retriever.release()
                } catch (_: Exception) {
                }
            }
            done(answer)
        }
    }

    private fun grab(done: (ByteArray?) -> Unit, source: (MediaMetadataRetriever) -> Unit) {
        thread {
            val retriever = MediaMetadataRetriever()
            val jpeg = try {
                source(retriever)
                // A second in: the very first frame of a clip is often black.
                val frame = retriever.getFrameAtTime(1_000_000, MediaMetadataRetriever.OPTION_CLOSEST_SYNC) ?: retriever.frameAtTime
                frame?.let(::encode)
            } catch (_: Exception) {
                null // a format Android cannot read: the file keeps its icon
            } finally {
                try {
                    retriever.release()
                } catch (_: Exception) {
                }
            }
            done(jpeg)
        }
    }

    private fun encode(frame: Bitmap): ByteArray {
        val longest = max(frame.width, frame.height)
        val small = if (longest <= EDGE) frame else Bitmap.createScaledBitmap(frame, frame.width * EDGE / longest, frame.height * EDGE / longest, true)
        return ByteArrayOutputStream().also { small.compress(Bitmap.CompressFormat.JPEG, 80, it) }.toByteArray()
    }
}
