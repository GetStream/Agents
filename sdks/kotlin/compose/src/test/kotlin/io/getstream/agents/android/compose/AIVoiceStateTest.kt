package io.getstream.agents.android.compose

import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.Turn
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceAgentState
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Instant

class AIVoiceStateTest {

    @Test
    fun resolvesTargetPhaseAndMapsToStreamVoiceAgentState() {
        val speaking = resolveVoiceTargetPhase(
            agentIsAudible = true,
            personSpeaking = false,
            conversationState = Conversation.State.Responding,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(AIVoicePhase.Speaking, speaking)
        assertEquals(AIVoiceAgentState.Speaking, speaking.toAgentState())

        val working = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = false,
            conversationState = Conversation.State.Working(listOf("web_search", "calendar")),
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(AIVoicePhase.Working(listOf("web_search", "calendar")), working)
        assertEquals("Working on web search and calendar", working.statusLabel())
        assertEquals(AIVoiceAgentState.Thinking, working.toAgentState())

        val listening = resolveVoiceTargetPhase(
            agentIsAudible = false,
            personSpeaking = true,
            conversationState = Conversation.State.Idle,
            latestTurnIsUser = false,
            awaitingVoiceForReply = false,
        )
        assertEquals(AIVoicePhase.Listening, listening)
        assertEquals(AIVoiceAgentState.Listening, listening.toAgentState())
    }

    @Test
    fun captionPacingHoldsIncompleteWords() {
        assertEquals("Hello", VoiceCaptionTracker.said("Hello world", 8))
        assertEquals("Hello world", VoiceCaptionTracker.said("Hello world", 11))
        assertEquals("", VoiceCaptionTracker.said("Hello", 3))
    }

    @Test
    fun previewStartsMutesAndHangsUp() {
        val state = AIVoiceState.preview(initialState = AIVoiceUIState(phase = AIVoicePhase.Idle))
        assertFalse(state.uiState.value.isActive)

        state.start()
        assertTrue(state.uiState.value.isActive)
        assertEquals(AIVoicePhase.Listening, state.uiState.value.phase)

        state.toggleMute()
        assertTrue(state.uiState.value.isMuted)

        state.hangUp()
        assertFalse(state.uiState.value.isActive)
        assertEquals(AIVoicePhase.Idle, state.uiState.value.phase)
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
}
