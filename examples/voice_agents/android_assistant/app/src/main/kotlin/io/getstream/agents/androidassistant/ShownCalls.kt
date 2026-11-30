package io.getstream.agents.androidassistant

import io.getstream.agents.android.core.ShownToolCall
import io.getstream.chat.android.ai.compose.parts.AIMessagePart
import io.getstream.chat.android.ai.compose.parts.AIToolCallPart
import io.getstream.chat.android.models.Message

/**
 * Tool call [id] as the newest reply the agent wrote shows it waiting for [userId], or null.
 *
 * Only a message written by the agent, [agentId], counts, and only a step that asks this
 * person or nobody in particular. Anybody in the channel can post a message carrying a tool
 * call step, so the name and arguments that run a tool here are read from the agent's own
 * reply, never from whichever card was tapped.
 *
 * The step is read the way the cards are, with Stream's own parser: Stream Chat lifts `name` out
 * of an attachment's custom data, and reads its numbers as `Double`s, which the parser writes
 * back as the router sent them, `5` rather than `5.0`.
 */
internal fun shownWaiting(messages: List<Message>, id: String, agentId: String, userId: String): ShownToolCall? {
    for (message in messages.asReversed()) {
        if (agentId.isEmpty() || message.user.id != agentId) continue
        val step = AIMessagePart.parts(message.attachments.map { it.type.orEmpty() to it.extraData + ("name" to it.name) })
            .mapNotNull { it.toolCall }
            .firstOrNull {
                it.id == id && it.status == AIToolCallPart.Status.AwaitingApproval &&
                    (it.targetUserId.isNullOrEmpty() || it.targetUserId == userId)
            } ?: continue
        val runtime = message.extraData["support_runtime"] as? Map<*, *>
        return ShownToolCall(
            id = id,
            name = step.name,
            arguments = step.arguments,
            requestId = runtime?.get("command_id") as? String ?: "",
            turnId = runtime?.get("turn_id") as? String ?: "",
        )
    }
    return null
}
