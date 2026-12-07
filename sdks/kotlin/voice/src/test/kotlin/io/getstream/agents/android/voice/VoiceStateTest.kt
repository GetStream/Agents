package io.getstream.agents.android.voice

import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.Turn
import kotlinx.coroutines.ExperimentalCoroutinesApi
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

class VoiceStateTest {

    @Test
    fun resolvesTargetPhaseAndStatusLabels() {
        val speaking = resolveVoiceTargetPhase(
            agentIsAudible = true,
            personSpeaking = false,
            conversationState = Conversation.State.Responding,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Speaking, speaking)
        assertEquals("Speaking", speaking.statusLabel())

        val working = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = false,
            conversationState = Conversation.State.Working(listOf("web_search", "calendar")),
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Working(listOf("web_search", "calendar")), working)
        assertEquals("Working on web search and calendar", working.statusLabel())

        val listening = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = true,
            conversationState = Conversation.State.Idle,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(CallConnectionState.Listening, listening)
        assertEquals("Listening", listening.statusLabel())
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
    fun mapsAgentErrorContextsToUserFacingVoiceTroubleMessages() {
        assertTrue(voiceTroubleText("stt").contains("speech recognition", ignoreCase = true))
        assertTrue(voiceTroubleText("llm").contains("AI model", ignoreCase = true))
        assertTrue(voiceTroubleText("sts").contains("AI model", ignoreCase = true))
        assertTrue(voiceTroubleText("tts").contains("voice synthesis", ignoreCase = true))
        assertTrue(voiceTroubleText("other").contains("agent", ignoreCase = true))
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
            assertTrue(state.error.value.orEmpty().contains("Context", ignoreCase = true))

            state.close()
            chat.close()
            agents.close()
        } finally {
            router.close()
        }
    }
}
