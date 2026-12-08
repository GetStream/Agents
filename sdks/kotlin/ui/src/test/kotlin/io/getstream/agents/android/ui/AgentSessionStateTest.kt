package io.getstream.agents.android.ui

import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.StreamAgents
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull

@OptIn(ExperimentalCoroutinesApi::class)
class AgentSessionStateTest {

    @Test
    fun connectCapturesFailureAndRetriesCleanly() = runTest {
        var attempts = 0
        val state = AgentSessionState.create(scope = this) {
            attempts += 1
            throw IllegalStateException("Network unavailable #$attempts")
        }

        testScheduler.runCurrent()
        assertEquals(1, attempts)
        val firstFailure = assertIs<SessionConnectionState.Failed>(state.connection.value)
        assertEquals("Network unavailable #1", firstFailure.message)
        assertFalse(state.hasMessages.value)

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
            sendAction = { _, _, _ -> sentCount += 1 },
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
    fun createResponseSendsWhatThePersonDidInAReplysUi() = runBlocking {
        val server = LocalAgentServer()
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }

            state.createResponse(
                "Track order 1042",
                uiAction = trackAction,
            )

            val body = Json.parseToJsonElement(server.awaitResponseRequest().body).jsonObject
            assertEquals(JsonPrimitive("Track order 1042"), body["text"])
            assertEquals(TRACK_ACTION, body["ui_action"])
            state.close()
        } finally {
            scope.cancel()
            agents.close()
            server.close()
        }
    }

    @Test
    fun retryingARefusedUiActionSendsTheActionAgain() = runBlocking {
        val server = LocalAgentServer()
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }
            server.refusals.set(1)

            state.createResponse("Track order 1042", uiAction = trackAction)
            server.awaitResponseRequest()
            withTimeout(5_000) { state.status.first { it is ThinkingStatus.Error } }
            state.retry()

            val again = Json.parseToJsonElement(server.awaitResponseRequest().body).jsonObject
            assertEquals(JsonPrimitive("Track order 1042"), again["text"])
            assertEquals(TRACK_ACTION, again["ui_action"])
            state.close()
        } finally {
            scope.cancel()
            agents.close()
            server.close()
        }
    }

    @Test
    fun aUiActionTheRouterWouldRefuseIsNotSentAndRetryDoesNotResendIt() = runBlocking {
        val server = LocalAgentServer()
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }

            val tooLarge = trackAction + ("payload" to mapOf("notes" to "x".repeat(UI_ACTION_MAX_BYTES)))
            state.createResponse("Track order 1042", uiAction = tooLarge)
            val error = withTimeout(5_000) { state.status.first { it is ThinkingStatus.Error } }
            assertIs<AgentsException.Configuration>((error as ThinkingStatus.Error).cause)
            state.retry()
            state.createResponse("Hello", uiAction = emptyMap())

            // The first question the router hears is the next one, and an empty action isn't sent.
            val next = Json.parseToJsonElement(server.awaitResponseRequest().body).jsonObject
            assertEquals(JsonPrimitive("Hello"), next["text"])
            assertNull(next["ui_action"])
            state.close()
        } finally {
            scope.cancel()
            agents.close()
            server.close()
        }
    }
}

/** What the person did in an order card, as an `AIUIAction`'s `json` holds it. */
private val trackAction: Map<String, Any?> = mapOf(
    "message_id" to "t1",
    "format" to "a2ui",
    "name" to "track",
    "payload" to mapOf("order_id" to "1042", "items" to listOf(1, 2)),
)

/** [trackAction] as the router reads it. */
private val TRACK_ACTION = Json.parseToJsonElement(
    """{"message_id":"t1","format":"a2ui","name":"track","payload":{"order_id":"1042","items":[1,2]}}""",
)
