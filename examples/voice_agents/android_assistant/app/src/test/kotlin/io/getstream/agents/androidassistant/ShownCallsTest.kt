package io.getstream.agents.androidassistant

import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/**
 * A reply carrying one tool call step waiting for approval, shaped as Stream Chat hands it over.
 *
 * The router writes the step's fields as the attachment's custom data. Stream Chat's mapping
 * (`DomainMapping.takeUndeclaredAttachmentFields`) takes `name` out of them into
 * [Attachment.name], and reads every number in them untyped, as a `Double`, so `5` arrives as
 * `5.0`. The router writes `arguments` as a JSON object (`json.RawMessage`), which arrives as a map.
 */
private fun reply(author: String, arguments: Any?, target: String? = "ana", id: String = "m1") = Message(
    id = id,
    user = User(id = author),
    attachments = listOf(
        Attachment(
            type = "ai_tool_call",
            name = "send_money",
            extraData = buildMap {
                put("id", "c1")
                put("status", "awaiting_approval")
                put("executor", "client")
                target?.let { put("target_user_id", it) }
                arguments?.let { put("arguments", it) }
            },
        ),
    ),
    extraData = mapOf("support_runtime" to mapOf("command_id" to "r1", "turn_id" to "t1")),
)

class ShownCallsTest {
    @Test
    fun `the agent's own reply is answered with its tool and arguments, request and turn`() {
        val shown = shownWaiting(listOf(reply("agent-1", mapOf("amount" to 5.0, "memo" to "rent"))), "c1", "agent-1", "ana")

        assertEquals("send_money", shown?.name)
        assertEquals("""{"amount":5,"memo":"rent"}""", shown?.arguments)
        assertEquals("r1", shown?.requestId)
        assertEquals("t1", shown?.turnId)
    }

    @Test
    fun `a fraction stays a fraction`() {
        val shown = shownWaiting(listOf(reply("agent-1", mapOf("amount" to 5.25))), "c1", "agent-1", "ana")

        assertEquals("""{"amount":5.25}""", shown?.arguments)
    }

    @Test
    fun `a card somebody else posted for the same call never supplies the arguments`() {
        val messages = listOf(
            reply("agent-1", mapOf("amount" to 5.0)),
            reply("mallory", mapOf("amount" to 5000.0), id = "m2"),
        )

        assertEquals("""{"amount":5}""", shownWaiting(messages, "c1", "agent-1", "ana")?.arguments)
        assertNull(shownWaiting(messages.drop(1), "c1", "agent-1", "ana"))
    }

    @Test
    fun `a step that asks somebody else is left alone, and one that names nobody is this person's`() {
        assertNull(shownWaiting(listOf(reply("agent-1", emptyMap<String, Any>(), target = "bob")), "c1", "agent-1", "ana"))
        assertEquals(
            "{}",
            shownWaiting(listOf(reply("agent-1", emptyMap<String, Any>(), target = null)), "c1", "agent-1", "ana")?.arguments,
        )
    }
}
