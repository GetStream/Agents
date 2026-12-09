package io.getstream.agents.android.core

import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User
import java.util.Date
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Instant
import kotlinx.coroutines.test.runTest

/** Minute [minute] of the conversation. */
private fun at(minute: Int): Instant = Instant.fromEpochSeconds(1_790_000_000L + minute * 60L)

private fun question(id: String, text: String, response: String, minute: Int) = Message(
    id = id,
    text = text,
    user = User(id = "jlahey"),
    createdAt = Date(at(minute).toEpochMilliseconds()),
    extraData = mutableMapOf("support_branch" to mapOf("response_id" to response)),
)

private fun reply(id: String, text: String, response: String, minute: Int) = Message(
    id = id,
    text = text,
    user = User(id = "agent-7"),
    createdAt = Date(at(minute).toEpochMilliseconds()),
    extraData = mutableMapOf(
        "ai_generated" to true,
        "support_runtime" to mapOf("role" to "assistant"),
        "support_branch" to mapOf("response_id" to response),
    ),
)

/** A message of a hidden branch, as getResponseBranch shapes it. */
private fun branchJson(id: String, text: String, response: String, minute: Int, role: String = "assistant"): String {
    val author = if (role == "user") "jlahey" else "agent-7"
    return """{"id":"$id","text":"$text","created_at":"${at(minute)}","user_id":"$author","role":"$role",""" +
        """"attachments":[],"custom":{"support_runtime":{"role":"$role"},"support_branch":{"response_id":"$response"}}}"""
}

/** A session, `extra` appended to its fields. */
private fun forkSessionJson(id: String, extra: String) =
    """{"id":"$id","call_id":"","call_type":"agent","user_id":"jlahey","agent_id":"a1","state":"live",""" +
        """"modality":"text","created_at":"${at(8)}"$extra}"""

/**
 * What a fork shows of the conversation it was forked from: its parent's, up to where the
 * history it carried stops, also once the parent went on, regenerated or edited after it.
 */
class ForkHistoryTest {
    private val router = TestRouter()
    private val agents = StreamAgents(url = router.url, customerId = "acme")

    /**
     * The parent's channel as the router writes it: each question and reply marked with its
     * response, the refund (r2) answered in two replies, and a turn (r3) after it.
     */
    private val parent = listOf(
        question("m1", "Can I return order A-1042?", "r1", 1),
        reply("m2", "Yes, within 30 days.", "r1", 2),
        question("m3", "Refund it to my card.", "r2", 3),
        reply("m4", "Looking it up.", "r2", 4),
        reply("m5", "Refunded $42.", "r2", 5),
        question("m6", "And order A-1043?", "r3", 6),
        reply("m7", "That one shipped yesterday.", "r3", 7),
    )

    @AfterTest
    fun stop() {
        agents.close()
        router.close()
    }

