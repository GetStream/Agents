package io.getstream.agents.android.ui

import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.staticCompositionLocalOf
import io.getstream.chat.android.ai.compose.conversation.AIMessage as HostMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import io.getstream.chat.android.ai.compose.generativeui.AIUIDocument
import io.getstream.chat.android.ai.compose.generativeui.AIUIHost

/** The host [AIMessageItem] draws a reply's UI with, which [AgentSessionScreen] and [MessageList] provide. */
internal val LocalAIUIHost: ProvidableCompositionLocal<AIUIHost?> = staticCompositionLocalOf { null }

/**
 * The part as Stream Chat's AI components read it, or null when they can't, such as a `v` newer
 * than theirs.
 */
internal val MessagePart.UI.document: AIUIDocument?
    get() {
        val fields = raw.ifEmpty {
            buildMap {
                put("format", format)
                put("content", content)
                put("status", if (isStreaming) "streaming" else "complete")
                version?.let { put("version", it) }
            }
        }
        return AIUIDocument.from(mapOf(AIUIDocument.CUSTOM_DATA_KEY to fields))
    }

/**
 * Gives the host the UI of every reply in [messages], as each arrives or changes, whether or not
 * the reply is on screen. A renderer builds a reply from the first piece of its UI it shows, such
 * as A2UI's from two characters of a streaming block, and follows it only through the host, so
 * this is what lets a card grow to the end. It also tells the renderers when a reply, or its UI,
 * is gone.
 */
internal fun AIUIHost.receiveMessages(messages: List<AIMessage>) {
    receive(messages.map(::HostedMessage))
}

/** A message as the host reads it: only its id, role and UI matter there. */
private class HostedMessage(message: AIMessage) : HostMessage {
    override val id: String = message.id
    override val role: AIMessageRole =
        if (message.role == MessageRole.User) AIMessageRole.User else AIMessageRole.Assistant
    override val text: String = message.text
    override val isGenerating: Boolean = message.isGenerating
    override val uiDocument: AIUIDocument? = message.parts.filterIsInstance<MessagePart.UI>().firstOrNull()?.document
}
