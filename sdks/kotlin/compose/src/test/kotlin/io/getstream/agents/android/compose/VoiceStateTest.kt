package io.getstream.agents.android.compose

import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.Turn
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Instant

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
    fun mapsAgentErrorContextsToTypedVoiceTroubles() {
        assertEquals(VoiceTrouble.SpeechRecognition, voiceTroubleForContext("stt"))
        assertEquals(VoiceTrouble.Model, voiceTroubleForContext("llm"))
        assertEquals(VoiceTrouble.Model, voiceTroubleForContext("sts"))
        assertEquals(VoiceTrouble.VoiceSynthesis, voiceTroubleForContext("tts"))
        assertEquals(VoiceTrouble.Agent, voiceTroubleForContext("other"))
    }
}
