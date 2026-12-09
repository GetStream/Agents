package io.getstream.agents.android.ui

import androidx.compose.runtime.Composable
import io.getstream.agents.android.core.StreamAgents
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/** An order card in A2UI 1.0, one message a line, as the model writes it. */
private val ORDER_CARD = listOf(
    """{"version":"1.0","createSurface":{"surfaceId":"order","catalogId":"getstream.io:app-catalog"}}""",
    """{"version":"1.0","updateComponents":{"surfaceId":"order","components":[{"id":"root","component":"Column","children":["status"]},{"id":"status","component":"Text","text":"Order 1042 has shipped"}]}}""",
).joinToString("\n")

/** The card as a JSON string inside a socket frame. */
private fun framed(text: String): String = text.replace("\\", "\\\\").replace("\"", "\\\"").replace("\n", "\\n")

class GenerativeUITest {

    private var activeServer: LocalAgentServer? = null
    private var activeAgents: StreamAgents? = null

    @AfterTest
    fun tearDown() {
        activeAgents?.close()
        activeServer?.close()
    }

    @Test
    fun theHostFollowsAStreamedCardFromItsFirstPieceToTheEnd() = runBlocking {
        val server = LocalAgentServer().also { activeServer = it }
        val agents = StreamAgents(url = server.url, customerId = "acme").also { activeAgents = it }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val renderer = KeepingRenderer()
        val host = AIUIHost(renderers = listOf(renderer)) {}

        // What MessageList does each time the messages change: the host takes every reply's UI,
        // then the reply's row asks the host to show it.
        fun compose(messages: List<AIMessage>) {
            host.receive(messages)
            for (message in messages) {
                val document = message.uiDocument ?: continue
                host.showsUI(document, message.id)
            }
        }

        try {
            val state = AgentSessionState.create(scope = scope) { agents.agent("orders").chat() }
            withTimeout(5_000) { state.connection.first { it is SessionConnectionState.Ready } }
            server.socketReady.await()

            state.createResponse("Where is my order?")
            server.awaitResponseRequest()
            server.send(
                """{"type":"responding","turn_id":"t1"}""",
                """{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"1.0","delta":"{\""}""",
            )
            val firstPiece = withTimeout(5_000) {
                state.messages.first { list -> list.any { m -> m.parts.any { it is MessagePart.UI } } }
            }
            assertEquals("{\"", firstPiece.single { it.id == "t1" }.parts.filterIsInstance<MessagePart.UI>().single().content)
            compose(firstPiece)

            server.send(
                """{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"1.0","delta":"${framed(ORDER_CARD.drop(2))}"}""",
                """{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"1.0","content":"${framed(ORDER_CARD)}"}""",
                """{"type":"responded","turn_id":"t1","text":""}""",
            )
            val complete = withTimeout(5_000) {
                state.messages.first { list ->
                    list.any { m -> m.id == "t1" && m.parts.any { it is MessagePart.UI && !it.isStreaming } }
                }
            }
            compose(complete)

            val shown = assertNotNull(renderer.shown["t1"])
            assertEquals(ORDER_CARD, shown.content)
            assertEquals(false, shown.isStreaming)
            state.close()
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun aUiNewerThanTheRenderersReadIsNoDocument() {
        val newer = MessagePart.UI(
            format = "a2ui",
            content = ORDER_CARD,
            version = "1.0",
            raw = mapOf("v" to 2, "format" to "a2ui", "version" to "1.0", "status" to "complete", "content" to ORDER_CARD),
        )
        assertNull(newer.document)
        assertNull(reply("m1", newer).uiDocument)

        val current = newer.copy(raw = newer.raw + ("v" to 1))
        val document = assertNotNull(current.document)
        assertEquals(ORDER_CARD, document.content)
        assertEquals(false, document.isStreaming)
    }

    @Test
    fun aPartMadeInCodeIsADocumentOfItsFields() {
        val document = assertNotNull(
            MessagePart.UI(format = "openui", content = "root = Card([])", isStreaming = true).document,
        )
        assertEquals("root = Card([])", document.content)
        assertEquals(true, document.isStreaming)
    }

    @Test
    fun aUiActionGoesOutWithTheResponse() {
        val sent = mutableListOf<Map<String, Any?>?>()
        val state = AgentSessionState(
            connection = kotlinx.coroutines.flow.MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
            messages = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            parentMessages = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            status = kotlinx.coroutines.flow.MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle),
            hasMessages = kotlinx.coroutines.flow.MutableStateFlow(false),
            hasOlderMessages = kotlinx.coroutines.flow.MutableStateFlow(false),
            isOffline = kotlinx.coroutines.flow.MutableStateFlow(false),
            activeToolCalls = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            session = kotlinx.coroutines.flow.MutableStateFlow(null),
            sendAction = { _, _, uiAction -> sent += uiAction },
            interruptAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { _, _ -> },
            declineToolAuthAction = {},
            closeAction = {},
        )
        val action = AIUIAction(messageId = "t1", format = AIUIFormat.A2UI, name = "track", label = "Track order 1042")

        state.createResponse(action.label, uiAction = action.json)
        state.createResponse("Thanks")

        assertEquals(listOf(action.json, null), sent)
    }

    private fun reply(id: String, part: MessagePart.UI): AIMessage =
        AIMessage(id = id, role = MessageRole.Assistant, text = "", parts = listOf(part))
}

/**
 * A renderer of A2UI that keeps each reply's UI as an A2UI engine does: made from the first piece
 * a row shows, and changed after that only by what the host gives it.
 */
private class KeepingRenderer : AIUIRenderer {
    /** The UI each reply shows, by message id. */
    val shown = mutableMapOf<String, AIUIDocument>()

    override val format: AIUIFormat = AIUIFormat.A2UI

    override fun makeEngine(host: AIUIHost): AIUIEngine = object : AIUIEngine {
        override fun receive(document: AIUIDocument, messageId: String) {
            if (messageId in shown) shown[messageId] = document
        }

        override fun remove(messageId: String) {
            shown.remove(messageId)
        }

        override fun content(document: AIUIDocument, messageId: String): @Composable () -> Unit {
            shown.getOrPut(messageId) { document }
            return {}
        }
    }
}
