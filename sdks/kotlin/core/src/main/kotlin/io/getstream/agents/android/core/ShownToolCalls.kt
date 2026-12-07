package io.getstream.agents.android.core

import io.getstream.chat.android.models.Message
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * Tool call [toolCallId] as the newest reply the agent wrote among [messages] shows it waiting
 * for this person, ready for [AgentSession.decide], or null when none does.
 *
 * Only a message whose author is the session's agent, [Session.agentId], counts, and only an
 * `ai_tool_call` step still `awaiting_approval` that asks the user [Backend.setUser] named, or
 * nobody in particular. Anybody in the channel can post a message carrying a tool call step, so
 * the name and arguments an allowed call runs with are read from the agent's own reply, never
 * from whichever card was tapped.
 *
 * [messages] are the channel's, in the order Stream Chat keeps them, oldest first. The step's
 * numbers are written back as the router sent them, `5` rather than the `5.0` Stream Chat reads.
 */
public fun AgentSession.shownToolCall(messages: List<Message>, toolCallId: String): ShownToolCall? {
    val agentId = session.agentId
    val userId = backend.user?.id.orEmpty()
    if (agentId.isEmpty() || userId.isEmpty()) return null
    for (message in messages.asReversed()) {
        if (message.user.id != agentId) continue
        val step = message.attachments.firstOrNull { attachment ->
            val fields = attachment.extraData
            val target = fields["target_user_id"] as? String
            attachment.type == "ai_tool_call" && fields["id"] == toolCallId &&
                fields["status"] == "awaiting_approval" && (target.isNullOrEmpty() || target == userId)
        } ?: continue
        val runtime = message.extraData["support_runtime"] as? Map<*, *>
        return ShownToolCall(
            id = toolCallId,
            // Stream Chat lifts `name` out of an attachment's custom data.
            name = step.name ?: step.extraData["name"] as? String ?: "",
            arguments = when (val arguments = step.extraData["arguments"]) {
                is Map<*, *>, is List<*> -> arguments.asJson().toString()
                else -> null
            },
            writtenBy = message.user.id,
            targetUserId = step.extraData["target_user_id"] as? String ?: "",
            requestId = runtime?.get("command_id") as? String ?: "",
            turnId = runtime?.get("turn_id") as? String ?: "",
        )
    }
    return null
}

/**
 * A value Stream Chat read from JSON, as JSON again: keys sorted, as the conversation's cards
 * write them, and a whole number Stream Chat read as a `Double` written whole.
 */
private fun Any?.asJson(): JsonElement = when (this) {
    null -> JsonNull
    is Map<*, *> -> JsonObject(entries.map { it.key.toString() to it.value.asJson() }.sortedBy { it.first }.toMap())
    is List<*> -> JsonArray(map { it.asJson() })
    is Double, is Float -> (this as Number).toDouble().let { number ->
        if (number % 1.0 == 0.0 && kotlin.math.abs(number) < WHOLE) JsonPrimitive(number.toLong()) else JsonPrimitive(number)
    }
    is Number -> JsonPrimitive(this)
    is Boolean -> JsonPrimitive(this)
    else -> JsonPrimitive(toString())
}

/** Past this a `Double` no longer holds every whole number, so it is written as it was read. */
private const val WHOLE = 9_007_199_254_740_992.0
