package app.keptbox.keptbox

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ShareRulesTest {
    private val own = "app.keptbox.keptbox"

    @Test fun anotherAppsFileIsAccepted() {
        assertTrue(ShareRules.acceptable("content", "com.google.android.apps.photos.contentprovider", own))
        assertTrue(ShareRules.acceptable("CONTENT", "media", own))
    }

    @Test fun plainPathsAreRefused() {
        assertFalse(ShareRules.acceptable("file", null, own))
        assertFalse(ShareRules.acceptable("file", "", own))
        assertFalse(ShareRules.acceptable("file", "localhost", own)) // file://localhost/data/data/...
        assertFalse(ShareRules.acceptable("http", "evil.example", own))
        assertFalse(ShareRules.acceptable(null, null, own))
    }

    @Test fun ownProvidersAreRefused() {
        assertFalse(ShareRules.acceptable("content", "$own.fileProvider.com.crazecoder.openfile", own))
        assertFalse(ShareRules.acceptable("content", own, own))
    }

    // Android looks past a user's number before the name, and opens the same provider (the review before the release).
    @Test fun ownProvidersWithAUsersNumberAreRefused() {
        assertFalse(ShareRules.acceptable("content", "0@$own.fileProvider.com.crazecoder.openfile", own))
        assertFalse(ShareRules.acceptable("content", "10@$own", own))
        assertFalse(ShareRules.acceptable("content", "1@0@$own", own))
        assertFalse(ShareRules.acceptable("content", "0@", own))
        assertTrue(ShareRules.acceptable("content", "0@media", own))
    }

    @Test fun anotherAppWhoseNameBeginsTheSameIsAccepted() {
        assertTrue(ShareRules.acceptable("content", "${own}two.files", own))
    }

    @Test fun onlyAnIdOpensAFile() {
        assertEquals("01HX_ab-9", ShareRules.nodeId("01HX_ab-9"))
        for (bad in listOf(null, "", "../me", "a/b", "a?b=1", "a#b", "a%2Fb", "a b", "a\nb", "a".repeat(65))) assertNull(ShareRules.nodeId(bad))
    }

    @Test fun contentWithoutAnAuthorityIsRefused() {
        assertFalse(ShareRules.acceptable("content", null, own))
        assertFalse(ShareRules.acceptable("content", "", own))
    }

    @Test fun onlyKnownWordsAreActedOn() {
        assertEquals("backup", ShareRules.todo("backup"))
        for (what in listOf(null, "", "Backup", "delete", "upload ")) assertNull(ShareRules.todo(what))
    }
}
