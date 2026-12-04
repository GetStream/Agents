package io.getstream.agents.android.compose

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class AISessionStateTest {

    @Test
    fun connectCapturesFailureAndRetriesCleanly() = runTest {
        var attempts = 0
        val state = AISessionState.connect(scope = this) {
            attempts += 1
            throw IllegalStateException("Network unavailable #$attempts")
        }

        testScheduler.runCurrent()
        assertEquals(1, attempts)
        val firstFailure = assertIs<SessionConnectionState.Failed>(state.connection.value)
        assertEquals("Network unavailable #1", firstFailure.message)
        assertFalse(state.hasMessages.value)
        assertFalse(state.voice.uiState.value.isActive)

        state.retry()
        testScheduler.runCurrent()
        assertEquals(2, attempts)
        val secondFailure = assertIs<SessionConnectionState.Failed>(state.connection.value)
        assertEquals("Network unavailable #2", secondFailure.message)
    }

    @Test
    fun blankCreateResponseIsIgnored() = runTest {
        var sentCount = 0
        val state = AISessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            conversationState = MutableStateFlow(null),
            session = MutableStateFlow(null),
            hasMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            toolCallStartTimes = MutableStateFlow(emptyMap()),
            voice = AIVoiceState.preview(initialState = AIVoiceUIState(phase = AIVoicePhase.Idle)),
            sendAction = { sentCount += 1 },
            sendAudioNoteAction = { _, _ -> },
            stopAction = {},
            retryAction = {},
            closeAction = {},
        )

        state.createResponse("   ")
        assertEquals(0, sentCount)

        state.createResponse("  Hello agent  ")
        assertEquals(1, sentCount)
    }

    @Test
    fun audioNoteAttachmentRoundTripsMetadata() {
        val original = AIAudioNote(
            durationMs = 5_200L,
            waveform = listOf(0.2f, 0.8f, 0.5f),
            mimeType = "audio/mp4",
        )
        val attachment = original.toAttachment(name = "memo.m4a")
        val decoded = attachment.toAudioNote()

        assertNotNull(decoded)
        assertEquals(5_200L, decoded.durationMs)
        assertEquals(listOf(0.2f, 0.8f, 0.5f), decoded.waveform)
        assertEquals("audio/mp4", decoded.mimeType)
    }

    @Test
    fun voiceStateOnSessionStartsAndHangsUp() {
        val voice = AIVoiceState.preview(initialState = AIVoiceUIState(phase = AIVoicePhase.Idle))
        val state = AISessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            conversationState = MutableStateFlow(null),
            session = MutableStateFlow(null),
            hasMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            toolCallStartTimes = MutableStateFlow(emptyMap()),
            voice = voice,
            sendAction = {},
            sendAudioNoteAction = { _, _ -> },
            stopAction = {},
            retryAction = {},
            closeAction = {},
        )

        assertFalse(state.voice.uiState.value.isActive)
        state.voice.start()
        assertTrue(state.voice.uiState.value.isActive)
        state.voice.hangUp()
        assertFalse(state.voice.uiState.value.isActive)
    }
}
