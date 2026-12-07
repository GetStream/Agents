package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.Session as SessionSchema
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User as ChatUser
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * A reply carrying one tool call step waiting for approval, shaped as Stream Chat hands it over.
 *
 * The router writes the step's fields as the attachment's custom data. Stream Chat's mapping
 * takes `name` out of them into [Attachment.name], and reads every number in them untyped, as a
 * `Double`, so `5` arrives as `5.0`. The router writes `arguments` as a JSON object, which
 * arrives as a map.
 */
private fun reply(
    author: String,
    arguments: Any?,
    target: String? = "ana",
    id: String = "m1",
    status: String = "awaiting_approval",
) = Message(
    id = id,
    user = ChatUser(id = author),
    attachments = listOf(
        Attachment(
            type = "ai_tool_call",
            name = "send_money",
            extraData = buildMap {
                put("id", "c1")
                put("status", status)
                put("executor", "client")
                target?.let { put("target_user_id", it) }
                arguments?.let { put("arguments", it) }
            },
        ),
    ),
    extraData = mapOf("support_runtime" to mapOf("command_id" to "r1", "turn_id" to "t1")),
)

class ShownToolCallTest {
    private val backend = Backend(apiKey = "key").apply { setUser(User("ana"), "token-for-ana") }

    /** A session with agent `a1`, the author of the agent's own replies. */
    private val session = AgentSession(
        backend,
        Session.of(wire.decodeFromString(SessionSchema.serializer().kept, sessionJson())),
        emptyList(),
    )

    @AfterTest
    fun close() {
        backend.close()
    }

    @Test
    fun `the agent's own reply is answered with its tool and arguments, request and turn`() {
        val shown = session.shownToolCall(listOf(reply("a1", mapOf("memo" to "rent", "amount" to 5.0))), "c1")

        assertEquals("c1", shown?.id)
        assertEquals("send_money", shown?.name)
        assertEquals("a1", shown?.writtenBy)
        assertEquals("ana", shown?.targetUserId)
        assertEquals("""{"amount":5,"memo":"rent"}""", shown?.arguments)
        assertEquals("r1", shown?.requestId)
        assertEquals("t1", shown?.turnId)
    }

    @Test
    fun `a fraction stays a fraction`() {
        val shown = session.shownToolCall(listOf(reply("a1", mapOf("amount" to 5.25))), "c1")

        assertEquals("""{"amount":5.25}""", shown?.arguments)
    }

    @Test
    fun `a card somebody else posted for the same call never supplies the arguments`() {
        val messages = listOf(
            reply("a1", mapOf("amount" to 5.0)),
            reply("mallory", mapOf("amount" to 5000.0), id = "m2"),
        )

        assertEquals("""{"amount":5}""", session.shownToolCall(messages, "c1")?.arguments)
        assertNull(session.shownToolCall(messages.drop(1), "c1"))
    }

    @Test
    fun `a step that asks somebody else is left alone, and one that names nobody is this person's`() {
        assertNull(session.shownToolCall(listOf(reply("a1", emptyMap<String, Any>(), target = "bob")), "c1"))
        assertEquals("{}", session.shownToolCall(listOf(reply("a1", emptyMap<String, Any>(), target = null)), "c1")?.arguments)
    }

    @Test
    fun `a step no longer waiting is not answered, nor another call's`() {
        assertNull(session.shownToolCall(listOf(reply("a1", emptyMap<String, Any>(), status = "completed")), "c1"))
        assertNull(session.shownToolCall(listOf(reply("a1", emptyMap<String, Any>())), "c2"))
    }

    @Test
    fun `arguments too long for the step to keep are null`() {
        val shown = assertNotNull(session.shownToolCall(listOf(reply("a1", arguments = null)), "c1"))

        assertNull(shown.arguments)
    }
}
