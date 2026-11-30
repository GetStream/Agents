package io.getstream.agents.androidassistant

import io.getstream.agents.android.core.ShownToolCall
import io.getstream.chat.android.models.Message
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * Tool call [id] as the newest reply the agent wrote shows it waiting for [userId], or null.
 *
 * Only a message written by the agent, [agentId], counts, and only a step that asks this
 * person or nobody in particular. Anybody in the channel can post a message carrying a tool
 * call step, so the name and arguments that run a tool here are read from the agent's own
 * reply, never from whichever card was tapped.
 */
internal fun shownWaiting(messages: List<Message>, id: String, agentId: String, userId: String): ShownToolCall? {
    for (message in messages.asReversed()) {
        if (agentId.isEmpty() || message.user.id != agentId) continue
        val step = message.attachments.firstOrNull {
            val target = it.extraData["target_user_id"] as? String
            it.type == "ai_tool_call" && it.extraData["id"] == id &&
                it.extraData["status"] == "awaiting_approval" &&
                (target.isNullOrEmpty() || target == userId)
        } ?: continue
        val runtime = message.extraData["support_runtime"] as? Map<*, *>
        return ShownToolCall(
            id = id,
            name = step.extraData["name"] as? String ?: "",
            arguments = step.extraData["arguments"]?.let { if (it is String) it else json(it).toString() },
            requestId = runtime?.get("command_id") as? String ?: "",
            turnId = runtime?.get("turn_id") as? String ?: "",
        )
    }
    return null
}

/** Plain values, as Stream Chat reads custom data, back as JSON. */
private fun json(value: Any?): JsonElement = when (value) {
    null -> JsonNull
    is String -> JsonPrimitive(value)
    is Number -> JsonPrimitive(value)
    is Boolean -> JsonPrimitive(value)
    is Map<*, *> -> JsonObject(value.entries.associate { (key, item) -> key.toString() to json(item) })
    is Iterable<*> -> JsonArray(value.map(::json))
    else -> JsonPrimitive(value.toString())
}
