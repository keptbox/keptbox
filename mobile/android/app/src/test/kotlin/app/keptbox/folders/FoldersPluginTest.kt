package app.keptbox.folders

import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

// The count of a listing going on and its Stop, as the app asks for them (K1702). Both once threw a
// ClassCastException on every call (String.valueOf took the uri for a char[]): the count stayed at 0 and
// Stop never reached a listing of thousands of files.
class FoldersPluginTest {
    private class Answer : MethodChannel.Result {
        var value: Any? = null
        var error: String? = null
        override fun success(result: Any?) { value = result }
        override fun error(code: String, message: String?, details: Any?) { error = code }
        override fun notImplemented() { error = "not implemented" }
    }

    private fun ask(plugin: FoldersPlugin, method: String, uri: String): Answer {
        val a = Answer()
        plugin.onMethodCall(MethodCall(method, mapOf("uri" to uri)), a)
        return a
    }

    private val uri = "content://com.android.externalstorage.documents/tree/primary%3AAndroid%2Fmedia%2Fcom.whatsapp%2FWhatsApp"

    @Test
    fun aListingGoingOnSaysHowFarItIs() {
        val plugin = FoldersPlugin()
        assertEquals(-1, ask(plugin, "listed", uri).value) // none going on
        plugin.listing[uri] = AtomicInteger(3120)
        val a = ask(plugin, "listed", uri)
        assertNull(a.error)
        assertEquals(3120, a.value)
    }

    @Test
    fun stopReachesTheListingGoingOn() {
        val plugin = FoldersPlugin()
        assertNull(ask(plugin, "stopListing", uri).error)
        assertTrue("none going on: nothing kept", plugin.stopped.isEmpty())
        plugin.listing[uri] = AtomicInteger(10)
        assertNull(ask(plugin, "stopListing", uri).error)
        assertTrue(plugin.stopped.contains(uri))
    }
}
