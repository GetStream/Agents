package io.getstream.agents.android.core

import android.net.Uri
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessageAttachment
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import io.getstream.chat.android.ai.compose.generativeui.AIUIDocument
import io.getstream.chat.android.ai.compose.parts.AIMessagePart
import io.getstream.chat.android.ai.compose.parts.AIReasoningPart
import io.getstream.chat.android.models.Message

/**
 * A message of a conversation with an agent, as Stream Chat's AI components show it: one of the
 * Stream Chat channel the session is kept in, or, for an incognito session, which keeps none, one
 * of its turns. [AgentTransport] makes them, for an `AIConversationState`.
 *
 * Two of them are equal when they show the same: a reply whose thinking grew, or whose streamed
 * UI changed, is a different message, so the conversation draws it again.
 */
@ConsistentCopyVisibility
public data class AgentMessage internal constructor(
    /** The channel's message this is, or null for an incognito session's turn. */
    public val message: Message?,
    /** The incognito session's turn this is, or null for one of the channel's messages. */
    public val turn: TurnMessage?,
    /** Each reply's thinking in full, from the channel's live updates. */
    private val reasoning: LiveReasoning? = null,
    /** How much live thinking had arrived when this was made. */
    private val version: Int = 0,
    /** The message's custom data with the UI the socket streamed for it, while it is written. */
    private val live: Map<String, Any?>? = null,
) : AIMessage {
    /** One of the channel's messages. */
    internal constructor(
        message: Message,
        reasoning: LiveReasoning,
        version: Int,
        live: Map<String, Any?>?,
    ) : this(message, null, reasoning, version, live)

    /** One of an incognito session's messages, whose steps and thinking are the session's own. */
    internal constructor(turn: TurnMessage) : this(null, turn)

    override val id: String = message?.id ?: turn!!.id

    /** [AIMessageRole.Assistant] for the agent's replies, which the router marks `ai_generated`. */
    override val role: AIMessageRole =
        if (message?.isAgentReply ?: turn!!.isAgentReply) AIMessageRole.Assistant else AIMessageRole.User

    override val text: String = message?.text ?: turn!!.text

    override val isGenerating: Boolean = message?.let { it.extraData["generating"] == true } ?: turn!!.isGenerating

    /**
     * The message's custom data as Stream Chat keeps it, such as `interrupted` on a reply the
     * person cut off, for a view of your own to show such a message differently. An incognito
     * session's turns hold only their UI.
     */
    public val customData: Map<String, Any?> = message?.extraData ?: turn!!.customData

    /**
     * The UI the agent wrote for the reply, its `ai_ui`. While the reply is written, the UI the
     * session's socket streamed for it, which comes before the channel catches up.
     */
    override val uiDocument: AIUIDocument? = AIUIDocument.from(live ?: customData)

    /**
     * The reply's steps, in the order they happened: each round of reasoning and each tool call.
     * Decoded once, when the message is made, since a streaming reply is read on every update.
     */
    override val parts: List<AIMessagePart> = if (message != null) {
        // Stream Chat lifts `name` out of an attachment's fields, and a tool call's step needs it back.
        AIMessagePart.parts(message.attachments.map { it.type.orEmpty() to it.extraData + ("name" to it.name) })
    } else {
        AIMessagePart.parts(turn!!.steps.map { it.type to it.fields })
    }

    /** The photos, audio notes, and files on the message. Photos asked with an incognito question don't show. */
    override val attachments: List<AIMessageAttachment> = message?.attachments.orEmpty().mapNotNull { attachment ->
        val isAudio = attachment.type == "audio" ||
            attachment.type == "voiceRecording" ||
            attachment.mimeType?.startsWith("audio/") == true
        when {
            isAudio -> (attachment.assetUrl ?: attachment.titleLink)?.let { url ->
                val extras = buildMap<String, Any> {
                    attachment.extraData["duration"]?.let { put("duration", it) }
                    attachment.extraData["waveform_data"]?.let { put("waveform", it) }
                    attachment.extraData["waveform"]?.let { put("waveform", it) }
                }
                AIMessageAttachment(
                    kind = AIMessageAttachment.Kind("audio"),
                    uri = Uri.parse(url),
                    name = attachment.title ?: attachment.name,
                    size = attachment.fileSize.toLong().takeIf { size -> size > 0 },
                    mimeType = attachment.mimeType ?: "audio/mp4",
                    extraData = extras,
                )
            }
            attachment.type == "image" -> (attachment.imageUrl ?: attachment.assetUrl)?.let {
                AIMessageAttachment.image(Uri.parse(it), name = attachment.title ?: attachment.name)
            }
            attachment.type == "file" -> attachment.assetUrl?.let {
                AIMessageAttachment.file(
                    Uri.parse(it),
                    name = attachment.title ?: attachment.name,
                    size = attachment.fileSize.toLong().takeIf { size -> size > 0 },
                    mimeType = attachment.mimeType,
                )
            }
            else -> null
        }
    }

    /**
     * The turn a reply belongs to, as the router writes it on the message, or null. An incognito
     * session's turns have their UI from the socket already, so they need none.
     */
    public val turnId: String?
        get() {
            val custom = message?.extraData ?: return null
            val runtime = custom["support_runtime"] as? Map<*, *>
            return (custom["turn_id"] as? String ?: runtime?.get("turn_id") as? String)?.takeIf { it.isNotEmpty() }
        }

    /**
     * The whole of a round of thinking. A stored step keeps only its opening; the rest came with
     * the live updates while the reply was written, or, for an incognito reply, with its turns.
     */
    override fun reasoningText(step: AIReasoningPart): String? =
        turn?.reasoning?.get(step.id) ?: reasoning?.get(id, step.id)
}

/** Whether the agent wrote [this] channel message, which the router marks `ai_generated`. */
internal val Message.isAgentReply: Boolean get() = extraData["ai_generated"] == true
