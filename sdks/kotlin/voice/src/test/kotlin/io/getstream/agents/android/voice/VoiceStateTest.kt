package io.getstream.agents.android.voice

import android.content.ContextWrapper
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.Turn
import io.getstream.agents.android.core.TurnStep
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.coroutines.resume
import kotlin.coroutines.suspendCoroutine
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlin.time.Instant

private const val CALL_SESSION = """{"id":"s1","call_id":"s1","call_type":"agent","user_id":"john","agent_id":"a1","state":"live","modality":"voice","created_at":"2026-09-24T04:03:19Z","text":false}"""

class VoiceStateTest {

    @Test
    fun resolvesTargetPhaseAndActiveFlags() {
        val speaking = resolveVoiceTargetPhase(
            agentIsAudible = true,
            personSpeaking = false,
            conversationState = Conversation.State.Responding,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Speaking, speaking)
        assertTrue(speaking.isActive)

        val working = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = false,
            conversationState = Conversation.State.Working(listOf("web_search", "calendar")),
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Working(listOf("web_search", "calendar")), working)
        assertTrue(working.isActive)

        val listening = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = true,
            conversationState = Conversation.State.Idle,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Listening, listening)
        assertTrue(listening.isActive)
    }

    @Test
    fun captionPacingHoldsIncompleteWords() {
        assertEquals("Hello", VoiceCaptionTracker.said("Hello world", 8))
        assertEquals("Hello world", VoiceCaptionTracker.said("Hello world", 11))
        assertEquals("", VoiceCaptionTracker.said("Hello", 3))
    }

    @Test
    fun previewStartsMutesAndHangsUp() {
        val state = VoiceState.preview(phase = CallConnectionState.Idle)
        assertFalse(state.isActive.value)

        state.start()
        assertTrue(state.isActive.value)
        assertEquals(CallConnectionState.Listening, state.phase.value)

        state.toggleMute()
        assertTrue(state.isMuted.value)

        state.hangUp()
        assertFalse(state.isActive.value)
        assertEquals(CallConnectionState.Idle, state.phase.value)
    }

    @Test
    fun excludesPreExistingChatTurnsFromLiveVoice() {
        val chatTurn = Turn(
            id = "chat-1",
            speaker = Turn.Speaker.Agent,
            text = "Previous text reply",
            at = Instant.fromEpochMilliseconds(1_000L),
        )
        val voiceTurn = Turn(
            id = "voice-1",
            speaker = Turn.Speaker.Person(null),
            text = "Hello LIX",
            at = Instant.fromEpochMilliseconds(2_000L),
        )

        assertNull(filterLiveVoiceTurn(listOf(chatTurn), setOf("chat-1")))
        assertEquals(voiceTurn, filterLiveVoiceTurn(listOf(chatTurn, voiceTurn), setOf("chat-1")))
    }

    @Test
    fun showsTheToolsOfTheAnswerOnTheCallUntilTheAgentTalksThenOnlyThoseRunningOrFailed() {
        val at = Instant.fromEpochMilliseconds(1_000L)
        fun call(id: String, turn: String, status: AgentEvent.ToolCallState.Status, durationMs: Long, progress: String = "") =
            AgentEvent.ToolCallState(
                id = id, tool = "look_up_order", turnId = turn, status = status, progress = progress,
                startedAt = null, durationMs = durationMs, approvedAt = null, rejectedAt = null, error = "",
            )
        fun agent(id: String, call: AgentEvent.ToolCallState, done: Boolean) =
            Turn(id = id, speaker = Turn.Speaker.Agent, text = "", at = at, steps = listOf(TurnStep.ToolCall(call, at)), isDone = done)
        fun answer(id: String, text: String) = Turn(id = id, speaker = Turn.Speaker.Agent, text = text, at = at)
        val written = agent("t0", call("c0", "t0", AgentEvent.ToolCallState.Status.Success, 50L), done = true)
        val startedAt = HashMap<String, Long>()

        // The agent opens the call with a tool right after an answer written before it: only the
        // call's own answer is the call screen's.
        val greeting = agent("t1", call("c1", "t1", AgentEvent.ToolCallState.Status.InProgress, 1_200L, "Finding A-1042"), done = false)
        val running = voiceToolCalls(listOf(written, greeting), isAnswering = true, setOf("t0"), startedAt, nowMillis = 10_000L)
        assertEquals(listOf("c1"), running.map { it.id })
        assertEquals("Finding A-1042" to "Look up order", running.single().title to running.single().detail)
        assertEquals(8_800L, running.single().startedAtMillis, "as long ago as it has run")

        val finished = call("c1", "t1", AgentEvent.ToolCallState.Status.Success, 1_900L)
        val shown = listOf(VoiceToolCall("c1", "Look up order", AgentEvent.ToolCallState.Status.Success, null, 8_800L, 1_900L))
        val stillOnIt = agent("t1", finished, done = false)
        assertEquals(shown, voiceToolCalls(listOf(written, stillOnIt), isAnswering = false, setOf("t0"), startedAt, 11_000L), "its turn is not done")
        val answered = agent("t1", finished, done = true)
        assertEquals(shown, voiceToolCalls(listOf(written, answered), isAnswering = true, setOf("t0"), startedAt, 11_000L), "still answering")

        assertEquals(emptyList(), voiceToolCalls(listOf(written, answered), isAnswering = false, setOf("t0"), startedAt, 12_000L), "done")

        // As on a call: the router counts the agent on the answer while it talks, so it is never
        // done there. The done call goes once the agent talks; one still running stays.
        val carried = listOf(written, answered, answer("t2", ""))
        assertEquals(shown, voiceToolCalls(carried, isAnswering = true, setOf("t0"), startedAt, 12_000L), "no words yet")
        val next = call("c2", "t2", AgentEvent.ToolCallState.Status.InProgress, 0L)
        val talking = Turn(
            id = "t2", speaker = Turn.Speaker.Agent, text = "Just a second.", at = at,
            steps = listOf(TurnStep.ToolCall(next, at)),
        )
        val whileTalking = voiceToolCalls(listOf(written, answered, talking), isAnswering = true, setOf("t0"), startedAt, 12_000L)
        assertEquals(listOf("c2"), whileTalking.map { it.id }, "the running call stays, the done one goes")
        val told = listOf(written, answered, answer("t2", "Your order ships today."))
        assertEquals(emptyList(), voiceToolCalls(told, isAnswering = true, setOf("t0"), startedAt, 12_000L), "talking, nothing running")

        // A failure stays once the agent talks: it says what went wrong.
        val failedCall = call("c3", "t2", AgentEvent.ToolCallState.Status.Failed, 90L)
        val failing = Turn(
            id = "t2", speaker = Turn.Speaker.Agent, text = "Your order ships today.", at = at,
            steps = listOf(TurnStep.ToolCall(failedCall, at)),
        )
        val afterFailure = voiceToolCalls(listOf(written, answered, failing), isAnswering = true, setOf("t0"), startedAt, 13_000L)
        assertEquals(listOf("c3"), afterFailure.map { it.id }, "the failure stays while the agent talks")
    }

    @Test
    fun mapsAgentErrorContextsToTypedVoiceTroubles() {
        assertEquals(VoiceTrouble.SpeechRecognition, voiceTroubleForContext("stt"))
        assertEquals(VoiceTrouble.Model, voiceTroubleForContext("llm"))
        assertEquals(VoiceTrouble.Model, voiceTroubleForContext("sts"))
        assertEquals(VoiceTrouble.VoiceSynthesis, voiceTroubleForContext("tts"))
        assertEquals(VoiceTrouble.Agent, voiceTroubleForContext("other"))
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun forSessionWaitsForSessionAndCancelsCleanlyOnHangUp() = runTest {
        val sessionFlow = MutableStateFlow<AgentSession?>(null)
        val state = VoiceState.forSession(scope = this, session = sessionFlow)

        assertFalse(state.isActive.value)
        assertEquals(CallConnectionState.Idle, state.phase.value)

        state.start()
        testScheduler.runCurrent()
        assertTrue(state.isActive.value)
        assertEquals(CallConnectionState.Connecting, state.phase.value)

        state.hangUp()
        testScheduler.runCurrent()
        assertFalse(state.isActive.value)
        assertEquals(CallConnectionState.Idle, state.phase.value)
    }

    @Test
    fun forSessionFailsWithoutAndroidContext() = runBlocking {
        val chatSessionJson =
            """{"id":"s1","call_id":"","call_type":"","user_id":"john","agent_id":"a1","state":"live","modality":"chat","created_at":"2026-09-24T04:03:19Z","text":true}"""
        val router = TestRouter().apply { answer = { Reply(200, chatSessionJson) } }
        try {
            val agents = StreamAgents(url = router.url, customerId = "acme")
            val chat = agents.agent("docs").chat()
            val sessionFlow = MutableStateFlow<AgentSession?>(chat)
            val state = VoiceState.forSession(scope = this, session = sessionFlow)

            state.start()
            val failed = withTimeout(5.seconds) {
                state.phase.first { it == CallConnectionState.Failed }
            }
            assertEquals(CallConnectionState.Failed, failed)
            val trouble = state.error.value
            assertTrue(trouble is VoiceTrouble.Custom && trouble.detail.contains("Context", ignoreCase = true))

            state.close()
            chat.close()
            agents.close()
        } finally {
            router.close()
        }
    }

    @Test
    fun `a start after a failed one leaves the failed voice session first`() = onRouter { router, agents, scope ->
        val made = CopyOnWriteArrayList<VoiceSession>()
        val state = VoiceState.createInternal(scope) {
            VoiceSession.resume(ContextWrapper(null), agents, "s1").also { made += it }
        }

        state.start()
        // With no Stream key the join fails, and the voice session it was on stays open.
        withTimeout(5.seconds) { state.phase.first { it == CallConnectionState.Failed } }
        val failed = made.single()
        assertTrue(failed.session.isConnected.value)

        state.start()
        until { made.size == 2 }
        until { !failed.session.isConnected.value }
        assertTrue(router.socketsClosed.isNotEmpty(), "the failed voice session's socket was never closed")
        state.close()
    }

    @Test
    fun `hanging up while the agent is put on the call takes it off again`() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            val creating = CompletableDeferred<Unit>()
            val left = CompletableDeferred<Unit>()
            val state = VoiceState.createInternal(scope, onLeave = { left.complete(Unit) }) {
                creating.complete(Unit)
                awaitCancellation()
            }

            state.start()
            withTimeout(5.seconds) { creating.await() }
            state.hangUp()

            withTimeout(5.seconds) { left.await() }
            assertEquals(CallConnectionState.Idle, state.phase.value)
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun `a voice session made after hanging up is left`() = onRouter { _, agents, scope ->
        val voice = VoiceSession.resume(ContextWrapper(null), agents, "s1")
        val creating = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        val left = AtomicInteger()
        val state = VoiceState.createInternal(scope, onLeave = { left.incrementAndGet() }) {
            creating.complete(Unit)
            // Made whatever happens meanwhile, as a session the router already opened is.
            suspendCoroutine { done -> release.invokeOnCompletion { done.resume(Unit) } }
            voice
        }

        state.start()
        withTimeout(5.seconds) { creating.await() }
        state.hangUp()
        release.complete(Unit)

        until { !voice.session.isConnected.value }
        until { left.get() == 1 }
        assertEquals(CallConnectionState.Idle, state.phase.value)
    }

    @Test
    fun `a start waits for the hang-up before it, so its leave cannot stop the new call`() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            val creates = AtomicInteger()
            val leaving = CompletableDeferred<Unit>()
            val leaveHeld = CompletableDeferred<Unit>()
            val state = VoiceState.createInternal(
                scope,
                onLeave = {
                    leaving.complete(Unit)
                    leaveHeld.await()
                },
            ) {
                creates.incrementAndGet()
                awaitCancellation()
            }

            state.start()
            until { creates.get() == 1 }
            state.hangUp()
            withTimeout(5.seconds) { leaving.await() }

            state.start()
            delay(200)
            assertEquals(1, creates.get(), "a start went ahead while the hang-up before it was still leaving")

            leaveHeld.complete(Unit)
            until { creates.get() == 2 }
            state.close()
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun `voice from a chat whose socket stopped for good fails rather than putting the agent on the call`() =
        onRouter { router, agents, scope ->
            val chat = agents.sessions.resume("s1")
            router.script.send(Script.Close(1012, "the router is restarting"))
            until { chat.failure.value != null }
            val state = VoiceState.forSession(scope, MutableStateFlow<AgentSession?>(chat), ContextWrapper(null))

            state.start()

            withTimeout(5.seconds) { state.phase.first { it == CallConnectionState.Failed } }
            assertTrue(state.error.value != null)
            assertEquals(emptyList(), router.requests.filter { it.path.endsWith("/voice") }.map { it.path })
            state.close()
        }

    /** Runs [test] against a router answering every request with a session on a call. */
    private fun onRouter(test: suspend (TestRouter, StreamAgents, CoroutineScope) -> Unit) = runBlocking {
        val router = TestRouter().apply { answer = { Reply(200, CALL_SESSION) } }
        val agents = StreamAgents(url = router.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        try {
            test(router, agents, scope)
        } finally {
            scope.cancel()
            agents.close()
            router.close()
        }
    }
}
