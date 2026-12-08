package io.getstream.agents.android.ui.internal

import androidx.compose.ui.platform.UriHandler
import java.util.Locale

private const val HTTP = "http"
private const val HTTPS = "https"
private const val MAILTO = "mailto"

/** The kinds of link an agent's reply opens by default: web and email links. */
internal val DefaultLinkSchemes: Set<String> = setOf(HTTP, HTTPS, MAILTO)

/**
 * Whether [url] is a link of one of [schemes], with a host of its own when it is a web link.
 *
 * @param url The link the agent wrote.
 * @param schemes The schemes that may open, in lower case.
 */
internal fun isOpenableLink(url: String, schemes: Set<String>): Boolean {
    val scheme = url.substringBefore(':', missingDelimiterValue = "").lowercase(Locale.ROOT)
    val allowed = scheme.isNotEmpty() && scheme in schemes
    if (!allowed || url.any { it.isWhitespace() || it.isISOControl() }) return false
    return scheme != HTTPS && scheme != HTTP || hasHost(url.substring(scheme.length + 1))
}

// Whether the rest of a web link, after its scheme, names a host.
private fun hasHost(rest: String): Boolean {
    if (!rest.startsWith("//")) return false
    val authority = rest.drop(2).substringBefore('/').substringBefore('?').substringBefore('#')
    val host = authority.substringAfterLast('@')
    // An IPv6 host keeps its colons in brackets; otherwise a colon starts the port.
    val name = if (host.startsWith("[")) host.substringBefore(']') else host.substringBefore(':')
    return name.isNotEmpty()
}

/**
 * A [UriHandler] that passes to [delegate] only the links [isOpenableLink] lets open, and ignores the rest.
 *
 * @param delegate What opens the links that may open.
 * @param schemes The schemes that may open, in lower case.
 */
internal class OpenableLinkUriHandler(
    private val delegate: UriHandler,
    private val schemes: Set<String> = DefaultLinkSchemes,
) : UriHandler {
    override fun openUri(uri: String) {
        if (isOpenableLink(uri, schemes)) delegate.openUri(uri)
    }
}
