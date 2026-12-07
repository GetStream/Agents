package io.getstream.agents.androidassistant

import android.net.Uri
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.agents.android.core.TurnMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessageAttachment
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import io.getstream.chat.android.ai.compose.generativeui.AIUIDocument
import io.getstream.chat.android.ai.compose.parts.AIMessagePart
import io.getstream.chat.android.ai.compose.parts.AIReasoningPart
import io.getstream.chat.android.models.Message

/**
 * Message adapter bridging Stream Chat / [TurnMessage] replies to Stream Chat's `AIMessage` for
 * this sample app.
 */
data class AgentMessage internal constructor(
    val message: Message?,
    val turn: TurnMessage?,
    private val reasoning: LiveReasoning? = null,
    private val version: Int = 0,
    private val live: Map<String, Any?>? = null,
) : AIMessage {
    internal constructor(
        message: Message,
        reasoning: LiveReasoning,
        version: Int,
        live: Map<String, Any?>?,
    ) : this(message, null, reasoning, version, live)

    internal constructor(turn: TurnMessage) : this(null, turn)

    override val id: String = message?.id ?: turn!!.id

    override val role: AIMessageRole =
        if (message?.isAgentReply ?: turn!!.isAgentReply) AIMessageRole.Assistant else AIMessageRole.User

    override val text: String = message?.text ?: turn!!.text

    override val isGenerating: Boolean = message?.let { it.extraData["generating"] == true } ?: turn!!.isGenerating

    val customData: Map<String, Any?> = message?.extraData ?: turn!!.customData

    override val uiDocument: AIUIDocument? = AIUIDocument.from(live ?: customData)

    override val parts: List<AIMessagePart> = if (message != null) {
        AIMessagePart.parts(message.attachments.map { it.type.orEmpty() to it.extraData + ("name" to it.name) })
    } else {
        AIMessagePart.parts(turn!!.steps.map { it.type to it.fields })
    }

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

    val turnId: String?
        get() {
            val custom = message?.extraData ?: return null
            val runtime = custom["support_runtime"] as? Map<*, *>
            return (custom["turn_id"] as? String ?: runtime?.get("turn_id") as? String)?.takeIf { it.isNotEmpty() }
        }

    override fun reasoningText(step: AIReasoningPart): String? =
        turn?.reasoning?.get(step.id) ?: reasoning?.get(id, step.id)
}

private val Message.isAgentReply: Boolean get() = extraData["ai_generated"] == true
