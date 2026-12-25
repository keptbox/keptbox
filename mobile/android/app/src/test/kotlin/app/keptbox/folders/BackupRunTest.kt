package app.keptbox.folders

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

// Whether a run that began still lives, which decides whether Android goes on with it: the lock as the app
// writes it (lib/run_lock.dart).
class BackupRunTest {
    @Test
    fun aRunOfAnotherProcessIsDeadHoweverFresh() {
        assertFalse(BackupRun.alive("999 12345 abc", "1000 777", 0))
        assertFalse(BackupRun.alive("1000 12345 abc", "1000 777", 0)) // the same number, given again
        assertFalse(BackupRun.alive("1000 7771 abc", "1000 777", 0))
    }

    @Test
    fun aRunOfThisProcessLivesWhileItIsHeardOf() {
        assertTrue(BackupRun.alive("1000 777 abc\n", "1000 777", 6_000))
        assertFalse(BackupRun.alive("1000 777 abc", "1000 777", 21_000))
        assertTrue(BackupRun.alive("", "1000 777", 100)) // being written
        assertFalse(BackupRun.alive("", "1000 777", 21_000))
    }

    @Test
    fun aClockSetBackEndsNoRunThatLives() {
        assertEquals(6_000L, BackupRun.untouched(100_000, 106_000, 50))
        // The lock's time is two hours ahead now: it counts from when that was seen.
        assertEquals(0L, BackupRun.untouched(7_300_000, 100_000, 1_000))
        assertEquals(12_000L, BackupRun.untouched(7_300_000, 112_000, 13_000))
        assertEquals(30_000L, BackupRun.untouched(7_300_000, 130_000, 31_000)) // the run died: it is dead then
        assertEquals(0L, BackupRun.untouched(7_400_000, 131_000, 32_000)) // touched meanwhile
    }

    @Test
    fun whenAProcessStartedIsReadPastAnyName() {
        val fields = (3..52).joinToString(" ") { if (it == 22) "424242" else "0" }
        assertEquals("424242", BackupRun.started("1000 (app) x (y z) $fields"))
    }

    @Test
    fun oneCutOffAgainAndAgainIsLookedAtLessOften() {
        assertEquals(listOf(2L, 4L, 8L, 16L, 32L, 60L, 60L), listOf(0, 1, 2, 3, 4, 5, 50).map { BackupRun.nextLook(it) })
    }
}
