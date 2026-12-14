package app.keptbox.keptbox

import org.junit.Assert.assertEquals
import org.junit.Test

class VideoDecodersTest {
    @Test fun perBufferLinesGoTheDecodersNameStays() {
        val name = "11-14 10:00:00.100 D/CCodec: allocate(c2.mtk.av1.decoder)"
        val lines = listOf(name) +
            List(5000) { "11-14 10:00:01.$it D/MediaCodec: [c2.mtk.av1.decoder] queueInputBuffer: size=$it" } +
            List(5000) { "11-14 10:00:02.$it D/CCodecBufferChannel: [c2.mtk.av1.decoder#1] onWorkDone" } +
            listOf("11-14 10:00:03.000 I/ExoPlayerImpl: Release", "11-14 10:00:03.100 D/Choreographer: frame")
        assertEquals(listOf(name, "11-14 10:00:03.000 I/ExoPlayerImpl: Release"), VideoDecoders.keep(lines))
    }

    @Test fun theNewestAreKept() {
        val lines = List(100) { "D/CCodec: line $it" }
        assertEquals(List(60) { "D/CCodec: line ${it + 40}" }, VideoDecoders.keep(lines))
    }

    @Test fun aDecodersKind() {
        assertEquals("software", VideoDecoders.kind("c2.android.av1.decoder", null, null))
        assertEquals("software", VideoDecoders.kind("OMX.google.vp9.decoder", null, null))
        assertEquals("maker's", VideoDecoders.kind("c2.mtk.av1.decoder", null, null))
        assertEquals("hardware", VideoDecoders.kind("c2.mtk.av1.decoder", false, true))
        assertEquals("software", VideoDecoders.kind("c2.dav1d.av1.decoder", true, false))
    }
}
