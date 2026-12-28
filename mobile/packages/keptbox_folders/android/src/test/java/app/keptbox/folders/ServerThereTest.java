package app.keptbox.folders;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import java.io.IOException;
import java.net.InetAddress;
import java.net.ServerSocket;
import java.net.Socket;
import java.net.SocketTimeoutException;
import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Collections;
import java.util.concurrent.atomic.AtomicReference;
import org.junit.Test;

/** Whether the server is there, asked before a run and its notification (the owner, 2026-12-27). */
public class ServerThereTest {
    private static final InetAddress HERE = InetAddress.getLoopbackAddress();

    /** Something that gives this answer to whoever comes, or none at all. */
    private static ServerSocket says(String answer, AtomicReference<String> asked) throws IOException {
        ServerSocket at = new ServerSocket(0, 5, HERE);
        Thread t = new Thread(() -> {
            while (true) {
                try {
                    Socket s = at.accept();
                    byte[] in = new byte[4096];
                    int n = s.getInputStream().read(in);
                    if (asked != null && n > 0) asked.set(new String(in, 0, n, StandardCharsets.UTF_8));
                    if (answer == null) continue; // held open, silent
                    s.getOutputStream().write(answer.getBytes(StandardCharsets.UTF_8));
                    s.close();
                } catch (IOException e) {
                    if (at.isClosed()) return;
                }
            }
        });
        t.setDaemon(true);
        t.start();
        return at;
    }

    private static String http(String status, String body) {
        return "HTTP/1.1 " + status + "\r\nContent-Length: " + body.length() + "\r\nConnection: close\r\n\r\n" + body;
    }

    private static String at(ServerSocket s) {
        return "http://127.0.0.1:" + s.getLocalPort();
    }

    private static ServerThere.Says ask(long within, String... addresses) {
        return ServerThere.ask(Arrays.asList(addresses), within);
    }

    private static String nobody() throws IOException {
        try (ServerSocket s = new ServerSocket(0, 5, HERE)) {
            return at(s);
        }
    }

    @Test
    public void theServersOwnWordsAreAYes() throws IOException {
        AtomicReference<String> asked = new AtomicReference<>();
        try (ServerSocket s = says(http("200 OK", "{\"status\":\"ok\"}"), asked); ServerSocket away = says(http("503 Service Unavailable", "{\"status\":\"error\",\"storage\":\"offline\"}"), null)) {
            assertEquals(ServerThere.Says.YES, ask(3000, at(s) + "/"));
            assertTrue(asked.get(), asked.get().startsWith("GET /api/v1/health HTTP/1.1\r\n"));
            assertTrue("nothing of the sign-in goes along", !asked.get().toLowerCase().contains("authorization") && !asked.get().toLowerCase().contains("cookie"));
            assertTrue("nor which phone this is, to whoever has that address elsewhere: " + asked.get(), asked.get().contains("User-Agent: KeptBox\r\n"));
            assertEquals("it answers, and says that its disk is away: nothing can go, so nothing shows itself before a run has seen to it", ServerThere.Says.MAYBE, ask(3000, at(away)));
        }
    }

    @Test
    public void nobodyAndAnotherPageAreANo() throws IOException {
        assertEquals(ServerThere.Says.NO, ask(3000, nobody()));
        try (ServerSocket signIn = says(http("200 OK", "<html>\"status\": \"sign in to this Wi-Fi\"</html>"), null);
             ServerSocket sent = says("HTTP/1.1 302 Found\r\nLocation: http://127.0.0.1:1/\r\nContent-Length: 0\r\n\r\n", null);
             ServerSocket other = says(http("200 OK", "{\"device\":\"router\"}"), null)) {
            assertEquals("a Wi-Fi's sign-in page", ServerThere.Says.NO, ask(3000, at(signIn)));
            assertEquals("sent elsewhere, perhaps to the server", ServerThere.Says.MAYBE, ask(3000, at(sent)));
            assertEquals("another device at the home address", ServerThere.Says.NO, ask(3000, at(other)));
            try (ServerSocket full = takesNoMore()) {
                assertEquals("and at the other address nobody: the device has had its say", ServerThere.Says.NO, ask(700, at(other), at(full)));
            }
        }
        for (String words : new String[] {"{\"status\":\"login required\"}", "{\"status\":\"error\"}", "{\"status\":\"okay\"}", "{\"data\":{\"status\":\"ok\"}}", "[\"status\",\"ok\"]", "\"status\":\"ok\"", ""}) {
            try (ServerSocket s = says(http("200 OK", words), null)) {
                assertEquals("words of others: " + words, ServerThere.Says.NO, ask(3000, at(s)));
            }
        }
        try (ServerSocket proxy = says(http("502 Bad Gateway", "{\"status\":\"502\"}"), null)) {
            assertEquals("a proxy answers for a server that is off", ServerThere.Says.NO, ask(3000, at(proxy)));
        }
    }

    @Test
    public void oneOfTwoIsEnoughAndTheSilentOneHoldsNothingUp() throws IOException {
        try (ServerSocket silent = says(null, null); ServerSocket s = says(http("200 OK", "{\"status\":\"ok\"}"), null)) {
            long began = System.nanoTime();
            assertEquals(ServerThere.Says.YES, ask(5000, at(silent), at(s)));
            assertTrue("it did not wait for the silent one", System.nanoTime() - began < 2_000_000_000L);
            assertEquals(ServerThere.Says.YES, ask(5000, nobody(), at(s)));
        }
    }

    @Test
    public void silenceEndsInTime() throws IOException {
        try (ServerSocket silent = says(null, null)) {
            long began = System.nanoTime();
            assertEquals("somebody is there, and takes long", ServerThere.Says.MAYBE, ask(700, at(silent)));
            assertEquals(ServerThere.Says.MAYBE, ask(700, nobody(), at(silent)));
            assertTrue(System.nanoTime() - began < 2_000_000_000L);
        }
    }

    @Test
    public void whatCannotBeToldIsLeftToTheRun() throws IOException {
        assertEquals("no address known", ServerThere.Says.MAYBE, ServerThere.ask(Collections.emptyList(), 1000));
        assertEquals(ServerThere.Says.MAYBE, ServerThere.ask(null, 1000));
        assertEquals("not an address", ServerThere.Says.MAYBE, ask(1000, "kept"));
        try (ServerSocket plain = says(http("400 Bad Request", "no"), null)) {
            assertEquals("a certificate this side does not take", ServerThere.Says.MAYBE, ask(3000, "https://127.0.0.1:" + plain.getLocalPort()));
        }
    }

    @Test
    public void anAnswerWithoutEndIsNotReadToItsEnd() throws IOException {
        StringBuilder long_ = new StringBuilder("{\"a\":\"");
        for (int i = 0; i < 200_000; i++) long_.append('x');
        try (ServerSocket s = says(http("200 OK", long_ + "\",\"status\":\"ok\"}"), null)) {
            assertEquals(ServerThere.Says.NO, ask(3000, at(s)));
        }
    }

    /** To connect there takes until the time is over, as at an address that nobody has. */
    private static ServerSocket takesNoMore() throws IOException {
        ServerSocket s = new ServerSocket(0, 1, InetAddress.getByName("127.0.0.1"));
        for (int i = 0; i < 8; i++) {
            try {
                new Socket().connect(s.getLocalSocketAddress(), 150);
            } catch (SocketTimeoutException e) {
                return s;
            }
        }
        throw new AssertionError("it still takes connections");
    }
}
