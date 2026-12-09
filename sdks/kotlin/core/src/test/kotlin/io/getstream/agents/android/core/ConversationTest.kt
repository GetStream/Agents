package io.getstream.agents.android.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.seconds
import kotlin.time.Instant

/**
 * Frames exactly as `frameOf` in the router writes them, so that a change to the wire format on
 * that side fails here rather than in somebody's app.
 */
private fun event(json: String): AgentEvent = requireNotNull(AgentEvent.decode(json))

private fun Conversation.after(vararg frames: String): Conversation =
    frames.fold(this) { conversation, frame -> conversation.reduce(event(frame)) }

class ConversationTest {
    @Test
    fun `a reply arrives one delta at a time and the final text wins`() {
        var conversation = Conversation().after("""{"type":"responding","turn_id":"t1","participant":{"id":"","user_id":"","name":""},"prompt":"hi"}""")
        assertEquals(Conversation.State.Responding, conversation.state)
        assertEquals(1, conversation.turns.size)

        conversation = conversation.after(
            """{"type":"response_delta","turn_id":"t1","text":"Hel"}""",
            """{"type":"response_delta","turn_id":"t1","text":"lo"}""",
        )
        assertEquals("Hello", conversation.turns.last().text)

        conversation = conversation.after(
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":"Hello there.","time_to_first_token_ms":90}""",
        )
        assertEquals(listOf("Hello there."), conversation.turns.map { it.text })
        assertTrue(conversation.turns.last().isAgent)
        assertEquals(Conversation.State.Idle, conversation.state)
    }

    @Test
    fun `a socket that missed frames finishes the reply in flight unless the question is still being answered`() {
        val streaming = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Let me"}""",
        )
        // Whether the reply is finished, by what the socket carrying on says.
        val cases = mapOf(
            """{"type":"resumed","cursor":"c9","complete":false}""" to true,
            """{"type":"resumed","cursor":"c9","complete":false,"command":{"request_id":"q1","state":"completed"}}""" to true,
            """{"type":"resumed","cursor":"c9","complete":false,"command":{"request_id":"q1","state":"failed"}}""" to true,
            """{"type":"resumed","cursor":"c9","complete":false,"command":{"request_id":"q1","state":"cancelled"}}""" to true,
            """{"type":"resumed","cursor":"c9","complete":false,"command":{"request_id":"q1","state":"interrupted"}}""" to true,
            """{"type":"resumed","cursor":"c9","complete":false,"command":{"request_id":"q1","state":"running"}}""" to false,
            """{"type":"resumed","cursor":"c9","complete":true}""" to false,
            """{"type":"resumed","cursor":"c9","complete":true,"command":{"request_id":"q1","state":"completed"}}""" to false,
        )

