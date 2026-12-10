package io.getstream.agents.android.ui

import io.getstream.agents.android.core.AgentsException
import java.net.ConnectException
import java.net.UnknownHostException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.test.runTest

@OptIn(ExperimentalCoroutinesApi::class)
class OfflineStateTest {

    @Test
    fun classifiesNetworkAndTransportErrorsAsOffline() {
        assertTrue(isOfflineError(UnknownHostException("api.stream-io-api.com")))
        assertTrue(isOfflineError(ConnectException("Failed to connect")))
        assertTrue(isOfflineError(AgentsException.Transport(UnknownHostException("host"))))
        assertTrue(isOfflineError(AgentsException.SocketClosed(1006, "")))
        assertTrue(isOfflineError(RuntimeException("Unable to resolve host \"chat.stream-io-api.com\"")))

        assertFalse(isOfflineError(AgentsException.Http(status = 401, reason = "Unauthorized")))
        assertFalse(isOfflineError(AgentsException.Configuration("missing API key")))
        assertFalse(isOfflineError(null))
    }

    @Test
    fun onlyANetworkThatWentAwayCountsAsOffline() = runTest {
        // A first reading of none is not believed.
        assertEquals(listOf(false), flowOf(true, true).wentOffline().toList())
        assertEquals(listOf(false, true, false), flowOf(true, false, true, true, false).wentOffline().toList())
    }

    @Test
    fun connectMarksOfflineFailuresClearlyAndRetries() = runTest {
        var attempts = 0
        val state = AgentSessionState.create(scope = this) {
            attempts += 1
            throw AgentsException.Transport(UnknownHostException("Unable to resolve host"))
        }

        testScheduler.runCurrent()
        assertEquals(1, attempts)
        val failed = assertIs<SessionConnectionState.Failed>(state.connection.value)
        assertTrue(failed.isOffline)
        assertTrue(state.isOffline.value)
        assertEquals("", failed.message)

        state.retry()
        testScheduler.runCurrent()
        assertEquals(2, attempts)
    }
}
