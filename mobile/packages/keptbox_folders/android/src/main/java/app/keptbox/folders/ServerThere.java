package app.keptbox.folders;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.net.ConnectException;
import java.net.HttpURLConnection;
import java.net.NoRouteToHostException;
import java.net.Proxy;
import java.net.SocketTimeoutException;
import java.net.URL;
import java.net.UnknownHostException;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.BlockingQueue;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.Pattern;

/**
 * Whether the server answers now, asked with one small request and without Flutter. Android wants the notification of
 * urgent work before that work begins, so this has to be known before it is asked for; and away from home a run that could
 * only find out that nobody answers is not worth waking the whole app for (ADR 0031). It says nothing of who answers: the
 * run asks the server for its proof before it sends anything, as ever.
 */
final class ServerThere {
    private ServerThere() {}

    /** MAYBE: not to be told from here, as with a certificate this side does not know, or somebody there who takes long: the run finds out. */
    enum Says { YES, MAYBE, NO }

    private static final int MOST = 4096;
    // A Wi-Fi's sign-in page, or another device at that address, answers anything, often as a 200: the words have to be the server's own.
    private static final Pattern OWN = Pattern.compile("^\\s*\\{[^{}]*\"status\"\\s*:\\s*\"ok\"");

    /** All addresses at once; the first yes is enough. Never on the main thread. */
    static Says ask(List<String> addresses, long withinMs) {
        if (addresses == null || addresses.isEmpty()) return Says.MAYBE;
        BlockingQueue<Says> said = new LinkedBlockingQueue<>();
        List<HttpURLConnection> open = new ArrayList<>();
        AtomicInteger owe = new AtomicInteger(); // took the connection, and have not answered yet
        for (String address : addresses) {
            Thread t = new Thread(() -> said.add(one(address, (int) withinMs, open, owe)), "keptbox-there");
            t.setDaemon(true);
            t.start();
        }
        long end = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(withinMs);
        Says best = Says.NO;
        try {
            for (int i = 0; i < addresses.size(); i++) {
                Says s = said.poll(Math.max(0, end - System.nanoTime()), TimeUnit.NANOSECONDS);
                if (s == null) return owe.get() > 0 ? Says.MAYBE : best; // the time is over
                if (s == Says.YES) return s;
                if (s == Says.MAYBE) best = s;
            }
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            return Says.MAYBE;
        } finally {
            synchronized (open) {
                for (HttpURLConnection c : open) c.disconnect();
            }
        }
        return best;
    }

    private static Says one(String address, int withinMs, List<HttpURLConnection> open, AtomicInteger owe) {
        boolean connected = false;
        try {
            String base = address.replaceAll("/+$", "");
            // To the address itself, as the app's own connections: no proxy.
            HttpURLConnection c = (HttpURLConnection) new URL(base + "/api/v1/health").openConnection(Proxy.NO_PROXY);
            synchronized (open) {
                open.add(c);
            }
            c.setConnectTimeout(withinMs);
            c.setReadTimeout(withinMs);
            c.setInstanceFollowRedirects(false);
            c.setUseCaches(false);
            c.setRequestProperty("User-Agent", "KeptBox"); // Android's own names the phone, to whoever has that address elsewhere
            c.connect();
            connected = true;
            owe.incrementAndGet();
            int code = c.getResponseCode();
            if (code >= 300 && code < 400) return Says.MAYBE; // sent elsewhere, which may be the server, or a Wi-Fi's sign-in page
            if (code == 503) return Says.MAYBE; // the server, with its disk away, or a proxy in front of one that is off: the run finds out, and says it
            if (code != 200) return Says.NO; // also a proxy that answers for a server that is off
            try (InputStream in = c.getInputStream()) {
                return in != null && OWN.matcher(read(in)).find() ? Says.YES : Says.NO;
            }
        } catch (UnknownHostException | ConnectException | NoRouteToHostException e) {
            return Says.NO;
        } catch (SocketTimeoutException e) {
            return connected ? Says.MAYBE : Says.NO; // somebody is there, and slow
        } catch (Exception e) {
            return Says.MAYBE;
        } finally {
            if (connected) owe.decrementAndGet();
        }
    }

    private static String read(InputStream in) throws java.io.IOException {
        ByteArrayOutputStream all = new ByteArrayOutputStream();
        byte[] part = new byte[1024];
        for (int n; all.size() < MOST && (n = in.read(part)) > 0; ) all.write(part, 0, n);
        return new String(all.toByteArray(), StandardCharsets.UTF_8);
    }
}