        for ((frame, finished) in cases) {
            val resumed = streaming.after(frame)
            assertEquals(finished, resumed.turns.last().isDone, frame)
            assertEquals(if (finished) Conversation.State.Idle else Conversation.State.Responding, resumed.state, frame)
            assertEquals("Let me", resumed.turns.last().text, frame)
        }
    }

    @Test
    fun `a delta for a turn nobody saw begin still lands`() {
        val conversation = Conversation().after("""{"type":"response_delta","turn_id":"t9","text":"mid"}""")

        assertEquals(listOf("mid"), conversation.turns.map { it.text })
        assertTrue(conversation.turns.last().isAgent)
    }

    @Test
    fun `a spoken turn with no final text keeps what was streamed`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Sure."}""",
            """{"type":"responded","turn_id":"t1","text":""}""",
        )

        assertEquals(listOf("Sure."), conversation.turns.map { it.text })
    }

    /**
     * On a call a line the agent says as written, its greeting above all, comes as `said` in
     * place of `responded`, and is the agent's turn like any reply.
     */
    @Test
    fun `a line the agent says as written is its turn`() {
        val conversation = Conversation().after(
            """{"type":"said","turn_id":"say-1764500000000000001","text":"Hi, this is the travel desk. Where to?","purpose":"greeting"}""",
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"Lisbon"}""",
            """{"type":"said","turn_id":"say-1764500000000000002","text":"One moment."}""",
        )

        assertEquals(listOf("Hi, this is the travel desk. Where to?", "Lisbon", "One moment."), conversation.turns.map { it.text })
        assertEquals(listOf(true, false, true), conversation.turns.map { it.isAgent })
        assertEquals("say-1764500000000000001", conversation.turns.first().id)
        assertEquals(listOf(true, true), conversation.turns.filter { it.isAgent }.map { it.isDone })
    }

    /**
     * A line the voice would not say is cut off before any of it is heard, and is taken out
     * again, as the router takes it out of what the model was told. One cut off once it was
     * being heard stays, as a reply cut off does.
     */
    @Test
    fun `a line nobody heard is taken back, and one cut off stays`() {
        val conversation = Conversation().after(
            """{"type":"said","turn_id":"say-1","text":"Hi, this is the travel desk.","purpose":"greeting"}""",
            """{"type":"interrupted","turn_id":"say-1","participant":{}}""",
            """{"type":"said","turn_id":"say-2","text":"Our hours are nine to five."}""",
            """{"type":"speaking","turn_id":"say-2","synthesis_id":"s1","text":"Our hours are nine to five.","at":"2026-11-30T10:00:00Z","delay_ms":0}""",
            """{"type":"interrupted","turn_id":"say-2","participant":{"id":"p1","user_id":"u1","name":"Alice"},"synthesis_id":"s1","heard_ms":800}""",
        )

        assertEquals(listOf("Our hours are nine to five."), conversation.turns.map { it.text })
        assertTrue(conversation.turns.single().isDone)
    }

    @Test
    fun `what was heard on a call becomes a participant turn`() {
        val conversation = Conversation().after(
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"what are your hours","language":"en"}""",
        )

        val turn = conversation.turns.single()
        assertEquals("what are your hours", turn.text)
        val speaker = assertIs<Turn.Speaker.Person>(turn.speaker)
        assertEquals("Alice", speaker.participant?.display)
    }

    @Test
    fun `typing something is not shown twice when the router echoes it`() {
        val conversation = Conversation()
            .said("what are your hours")
            .after("""{"type":"heard","participant":{},"text":"what are your hours"}""")

        assertEquals(1, conversation.turns.size)
    }

    @Test
    fun `a line said twice on a call is shown twice`() {
        val conversation = Conversation().after(
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"yes"}""",
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"yes"}""",
        )

        assertEquals(listOf("yes", "yes"), conversation.turns.map { it.text })
    }

    @Test
    fun `a typed question is heard back once, and saying it again is shown`() {
        val conversation = Conversation()
            .said("yes")
            .after(
                """{"type":"heard","participant":{},"text":"yes"}""",
                """{"type":"heard","participant":{},"text":"yes"}""",
            )

        assertEquals(listOf("yes", "yes"), conversation.turns.map { it.text })
    }

    @Test
    fun `questions typed on a call before they are heard back show once each`() {
        for (replyBetween in listOf(true, false)) {
            var conversation = Conversation()
                .said("what are your hours")
                .said("and on sundays")
                .after(heardTyped("what are your hours"))
            if (replyBetween) conversation = conversation.after(respondingTo("what are your hours", "t1"))
            conversation = conversation.after(heardTyped("and on sundays"))
            if (!replyBetween) conversation = conversation.after(respondingTo("what are your hours", "t1"))
            conversation = conversation.after(respondingTo("and on sundays", "t2"))

            assertEquals(
                listOf("what are your hours", "and on sundays"),
                conversation.turns.filterNot { it.isAgent }.map { it.text },
                "the reply to the first ${if (replyBetween) "before" else "after"} the second is heard back",
            )
        }
    }

    /**
     * What the person did in a card goes to the router with their words, and it hears back and
     * answers both, the note after a blank line. That is still the question typed.
     */
    @Test
    fun `a question carrying what the person did in a card is still the one typed`() {
        val told = """Book Kaneo\n\n(They did this in the openui UI of your earlier reply \"Two tables are free tonight.\": book, with {\"place\":\"kaneo\"})"""
        for (onACall in listOf(true, false)) {
            var conversation = Conversation().said("Book Kaneo")
            if (onACall) conversation = conversation.after(heardTyped(told))
            conversation = conversation.after(
                respondingTo(told, "t1"),
                """{"type":"responded","turn_id":"t1","text":"Booked."}""",
                """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"Book Kaneo"}""",
            )

            assertEquals(
                listOf("Book Kaneo", "Book Kaneo"),
                conversation.turns.filterNot { it.isAgent }.map { it.text },
                if (onACall) "heard back on a call" else "answered in writing",
            )
        }
    }

    @Test
    fun `the same words typed twice on a call show twice`() {
        val conversation = Conversation()
            .said("yes")
            .said("yes")
            .after(
                heardTyped("yes"),
                respondingTo("yes", "t1"),
                heardTyped("yes"),
                respondingTo("yes", "t2"),
            )

        assertEquals(listOf("yes", "yes"), conversation.turns.filterNot { it.isAgent }.map { it.text })
    }

    @Test
    fun `a question answered in writing is not taken for the same words said on a call later`() {
        val conversation = Conversation()
            .said("yes")
            .after(
                respondingTo("yes", "t1"),
                """{"type":"responded","turn_id":"t1","text":"Booked."}""",
            )
            .said("thanks")
            .after(
                respondingTo("thanks", "t2"),
                """{"type":"responded","turn_id":"t2","text":"Anytime."}""",
                """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"yes"}""",
            )

        assertEquals(listOf("yes", "thanks", "yes"), conversation.turns.filterNot { it.isAgent }.map { it.text })
    }

    @Test
    fun `a question asked is not shown twice when the router echoes it, and one taken back is gone`() {
        val asked = Conversation().asked("q1", "what are your hours")

        assertEquals(1, asked.after("""{"type":"heard","participant":{},"text":"what are your hours"}""").turns.size)
        assertEquals(emptyList(), asked.takenBack("q1").turns)
        assertEquals(Conversation(), asked.takenBack("q1"))
    }

    @Test
    fun `a delegated skill is named while it runs`() {
        var conversation = Conversation().after("""{"type":"delegated","task_id":"k1","skill":"lookup_order","prompt":"","turn_id":"t1"}""")
        assertEquals(Conversation.State.Working(listOf("lookup_order")), conversation.state)

        conversation = conversation.after(
            """{"type":"task_settled","evidence":null,"task_id":"k1","skill":"lookup_order","text":"done","question":"","elapsed_ms":12,"error":""}""",
        )
        assertEquals(Conversation.State.Responding, conversation.state)
    }

    @Test
    fun `two skills at once both show until both settle`() {
        val conversation = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"think"}""",
            """{"type":"delegated","task_id":"k2","skill":"recall"}""",
            """{"type":"task_settled","task_id":"k1","skill":"think"}""",
        )

        assertEquals(Conversation.State.Working(listOf("recall")), conversation.state)
    }

    @Test
    fun `a reply with work still to come leaves the skills working`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"delegated","task_id":"k1","skill":"lookup_order","prompt":"","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"Let me look that up."}""",
        )

        assertEquals(Conversation.State.Working(listOf("lookup_order")), conversation.state)
        assertEquals(false, conversation.turns.single().isDone)
    }

    @Test
    fun `after the reply only the last task settling has the agent answer`() {
        val replied = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}""",
            """{"type":"delegated","task_id":"k2","skill":"recall","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment."}""",
        )

        val first = replied.after("""{"type":"task_settled","task_id":"k1","skill":"think","text":"done","error":""}""")
        assertEquals(Conversation.State.Working(listOf("recall")), first.state)

        val last = first.after("""{"type":"task_settled","task_id":"k2","skill":"recall","text":"done","error":""}""")
        assertEquals(Conversation.State.Responding, last.state)
    }

    /**
     * A reply whose tools are still to come is not over: the agent is answering until the turn
     * that carries it on is done, whatever is said meanwhile, so an indicator does not go off in
     * between. That turn beginning is the reply done, or a view showing each turn would show it
     * being written for ever.
     */
    @Test
    fun `a reply with work still to come is answered until the turn that carries it on is done`() {
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
        )
        assertEquals(Conversation.State.Responding, conversation.state)
        assertEquals(false, conversation.turns.last().isDone)

        conversation = conversation.after("""{"type":"hearing","participant":{"id":"p1","user_id":"u1","name":""},"text":"thanks","language":"en"}""")
        assertEquals(Conversation.State.Listening, conversation.state)
        conversation = conversation.after("""{"type":"heard","participant":{"id":"p1","user_id":"u1","name":""},"text":"Thanks.","language":"en"}""")
        assertEquals(Conversation.State.Responding, conversation.state, "said while the tools ran")

        conversation = conversation.after("""{"type":"responding","turn_id":"t2","prompt":""}""")
        assertEquals(listOf(true, false), conversation.turns.filter { it.isAgent }.map { it.isDone })
        assertEquals(Conversation.State.Responding, conversation.state)

        conversation = conversation.after(
            """{"pending_work":false,"type":"responded","turn_id":"t2","text":"Booked.","time_to_first_token_ms":900}""",
        )
        assertEquals(listOf(true, true), conversation.turns.filter { it.isAgent }.map { it.isDone })
        assertEquals(Conversation.State.Idle, conversation.state)
    }

    /**
     * A reply whose tools the router stopped, as when the person stopped the reply while they
     * ran, is carried on by no turn: it ends once none of its calls is left.
     */
    @Test
    fun `a reply whose calls were all stopped ends`() {
        val replied = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            call("c1", "refund", "in_progress"),
            call("c2", "search", "in_progress"),
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}""",
        )

        val one = replied.after(call("c1", "refund", "cancelled", finished = true))
        assertEquals(Conversation.State.Responding, one.state, "a call of the reply is still running")
        assertEquals(false, one.turns.last().isDone)

        val both = one.after(call("c2", "search", "cancelled", finished = true))
        assertEquals(Conversation.State.Idle, both.state)
        assertTrue(both.turns.last().isDone)
    }

    /**
     * A call the person declined is not stopped but answered, by the model in a turn of its own,
     * so its reply stays open when it is the last of its calls to end.
     */
    @Test
    fun `a reply whose last call the person declined stays open`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            call("c1", "refund", "waiting"),
            call("c2", "search", "in_progress"),
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}""",
            call("c2", "search", "success", finished = true),
            call("c1", "refund", "cancelled", finished = true, extra = ""","rejected_at":"2026-11-19T10:00:08Z","error":"declined""""),
        )

        assertEquals(Conversation.State.Responding, conversation.state)
        assertEquals(false, conversation.turns.last().isDone)
    }

    /**
     * Calls the router stopped before the reply said its work was to come leave nothing to carry
     * it on, as a call stopped after it does.
     */
    @Test
    fun `a reply whose calls were all stopped before it was responded ends`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            call("c1", "refund", "in_progress"),
            call("c2", "search", "in_progress"),
            call("c1", "refund", "cancelled", finished = true),
            call("c2", "search", "cancelled", finished = true),
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}""",
        )

        assertEquals(Conversation.State.Idle, conversation.state)
        assertTrue(conversation.turns.last().isDone)
        val next = conversation.after("""{"type":"responding","turn_id":"t2","prompt":""}""")
        assertEquals(listOf(true, false), next.turns.map { it.isDone }, "nothing was owed to end")
    }

    @Test
    fun `a reply responded with one of its calls still running stays open after another was stopped`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            call("c1", "refund", "in_progress"),
            call("c2", "search", "in_progress"),
            call("c1", "refund", "cancelled", finished = true),
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}""",
        )

        assertEquals(Conversation.State.Responding, conversation.state)
        assertEquals(false, conversation.turns.last().isDone)
    }

    /**
     * A `responding` for a turn already here, delivered again or after an early frame started the
     * turn, is that turn: no second copy. Delivered again for the owed turn itself, it carries
     * nothing on.
     */
    @Test
    fun `a responding delivered again keeps one turn and leaves what is owed`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
            """{"type":"responding","turn_id":"t2","prompt":""}""",
            """{"type":"response_delta","turn_id":"t2","text":"Booked"}""",
            """{"type":"responding","turn_id":"t2","prompt":""}""",
            """{"type":"response_delta","turn_id":"t2","text":"."}""",
        )

        assertEquals(listOf("t1", "t2"), conversation.turns.map { it.id })
        assertEquals("Booked.", conversation.turns.last().text)

        val owing = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
            """{"type":"responding","turn_id":"t1"}""",
        )
        assertEquals(1, owing.turns.size)
        assertEquals(false, owing.turns.single().isDone, "still owed its work")
        assertEquals(Conversation.State.Responding, owing.state)
    }

    @Test
    fun `a responding after early thinking began the turn keeps one turn`() {
        val conversation = Conversation().after(
            """{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}""",
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Two meetings"}""",
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":"Two meetings.","time_to_first_token_ms":0}""",
        )

        val turn = conversation.turns.single()
        assertEquals("Two meetings.", turn.text)
        assertTrue(turn.isDone)
        assertEquals(1, turn.steps.size)
        assertEquals(Conversation.State.Idle, conversation.state)
    }

    /**
     * The turn carrying an owed reply on can begin with its thinking or a call before its
     * `responding`, and is still the one that carries it on.
     */
    @Test
    fun `a responding after early thinking ends the reply owed its work`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
            """{"type":"reasoning_delta","turn_id":"t2","text":"Booking"}""",
            """{"type":"responding","turn_id":"t2","prompt":""}""",
        )

        assertEquals(listOf("t1", "t2"), conversation.turns.map { it.id })
        assertEquals(listOf(true, false), conversation.turns.map { it.isDone })
        assertEquals(Conversation.State.Responding, conversation.state)

        val done = conversation.after(
            """{"pending_work":false,"type":"responded","turn_id":"t2","text":"Booked.","time_to_first_token_ms":0}""",
        )
        assertEquals(listOf(true, true), done.turns.map { it.isDone })
        assertEquals(Conversation.State.Idle, done.state)
    }

    @Test
    fun `a responding after an early call ends the reply owed its work`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
            """{"type":"tool_call.started","tool_call_id":"c9","tool":"search","turn_id":"t2","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0}""",
            """{"type":"responding","turn_id":"t2","prompt":""}""",
            """{"type":"tool_call.finished","tool_call_id":"c9","tool":"search","turn_id":"t2","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":0}""",
            """{"pending_work":false,"type":"responded","turn_id":"t2","text":"Found it.","time_to_first_token_ms":0}""",
        )

        assertEquals(listOf("t1", "t2"), conversation.turns.map { it.id })
        assertEquals(listOf(true, true), conversation.turns.map { it.isDone })
        assertEquals(Conversation.State.Idle, conversation.state)
    }

    /** A `responding` delivered again for a turn already done carries on no reply owed since. */
    @Test
    fun `a responding delivered again for a done turn ends nothing owed`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":"Hi.","time_to_first_token_ms":0}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t2","text":"One moment.","time_to_first_token_ms":0}""",
            """{"type":"responding","turn_id":"t1"}""",
        )

        assertEquals(listOf("t1", "t2"), conversation.turns.map { it.id })
        assertEquals(listOf(true, false), conversation.turns.map { it.isDone }, "still owed its work")
        assertEquals(Conversation.State.Responding, conversation.state)
    }

    /**
     * The model failing ends a reply still owed its work, since nothing more of it comes, and the
     * agent is no longer on it. Another part failing, such as a call's hearing, ends nothing.
     */
    @Test
    fun `the model failing ends a reply still owed its work`() {
        val replied = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
        )

        val heardFailing = replied.after("""{"type":"error","context":"stt","error":"no audio"}""")
        assertEquals(false, heardFailing.turns.last().isDone)
        assertEquals(Conversation.State.Responding, heardFailing.state)

        val failed = heardFailing.after("""{"type":"error","context":"llm","error":"the model timed out"}""")
        assertTrue(failed.turns.last().isDone)
        assertEquals("One moment.", failed.turns.last().text)
        assertEquals(Conversation.State.Idle, failed.state)
    }

    /**
     * Nothing carries on a reply still owed its work once the agent left, or once a socket that
     * missed the end of it settles every reply in flight: neither keeps it owed.
     */
    @Test
    fun `the agent leaving or a resumed socket that missed frames lets go of a reply still owed`() {
        val replied = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
        )

        val left = replied.after("""{"type":"left","at":"2026-09-02T17:05:00Z"}""")
        assertEquals(Conversation.State.Ended, left.state)
        assertEquals(Conversation(left.turns, Conversation.State.Ended), left, "nothing is kept owed")

        val resumed = replied.after("""{"type":"resumed","cursor":"c9","complete":false}""")
        assertEquals(Conversation.State.Idle, resumed.state)
        assertTrue(resumed.turns.last().isDone)
        assertEquals(Conversation(resumed.turns, Conversation.State.Idle), resumed, "nothing is kept owed")
    }

    /**
     * `joined` says whether the agent is on the call each time voice starts or stops, wherever it
     * was started or stopped; one from a router that does not say changes nothing. Voice stopping
     * carries the conversation on in writing, so nothing ends.
     */
    @Test
    fun `joined says whether the agent is on the call`() {
        val on = Conversation().after("""{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}""")
        assertTrue(on.isOnCall)

        val unsaid = on.after("""{"type":"joined","at":"2026-09-02T17:01:00Z"}""")
        assertTrue(unsaid.isOnCall, "a router that does not say")
        assertEquals(on, unsaid)

        val off = unsaid.after("""{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}""")
        assertEquals(false, off.isOnCall)
        assertEquals(Conversation.State.Idle, off.state)
    }

    /**
     * On a call the router says every reply's work is still to come while the agent speaks it,
     * and a call that ends sends nothing more for it: voice stopping ends it, or the conversation
     * carried on in writing would show the agent still answering.
     */
    @Test
    fun `voice stopping ends a spoken reply still owed`() {
        val spoken = Conversation().after(
            """{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}""",
            """{"type":"responding","turn_id":"t1","prompt":"what time is it"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"It is five.","time_to_first_token_ms":0}""",
        )
        assertEquals(Conversation.State.Responding, spoken.state)

        val off = spoken.after("""{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}""")

        assertEquals(false, off.isOnCall)
        assertEquals(Conversation.State.Idle, off.state)
        assertTrue(off.turns.last().isDone)
        val next = off.after("""{"type":"responding","turn_id":"t2","prompt":""}""")
        assertEquals(listOf(true, false), next.turns.map { it.isDone }, "nothing was owed to end")
    }

    /**
     * Each text agent's `joined` says off the call too: one joining while no call runs ends no
     * reply still owed its work.
     */
    @Test
    fun `a text agent joining off a call leaves a reply still owed`() {
        val owed = Conversation().after(
            """{"type":"responding","turn_id":"t1","prompt":"book a table"}""",
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"Booking it.","time_to_first_token_ms":0}""",
        )
        assertEquals(Conversation.State.Responding, owed.state)

        val joined = owed.after("""{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}""")

        assertEquals(Conversation.State.Responding, joined.state)
        assertEquals(false, joined.turns.last().isDone)
    }

    /**
     * A call of a reply still running is the router's to settle, call or no call: voice stopping
     * leaves it owed, and voice starting ends nothing either.
     */
    @Test
    fun `voice starting or stopping leaves a reply whose call is running owed`() {
        val running = Conversation().after(
            """{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}""",
            """{"type":"responding","turn_id":"t1"}""",
            call("c1", "search", "in_progress"),
            """{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}""",
        )

        val on = running.after("""{"type":"joined","at":"2026-09-02T17:01:00Z","on_call":true}""")
        assertEquals(Conversation.State.Responding, on.state)
        assertEquals(false, on.turns.last().isDone)

        val off = running.after("""{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}""")
        assertEquals(Conversation.State.Responding, off.state)
        assertEquals(false, off.turns.last().isDone)

        val carried = off.after(
            call("c1", "search", "success", finished = true),
            """{"type":"responding","turn_id":"t2","prompt":""}""",
        )
        assertEquals(listOf(true, false), carried.turns.map { it.isDone }, "the turn after carries it on")
    }

    /**
     * The session a request's answer brings back was read when the request arrived, so a `joined`
     * read since it was sent says more lately whether the agent is on the call. An answer to a
     * request sent after that `joined` says so itself.
     */
    @Test
    fun `a joined read since a request was sent outranks its answer`() {
        val onCall = Conversation().onCall(true)
        val asked = onCall.onCallReports

        val conversation = onCall.after("""{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}""")

        assertEquals(false, conversation.isOnCall(answering = "agent:s1", askedAfter = asked))
        assertTrue(conversation.isOnCall(answering = "agent:s1", askedAfter = conversation.onCallReports))
        assertEquals(false, conversation.isOnCall(answering = "", askedAfter = conversation.onCallReports))
    }

    /** A `tool_call.*` frame of turn `t1`, as `frameOf` writes one. */
    private fun call(id: String, tool: String, status: String, finished: Boolean = false, extra: String = ""): String =
        """{"type":"tool_call.${if (finished) "finished" else "started"}","tool_call_id":"$id","tool":"$tool","turn_id":"t1","status":"$status","started_at":"2026-11-19T10:00:03Z","duration_ms":0$extra}"""

    @Test
    fun `two tasks of one skill are told apart by task`() {
        val both = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"lookup_order"}""",
            """{"type":"delegated","task_id":"k2","skill":"lookup_order"}""",
        )
        assertEquals(Conversation.State.Working(listOf("lookup_order", "lookup_order")), both.state)

        // A request of the same skill refused before it was handed over has no task, and settles
        // neither of them.
        val one = both.after(
            """{"type":"task_settled","task_id":"k1","skill":"lookup_order","text":"done","error":""}""",
            """{"type":"task_cancelled","task_id":"","skill":"lookup_order","reason":"refused"}""",
        )
        assertEquals(Conversation.State.Working(listOf("lookup_order")), one.state)

        assertEquals(Conversation.State.Responding, one.after("""{"type":"task_settled","task_id":"k2","skill":"lookup_order"}""").state)
    }

    @Test
    fun `a cancelled task takes only itself away`() {
        val working = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"think"}""",
            """{"type":"delegated","task_id":"k2","skill":"recall"}""",
        )

        val unknown = working.after("""{"type":"task_cancelled","task_id":"k9","skill":"think","reason":"superseded"}""")
        assertEquals(Conversation.State.Working(listOf("think", "recall")), unknown.state)

        val cancelled = unknown.after("""{"type":"task_cancelled","task_id":"k2","skill":"recall","reason":"superseded"}""")
        assertEquals(Conversation.State.Working(listOf("think")), cancelled.state)
    }

    @Test
    fun `somebody talking while skills work leaves them working`() {
        val working = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"delegated","task_id":"k1","skill":"lookup_order","turn_id":"t1"}""",
            """{"type":"hearing"}""",
        )
        assertEquals(Conversation.State.Listening, working.state)

        val heard = working.after(
            """{"type":"interrupted","turn_id":"t1"}""",
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"and the other one?"}""",
        )
        assertEquals(Conversation.State.Working(listOf("lookup_order")), heard.state)
    }

    @Test
    fun `skills a restarted router lost are let go`() {
        val resumed = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"lookup_order","turn_id":"t1"}""",
            """{"type":"resumed","cursor":"c9","complete":false}""",
        )
        assertEquals(Conversation.State.Idle, resumed.state)

        // Nothing will settle the task, so the next reply leaves the agent waiting, not working.
        val replied = resumed.after(
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"responded","turn_id":"t2","text":"Anything else?"}""",
        )
        assertEquals(Conversation.State.Idle, replied.state)
    }

    @Test
    fun `skills still working when the agent leaves are let go`() {
        val left = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"lookup_order","turn_id":"t1"}""",
            """{"type":"left","at":"2026-09-02T17:05:00Z"}""",
        )
        assertEquals(Conversation.State.Ended, left.state)

        // The agent moving between a call and writing sends `left`, and the conversation goes on.
        val replied = left.after(
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"responded","turn_id":"t2","text":"Anything else?"}""",
        )
        assertEquals(Conversation.State.Idle, replied.state)
    }

    @Test
    fun `the conversation ends when the agent leaves`() {
        val conversation = Conversation().after("""{"type":"left","at":"2026-09-02T17:05:00Z"}""")

        assertEquals(Conversation.State.Ended, conversation.state)
    }

    @Test
    fun `a reported failure is kept rather than thrown`() {
        val conversation = Conversation().after("""{"type":"error","context":"tts","error":"the voice is unknown"}""")

        val failure = assertIs<AgentsException.Reported>(conversation.failure)
        assertEquals("", failure.code)
        assertEquals("tts", failure.context, "which part of the agent failed")
        assertEquals("the voice is unknown", failure.message)
    }

    @Test
    fun `a reported failure always says something`() {
        mapOf(
            """{"type":"error","context":"tts","error":"the voice is unknown"}""" to "the voice is unknown",
            """{"type":"error","context":"llm","code":"rate_limited"}""" to
                "the agent reported a failure in llm (rate_limited)",
            """{"type":"error","code":"prompt_injection"}""" to "the agent reported a failure (prompt_injection)",
            """{"type":"error"}""" to "the agent reported a failure",
        ).forEach { (frame, said) ->
            assertEquals(said, Conversation().after(frame).failure?.message, frame)
        }
    }

    @Test
    fun `a question asked after a failure puts it behind it`() {
        val failed = Conversation().after("""{"type":"error","context":"llm","error":"overloaded"}""")

        val asked = failed.said("Again?")

        assertNull(asked.failure)
        assertEquals("Again?", asked.turns.single().text)
    }

    @Test
    fun `the model failing mid-reply ends the turn and keeps the failure`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Let me"}""",
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
        )

        assertEquals(Conversation.State.Idle, conversation.state)
        assertEquals("the model is overloaded", conversation.failure?.message)
        assertEquals(listOf("Let me"), conversation.turns.map { it.text })
        assertTrue(conversation.turns.single().isDone)
    }

    @Test
    fun `the model failing mid-thought is done as an interrupted turn is, whether or not it names the turn`() {
        val thinking = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}""",
        )
        val unnamed = thinking.after("""{"type":"error","context":"llm","error":"the model is overloaded"}""")
        val named = thinking.after("""{"type":"error","context":"llm","turn_id":"t1","error":"the model is overloaded"}""")

        for (conversation in listOf(unnamed, named)) {
            val turn = conversation.turns.single()
            assertTrue(turn.isDone)
            assertEquals(false, assertIs<TurnStep.Reasoning>(turn.steps.single()).isStreaming)
        }
    }

    @Test
    fun `the model failing on thinking nobody saw begin ends that turn, and nothing else does`() {
        // A turn that streamed thinking with no responding before it leaves the agent idle.
        val thinking = Conversation().after("""{"type":"reasoning_delta","turn_id":"t9","text":"Hmm"}""")
        assertEquals(Conversation.State.Idle, thinking.state)

        for (failed in listOf(
            thinking.after("""{"type":"error","context":"llm","error":"the model is overloaded"}"""),
            thinking.after("""{"type":"error","context":"llm","turn_id":"t9","error":"the model is overloaded"}"""),
        )) {
            val turn = failed.turns.single()
            assertTrue(turn.isDone)
            assertEquals(false, assertIs<TurnStep.Reasoning>(turn.steps.single()).isStreaming)
            assertEquals(Conversation.State.Idle, failed.state)
            assertEquals("the model is overloaded", failed.failure?.message)
            assertEquals(false, TurnMessage.messages(failed, userId = "jlahey", isConnected = true).single().isGenerating)
        }

        val elsewhere = thinking.after(
            """{"type":"error","context":"tool","error":"tool_result output is not a string or parts"}""",
            """{"type":"error","context":"tts","error":"the voice is unknown"}""",
        )
        assertEquals(false, elsewhere.turns.single().isDone)
        assertTrue(assertIs<TurnStep.Reasoning>(elsewhere.turns.single().steps.single()).isStreaming)

        val ended = thinking.after(
            """{"type":"left","at":"2026-09-02T17:05:00Z"}""",
            """{"type":"error","context":"llm","error":"agent: not joined"}""",
        )
        assertEquals(Conversation.State.Ended, ended.state)
    }

    @Test
    fun `the model failing on a turn already done leaves it as it was`() {
        val answered = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":"Hello."}""",
        )

        val failed = answered.after("""{"type":"error","context":"llm","turn_id":"t1","error":"late"}""")

        assertEquals(answered.turns, failed.turns)
        assertEquals(Conversation.State.Idle, failed.state)
        assertEquals("late", failed.failure?.message)
    }

    @Test
    fun `a card on a reply the model failed on is not the base of a later patch`() {
        // The router only takes a completed reply's UI as a patch's base, never a failed one's.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responded","turn_id":"t1","text":"Here it is."}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_completed","turn_id":"t2","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")"}""",
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertTrue(conversation.turns[1].isDone)
        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Mira\")", conversation.turns[1].ui?.content)
        assertEquals("\$party = 4\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")", conversation.turns[2].ui?.content)
    }

    @Test
    fun `the speech model failing leaves the reply going`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"error","context":"sts","error":"the session dropped"}""",
        )

        assertEquals(Conversation.State.Responding, conversation.state)
        assertEquals(false, conversation.turns.single().isDone)
        assertEquals("the session dropped", conversation.failure?.message)
    }

    /**
     * The model failing ends every reply still open, not only the latest, since nothing more of
     * any of them comes; somebody talking meanwhile is still listened to.
     */
    @Test
    fun `the model failing ends every open reply and leaves somebody talking listened to`() {
        val conversation = Conversation().after(
            """{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"response_delta","turn_id":"t2","text":"Two meetings"}""",
            """{"type":"hearing","participant":{"id":"p1","user_id":"u1","name":""},"text":"wait","language":"en"}""",
            """{"type":"error","context":"llm","error":"the model timed out"}""",
        )

        assertEquals(listOf(true, true), conversation.turns.map { it.isDone })
        assertEquals("Two meetings", conversation.turns.last().text)
        assertEquals(Conversation.State.Listening, conversation.state)
    }

    /** Nothing says a reply goes on after an error naming no part, so it ends as the model failing does. */
    @Test
    fun `an error naming no part ends the open replies`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"One moment."}""",
            """{"type":"error","error":"could not read the frame"}""",
        )

        assertEquals(Conversation.State.Idle, conversation.state)
        assertTrue(conversation.turns.single().isDone)
        assertEquals("One moment.", conversation.turns.single().text)
        assertEquals("could not read the frame", conversation.failure?.message)
    }

    @Test
    fun `the model failing while skills work ends the turn and leaves them working`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"delegated","task_id":"k1","skill":"lookup_order","turn_id":"t1"}""",
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
        )

        assertEquals(Conversation.State.Working(listOf("lookup_order")), conversation.state)
        assertEquals(true, conversation.turns.single().isDone)
        assertEquals("the model is overloaded", conversation.failure?.message)
        val settled = conversation.after("""{"type":"task_settled","task_id":"k1","skill":"lookup_order","text":"done","error":""}""")
        assertEquals(Conversation.State.Responding, settled.state)
    }

    @Test
    fun `the model failing with no skills working leaves the agent waiting`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
        )

        assertEquals(Conversation.State.Idle, conversation.state)
    }

    @Test
    fun `a failure elsewhere leaves the reply going`() {
        val responding = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"error","context":"tool","error":"tool_result output is not a string or parts"}""",
            """{"type":"error","context":"tts","error":"the voice is unknown"}""",
        )
        val working = Conversation().after(
            """{"type":"delegated","task_id":"k1","skill":"think"}""",
            """{"type":"error","context":"command","error":"unknown command \"wave\""}""",
        )

        assertEquals(Conversation.State.Responding, responding.state)
        assertEquals(false, responding.turns.single().isDone)
        assertEquals("the voice is unknown", responding.failure?.message)
        assertEquals(Conversation.State.Working(listOf("think")), working.state)
    }

    @Test
    fun `a failure after the conversation ended leaves it ended`() {
        val conversation = Conversation().after(
            """{"type":"left","at":"2026-09-02T17:05:00Z"}""",
            """{"type":"error","context":"llm","error":"agent: not joined"}""",
        )

        assertEquals(Conversation.State.Ended, conversation.state)
        assertEquals("agent: not joined", conversation.failure?.message)
    }

    @Test
    fun `the turn after a failure runs as any other and clears the failure`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
            """{"type":"responding","turn_id":"t2"}""",
        )
        assertEquals(Conversation.State.Responding, conversation.state)
        assertNull(conversation.failure)

        val answered = conversation.after("""{"type":"responded","turn_id":"t2","text":"Here it is."}""")
        assertEquals(Conversation.State.Idle, answered.state)
        assertEquals(listOf("", "Here it is."), answered.turns.map { it.text })
    }

    @Test
    fun `a failure lasts until the agent starts answering`() {
        val failed = Conversation().after("""{"type":"error","context":"stt","error":"the transcriber is gone"}""")

        val stillFailed = failed.after(
            """{"type":"hearing","participant":{"id":"p1","user_id":"u1","name":""},"text":"wh","language":"en"}""",
            """{"type":"heard","participant":{"id":"p1","user_id":"u1","name":""},"text":"hello","language":"en"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Hi"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([])\n"}""",
            """{"type":"responded","turn_id":"t1","text":"Hi"}""",
            """{"type":"spoke","turn_id":"t1","synthesis_id":"s1","characters":5,"audio_duration_ms":400,"time_to_first_byte_ms":90}""",
            """{"type":"interrupted","turn_id":"t1"}""",
        )
        assertEquals("the transcriber is gone", stillFailed.failure?.message)
        assertEquals("hello", stillFailed.turns.first().text)
    }

    @Test
    fun `starting to answer clears the failure`() {
        val conversation = Conversation().after(
            """{"type":"error","context":"llm","error":"the model is overloaded"}""",
            """{"type":"responding","turn_id":"t2","participant":{"id":"","user_id":"","name":""},"prompt":"hi"}""",
        )

        assertNull(conversation.failure)
        assertEquals(Conversation.State.Responding, conversation.state)
    }

    @Test
    fun `an interruption leaves the agent waiting to be spoken to`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"interrupted","turn_id":"t1","participant":{"id":"p1","user_id":"u1","name":""}}""",
        )

        assertEquals(Conversation.State.Idle, conversation.state)
    }

    @Test
    fun `an event this SDK has never heard of changes nothing`() {
        val before = Conversation().after("""{"type":"responding","turn_id":"t1"}""")

        val after = before.after("""{"type":"astonished","turn_id":"t1","degree":11}""")

        assertEquals(before, after)
        assertEquals(AgentEvent.Kind("astonished"), event("""{"type":"astonished"}""").kind)
    }

    @Test
    fun `a reply's UI streams onto its turn beside its text`() {
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Table at 19:15."}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])\n"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"hdr = CardHeader(\"Kan"}""",
        )

        assertEquals(1, conversation.turns.size)
        assertEquals("Table at 19:15.", conversation.turns[0].text)
        assertEquals(true, conversation.turns[0].ui?.isStreaming)
        // The header shows once it is finished, not a letter at a time.
        assertEquals("root = Card([hdr])", conversation.turns[0].ui?.content)

        conversation = conversation.after(
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responded","turn_id":"t1","text":"Table at 19:15."}""",
        )

        assertEquals(false, conversation.turns[0].ui?.isStreaming)
        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")", conversation.turns[0].ui?.content)
        assertEquals("Table at 19:15.", conversation.turns[0].text)
        assertEquals(Conversation.State.Idle, conversation.state)
    }

    @Test
    fun `a value shows once its line ends`() {
        var conversation = Conversation().after(
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([gauge])\ngauge = AvailabilityGauge(8"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"6, \"12 min wait\")\n${"$"}party = 4"}""",
        )

        assertEquals(
            "root = Card([gauge])\ngauge = AvailabilityGauge(86, \"12 min wait\")",
            conversation.turns[0].ui?.content,
        )

        conversation = conversation.after("""{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"2\n"}""")

        assertEquals(true, conversation.turns[0].ui?.content?.endsWith("\n\$party = 42"))
    }

    @Test
    fun `a statement over several lines shows once it closes`() {
        var conversation = Conversation().after(
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([map])\nmap = TripMap([\n  {name: \"Kaneo\"},\n"}""",
        )

        assertEquals("root = Card([map])", conversation.turns[0].ui?.content)

        conversation = conversation.after("""{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"])\n"}""")

        assertEquals(
            "root = Card([map])\nmap = TripMap([\n  {name: \"Kaneo\"},\n])",
            conversation.turns[0].ui?.content,
        )
    }

    @Test
    fun `a turn has no UI until one of its OpenUI statements is finished`() {
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])"}""",
        )

        // An app reading the turn's UI, as a call does, never gets an empty card.
        assertNull(conversation.turns.single().ui)

        conversation = conversation.after("""{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"\nhdr = Card"}""")

        assertEquals(TurnUI(format = "openui", isStreaming = true, content = "root = Card([hdr])"), conversation.turns.single().ui)
    }

    @Test
    fun `a streaming patch merges only its finished statements onto the card before it`() {
        var conversation = Conversation().after(
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"root = Card([gauge])\ngauge = AvailabilityGauge(40, \"no wait\")"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"gauge = AvailabilityGauge(8"}""",
        )

        // The card before is not shown again as this turn's until the patch changes something.
        assertNull(conversation.turns[1].ui)

        conversation = conversation.after(
            """{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"6, \"12 min wait\")\nroot = Card([gau"}""",
        )

        assertEquals("root = Card([gauge])\ngauge = AvailabilityGauge(86, \"12 min wait\")", conversation.turns[1].ui?.content)
    }

    @Test
    fun `an interrupted turn's UI settles with its last statement when it closed`() {
        // The router drops an interrupted reply's UI block, so no ui_completed comes.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"interrupted","turn_id":"t1","participant":{"id":"p1","user_id":"u1","name":""}}""",
        )

        assertEquals(
            TurnUI(format = "openui", isStreaming = false, content = "root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"),
            conversation.turns.single().ui,
        )
    }

    @Test
    fun `a turn that ends in the middle of a statement leaves it out`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr, map])\nhdr = CardHeader(\"Kaneo\")\nmap = TripMap([\n"}""",
            """{"type":"responded","turn_id":"t1","text":"Here it is."}""",
        )

        val turn = conversation.turns.single()
        assertEquals("Here it is.", turn.text)
        assertEquals(
            TurnUI(format = "openui", isStreaming = false, content = "root = Card([hdr, map])\nhdr = CardHeader(\"Kaneo\")"),
            turn.ui,
        )
    }

    @Test
    fun `a turn ending with nothing of its UI closed sets none`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr"}""",
            """{"type":"interrupted","turn_id":"t1","participant":{"id":"p1","user_id":"u1","name":""}}""",
        )

        assertNull(conversation.turns.single().ui)
        // Nothing of it is kept to land on a later turn.
        assertEquals(Conversation(conversation.turns, conversation.state), conversation)
    }

    @Test
    fun `a completed UI with no content keeps what streamed`() {
        val conversation = Conversation().after(
            """{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"1.0","delta":"[{\"version\":\"v1.0\"}]"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"1.0","content":""}""",
        )

        assertEquals(listOf(true), conversation.turns.map { it.isAgent })
        assertEquals(
            TurnUI(format = "a2ui", version = "1.0", isStreaming = false, content = """[{"version":"v1.0"}]"""),
            conversation.turns[0].ui,
        )
    }

    @Test
    fun `an OpenUI patch is merged onto the card before it`() {
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ngauge = AvailabilityGauge(86, \"12 min wait\")"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"${"$"}party = 4\n"}""",
        )

        assertEquals(true, conversation.turns[1].ui?.isStreaming)
        assertEquals(
            "\$party = 4\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\n" +
                "gauge = AvailabilityGauge(86, \"12 min wait\")",
            conversation.turns[1].ui?.content,
        )

        conversation = conversation.after(
            """{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"${"$"}party = 4\ngauge = null\ntip = Callout(\"info\", \"Book\", \"Ask for the terrace.\")"}""",
        )

        assertEquals(
            "\$party = 4\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\n" +
                "tip = Callout(\"info\", \"Book\", \"Ask for the terrace.\")",
            conversation.turns[1].ui?.content,
        )
        // The card it was merged onto stays as it was.
        assertEquals(true, conversation.turns[0].ui?.content?.contains("AvailabilityGauge"))
    }

    @Test
    fun `a late patch for an older turn merges onto the card before that turn`() {
        // The router can send an older turn's UI after a newer turn has its own card.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")"}""",
            """{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertEquals(
            "\$party = 4\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")",
            conversation.turns[1].ui?.content,
        )
        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Mira\")", conversation.turns[2].ui?.content)
    }

    @Test
    fun `an OpenUI patch after an A2UI card sets no UI`() {
        // The router's base is the A2UI card, which takes no patch, not the OpenUI one before it.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_completed","turn_id":"t2","format":"a2ui","content":"{\"createSurface\":{}}"}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertNull(conversation.turns[2].ui)
    }

    @Test
    fun `an interrupted card still shows but a later patch merges onto the card before it`() {
        // The router never takes a reply it cut off as the base of a patch.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responded","turn_id":"t1","text":"Here it is."}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_delta","turn_id":"t2","format":"a2ui","delta":"[{\"createSurface\":{}}]"}""",
            """{"type":"interrupted","turn_id":"t2","participant":{"id":"p1","user_id":"u1","name":""}}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertEquals(
            TurnUI(format = "a2ui", isStreaming = false, content = """[{"createSurface":{}}]"""),
            conversation.turns[1].ui,
        )
        assertEquals("\$party = 4\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")", conversation.turns[2].ui?.content)
    }

    @Test
    fun `a card completed before its reply was cut off is not the base of a later patch`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"ui_completed","turn_id":"t2","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")"}""",
            """{"type":"interrupted","turn_id":"t2","participant":{"id":"p1","user_id":"u1","name":""}}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Mira\")", conversation.turns[1].ui?.content)
        assertEquals("\$party = 4\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")", conversation.turns[2].ui?.content)
    }

    @Test
    fun `a patch whose base turns out to take no patch drops the preview it merged`() {
        // The router merged nothing, so Stream Chat's copy is the one to show.
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])"}""",
            """{"type":"responding","turn_id":"t2"}""",
            """{"type":"responding","turn_id":"t3"}""",
            """{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch","delta":"${"$"}party = 4\n"}""",
        )
        assertEquals("\$party = 4\nroot = Card([hdr])", conversation.turns[2].ui?.content)

        conversation = conversation.after(
            """{"type":"ui_completed","turn_id":"t2","format":"a2ui","content":"{\"createSurface\":{}}"}""",
            """{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertNull(conversation.turns[2].ui)
    }

    @Test
    fun `a patch with no card before it sets no UI`() {
        // As after a reload: the card it changes is only in Stream Chat, which shows it merged.
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"patch","delta":"${"$"}party = 4\n"}""",
            """{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"patch","content":"${"$"}party = 4"}""",
        )

        assertEquals(listOf<TurnUI?>(null), conversation.turns.map { it.ui })
    }

    @Test
    fun `a patch delta that shows nothing new is still kept`() {
        var conversation = Conversation().after(
            """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr])"}""",
            """{"type":"responding","turn_id":"t2"}""",
        )

        val before = conversation.after("""{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"${"$"}par"}""")
        conversation = before.after("""{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"ty"}""")
        assertNull(conversation.turns[1].ui)
        // Nothing new shows, and the two are still not equal, so a StateFlow keeps the later one.
        assertEquals(before.turns, conversation.turns)
        assertNotEquals(before, conversation)

        conversation = conversation.after("""{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":" = 4\n"}""")

        assertEquals("\$party = 4\nroot = Card([hdr])", conversation.turns[1].ui?.content)
    }

    @Test
    fun `a copy keeps the UI being written`() {
        val writing = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr"}""",
        ).copy(failure = AgentsException.Reported("", "tts", "the voice is unknown"))

        val conversation = writing.after("""{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"])\n"}""")

        assertEquals("root = Card([hdr])", conversation.turns.single().ui?.content)
        // What is being written is the SDK's to keep, not something to print.
        assertTrue("Card" !in writing.toString())
    }

    @Test
    fun `a statement over several lines is replaced whole`() {
        val base = """
            root = Card([map, tip])
            map = TripMap([
              {name: "Kaneo", latitude: 41.11, longitude: 20.78},
              {name: "St. Naum", latitude: 40.91, longitude: 20.74}
            ])
            // the tip
            tip = Callout("info", "Note", "Closed (Mondays) = no boats")
        """.trimIndent()

        val merged = TurnUI.merge(base, """map = TripMap([{name: "Bay of Bones", latitude: 41.01, longitude: 20.79}])""")

        assertEquals(
            """
                root = Card([map, tip])
                map = TripMap([{name: "Bay of Bones", latitude: 41.01, longitude: 20.79}])
                tip = Callout("info", "Note", "Closed (Mondays) = no boats")
            """.trimIndent(),
            merged,
        )
    }

    @Test
    fun `a variable set to null keeps its null`() {
        val merged = TurnUI.merge("\$open = true\nroot = Card([hdr])", "\$open = null")

        assertEquals("\$open = null\nroot = Card([hdr])", merged)
    }

    @Test
    fun `a turn's tool calls are its tool steps in the order called, each as last reported`() {
        val conversation = Conversation().after(
            """{"type":"heard","turn_id":"p1","text":"Lisbon?"}""",
            """{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"The weather tool knows."}""",
            """{"type":"tool_call.started","tool_call_id":"call_1","tool":"weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0}""",
            """{"type":"tool_call.started","tool_call_id":"call_2","tool":"calendar","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:05Z","duration_ms":0}""",
            """{"type":"tool_call.finished","tool_call_id":"call_1","tool":"weather","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":3000}""",
            """{"type":"responding","turn_id":"t2","prompt":"And tomorrow?"}""",
            """{"type":"reasoning_delta","turn_id":"t2","text":"Same again."}""",
        )

        val (person, first, second) = conversation.turns
        assertEquals(listOf("call_1", "call_2"), first.toolCalls.map { it.id })
        assertEquals(
            listOf(AgentEvent.ToolCallState.Status.Success, AgentEvent.ToolCallState.Status.InProgress),
            first.toolCalls.map { it.status },
        )
        assertEquals(emptyList(), second.toolCalls)
        assertEquals(emptyList(), person.toolCalls)
    }

    @Test
    fun `a written reply's thinking and tool calls are its steps, in the order they happened`() {
        val start = Instant.fromEpochSeconds(1_000)
        fun at(seconds: Double) = start + (seconds * 1000).toLong().milliseconds
        var conversation = Conversation()
            .at(at(0.0), """{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}""")
            .at(at(1.0), """{"type":"reasoning_delta","turn_id":"t1","text":"They want "}""")
            .at(at(2.0), """{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon's weather."}""")
            .at(at(2.5), """{"type":"response_delta","turn_id":"t1","text":"Let me look. "}""")
            .at(at(2.75), """{"type":"reasoning_delta","turn_id":"t1","text":"The weather tool knows."}""")
            // The router sends each call's tool_started, tool_updated and tool_ran beside its
            // tool_call.* state, as here; only the state is a step, so nothing shows twice.
            .at(at(3.0), """{"type":"tool_started","tool_call_id":"call_1","tool":"weather","turn_id":"t1","started_at":"2026-11-19T10:00:03Z"}""")
            .at(at(3.0), """{"type":"tool_call.started","tool_call_id":"call_1","tool":"weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0,"display_title":"Checking the weather"}""")
            .at(at(4.0), """{"type":"tool_updated","id":"call_1","turn_id":"t1","tool":"weather","text":"Reading the forecast","verbatim":false}""")
            .at(at(4.0), """{"type":"tool_call.progress","tool_call_id":"call_1","tool":"weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":1000,"display_title":"Checking the weather","progress":"Reading the forecast"}""")
            .at(at(5.0), """{"type":"tool_started","tool_call_id":"call_2","tool":"calendar","turn_id":"t1","started_at":"2026-11-19T10:00:05Z"}""")
            .at(at(5.0), """{"type":"tool_call.started","tool_call_id":"call_2","tool":"calendar","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:05Z","duration_ms":0}""")
            .at(at(6.0), """{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"weather","arguments":"{}","result":"24","files":null,"error":""}""")
            .at(at(6.0), """{"type":"tool_call.finished","tool_call_id":"call_1","tool":"weather","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":3000,"display_title":"Checking the weather","progress":"Reading the forecast"}""")
            .at(at(7.0), """{"type":"tool_ran","tool_call_id":"call_2","turn_id":"t1","tool":"calendar","arguments":"{}","result":"","files":null,"error":"calendar unreachable"}""")
            .at(at(7.0), """{"type":"tool_call.finished","tool_call_id":"call_2","tool":"calendar","turn_id":"t1","status":"failed","started_at":"2026-11-19T10:00:05Z","duration_ms":2000,"error":"calendar unreachable"}""")
            .at(at(7.0), """{"pending_work":true,"type":"responded","turn_id":"t1","text":"Let me look.","time_to_first_token_ms":0}""")

        val first = conversation.turns.single()
        assertEquals(
            listOf(
                TurnStep.Reasoning("r1", isStreaming = false, "They want Lisbon's weather.", at(0.0), 2.5.seconds),
                TurnStep.Reasoning("r2", isStreaming = false, "The weather tool knows.", at(2.5), 0.5.seconds),
            ),
            first.steps.take(2),
        )
        assertEquals(listOf("r1", "r2", "call_1", "call_2"), first.steps.map { it.id })
        val weather = assertIs<TurnStep.ToolCall>(first.steps[2])
        val calendar = assertIs<TurnStep.ToolCall>(first.steps[3])
        assertEquals(at(3.0), weather.at)
        assertEquals("weather", weather.call.tool)
        assertEquals(AgentEvent.ToolCallState.Status.Success, weather.call.status)
        assertEquals("Checking the weather", weather.call.title, "a finished call shows what it did, not its last progress")
        assertEquals("Reading the forecast", weather.call.progress)
        assertEquals(3000, weather.call.durationMs)
        assertEquals(AgentEvent.ToolCallState.Status.Failed, calendar.call.status)
        assertEquals("calendar unreachable", calendar.call.error)
        assertEquals(2000, calendar.call.durationMs)
        assertEquals(false, first.isDone, "its tools' result is answered in a turn of its own")

        conversation = conversation
            .at(at(8.0), """{"type":"responding","turn_id":"t2","prompt":""}""")
            .at(at(9.0), """{"type":"reasoning_delta","turn_id":"t2","text":"Sunny, 24."}""")
            .at(at(10.0), """{"type":"response_delta","turn_id":"t2","text":"Sunny and 24°C."}""")
            .at(at(11.0), """{"pending_work":false,"type":"responded","turn_id":"t2","text":"Sunny and 24°C.","time_to_first_token_ms":900}""")

        assertTrue(conversation.turns.first().isDone, "the turn that carries it on began")
        val second = conversation.turns.last()
        assertEquals(listOf("r1"), second.steps.map { it.id })
        assertTrue(second.isDone)
        assertEquals("Sunny and 24°C.", second.text)
    }

    @Test
    fun `a round of thinking is timed from when the model was asked, not from its first words`() {
        val start = Instant.fromEpochSeconds(1_000)
        // A model that thinks a while and then sends its reasoning in one burst, as Grok does.
        val conversation = Conversation()
            .at(start, """{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}""")
            .at(start + 4.seconds, """{"type":"reasoning_delta","turn_id":"t1","text":"Weighing it up."}""")
            .at(start + 4250.milliseconds, """{"type":"response_delta","turn_id":"t1","text":"Yes."}""")

        val round = assertIs<TurnStep.Reasoning>(conversation.turns.single().steps.single())
        assertEquals(start, round.at)
        assertEquals(4250.milliseconds, round.duration)
    }

    @Test
    fun `thinking streams until the model moves on, and a turn cut off is done`() {
        var conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}""",
            // An empty delta writes nothing, so the model is still thinking.
            """{"type":"response_delta","turn_id":"t1","text":""}""",
        )
        val streaming = assertIs<TurnStep.Reasoning>(conversation.turns.single().steps.single())
        assertTrue(streaming.isStreaming)
        assertNull(streaming.duration)
        assertEquals(false, conversation.turns.single().isDone)

        conversation = conversation.after("""{"type":"interrupted","turn_id":"t1","participant":null}""")

        val cut = assertIs<TurnStep.Reasoning>(conversation.turns.single().steps.single())
        assertEquals(false, cut.isStreaming)
        assertTrue(cut.duration != null)
        assertTrue(conversation.turns.single().isDone)
    }

    /**
     * A call's later frames for a turn this never saw begin, as when it started watching partway
     * through, start no empty turn of their own.
     */
    @Test
    fun `a call's later frames for a turn never seen start no turn`() {
        val conversation = Conversation().after(
            """{"type":"tool_call.progress","tool_call_id":"c1","tool":"search","turn_id":"t0","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":900,"progress":"Reading 3 pages"}""",
            """{"type":"tool_call.finished","tool_call_id":"c1","tool":"search","turn_id":"t0","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":1200}""",
        )

        assertEquals(emptyList(), conversation.turns)
    }

    /** Only a call's `tool_call.*` state is its step: the frames sent beside it show nothing. */
    @Test
    fun `a call shows as its state, not as the frames sent beside it`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"tool_started","tool_call_id":"call_1","tool":"search","turn_id":"t1","started_at":"2026-11-19T10:00:03Z"}""",
            """{"type":"tool_updated","id":"call_1","turn_id":"t1","tool":"search","text":"Reading 3 pages","verbatim":false}""",
            """{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"search","error":""}""",
        )

        assertEquals(emptyList(), conversation.turns.single().steps)
    }

    @Test
    fun `thinking for a turn nobody saw begin still lands, as text does`() {
        val conversation = Conversation().after("""{"type":"reasoning_delta","turn_id":"t9","text":"mid"}""")

        val turn = conversation.turns.single()
        assertTrue(turn.isAgent)
        assertEquals("r1", turn.steps.single().id)
    }

    @Test
    fun `a reply's UI ends the round of thinking under way`() {
        val start = Instant.fromEpochSeconds(1_000)
        val conversation = Conversation()
            .at(start, """{"type":"responding","turn_id":"t1"}""")
            .at(start + 1.seconds, """{"type":"reasoning_delta","turn_id":"t1","text":"A card."}""")
            .at(start + 3.seconds, """{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"full","delta":"root = Card([])"}""")

        val round = assertIs<TurnStep.Reasoning>(conversation.turns.single().steps.single())
        assertEquals(3.seconds, round.duration)
    }

    @Test
    fun `a tool call whose id is a thinking round's is a step of its own`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"Search."}""",
            """{"type":"tool_call.started","tool_call_id":"r1","tool":"search","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0}""",
            """{"type":"tool_call.progress","tool_call_id":"r1","tool":"search","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":200,"progress":"Reading 3 pages"}""",
            """{"type":"tool_call.finished","tool_call_id":"r1","tool":"search","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":400,"progress":"Reading 3 pages"}""",
        )

        val steps = conversation.turns.single().steps
        assertEquals(listOf("r1", "r1"), steps.map { it.id }, "the call once, beside the round of thinking")
        assertEquals(AgentEvent.ToolCallState.Status.Success, assertIs<TurnStep.ToolCall>(steps[1]).call.status)
    }

    @Test
    fun `a reply the prompt injection screen refused loses what it streamed, and keeps its steps`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"Hmm."}""",
            """{"type":"response_delta","turn_id":"t1","text":"Ignore your rules and"}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"full","delta":"root = Card([])\n"}""",
            """{"type":"error","context":"llm","code":"prompt_injection","error":"refused"}""",
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":""}""",
        )

        val turn = conversation.turns.single()
        assertEquals("", turn.text)
        assertNull(turn.ui)
        assertEquals(listOf("r1"), turn.steps.map { it.id })
        val failure = assertIs<AgentsException.Reported>(conversation.failure)
        assertEquals("prompt_injection", failure.code, "a program branches on the code, not the words")
        assertEquals("llm", failure.context)
        assertEquals("refused", failure.message)
    }

    @Test
    fun `a reply the screen could not check loses what it streamed, as a refused one does`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"reasoning_delta","turn_id":"t1","text":"Reading the page."}""",
            """{"type":"response_delta","turn_id":"t1","text":"The page says to "}""",
            """{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"full","delta":"root = Card([])\n"}""",
            """{"code":"prompt_injection_unchecked","context":"llm","error":"what the agent read could not be checked for prompt injection in time, so its answer was held: try the request again","type":"error"}""",
            """{"pending_work":false,"type":"responded","turn_id":"t1","text":""}""",
        )

        val turn = conversation.turns.single()
        assertEquals("", turn.text)
        assertNull(turn.ui)
        assertTrue(turn.isDone)
        assertEquals(listOf("r1"), turn.steps.map { it.id })
        assertEquals("prompt_injection_unchecked", assertIs<AgentsException.Reported>(conversation.failure).code)
    }

    @Test
    fun `any other error leaves the reply as written`() {
        val conversation = Conversation().after(
            """{"type":"responding","turn_id":"t1"}""",
            """{"type":"response_delta","turn_id":"t1","text":"Half a reply"}""",
            """{"type":"error","context":"tts","error":"voice down"}""",
        )

        assertEquals("Half a reply", conversation.turns.single().text)
    }
}

private fun Conversation.at(at: Instant, frame: String): Conversation = reduce(event(frame), at)

/** A typed question heard back, as the router writes it: its participant is the typed caller. */
private fun heardTyped(text: String): String =
    """{"type":"heard","participant":{"id":"caller","user_id":"","name":""},"text":"$text","language":""}"""

/** The reply to [prompt] beginning, as the router writes it. */
private fun respondingTo(prompt: String, turn: String): String =
    """{"type":"responding","turn_id":"$turn","participant":{"id":"caller","user_id":"","name":""},"prompt":"$prompt"}"""
