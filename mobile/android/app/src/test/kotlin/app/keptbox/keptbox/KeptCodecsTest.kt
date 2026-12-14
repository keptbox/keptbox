package app.keptbox.keptbox

import io.flutter.plugins.videoplayer.KeptCodecs
import org.junit.Assert.assertEquals
import org.junit.Test

class KeptCodecsTest {
    @Test fun theOldOmxDecodersGoLastEachSideInItsOrder() {
        // A phone's AV1 decoders, as Android lists them (from its log).
        val phone = listOf("OMX.MTK.VIDEO.DECODER.AV1", "OMX.MTK.VIDEO.DECODER.AV1.secure", "c2.android.av1.decoder")
        assertEquals(listOf("c2.android.av1.decoder", "OMX.MTK.VIDEO.DECODER.AV1", "OMX.MTK.VIDEO.DECODER.AV1.secure"), KeptCodecs.omxLast(phone) { it })
    }

    @Test fun aNewerPhonesHardwareDecoderStaysFirst() {
        val phone = listOf("c2.mtk.av1.decoder", "c2.android.av1.decoder", "OMX.vendor.av1.decoder")
        assertEquals(listOf("c2.mtk.av1.decoder", "c2.android.av1.decoder", "OMX.vendor.av1.decoder"), KeptCodecs.omxLast(phone) { it })
    }

    @Test fun nothingToMove() {
        assertEquals(emptyList<String>(), KeptCodecs.omxLast(emptyList<String>()) { it })
        assertEquals(listOf("OMX.only"), KeptCodecs.omxLast(listOf("OMX.only")) { it })
    }
}
