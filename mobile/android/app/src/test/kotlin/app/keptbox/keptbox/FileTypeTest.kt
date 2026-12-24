package app.keptbox.keptbox

import org.junit.Assert.assertEquals
import org.junit.Test

class FileTypeTest {
    private val known = mapOf("txt" to "text/plain", "pdf" to "application/pdf")
    private fun toOpen(mime: String?, name: String) = FileType.toOpen(mime, name) { known[it] }

    @Test fun aKnownTypeIsKept() {
        assertEquals("image/jpeg", toOpen("image/jpeg", "a.txt"))
        assertEquals("text/plain", toOpen("Text/Plain; charset=utf-8", "a.pdf"))
        assertEquals("image/svg+xml", FileType.toSave("image/svg+xml"))
    }

    // Seen on 2026-12-13: a file of the vault with an empty type, and Android said "No apps can perform this action".
    @Test fun anEmptyTypeIsFoundByTheName() {
        assertEquals("text/plain", toOpen("", "Insurance.TXT"))
        assertEquals("application/pdf", toOpen(null, "a.b.pdf"))
        assertEquals("application/pdf", toOpen("application/octet-stream", "a.pdf"))
    }

    @Test fun nonsenseIsAnyType() {
        for (mime in listOf("", " ", "/", "text", "text/", "/plain", "a/b/c", "text/pla in", "text/\nplain")) {
            assertEquals("'$mime'", "*/*", toOpen(mime, "noending"))
            assertEquals("'$mime'", "application/octet-stream", FileType.toSave(mime))
        }
        assertEquals("*/*", toOpen("", "strange.xyz"))
    }

    @Test fun severalFilesUseTheMostSpecificCommonType() {
        assertEquals("image/jpeg", FileType.common(listOf("image/jpeg", "image/jpeg")))
        assertEquals("image/*", FileType.common(listOf("image/jpeg", "image/png")))
        assertEquals("*/*", FileType.common(listOf("text/plain", "image/png")))
        assertEquals("*/*", FileType.common(listOf("*/*", "image/jpeg")))
    }
}
