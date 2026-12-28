package app.keptbox.folders;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

import java.util.Locale;
import org.junit.Test;

/** When a run in the background shows itself (the owner, 2026-12-21: "Getting the backup ready", away from home). */
public class SendRulesTest {
    @Test
    public void atHomeANewPhotoIsUrgentAndShown() {
        SendRules.How how = SendRules.how(ServerThere.Says.YES, false, false, false);
        assertEquals(SendRules.How.SHOWN, how);
        assertTrue(SendRules.urgent(false, how, false, 30));
        assertTrue(SendRules.urgent(false, how, false, 34));
        assertTrue(SendRules.showsAtOnce(false, false, 30, false));
        assertTrue(SendRules.showsAtOnce(false, false, 34, true));
    }

    @Test
    public void afterOneThatCouldNotReachTheServerTheNextIsQuiet() {
        SendRules.How how = SendRules.how(ServerThere.Says.MAYBE, false, true, false);
        assertEquals(SendRules.How.QUIET, how);
        assertFalse(SendRules.urgent(false, how, true, 30)); // urgent work must show itself below Android 12
        assertFalse(SendRules.urgent(false, how, true, 34));
        assertFalse(SendRules.showsAtOnce(false, true, 30, false));
        assertFalse(SendRules.showsAtOnce(false, true, 34, true));
    }

    /** The first photo after leaving home still showed "Getting the backup ready", for half a minute (the owner, 2026-12-27). */
    @Test
    public void theFirstPhotoAwayFromHomeShowsNothingEither() {
        SendRules.How how = SendRules.how(ServerThere.Says.NO, false, false, false);
        assertEquals("a run makes sure, and says nothing", SendRules.How.QUIET, how);
        assertFalse("below Android 12 urgent work shows itself", SendRules.urgent(false, how, false, 30));
        assertTrue("from Android 12 on it does not, and loses no time", SendRules.urgent(false, how, false, 31));
        assertFalse(SendRules.showsAtOnce(false, true, 34, true));
    }

    @Test
    public void whileTheServerIsKnownToBeAwayNothingIsStarted() {
        for (boolean check : new boolean[] {false, true}) {
            assertEquals(SendRules.How.NOT, SendRules.how(ServerThere.Says.NO, check, true, false));
            assertEquals("once in a while a run makes sure", SendRules.How.QUIET, SendRules.how(ServerThere.Says.NO, check, true, true));
            assertEquals("not to be told, or no network: a run finds out, when there is one", SendRules.How.QUIET, SendRules.how(ServerThere.Says.MAYBE, check, true, false));
        }
        assertEquals("there again: at once", SendRules.How.SHOWN, SendRules.how(ServerThere.Says.YES, false, true, false));
        for (boolean away : new boolean[] {false, true}) for (boolean overdue : new boolean[] {false, true}) for (ServerThere.Says says : ServerThere.Says.values()) {
            assertEquals("shown only when the server said yes: " + says, says == ServerThere.Says.YES, SendRules.how(says, false, away, overdue) == SendRules.How.SHOWN);
        }
    }

    @Test
    public void newPhotosForWifiOnlyWakeNothingOnMobileData() {
        assertTrue(SendRules.waitsForWifi(true, false, false));
        assertFalse(SendRules.waitsForWifi(true, false, true));
        assertFalse("something may go on mobile data", SendRules.waitsForWifi(true, true, false));
        assertFalse("something else is due", SendRules.waitsForWifi(false, false, false));
    }

    /** A Samsung sent new photos later than a Xiaomi, though free of battery limits (the owner, 2026-12-27). */
    @Test
    public void aPhoneWhoseJobsComeLateIsNoticed() {
        assertFalse("the usual", SendRules.late(12, false));
        assertTrue(SendRules.late(21, false));
        assertTrue(SendRules.late(3600, false));
        assertFalse("it was off, or its clock was set", SendRules.late(20 * 3600, false));
        assertFalse(SendRules.late(-500, false));
        assertFalse("held back on purpose", SendRules.late(600, true));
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
        assertEquals(SendRules.Listen.WIFI, SendRules.listens(true, true, false));
        assertEquals("on one that does not lead to the server it was put off for an hour, and coming home was not heard", SendRules.Listen.LEAVING_WIFI, SendRules.listens(true, true, true));
        assertEquals("it came just as the run stopped for want of it: at once", SendRules.Listen.WIFI, SendRules.listens(true, false, true));
    }

