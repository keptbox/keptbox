package app.keptbox.keptbox

import androidx.biometric.BiometricPrompt
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class VaultLockTest {
    // Said to nobody, too many tries left the person with a button that seemed dead (2026-12-29).
    @Test fun tooManyTriesAreSaid() {
        assertEquals("wait", VaultLock.whyNot(BiometricPrompt.ERROR_LOCKOUT))
        assertEquals("locked out", VaultLock.whyNot(BiometricPrompt.ERROR_LOCKOUT_PERMANENT))
    }

    @Test fun whatThePersonClosedThemselvesNeedsNoWord() {
        assertNull(VaultLock.whyNot(BiometricPrompt.ERROR_USER_CANCELED))
        assertNull(VaultLock.whyNot(BiometricPrompt.ERROR_NEGATIVE_BUTTON))
    }

    @Test fun whatThePhoneClosedIsSaid() {
        for (code in listOf(BiometricPrompt.ERROR_CANCELED, BiometricPrompt.ERROR_TIMEOUT, BiometricPrompt.ERROR_HW_UNAVAILABLE, BiometricPrompt.ERROR_UNABLE_TO_PROCESS, BiometricPrompt.ERROR_VENDOR, 4711)) {
            assertEquals("unread", VaultLock.whyNot(code))
        }
    }
}
