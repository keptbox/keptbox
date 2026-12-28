package app.keptbox.folders;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** The watching service is never stopped between being asked for and being there: Android ends the app for that (2026-12-27). */
public class WatchTurnTest {
    private final WatchTurn turn = new WatchTurn();

    @Test
    public void oneThatIsThereIsStopped() {
        turn.asked();
        assertTrue(turn.came());
        turn.asked(); // the settings were saved again: it is there already
        assertTrue(turn.ends());
        turn.went();
        assertTrue("nothing there: nothing on its way that could be hurt", turn.ends());
    }

    @Test
    public void oneOnItsWayComesFirstAndThenGoes() {
        turn.asked();
        assertFalse("not now", turn.ends());
        assertFalse("still not", turn.ends());
        assertFalse("it goes by itself", turn.came());
        turn.went();
        turn.asked();
        assertTrue("asked for anew, it stays", turn.came());
    }

    @Test
    public void wantedAgainBeforeItCameItStays() {
        turn.asked();
        assertFalse(turn.ends());
        turn.asked();
        assertTrue(turn.came());
        assertTrue(turn.ends());
    }

    @Test
    public void oneAskedForWhileTheLastOneStillGoesIsOnItsWay() {
        turn.asked();
        turn.came();
        assertTrue(turn.ends()); // Android was told; the old one hears it later
        turn.asked();
        assertFalse("the new one is on its way", turn.ends());
        turn.went(); // the old one is gone now
        turn.asked();
        assertTrue(turn.came());
    }

    @Test
    public void oneThatAndroidBringsBackByItselfStays() {
        assertTrue(turn.came());
        assertTrue(turn.ends());
    }
}
