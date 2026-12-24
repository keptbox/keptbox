package app.keptbox.keptbox

/** Which addresses other apps may hand us. Plain Kotlin, so it can be tested off a phone. */
object ShareRules {
    /**
     * Only content:// from another app. file:// could name this app's private files, which it can
     * read and would then upload. So could this app's own providers: nobody else can open them,
     * but this app can, and open_filex's reaches the whole file system. Android takes a user's number
     * before the name ("0@..."), and looks past it.
     */
    fun acceptable(scheme: String?, authority: String?, ownPackage: String): Boolean {
        if (!scheme.equals("content", ignoreCase = true)) return false
        val name = authority.orEmpty().substringAfterLast('@')
        return name.isNotEmpty() && !name.equals(ownPackage, ignoreCase = true) && !name.startsWith("$ownPackage.", ignoreCase = true)
    }

    /** What a shortcut may ask to begin with: any app can send one, so only these words. */
    fun todo(what: String?): String? = what?.takeIf { it in setOf("upload", "search", "text", "backup") }

    /** Whether this can be the id of a file or a folder in KeptBox. */
    fun nodeId(id: String?): String? = id?.takeIf { Regex("[A-Za-z0-9_-]{1,64}").matches(it) }
}
