package app.keptbox.keptbox

import java.io.IOException
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.ProxySelector
import java.net.ServerSocket
import java.net.Socket
import java.net.SocketAddress
import java.net.URI
import java.net.URL
import java.util.concurrent.CopyOnWriteArrayList
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec
import kotlin.concurrent.thread
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class HomeProofTest {
    private val key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
    private val sessions = CopyOnWriteArrayList<String>()
    private val asked = CopyOnWriteArrayList<String>()
    private var real = true
    private lateinit var server: ServerSocket
    private val was = ProxySelector.getDefault()
    private lateinit var proof: HomeProof

    /** Android's own library for tests knows no server, so this one is by hand: one question for each connection. */
    private fun answer(s: Socket) = s.use {
        val lines = s.getInputStream().bufferedReader().lineSequence().takeWhile { it.isNotEmpty() }.toList()
        val (path, query) = lines.first().split(' ')[1].let { it.substringBefore('?') to it.substringAfter('?', "") }
        asked += path
        if (lines.any { it.startsWith("Authorization:", ignoreCase = true) }) sessions += path
        val said = if (!path.endsWith("/api/v1/server/proof")) "a film" else {
            val nonce = query.substringAfter("nonce=")
            val mac = Mac.getInstance("HmacSHA256").apply { init(SecretKeySpec(key.chunked(2).map { it.toInt(16).toByte() }.toByteArray(), "HmacSHA256")) }
            "{\"proof\":\"${if (real) mac.doFinal("keptbox-home:$nonce".toByteArray()).joinToString("") { "%02x".format(it) } else "f".repeat(64)}\"}\n"
        }
        s.getOutputStream().write("HTTP/1.1 200 OK\r\nContent-Length: ${said.length}\r\nConnection: close\r\n\r\n$said".toByteArray())
    }

    private val base get() = "http://127.0.0.1:${server.localPort}"

    /** As Android's player opens a film. */
    private fun play(at: String = base): String = (URL("$at/film").openConnection() as HttpURLConnection).run {
        setRequestProperty("Authorization", "Bearer secret")
        setRequestProperty("Connection", "close")
        inputStream.use { it.readBytes().decodeToString() }
    }

    @Before fun start() {
        server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        thread(isDaemon = true) {
            while (true) {
                val s = runCatching { server.accept() }.getOrNull() ?: break
                thread(isDaemon = true) { runCatching { answer(s) } }
            }
        }
        proof = HomeProof(was)
        ProxySelector.setDefault(proof)
        proof.of(key, listOf(base))
    }

    @After fun stop() {
        ProxySelector.setDefault(was)
        server.close()
    }

    @Test fun theServerIsAskedBeforeEachConnection() {
        repeat(3) { assertEquals("a film", play()) }
        assertEquals(3, asked.count { it.endsWith("/proof") })
        assertEquals(listOf("/film", "/film", "/film"), sessions)
    }

    /** On another network, or on the same one: somebody can take the address in the middle of a film. */
    @Test fun whoeverTakesTheAddressIsNotSentTheSession() {
        assertEquals("a film", play())
        sessions.clear()
        real = false
        repeat(2) { assertTrue(runCatching { play() }.isFailure) }
        assertEquals(emptyList<String>(), sessions)
        real = true
        assertEquals("a film", play())
    }

    /** Who was asked is who is sent the session: a proxy the phone's network has is not asked, and so not used for the server at home. */
    @Test fun theSessionGoesWhereTheProofCameFromAndNotThroughAProxy() {
        val other = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        val through = CopyOnWriteArrayList<String>()
        thread(isDaemon = true) {
            while (true) {
                val s = runCatching { other.accept() }.getOrNull() ?: break
                s.use { through += it.getInputStream().bufferedReader().readLine() ?: ""; it.getOutputStream().write("HTTP/1.1 200 OK\r\nContent-Length: 1\r\nConnection: close\r\n\r\nx".toByteArray()) }
            }
        }
        val proxy = Proxy(Proxy.Type.HTTP, InetSocketAddress("127.0.0.1", other.localPort))
        proof = HomeProof(object : ProxySelector() {
            override fun select(uri: URI) = listOf(proxy)
            override fun connectFailed(uri: URI, address: SocketAddress, e: IOException) {}
        })
        ProxySelector.setDefault(proof)
        proof.of(key, listOf(base))
        assertEquals("a film", play())
        assertEquals(emptyList<String>(), through)
        proof.of(null, listOf(base)) // nothing is known of the server: as the phone says
        assertEquals("x", play())
        other.close()
    }

    @Test fun nothingIsAskedOfOthersOrBeforeTheKeyIsKnown() {
        real = false
        proof.of(null, listOf(base))
        assertEquals("a film", play())
        proof.of(key, listOf("http://192.168.77.77:8044"))
        assertEquals("a film", play())
        assertEquals(0, asked.count { it.endsWith("/proof") })
    }

    @Test fun anAddressWithAPathIsAskedBelowIt() {
        proof.of(key, listOf("$base/kept"))
        assertEquals("a film", play("$base/kept"))
        assertTrue("/kept/api/v1/server/proof" in asked)
    }
}
