package app.keptbox.folders;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** Whom the keep-alive service is for: one that nothing ends keeps "Getting the backup ready" up (2026-12-20). */
public class RunKeepTest {
    @Test
    public void theAppsOwnRunKeepsItAndItsEndEndsIt() {
        RunKeep k = new RunKeep();
        assertTrue(k.begins("a", true));
        assertTrue(k.still("a"));
        assertTrue(k.ends("a", true));
        assertFalse(k.still("a"));
    }

    @Test
    public void aRunInTheBackgroundNeverAsksForIt() {
        RunKeep k = new RunKeep();
        assertFalse(k.begins("b", false));
        assertFalse(k.still("b"));
    }

    // The owner's case: the app closed in the middle, the run that went on in the background was ended by Android.
    @Test
    public void theRunThatWentOnAfterAHandOverEndsItWhenItDies() {
        RunKeep k = new RunKeep();
        k.begins("a", true);
        k.handsOver();
        k.begins("b", false);
        assertTrue(k.died("b", false));
    }

    @Test
    public void aRunThatWasTakenOverStillEndsItsOwn() {
        RunKeep k = new RunKeep();
        k.begins("a", true);
        assertTrue(k.ends("a", false));
    }

    @Test
    public void anOlderRunNeverEndsALaterRunsService() {
        RunKeep k = new RunKeep();
        k.begins("a", true);
        k.begins("b", true);
        assertFalse(k.ends("a", false));
        assertFalse(k.died("a", true));
        assertTrue(k.still("b"));
    }

    @Test
    public void aBackgroundRunThatDiesLeavesTheAppsOwnRunAlone() {
        RunKeep k = new RunKeep();
        k.begins("a", true);
        assertFalse(k.died("b", false));
        assertTrue(k.ownRun());
    }

    @Test
    public void theAppsOwnRunThatDiesEndsIt() {
        RunKeep k = new RunKeep();
        k.begins("a", true);
        assertTrue(k.died("a", true));
        assertFalse(k.ownRun());
    }
}
