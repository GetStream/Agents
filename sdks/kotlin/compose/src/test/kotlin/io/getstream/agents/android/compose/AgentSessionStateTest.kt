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
class AgentSessionStateTest {

    @Test
    fun connectCapturesFailureAndRetriesCleanly() = runTest {
        var attempts = 0
        val state = AgentSessionState.connect(scope = this) {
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
    fun blankSendIsIgnored() = runTest {
        var sentCount = 0
        val state = AgentSessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            messages = MutableStateFlow(emptyList()),
            status = MutableStateFlow<ChatStatus>(ChatStatus.Idle),
            hasMessages = MutableStateFlow(false),
            hasOlderMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            session = MutableStateFlow(null),
            voice = VoiceState.preview(initialState = VoiceUIState(phase = VoicePhase.Idle)),
            sendAction = { _, _ -> sentCount += 1 },
            sendAudioNoteAction = { _, _ -> },
            stopAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { _, _ -> },
            declineToolAuthAction = {},
            closeAction = {},
        )

        state.send("   ")
        assertEquals(0, sentCount)

        state.send("  Hello agent  ")
        assertEquals(1, sentCount)
    }

    @Test
    fun audioNoteAttachmentRoundTripsMetadata() {
        val original = AudioNote(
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
        val voice = VoiceState.preview(initialState = VoiceUIState(phase = VoicePhase.Idle))
        val state = AgentSessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            messages = MutableStateFlow(emptyList()),
            status = MutableStateFlow<ChatStatus>(ChatStatus.Idle),
            hasMessages = MutableStateFlow(false),
            hasOlderMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            session = MutableStateFlow(null),
            voice = voice,
            sendAction = { _, _ -> },
            sendAudioNoteAction = { _, _ -> },
            stopAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { _, _ -> },
            declineToolAuthAction = {},
            closeAction = {},
        )

        assertFalse(state.voice.uiState.value.isActive)
        state.voice.start()
        assertTrue(state.voice.uiState.value.isActive)
        state.voice.hangUp()
        assertFalse(state.voice.uiState.value.isActive)
    }
}
