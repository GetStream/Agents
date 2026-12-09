package io.getstream.agents.android.core

import android.content.Context
import io.getstream.agents.android.core.generated.BranchMessage
import io.getstream.agents.android.core.generated.BranchMessagePage
import io.getstream.agents.android.core.generated.Session as SessionSchema
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User
import java.util.Date
import kotlin.time.Instant
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.longOrNull

/** How many messages of a hidden branch each request reads. */
private const val BRANCH_PAGE = 200

/**
 * What this session, if it is a fork, carried of its parent's conversation, as Stream Chat
 * messages oldest first ([ForkHistory]), read on the same client as [chat].
 */
@InternalAgentsApi
public suspend fun AgentSession.parentMessages(context: Context): List<Message> =
    ForkHistory.read(session, backend) { messages(context, it) }

/**
 * What a fork carried of its parent's conversation, for a screen to show above the fork's own:
 * a fork's channel starts empty, since the history went to its model alone.
 *
 * One level: the parent's channel holds only its own turns, not the ones it was forked with,
 * which is also all the router hands a fork. Never more than the fork carried: a fork point that
 * cannot be found shows nothing.
 */
internal object ForkHistory {
    /**
     * The messages of [fork]'s parent up to where the fork's history stops, oldest first, or none
     * for a session that is not a fork, one forked without history and one whose parent kept no
     * channel. [channel] reads every message of the channel it names, oldest first.
     */
    suspend fun read(fork: Session, backend: Backend, channel: suspend (String) -> List<Message>): List<Message> {
        val point = fork.forkPoint
        if (fork.forkedFrom.isEmpty() || point == null || !point.carriedHistory) return emptyList()
        val parent = Session.of(
            backend.get(listOf("v1", "agents", "sessions", fork.forkedFrom), SessionSchema.serializer().kept),
        )
        if (parent.conversationId.isEmpty()) return emptyList()
        val shown = channel(parent.conversationId)
        val responseId = point.responseId ?: return written(fork.createdAt, shown)
        upTo(responseId, shown)?.let { return it }
        // The conversation shows the response with no reply, as one stopped before it wrote any:
        // its question ends what the fork carried. A turn spoken on a call has neither.
        val branch = hidden(responseId, parent.id, backend)
            ?: return shown.take(shown.indexOfLast { it.responseId == responseId } + 1)
        return upTo(responseId, shown, branch)
    }

    /**
     * The channel up to the reply of response [responseId], or null when no reply of it shows
     * there: the parent regenerated or edited it after the fork, which hid it, or it is a turn
     * spoken on a call, whose messages carry no response.
     */
    fun upTo(responseId: String, channel: List<Message>): List<Message>? {
        val reply = channel.indexOfLast { it.responseId == responseId && LiveUI.isAgentReply(it.extraData) }
        return if (reply < 0) null else channel.take(reply + 1)
    }

    /**
     * The channel before where [branch], the hidden branch holding response [responseId], left
     * it, then the branch up to that response's last message. None when the branch holds no
     * message of it.
     */
    fun upTo(responseId: String, channel: List<Message>, branch: List<Message>): List<Message> {
        // The branch is in the order of its turns; a message an earlier switch sent again is
        // newer than where it left, so the oldest one is where it did.
        val last = branch.indexOfLast { it.responseId == responseId }
        val left = branch.mapNotNull { it.createdAt }.minOrNull()
        if (last < 0 || left == null) return emptyList()
        return channel.filter { it.createdAt?.before(left) == true } + branch.take(last + 1)
    }

    /**
     * The channel's messages written by [at]: what a fork carried of a parent that had recorded
     * no response, made at [at].
     */
    fun written(at: Instant, channel: List<Message>): List<Message> {
        val by = Date(at.toEpochMilliseconds())
        return channel.filter { it.createdAt?.after(by) == false }
    }

    /**
     * The messages of the branch holding response [responseId] of session [sessionId], from
     * where it left the conversation, or null when the conversation shows the response.
     */
    private suspend fun hidden(responseId: String, sessionId: String, backend: Backend): List<Message>? {
        val messages = mutableListOf<Message>()
        var cursor: String? = null
        do {
            val page = backend.get(
                listOf("v1", "agents", "sessions", sessionId, "responses", responseId, "branch"),
                BranchMessagePage.serializer(),
                queryOf("limit" to BRANCH_PAGE, "cursor" to cursor),
            )
            if (page.active) return null
            messages += page.items.map { it.message() }
            cursor = page.nextCursor.takeIf { page.hasMore }
        } while (cursor != null)
        return messages
    }
}

/** The response a message belongs to (its `support_branch`), or empty for one with no mark. */
private val Message.responseId: String
    get() = (extraData["support_branch"] as? Map<*, *>)?.get("response_id") as? String ?: ""

/** A message of a branch the conversation's channel no longer shows, as the router kept it. */
private fun BranchMessage.message(): Message = Message(
    id = id,
    text = text,
    user = User(id = userId),
    createdAt = Date(instant(createdAt).toEpochMilliseconds()),
    extraData = custom.plain(),
    attachments = attachments.mapNotNull { fields ->
        val type = (fields["type"] as? JsonPrimitive)?.contentOrNull ?: return@mapNotNull null
        Attachment(type = type, extraData = fields.filterKeys { it != "type" }.plain())
    },
)

/** The fields as Stream Chat holds custom data, leaving out those that are null. */
private fun Map<String, JsonElement>.plain(): Map<String, Any> = buildMap {
    for ((key, value) in this@plain) value.plain()?.let { put(key, it) }
}

/** The value as Stream Chat holds custom data: plain Kotlin values. */
private fun JsonElement.plain(): Any? = when (this) {
    JsonNull -> null
    is JsonObject -> mapValues { it.value.plain() }
    is JsonArray -> map { it.plain() }
    is JsonPrimitive -> if (isString) content else booleanOrNull ?: longOrNull ?: doubleOrNull ?: content
}
