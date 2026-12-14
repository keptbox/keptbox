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
    fun whenAProcessStartedIsReadPastAnyName() {
        val fields = (3..52).joinToString(" ") { if (it == 22) "424242" else "0" }
        assertEquals("424242", BackupRun.started("1000 (app) x (y z) $fields"))
    }

    @Test
    fun oneCutOffAgainAndAgainIsLookedAtLessOften() {
        assertEquals(listOf(2L, 4L, 8L, 16L, 32L, 60L, 60L), listOf(0, 1, 2, 3, 4, 5, 50).map { BackupRun.nextLook(it) })
    }
}
