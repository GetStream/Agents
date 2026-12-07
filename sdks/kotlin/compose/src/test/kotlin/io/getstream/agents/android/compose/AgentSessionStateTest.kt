package io.getstream.agents.android.compose

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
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
        assertFalse(state.voice.isActive.value)

        state.retry()
        testScheduler.runCurrent()
        assertEquals(2, attempts)
        val secondFailure = assertIs<SessionConnectionState.Failed>(state.connection.value)
        assertEquals("Network unavailable #2", secondFailure.message)
    }

    @Test
    fun blankCreateResponseIsIgnored() = runTest {
        var sentCount = 0
        val state = AgentSessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            messages = MutableStateFlow(emptyList()),
            status = MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle),
            hasMessages = MutableStateFlow(false),
            hasOlderMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            session = MutableStateFlow(null),
            voice = VoiceState.preview(phase = CallConnectionState.Idle),
            sendAction = { _, _ -> sentCount += 1 },
            interruptAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { _, _ -> },
            declineToolAuthAction = {},
            closeAction = {},
        )

        state.createResponse("   ")
        assertEquals(0, sentCount)

        state.createResponse("  Hello agent  ")
        assertEquals(1, sentCount)
    }

    @Test
    fun voiceStateOnSessionStartsAndHangsUp() {
        val voice = VoiceState.preview(phase = CallConnectionState.Idle)
        val state = AgentSessionState(
            connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            messages = MutableStateFlow(emptyList()),
            status = MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle),
            hasMessages = MutableStateFlow(false),
            hasOlderMessages = MutableStateFlow(false),
            isOffline = MutableStateFlow(false),
            activeToolCalls = MutableStateFlow(emptyList()),
            session = MutableStateFlow(null),
            voice = voice,
            sendAction = { _, _ -> },
            interruptAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { _, _ -> },
            declineToolAuthAction = {},
            closeAction = {},
        )

        assertFalse(state.voice.isActive.value)
        state.voice.start()
        assertTrue(state.voice.isActive.value)
        state.voice.hangUp()
        assertFalse(state.voice.isActive.value)
    }
}
