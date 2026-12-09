package io.getstream.agents.android.openui.utils

import java.util.Locale

/**
 * The links a response may open. The model writes every link, so only the schemes upstream
 * OpenUI's Markdown renderer keeps by default for web links and email open; a link to another
 * app or a phone number doesn't.
 */
internal object OpenUILink {
    private val schemes = setOf("http", "https", "mailto")

    /** Whether [url] is a web or email link, without spaces or control characters. */
    fun isOpenable(url: String?): Boolean = isWellFormed(url) && scheme(url) in schemes

    /**
     * Whether [url] has a scheme and no spaces or control characters. Used when a host handler
     * opens links, so the host decides which schemes it accepts.
     */
    fun isWellFormed(url: String?): Boolean {
        if (url.isNullOrEmpty() || url.any { it.isWhitespace() || it.isISOControl() }) return false
        val scheme = scheme(url)
        return scheme.isNotEmpty() && scheme[0].isLetter() && scheme.all { it.isLetterOrDigit() || it in "+-." }
    }

    private fun scheme(url: String?): String =
        url.orEmpty().substringBefore(':', missingDelimiterValue = "").lowercase(Locale.ROOT)
}
