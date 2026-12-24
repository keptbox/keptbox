package app.keptbox.keptbox

/**
 * The type of a file, as Android is told it. What the app knows can be nothing, an empty text (a file put
 * into the vault from a place that told no type) or something a person or another program wrote: Android
 * offers no app at all for a type it cannot read.
 */
internal object FileType {
    private val shape = Regex("[A-Za-z0-9!#$&^_.+-]+/[A-Za-z0-9!#$&^_.+-]+")
    private const val ANYTHING = "application/octet-stream"

    /** The type itself, in small letters and without what follows a ";", or null when it is none. */
    fun clean(mime: String?): String? = mime?.substringBefore(';')?.trim()?.lowercase()?.takeIf { shape.matches(it) }

    /** To save a file: what is not known is said to be so, and the name stays as it is. */
    fun toSave(mime: String?): String = clean(mime) ?: ANYTHING

    /** To hand a file to another app: by its name when the type says nothing, and any app when that does not either. */
    fun toOpen(mime: String?, name: String, byEnding: (String) -> String?): String =
        clean(mime)?.takeIf { it != ANYTHING } ?: byEnding(name.substringAfterLast('.', "").lowercase()) ?: "*/*"

    /** The narrowest Android type that covers every file in a share. */
    fun common(mimes: List<String>): String {
        val family = mimes.first().substringBefore('/')
        return when {
            mimes.all { it == mimes.first() } -> mimes.first()
            mimes.all { it.substringBefore('/') == family } -> "$family/*"
            else -> "*/*"
        }
    }
}
