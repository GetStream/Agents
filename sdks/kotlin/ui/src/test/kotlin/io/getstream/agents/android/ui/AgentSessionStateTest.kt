package io.getstream.agents.android.ui

import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.StreamAgents
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertSame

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
            sendAction = { _, _, _, _ -> sentCount += 1 },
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
    fun createResponseSendsReasoningEffortAndPreservesItOnRetry() = runBlocking {
        val server = LocalAgentServer()
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }
            server.refusals.set(1)

            state.createResponse("Deep dive", reasoningEffort = "high")
            val firstBody = Json.parseToJsonElement(server.awaitResponseRequest().body).jsonObject
            assertEquals(JsonPrimitive("Deep dive"), firstBody["text"])
            assertEquals(JsonPrimitive("high"), firstBody["reasoning_effort"])

            withTimeout(5_000) { state.status.first { it is ThinkingStatus.Error } }
            state.retry()

            val retryBody = Json.parseToJsonElement(server.awaitResponseRequest().body).jsonObject
            assertEquals(JsonPrimitive("Deep dive"), retryBody["text"])
            assertEquals(JsonPrimitive("high"), retryBody["reasoning_effort"])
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
    fun retryAfterAQuestionWasSentAsksNothingAgain() = runBlocking {
        val server = LocalAgentServer()
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }

            state.createResponse("Track order 1042")
            server.awaitResponseRequest()
            // The router took it; let the send settle before the person taps retry, as after a
            // page of older messages failed to load.
            delay(500)
            state.retry()
            delay(500)

            assertEquals(1, server.requests.count { it.path.endsWith("/responses") })
            state.close()
        } finally {
            scope.cancel()
            agents.close()
            server.close()
        }
    }

    @Test
    fun olderMessagesThatFailedToLoadAreNoQuestionToAskAgain() {
        val status = assertIs<ThinkingStatus.Error>(
            computeThinkingStatus(
                messages = emptyList(),
                inFlight = false,
                conversationState = Conversation.State.Idle,
                sendError = null,
                agentFailed = false,
                stoppedMessageId = null,
                pagingError = IllegalStateException("Could not load older messages"),
            ),
        )
        assertFalse(status.canRetry)
        assertEquals("Could not load older messages", status.message)
    }

    @Test
    fun retryingAFailedConnectionLeavesOneLiveSession() = runBlocking {
        // A session kept in a chat channel cannot be shown without an Android Context, so every
        // connection fails once its session is open.
        val server = LocalAgentServer(sessionJson = PERSISTENT_SESSION_JSON)
        val agents = StreamAgents(url = server.url, customerId = "acme")
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val sessions = CopyOnWriteArrayList<AgentSession>()
        try {
            val state = AgentSessionState.create(scope = scope) {
                agents.agent("orders").chat().also { sessions += it }
            }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Failed } }
            assertEquals(1, sessions.size)

            state.retry()
            withTimeout(5_000) {
                state.connection.first { it is SessionConnectionState.Failed && sessions.size == 2 }
            }

            val firstClosed = withTimeoutOrNull(5_000) { sessions[0].isConnected.first { !it } }
            assertEquals(false, firstClosed, "the first attempt's session is still open")
            assertEquals(1, sessions.count { it.isConnected.value })
            assertSame(sessions[1], state.session.value)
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

/** A session whose conversation is kept in a Stream Chat channel. */
private const val PERSISTENT_SESSION_JSON =
    """{"id":"s-kept","call_id":"","call_type":"default","user_id":"u1","agent_id":"a1","state":"live","modality":"text","created_at":"2026-12-06T10:00:00Z","text":true,"conversation_id":"messaging:kept"}"""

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
