package io.getstream.agents.android.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier

/**
 * A reply's generated UI, from the first of [host]'s renderers that reads its format. It comes in
 * as it first shows while the agent writes it, and its parts as they show after it (see
 * [AIUIEntrance]). It shows nothing when no renderer shows something of its own for the reply.
 *
 * `MessageList` shows it in place of a reply's text when it is given the host. Showing a reply
 * yourself, call [AIUIHost.receive] with the conversation's messages first, then show it after the
 * reply's steps when [AIUIHost.showsUI], and the reply's text otherwise.
 *
 * @param host The conversation's host.
 * @param document The reply's document.
 * @param messageId The reply's id.
 * @param modifier The modifier to apply.
 */
@Composable
public fun AIUIContent(host: AIUIHost, document: AIUIDocument, messageId: String, modifier: Modifier = Modifier) {
    val content = host.content(document, messageId) ?: return
    AIUIEntranceStage(isStreaming = document.isStreaming, modifier = modifier.fillMaxWidth()) {
        content()
    }
}

/**
 * A reply's generated UI, from its [MessagePart.UI]: the first of [host]'s renderers that reads
 * the part's format shows it, as the [AIUIContent] of its document does. It shows nothing when no
 * renderer shows something of its own for the reply.
 *
 * @param host The conversation's host.
 * @param part The reply's UI part.
 * @param messageId The reply's id.
 * @param modifier The modifier to apply.
 */
@Composable
public fun AIUIContent(host: AIUIHost, part: MessagePart.UI, messageId: String, modifier: Modifier = Modifier) {
    // A part from an `ai_ui` field this SDK can't read, such as one of a newer `v`, shows nothing.
    val document = remember(part) { part.document } ?: return
    AIUIContent(host = host, document = document, messageId = messageId, modifier = modifier)
}