    /** Taken on mobile data, for Wi-Fi only: the run stopped, and on Wi-Fi nobody asked for its photos any more (2026-12-27). */
    @Test
    public void whatStoppedForWantOfWifiGoesOnThere() {
        assertEquals("something waited for Wi-Fi", SendRules.waits(false, false, false, false, true, true));
        assertNull("not before", SendRules.waits(false, false, false, false, true, false));
        assertNull("Wi-Fi alone starts nothing", SendRules.waits(false, false, false, false, false, true));
        assertEquals("something was left", SendRules.waits(false, true, false, false, true, false));
        assertEquals("the set time has passed", SendRules.waits(true, true, true, true, true, true));
        assertEquals("stopped until the charger came", SendRules.waits(false, false, true, true, false, false));
        assertNull("stopped by the person", SendRules.waits(false, false, true, false, false, true));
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
        for (ServerThere.Says says : ServerThere.Says.values()) {
            assertEquals(SendRules.How.QUIET, SendRules.how(says, true, false, false));
            assertFalse(SendRules.urgent(true, SendRules.How.QUIET, false, 34));
        }
        assertFalse(SendRules.showsAtOnce(true, false, 30, true));
    }

    @Test
    public void whereAndroidForbidsItNothingIsAsked() {
        assertFalse(SendRules.showsAtOnce(false, false, 31, false));
        assertFalse(SendRules.showsWhenItBegins(true, 31, false));
    }

    /** Free of battery limits it still sent new photos late: there the app listens itself from the first photo on (the owner's Samsung, 2026-12-27). */
    @Test
    public void onSomeMakersPhonesTheAppListensItself() {
        assertTrue(SendRules.listensItself(true, true, "samsung", false));
        assertFalse("Android's jobs do it", SendRules.listensItself(true, true, "Google", false));
        assertFalse(SendRules.listensItself(true, true, null, false));
        assertTrue("until they were late", SendRules.listensItself(true, true, "Google", true));
        assertTrue("battery limits apply", SendRules.listensItself(true, false, "Google", false));
        assertFalse("at set times nobody waits for a photo", SendRules.listensItself(false, true, "samsung", true));
        assertTrue(SendRules.listensItself(false, false, "samsung", false));
        Locale was = Locale.getDefault();
        Locale.setDefault(new Locale("tr", "TR"));
        try {
            assertTrue("XIAOMI in small letters has a dot on a Turkish phone too", SendRules.listensItself(true, true, "XIAOMI", false));
        } finally {
            Locale.setDefault(was);
        }
    }

    private static final long NOW = 1_800_000_000_000L, HOUR = 60 * 60 * 1000L;

    /** After Stop each new photo still woke the whole app, and showed "Getting the backup ready", only to find out that nothing was due (2026-12-27). */
    @Test
    public void stopHoldsForNewPhotosToo() {
        assertFalse("nobody stopped it", SendRules.stopped(0, false, NOW));
        assertTrue(SendRules.stopped(NOW - 1000, false, NOW));
        assertTrue(SendRules.stopped(NOW - 6 * HOUR + 1000, false, NOW));
        assertFalse("for a while, not for good", SendRules.stopped(NOW - 6 * HOUR, false, NOW));
        assertFalse("the charger is on", SendRules.stopped(NOW - 1000, true, NOW));
        assertTrue("the phone put its clock right by a little", SendRules.stopped(NOW + 60_000, false, NOW));
        assertFalse("the clock was set back: how long ago is not known", SendRules.stopped(NOW + HOUR, false, NOW));
    }

    /** One taken during a run asked for its own in vain, and lay there until the next one or for an hour (2026-12-27). */
    @Test
    public void aPhotoThatCameDuringARunGetsItsOwn() {
        assertFalse("none since the run began", SendRules.newer(40, 7, 40, 7));
        assertTrue("a photo", SendRules.newer(41, 7, 40, 7));
        assertTrue("a film", SendRules.newer(40, 8, 40, 7));
        assertTrue("no run has looked yet", SendRules.newer(41, 7, -1, -1));
        assertFalse("deleted meanwhile", SendRules.newer(39, 7, 40, 7));
        assertFalse("the phone does not say", SendRules.newer(-1, -1, 40, 7));
        assertFalse(SendRules.cameMeanwhile(false, "as it was", null));
        assertTrue(SendRules.cameMeanwhile(true, "one more", null));
        // The run asked for it did not look, whatever kept it: not again and again for the same one.
        assertFalse(SendRules.cameMeanwhile(true, "one more", "one more"));
        assertTrue("but for the one after it", SendRules.cameMeanwhile(true, "two more", "one more"));
    }

    /** At the edge of a Wi-Fi's reach the pause after each cut doubled, and a new photo waited it out too: hours (2026-12-27). */
    @Test
    public void whatComesNowDoesNotWaitWithOneThatPauses() {
        for (String s : new String[] {"photo", "wifi", "charger", "check", "continue", "time", "button", "restart"}) assertTrue(s, SendRules.takesOver(false, s));
        assertTrue("a photo was taken", SendRules.takesOver(true, "photo"));
        assertTrue("somebody pressed it", SendRules.takesOver(true, "button"));
        assertTrue("its set time came", SendRules.takesOver(true, "time"));
        // The service hears of the Wi-Fi each time it comes back, which it does by itself after its process died.
        for (String s : new String[] {"wifi", "charger", "check", "found", "week", "server", "continue", "restart", "cool"}) assertFalse("a run that brings the app down goes in a circle by " + s, SendRules.takesOver(true, s));
    }
}
