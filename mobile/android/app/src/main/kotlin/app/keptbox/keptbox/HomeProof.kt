package app.keptbox.keptbox

import java.io.IOException
import java.net.HttpURLConnection
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.ProxySelector
import java.net.Socket
import java.net.SocketAddress
import java.net.URI
import java.security.MessageDigest
import java.security.SecureRandom
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Android's players, and what takes a picture of a film, open their connections themselves, with the session in the headers. Over plain
 * http an address like 192.168.1.5 is on every network, so a song that goes on while the phone joins another Wi-Fi would hand the session
 * to whoever has it there. Before each new connection the system asks which proxy it is to go through. That is where whoever is at such an
 * address has to prove to be the server first (ADR 0113), as every connection of the app's own does (proven_line.dart). Each time:
 * on the same network, too, somebody can take the address in the middle of a film.
 */
class HomeProof(private val before: ProxySelector?) : ProxySelector() {
    private class Server(val key: ByteArray, val bases: Map<String, String>)

    @Volatile private var server: Server? = null

    /** [bases] are the server's addresses that anyone can have; [key] is what it proves itself with, null when that is not known. */
    fun of(key: String?, bases: List<String>) {
        server = if (key == null || bases.isEmpty()) null else Server(key.chunked(2).map { it.toInt(16).toByte() }.toByteArray(), bases.associateBy { place(URI(it)) })
    }

    override fun select(uri: URI): List<Proxy> {
        val at = server
        if (at != null && uri.scheme.equals("http", ignoreCase = true)) {
            at.bases[place(uri)]?.let {
                // Not an IOException, which the method may not throw: whoever opens the connection takes this as one that failed.
                if (!proves(it, at.key)) throw IllegalStateException("another device answers at the address of the server")
                return listOf(Proxy.NO_PROXY) // to the one who was asked, as the app's own connections
            }
        }
        return before?.select(uri) ?: listOf(Proxy.NO_PROXY)
    }

    override fun connectFailed(uri: URI, address: SocketAddress, e: IOException) {
        before?.connectFailed(uri, address, e)
    }

    companion object {
        private const val WITHIN = 10_000
        private var installed: HomeProof? = null

        /** Asks from now on. The system puts its own back when the proxy of the phone changes, so it is looked at each time. */
        @Synchronized
        fun install(key: String?, bases: List<String>) {
            val now = ProxySelector.getDefault()
            val mine = installed
            val asking = if (mine != null && now === mine) mine else HomeProof(now).also {
                ProxySelector.setDefault(it)
                installed = it
            }
            asking.of(key, bases)
        }

        private fun place(uri: URI) = "${uri.host.orEmpty().lowercase().trim('[', ']')}:${if (uri.port < 0) 80 else uri.port}"

        /** Whether the server is at [base], over a connection of its own: nothing secret goes out, and each question is new. */
        fun proves(base: String, key: ByteArray): Boolean = try {
            val uri = URI(base)
            val nonce = ByteArray(24).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
            val said = Socket(Proxy.NO_PROXY).use { s ->
                s.connect(InetSocketAddress(uri.host.trim('[', ']'), if (uri.port < 0) 80 else uri.port), WITHIN)
                s.soTimeout = WITHIN
                s.getOutputStream().write("GET ${uri.rawPath.orEmpty().trimEnd('/')}/api/v1/server/proof?nonce=$nonce HTTP/1.1\r\nHost: ${uri.rawAuthority}\r\nConnection: close\r\n\r\n".toByteArray())
                val all = java.io.ByteArrayOutputStream()
                val part = ByteArray(2048)
                val end = System.nanoTime() + WITHIN * 1_000_000L
                while (all.size() <= 8192 && System.nanoTime() < end) {
                    val n = s.getInputStream().read(part)
                    if (n < 0) break
                    all.write(part, 0, n)
                }
                if (all.size() > 8192) "" else all.toString("ISO-8859-1")
            }
            val mac = Mac.getInstance("HmacSHA256").apply { init(SecretKeySpec(key, "HmacSHA256")) }.doFinal("keptbox-home:$nonce".toByteArray())
            // 64 hex digits right after "proof", in an answer of any framing: nobody without the key can say them.
            val proof = Regex("\"proof\"\\s*:\\s*\"([0-9a-f]{64})\"").find(said)?.groupValues?.get(1)
            Regex("^HTTP/1\\.[01] ${HttpURLConnection.HTTP_OK}\\b").containsMatchIn(said) && proof != null &&
                MessageDigest.isEqual(proof.chunked(2).map { it.toInt(16).toByte() }.toByteArray(), mac)
        } catch (_: Exception) {
            false
        }
    }
}
