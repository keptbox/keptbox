package app.keptbox.folders;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** When a run in the background shows itself (the owner, 2026-12-21: "Getting the backup ready", away from home). */
public class SendRulesTest {
    @Test
    public void atHomeANewPhotoIsUrgentAndShown() {
        assertTrue(SendRules.urgent(false, false));
        assertTrue(SendRules.showsAtOnce(false, false, 30, false));
        assertTrue(SendRules.showsAtOnce(false, false, 34, true));
    }

    @Test
    public void afterOneThatCouldNotReachTheServerTheNextIsQuiet() {
        assertFalse(SendRules.urgent(false, true)); // urgent work must show itself below Android 12
        assertFalse(SendRules.showsAtOnce(false, true, 30, false));
        assertFalse(SendRules.showsAtOnce(false, true, 34, true));
    }

    @Test
    public void aQuietOneThatGotThroughShowsItself() {
        assertTrue(SendRules.showsWhenItBegins(true, 30, false));
        assertTrue(SendRules.showsWhenItBegins(true, 34, true));
        assertFalse(SendRules.showsWhenItBegins(false, 30, false)); // it is shown already
    }

    /** Photos taken outside, the server out of reach: at home they go as Wi-Fi comes on, not up to an hour later (2026-12-25). */
    @Test
    public void afterOneThatCouldNotReachTheServerTheNextWifiIsListenedFor() {
        assertEquals(SendRules.Listen.WIFI, SendRules.listens(false, true, false));
        assertEquals("on one where it does not answer, that has to be left first", SendRules.Listen.LEAVING_WIFI, SendRules.listens(false, true, true));
        assertEquals("nothing waits: the phone is not woken", SendRules.Listen.NOTHING, SendRules.listens(false, false, false));
        assertEquals(SendRules.Listen.NOTHING, SendRules.listens(false, false, true));
        assertEquals("what waits for Wi-Fi by its settings", SendRules.Listen.WIFI, SendRules.listens(true, false, false));
        assertEquals(SendRules.Listen.WIFI, SendRules.listens(true, true, true));
    }

    @Test
    public void whatStartsByItselfSparesTheBattery() {
        assertEquals("waits: battery low", SendRules.rests(false, 15, false, false));
        assertEquals("waits: battery saver", SendRules.rests(false, 60, true, false));
        assertNull(SendRules.rests(false, 16, false, false));
        assertNull("the charger ends both", SendRules.rests(true, 5, true, false));
        assertNull("not known", SendRules.rests(false, -1, false, false));
        assertNull("asked for by hand", SendRules.rests(false, 60, true, true));
        assertEquals("nearly empty it waits all the same", "waits: battery low", SendRules.rests(false, 5, true, true));
    }

    @Test
    public void theRegularCheckStaysQuiet() {
        assertFalse(SendRules.urgent(true, false));
        assertFalse(SendRules.showsAtOnce(true, false, 30, true));
    }

    @Test
    public void whereAndroidForbidsItNothingIsAsked() {
        assertFalse(SendRules.showsAtOnce(false, false, 31, false));
        assertFalse(SendRules.showsWhenItBegins(true, 31, false));
    }
}