    /** The router, answering the parent `s1` (its channel `messaging:s1`) and the fork `s2`, at [point]. */
    private fun answering(point: String, branch: (Arrived) -> Reply? = { null }) {
        router.answer = { arrived ->
            when (arrived.path) {
                "/v1/agents/sessions/s1" -> Reply(body = forkSessionJson("s1", ""","conversation_id":"messaging:s1""""))
                "/v1/agents/sessions/s2" -> Reply(body = forkSessionJson("s2", ""","forked_from":"s1"$point"""))
                else -> branch(arrived) ?: Reply(404, envelope("not_found", "not_found", "nothing scripted"))
            }
        }
    }

    private suspend fun shown(channel: List<Message>): List<Message> =
        ForkHistory.read(agents.sessions.get("s2"), agents.backend) { if (it == "messaging:s1") channel else emptyList() }

    @Test
    fun `a fork at a response shows the parent up to that response's last reply`() {
        assertEquals(listOf("m1", "m2", "m3", "m4", "m5"), ForkHistory.upTo("r2", parent)?.map { it.id })
    }

    /**
     * The parent edited the refund question after the fork, which hid it and all after it: the
     * fork still shows the question and replies it was handed, not the edit.
     */
    @Test
    fun `a fork whose question the parent edited shows the question it was handed`() {
        val channel = parent.take(2) + listOf(
            question("m9", "Refund it to my Visa.", "r5", 10),
            reply("m10", "Refunded $42 to your Visa.", "r5", 11),
        )
        val branch = parent.drop(2)

        assertNull(ForkHistory.upTo("r2", channel), "the channel no longer shows r2")
        assertEquals(listOf("m1", "m2", "m3", "m4", "m5"), ForkHistory.upTo("r2", channel, branch).map { it.id })
    }

    /**
     * The parent had recorded no response, so the fork carried its conversation as it was when
     * the fork was made, and nothing the parent wrote since.
     */
    @Test
    fun `a fork of a parent with no response shows what was written by the fork`() {
        val channel = listOf(
            Message(
                id = "g1",
                text = "Hi, I'm the returns desk.",
                createdAt = Date(at(1).toEpochMilliseconds()),
                extraData = mutableMapOf("ai_generated" to true),
            ),
            Message(id = "m11", text = "Hello?", createdAt = Date(at(20).toEpochMilliseconds())),
        )

        assertEquals(listOf("g1"), ForkHistory.written(at(10), channel).map { it.id })
    }

    /**
     * The parent regenerated the refund after the fork, which hid it and the turn after it, and
     * the router hands the hidden branch back in two pages: the fork shows the refund it was
     * handed, read from the parent's channel and the branch, not the regenerated one.
     */
    @Test
    fun `a fork whose response the parent regenerated shows the reply it was handed`() = runTest {
        answering(""","fork_point":{"messages":true,"response_id":"r2"}""") { arrived ->
            if (arrived.path != "/v1/agents/sessions/s1/responses/r2/branch") return@answering null
            when (arrived.query["cursor"]?.single()) {
                null -> Reply(
                    body = """{"active":false,"has_more":true,"next_cursor":"c1","items":[${branchJson("m4", "Looking it up.", "r2", 4)}]}""",
                )
                "c1" -> Reply(
                    body = """{"active":false,"has_more":false,"items":[${branchJson("m5", "Refunded $42.", "r2", 5)},""" +
                        """${branchJson("m6", "And order A-1043?", "r3", 6, role = "user")},""" +
                        """${branchJson("m7", "That one shipped yesterday.", "r3", 7)}]}""",
                )
                else -> null
            }
        }
        val channel = parent.take(3) + reply("m8", "Refunded $42 to your Visa.", "r4", 9)

        val shown = shown(channel)

        assertEquals(listOf("m1", "m2", "m3", "m4", "m5"), shown.map { it.id })
        assertEquals(listOf("Looking it up.", "Refunded $42."), shown.drop(3).map { it.text })
    }

    @Test
    fun `a fork at a response the parent still shows reads it from the parent's channel`() = runTest {
        answering(""","fork_point":{"messages":true,"response_id":"r1"}""")

        assertEquals(listOf("m1", "m2"), shown(parent).map { it.id })
    }

    /** A fork made without history shows nothing of its parent: it was handed none. */
    @Test
    fun `a fork without history shows none`() = runTest {
        answering(""","fork_point":{"messages":false}""")

        assertTrue(shown(parent).isEmpty())
    }

    /** A fork made before the router kept where its history stops: nothing says how much it had. */
    @Test
    fun `a fork with no fork point shows none`() = runTest {
        answering("")

        assertTrue(shown(parent).isEmpty())
    }

    /**
     * The fork point is a turn spoken on a call, whose messages carry no response, so nothing
     * in the channel says where it ends: the fork shows none of it rather than more than it had.
     */
    @Test
    fun `a fork at a spoken turn shows none`() = runTest {
        answering(""","fork_point":{"messages":true,"response_id":"r2"}""") { arrived ->
            if (arrived.path == "/v1/agents/sessions/s1/responses/r2/branch") {
                Reply(body = """{"active":true,"has_more":false,"items":[]}""")
            } else {
                null
            }
        }
        val spoken = listOf(
            Message(id = "v1", text = "Where is my order?", user = User(id = "jlahey")),
            Message(id = "v2", text = "It arrives Friday.", extraData = mutableMapOf("ai_generated" to true)),
        )

        assertTrue(shown(spoken).isEmpty())
    }

    /**
     * The parent's refund was stopped before it wrote a reply, and the person asked on: the fork
     * carried the refund's question and nothing after it.
     */
    @Test
    fun `a fork at a response stopped before its reply shows its question`() = runTest {
        answering(""","fork_point":{"messages":true,"response_id":"r2"}""") { arrived ->
            if (arrived.path == "/v1/agents/sessions/s1/responses/r2/branch") {
                Reply(body = """{"active":true,"has_more":false,"items":[]}""")
            } else {
                null
            }
        }

        assertEquals(listOf("m1", "m2", "m3"), shown(parent.take(3) + parent.drop(5)).map { it.id })
    }

    @Test
    fun `a session says where its forked history stops`() = runTest {
        router.answer = { arrived ->
            when (arrived.path) {
                "/v1/agents/sessions/s2" ->
                    Reply(body = forkSessionJson("s2", ""","forked_from":"s1","fork_point":{"messages":true,"response_id":"r2"}"""))
                "/v1/agents/sessions/s3" ->
                    Reply(body = forkSessionJson("s3", ""","forked_from":"s1","fork_point":{"messages":false}"""))
                else -> Reply(body = forkSessionJson("s1", ""))
            }
        }

        assertEquals(ForkPoint(carriedHistory = true, responseId = "r2"), agents.sessions.get("s2").forkPoint)
        assertEquals(ForkPoint(carriedHistory = false), agents.sessions.get("s3").forkPoint)
        assertNull(agents.sessions.get("s1").forkPoint)
    }
}
