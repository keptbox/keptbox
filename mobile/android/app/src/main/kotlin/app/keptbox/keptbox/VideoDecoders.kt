package app.keptbox.keptbox

import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.os.Build

/**
 * What the Logs page gets about a film that stays black (K539, K724): the phone's decoders for the
 * formats that cause trouble, and the player's lines without the one-per-buffer ones, which on some
 * phones are thousands a minute and pushed out the line naming the decoder.
 */
object VideoDecoders {
    private val wanted = Regex("CCodec|MediaCodec|Codec2|ACodec|MediaCodecRenderer|ExoPlayer|av01|vp09|OMX|Decoder")
    private val perBuffer = Regex(
        "queueInputBuffer|queueSecureInputBuffer|dequeueInputBuffer|dequeueOutputBuffer|onInputBufferAvailable|" +
            "onOutputBufferAvailable|releaseOutputBuffer|renderOutputBuffer|onWorkDone|BufferChannel|flushedWork|onInputBufferDone",
        RegexOption.IGNORE_CASE,
    )

    /** The lines worth reading, the newest [most] of them. */
    fun keep(lines: List<String>, most: Int = 60): List<String> = lines.filter { wanted.containsMatchIn(it) && !perBuffer.containsMatchIn(it) }.takeLast(most)

    /** A decoder's kind, by its name where Android is too old to say. */
    fun kind(name: String, software: Boolean?, hardware: Boolean?): String = when {
        software == true -> "software"
        hardware == true -> "hardware"
        name.startsWith("c2.android.") || name.startsWith("OMX.google.") -> "software"
        else -> "maker's"
    }

    fun list(): List<String> = try {
        val all = MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos.filter { !it.isEncoder }
        listOf("${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE}") +
            listOf("video/av01" to "AV1", "video/x-vnd.on2.vp9" to "VP9", "video/hevc" to "HEVC").map { (mime, label) ->
                val names = all.filter { info -> info.supportedTypes.any { it.equals(mime, ignoreCase = true) } }.map(::describe)
                "$label decoders, in Android's order: ${names.joinToString(", ").ifEmpty { "none" }}"
            }
    } catch (e: Exception) {
        listOf("decoders: ${e.javaClass.simpleName}")
    }

    private fun describe(info: MediaCodecInfo): String {
        val q = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q
        return "${info.name} (${kind(info.name, if (q) info.isSoftwareOnly else null, if (q) info.isHardwareAccelerated else null)})"
    }
}
