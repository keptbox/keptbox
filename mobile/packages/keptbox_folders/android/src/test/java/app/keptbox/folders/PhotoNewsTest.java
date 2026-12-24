package app.keptbox.folders;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/** What of the gallery's changes starts a run (the owner, 2026-12-23: it looked through every album all the time). */
public class PhotoNewsTest {
    private final Map<String, List<String>> camera = Collections.singletonMap("1", Collections.singletonList("55"));

    @Test
    public void onlyAnAlbumThatIsBackedUp() {
        Set<String> chosen = new HashSet<>(Collections.singletonList("1")), other = new HashSet<>(Collections.singletonList("2"));
        assertTrue(PhotoNews.touches(camera, chosen));
        assertFalse(PhotoNews.touches(camera, other));
        assertFalse(PhotoNews.touches(camera, Collections.emptySet()));
        assertTrue("all are backed up", PhotoNews.touches(camera, null));
        assertFalse(PhotoNews.touches(Collections.emptyMap(), null));
    }

    @Test
    public void whatCannotBeToldIsLookedAt() {
        assertTrue(PhotoNews.touches(null, Collections.emptySet()));
        assertTrue(PhotoNews.touches(null, null));
    }

    @Test
    public void allOfThemOnceAWeek() {
        long now = 1_800_000_000_000L;
        assertFalse(PhotoNews.weekOver(now - PhotoNews.WEEK_MS + 1, now));
        assertTrue(PhotoNews.weekOver(now - PhotoNews.WEEK_MS, now));
        assertTrue("never", PhotoNews.weekOver(0, now));
        assertTrue("the clock was set back", PhotoNews.weekOver(now + 5000, now));
    }

    @Test
    public void theQuietOnesShowNothing() {
        for (String quiet : new String[] {"check", BackupTriggers.FOUND, BackupTriggers.WEEK, BackupTriggers.SERVER}) assertTrue(quiet, BackupTriggers.isCheck(quiet));
        for (String loud : new String[] {"photo", "charger", "wifi", "button"}) assertFalse(loud, BackupTriggers.isCheck(loud));
    }
}
