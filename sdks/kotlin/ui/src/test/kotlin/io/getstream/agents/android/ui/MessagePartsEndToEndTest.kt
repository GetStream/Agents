package io.getstream.agents.android.ui

import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.agents.android.core.LiveUI
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.overlay
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.ktor.http.ContentType
import io.ktor.http.HttpStatusCode
import io.ktor.server.application.install
import io.ktor.server.cio.CIO
import io.ktor.server.engine.embeddedServer
import io.ktor.server.request.path
import io.ktor.server.request.receiveText
import io.ktor.server.response.respond
import io.ktor.server.response.respondText
import io.ktor.server.routing.delete
import io.ktor.server.routing.post
import io.ktor.server.routing.routing
import io.ktor.server.websocket.WebSockets
import io.ktor.server.websocket.webSocket
import io.ktor.websocket.Frame
import io.ktor.websocket.readText
import java.net.ServerSocket
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

private const val E2E_SESSION_JSON =
    """{"id":"s-e2e","call_id":"","call_type":"default","user_id":"u1","agent_id":"a1","state":"live","modality":"text","created_at":"2026-12-06T10:00:00Z","text":true}"""

private const val E2E_RESPONSE_JSON =
    """{"id":"r1","session_id":"s-e2e","status":"running","created_at":"2026-12-06T10:00:00Z"}"""

/**
 * End-to-end tests exercising the real HTTP + WebSocket wire protocol, [StreamAgents],
 * [AgentSessionState], [LiveUI], and [buildChannelMessage] for web search sources, OpenUI,
 * and A2UI message parts.
 */
class MessagePartsEndToEndTest {

    private var activeServer: LocalAgentServer? = null
    private var activeAgents: StreamAgents? = null

    @AfterTest
    fun tearDown() {
        activeAgents?.close()
        activeServer?.close()
        activeAgents = null
        activeServer = null
    }

    @Test
    fun streamsOpenUiFullAndPatchEndToEndThroughAgentSessionState() = runBlocking {
        val server = LocalAgentServer().also { activeServer = it }
        val agents = StreamAgents(url = server.url, customerId = "acme").also { activeAgents = it }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        try {
            val state = AgentSessionState.create(scope = scope) {
                agents.agent("concierge").chat()
            }

            withTimeout(5_000) {
                state.connection.first { it is SessionConnectionState.Ready }
            }
            withTimeout(5_000) { server.socketReady.await() }

            // Turn 1: user asks -> agent thinks, runs web_search, streams prose + OpenUI card.
            state.createResponse("Find a lakeside restaurant in Ohrid")
            val turn1Request = server.awaitResponseRequest()
            assertTrue(turn1Request.path.endsWith("/sessions/s-e2e/responses"))
            assertTrue(turn1Request.body.contains("Find a lakeside restaurant in Ohrid"))

            server.send(
                """{"type":"heard","turn_id":"u1","text":"Find a lakeside restaurant in Ohrid","participant":{"id":"u1","user_id":"u1","name":"Thierry"}}""",
                """{"type":"responding","turn_id":"t1"}""",
                """{"type":"reasoning_delta","turn_id":"t1","text":"Searching Ohrid restaurants and checking wait times."}""",
                """{"type":"tool_call.started","tool_call_id":"tc-search","tool":"web_search","turn_id":"t1","display_title":"Searching the web","progress":"Searching Ohrid restaurants"}""",
            )

            // Verify activeToolCalls exposes the live running web_search tool call with its live progress text.
            val runningTool = withTimeout(5_000) {
                state.activeToolCalls.first { calls ->
                    calls.any { it.name == "web_search" && it.status == ToolCallStatus.Running }
                }.first { it.name == "web_search" }
            }
            assertEquals("Searching Ohrid restaurants", runningTool.title)

            server.send(
                """{"type":"tool_call.finished","tool_call_id":"tc-search","tool":"web_search","turn_id":"t1","status":"success","display_title":"Searching the web","duration_ms":420}""",
                """{"type":"response_delta","turn_id":"t1","text":"Kaneo Cliffside Kitchen has two tables free tonight."}""",
                """{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"${"$"}party = 2\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ngauge = AvailabilityGauge(8"}""",
            )

            // Verify live streaming OpenUI omits the unfinished trailing gauge line.
            val streamingReply = withTimeout(5_000) {
                state.messages.first { list ->
                    list.lastOrNull()?.parts?.any { it is MessagePart.UI && it.isStreaming } == true
                }.last()
            }
            assertEquals(MessageRole.Assistant, streamingReply.role)
            assertTrue(streamingReply.isGenerating)
            withTimeout(5_000) {
                state.status.first { it == ThinkingStatus.Streaming }
            }

            val streamingUi = assertIs<MessagePart.UI>(
                streamingReply.parts.first { it is MessagePart.UI },
            )
            assertEquals("openui", streamingUi.format)
            assertTrue(streamingUi.isStreaming)
            assertEquals(
                "\$party = 2\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")",
                streamingUi.content,
            )

            // Complete OpenUI and finish Turn 1.
            server.send(
                """{"type":"ui_completed","turn_id":"t1","format":"openui","content":"${"$"}party = 2\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ngauge = AvailabilityGauge(86, \"12 min wait\")"}""",
                """{"type":"responded","turn_id":"t1","text":"Kaneo Cliffside Kitchen has two tables free tonight."}""",
            )

            val settledReply = withTimeout(5_000) {
                state.messages.first { list ->
                    val last = list.lastOrNull()
                    last != null && !last.isGenerating &&
                        last.parts.any { it is MessagePart.UI && !it.isStreaming }
                }.last()
            }
            withTimeout(5_000) {
                state.status.first { it == ThinkingStatus.Idle }
            }
            val reasoning = assertIs<MessagePart.Reasoning>(
                settledReply.parts.first { it is MessagePart.Reasoning },
            )
            assertEquals("Searching Ohrid restaurants and checking wait times.", reasoning.text)
            val searchTool = assertIs<MessagePart.Tool>(
                settledReply.parts.first { it is MessagePart.Tool },
            )
            assertEquals("web_search", searchTool.call.name)
            assertEquals(ToolCallStatus.Completed, searchTool.call.status)
            assertEquals(420L, searchTool.call.durationMs)
            val textPart = assertIs<MessagePart.Text>(
                settledReply.parts.first { it is MessagePart.Text },
            )
            assertEquals("Kaneo Cliffside Kitchen has two tables free tonight.", textPart.text)
            val completedUi = assertIs<MessagePart.UI>(
                settledReply.parts.first { it is MessagePart.UI },
            )
            assertEquals("openui", completedUi.format)
            assertFalse(completedUi.isStreaming)
            assertTrue(completedUi.content.contains("""gauge = AvailabilityGauge(86, "12 min wait")"""))

            // Turn 2: OpenUI patch refines the existing card ($party = 4, drops gauge, adds tip).
            state.createResponse("Make it for 4 people")
            server.send(
                """{"type":"heard","turn_id":"u2","text":"Make it for 4 people","participant":{"id":"u1","user_id":"u1","name":"Thierry"}}""",
                """{"type":"responding","turn_id":"t2"}""",
                """{"type":"response_delta","turn_id":"t2","text":"Updated for 4 guests."}""",
                """{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"${"$"}party = 4\ngauge = null\ntip = Callout(\"info\", \"Book\", \"Ask for the terrace.\")"}""",
                """{"type":"responded","turn_id":"t2","text":"Updated for 4 guests."}""",
            )

            val patchedReply = withTimeout(5_000) {
                state.messages.first { list ->
                    list.lastOrNull()?.id == "t2" && !list.last().isGenerating
                }.last()
            }
            val patchedUi = assertIs<MessagePart.UI>(
                patchedReply.parts.first { it is MessagePart.UI },
            )
            assertEquals("openui", patchedUi.format)
            assertFalse(patchedUi.isStreaming)
            assertTrue(patchedUi.content.contains("\$party = 4"))
            assertTrue(patchedUi.content.contains("""hdr = CardHeader("Kaneo")"""))
            assertFalse(patchedUi.content.contains("AvailabilityGauge"))
            assertTrue(patchedUi.content.contains("""tip = Callout("info", "Book", "Ask for the terrace.")"""))

            state.close()
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun streamsA2UiWithVersionEndToEndThroughAgentSessionState() = runBlocking {
        val server = LocalAgentServer().also { activeServer = it }
        val agents = StreamAgents(url = server.url, customerId = "acme").also { activeAgents = it }
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        try {
            val state = AgentSessionState.create(scope = scope) {
                agents.agent("travel").chat()
            }

            withTimeout(5_000) {
                state.connection.first { it is SessionConnectionState.Ready }
            }
            withTimeout(5_000) { server.socketReady.await() }

            state.createResponse("Show me my flight card")
            val flightRequest = server.awaitResponseRequest()
            assertTrue(flightRequest.path.endsWith("/sessions/s-e2e/responses"))
            assertTrue(flightRequest.body.contains("Show me my flight card"))

            server.send(
                """{"type":"heard","turn_id":"u1","text":"Show me my flight card","participant":{"id":"u1","user_id":"u1","name":"Thierry"}}""",
                """{"type":"responding","turn_id":"t1"}""",
                """{"type":"response_delta","turn_id":"t1","text":"Here is your flight summary."}""",
                """{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"1.0","delta":"[{\"version\":\"v1.0\",\"createSurface\":{\"surfaceId\":\"flight-1\"}}]"}""",
            )

            val streamingReply = withTimeout(5_000) {
                state.messages.first { list ->
                    list.lastOrNull()?.parts?.any { it is MessagePart.UI && it.format == "a2ui" } == true
                }.last()
            }
            val streamingA2Ui = assertIs<MessagePart.UI>(
                streamingReply.parts.first { it is MessagePart.UI },
            )
            assertEquals("a2ui", streamingA2Ui.format)
            assertEquals("1.0", streamingA2Ui.version)
            assertTrue(streamingA2Ui.isStreaming)
            assertEquals(
                """[{"version":"v1.0","createSurface":{"surfaceId":"flight-1"}}]""",
                streamingA2Ui.content,
            )

            server.send(
                """{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"1.0","content":""}""",
                """{"type":"responded","turn_id":"t1","text":"Here is your flight summary."}""",
            )

            val settledReply = withTimeout(5_000) {
                state.messages.first { list ->
                    val last = list.lastOrNull()
                    last != null && !last.isGenerating &&
                        last.parts.any { it is MessagePart.UI && !it.isStreaming }
                }.last()
            }
            val settledA2Ui = assertIs<MessagePart.UI>(
                settledReply.parts.first { it is MessagePart.UI },
            )
            assertEquals("a2ui", settledA2Ui.format)
            assertEquals("1.0", settledA2Ui.version)
            assertFalse(settledA2Ui.isStreaming)
            assertEquals(
                """[{"version":"v1.0","createSurface":{"surfaceId":"flight-1"}}]""",
                settledA2Ui.content,
            )
            val textPart = assertIs<MessagePart.Text>(
                settledReply.parts.first { it is MessagePart.Text },
            )
            assertEquals("Here is your flight summary.", textPart.text)

            state.close()
        } finally {
            scope.cancel()
        }
    }

    @Test
    fun webSearchChannelMessageSurfacesToolCallSourcesAndLiveToSettledUiEndToEnd() {
        // 1. Live socket streams OpenUI deltas while the persistent Stream Chat reply is still generating.
        val liveUi = LiveUI()
        val streamingConv = listOf(
            """{"type":"responding","turn_id":"t-search"}""",
            """{"type":"ui_delta","turn_id":"t-search","format":"openui","delta":"root = Card([hdr])\nhdr = CardHeader(\"Weather\")\n"}""",
        ).fold(Conversation()) { conv, frame ->
            conv.reduce(requireNotNull(AgentEvent.decode(frame)))
        }
        assertTrue(liveUi.observe(streamingConv))

        // 2. Persistent Stream Chat message carries router web_search tool step + verified support_message.sources.
        val sourcesWire = listOf(
            mapOf(
                "id" to "knmi-1",
                "title" to "KNMI Daily Forecast",
                "url" to "https://www.knmi.nl/nederland-nu/weer/verwachtingen",
                "citation" to "18°C and sunny across North Holland",
            ),
            mapOf(
                "id" to "buienradar-2",
                "title" to "Buienradar Amsterdam",
                "url" to "https://www.buienradar.nl/weer/amsterdam/nl/2759794",
                "citation" to "0% chance of rain this afternoon",
            ),
        )
        val generatingChatMsg = Message(
            id = "m-search-1",
            text = "Amsterdam is 18°C and sunny with no rain expected.",
            attachments = mutableListOf(
                Attachment(
                    type = "ai_reasoning",
                    extraData = mutableMapOf(
                        "id" to "r1",
                        "text" to "Checking current Amsterdam weather sources.",
                        "status" to "completed",
                        "duration_ms" to 510L,
                    ),
                ),
                Attachment(
                    type = "ai_tool_call",
                    extraData = mutableMapOf(
                        "id" to "tc-web-1",
                        "name" to "web_search",
                        "display_title" to "Searching the web",
                        "summary" to "Verified 2 source citations",
                        "status" to "completed",
                        "duration_ms" to 640L,
                    ),
                ),
            ),
            extraData = mutableMapOf(
                "ai_generated" to true,
                "generating" to true,
                "support_runtime" to mapOf("role" to "assistant", "turn_id" to "t-search"),
                "support_message" to mapOf(
                    "schema_version" to 1,
                    "sequence" to 2,
                    "state" to "streaming",
                    "sources" to sourcesWire,
                ),
            ),
        )

        val liveOverlay = liveUi.overlay(listOf(generatingChatMsg))
        val streamingBuilt = buildChannelMessage(
            message = generatingChatMsg,
            reasoning = LiveReasoning(),
            liveCustomData = liveOverlay[generatingChatMsg.id],
            startTimeLookup = { _, _, _ -> null },
            agentId = "a1",
            userId = "u1",
        )

        assertEquals(MessageRole.Assistant, streamingBuilt.role)
        assertTrue(streamingBuilt.isGenerating)
        assertTrue(streamingBuilt.attachments.isEmpty())
        assertEquals(6, streamingBuilt.parts.size)

        assertIs<MessagePart.Reasoning>(streamingBuilt.parts[0])
        val tool = assertIs<MessagePart.Tool>(streamingBuilt.parts[1])
        assertEquals("web_search", tool.call.name)
        assertEquals("Searching the web", tool.call.title)
        assertEquals("Verified 2 source citations", tool.call.detail)
        assertEquals(ToolCallStatus.Completed, tool.call.status)

        val text = assertIs<MessagePart.Text>(streamingBuilt.parts[2])
        assertEquals("Amsterdam is 18°C and sunny with no rain expected.", text.text)

        val liveUiPart = assertIs<MessagePart.UI>(streamingBuilt.parts[3])
        assertEquals("openui", liveUiPart.format)
        assertTrue(liveUiPart.isStreaming)
        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Weather\")", liveUiPart.content)

        val firstSource = assertIs<MessagePart.Source>(streamingBuilt.parts[4])
        assertEquals("knmi-1", firstSource.id)
        assertEquals("KNMI Daily Forecast", firstSource.title)
        assertEquals("https://www.knmi.nl/nederland-nu/weer/verwachtingen", firstSource.url)
        assertEquals("18°C and sunny across North Holland", firstSource.citation)

        val secondSource = assertIs<MessagePart.Source>(streamingBuilt.parts[5])
        assertEquals("buienradar-2", secondSource.id)
        assertEquals("Buienradar Amsterdam", secondSource.title)
        assertEquals("https://www.buienradar.nl/weer/amsterdam/nl/2759794", secondSource.url)

        // 3. Once Stream Chat persists the settled A2UI or OpenUI payload, LiveUI yields to it.
        val settledChatMsg = generatingChatMsg.copy(
            extraData = (generatingChatMsg.extraData + mapOf(
                "generating" to false,
                "ai_ui" to mapOf(
                    "v" to 1,
                    "format" to "a2ui",
                    "version" to "1.0",
                    "status" to "complete",
                    "content" to """[{"version":"v1.0","createSurface":{"surfaceId":"weather-amsterdam"}}]""",
                ),
            )).toMutableMap(),
        )
        val settledOverlay = liveUi.overlay(listOf(settledChatMsg))
        assertNull(settledOverlay[settledChatMsg.id])

        val settledBuilt = buildChannelMessage(
            message = settledChatMsg,
            reasoning = LiveReasoning(),
            liveCustomData = settledOverlay[settledChatMsg.id],
            startTimeLookup = { _, _, _ -> null },
            agentId = "a1",
            userId = "u1",
        )
        assertFalse(settledBuilt.isGenerating)
        val settledUiPart = assertIs<MessagePart.UI>(
            settledBuilt.parts.first { it is MessagePart.UI },
        )
        assertEquals("a2ui", settledUiPart.format)
        assertEquals("1.0", settledUiPart.version)
        assertFalse(settledUiPart.isStreaming)
        assertEquals(
            """[{"version":"v1.0","createSurface":{"surfaceId":"weather-amsterdam"}}]""",
            settledUiPart.content,
        )
        assertEquals(2, settledBuilt.parts.count { it is MessagePart.Source })
    }

    @Test
    fun webSearchChannelMessageStreamsA2UiLiveAndHandoffsToSettledOpenUiWithSources() {
        val liveUi = LiveUI()
        val a2uiStreamingConv = listOf(
            """{"type":"responding","turn_id":"t-a2ui"}""",
            """{"type":"ui_delta","turn_id":"t-a2ui","format":"a2ui","version":"1.0","delta":"[{\"version\":\"v1.0\",\"createSurface\":{\"surfaceId\":\"hotels-1\"}}]"}""",
        ).fold(Conversation()) { conv, frame ->
            conv.reduce(requireNotNull(AgentEvent.decode(frame)))
        }
        assertTrue(liveUi.observe(a2uiStreamingConv))

        val generatingChatMsg = Message(
            id = "m-a2ui-1",
            text = "Found two boutique hotels near the lake.",
            attachments = mutableListOf(
                Attachment(
                    type = "ai_tool_call",
                    extraData = mutableMapOf(
                        "id" to "tc-web-2",
                        "name" to "web_search",
                        "display_title" to "Searching the web",
                        "status" to "completed",
                        "duration_ms" to 310L,
                    ),
                ),
            ),
            extraData = mutableMapOf(
                "ai_generated" to true,
                "generating" to true,
                "support_runtime" to mapOf("role" to "assistant", "turn_id" to "t-a2ui"),
                "support_message" to mapOf(
                    "schema_version" to 1,
                    "sequence" to 1,
                    "state" to "streaming",
                    "sources" to listOf(
                        mapOf(
                            "id" to "src-guide",
                            "title" to "Lake Ohrid Travel Guide",
                            "url" to "https://example.com/ohrid-guide",
                            "citation" to "Top lakeside boutique stays",
                        ),
                    ),
                ),
            ),
        )

        val liveOverlay = liveUi.overlay(listOf(generatingChatMsg))
        val streamingBuilt = buildChannelMessage(
            message = generatingChatMsg,
            reasoning = LiveReasoning(),
            liveCustomData = liveOverlay[generatingChatMsg.id],
            startTimeLookup = { _, _, _ -> null },
            agentId = "a1",
            userId = "u1",
        )
        val liveA2Ui = assertIs<MessagePart.UI>(streamingBuilt.parts.first { it is MessagePart.UI })
        assertEquals("a2ui", liveA2Ui.format)
        assertEquals("1.0", liveA2Ui.version)
        assertTrue(liveA2Ui.isStreaming)
        assertEquals(
            """[{"version":"v1.0","createSurface":{"surfaceId":"hotels-1"}}]""",
            liveA2Ui.content,
        )
        val liveSource = assertIs<MessagePart.Source>(streamingBuilt.parts.first { it is MessagePart.Source })
        assertEquals("Lake Ohrid Travel Guide", liveSource.title)
        assertEquals("https://example.com/ohrid-guide", liveSource.url)

        // Once settled in Stream Chat, LiveUI clears and the persisted OpenUI payload takes over.
        val settledChatMsg = generatingChatMsg.copy(
            extraData = (generatingChatMsg.extraData + mapOf(
                "generating" to false,
                "ai_ui" to mapOf(
                    "v" to 1,
                    "format" to "openui",
                    "status" to "complete",
                    "content" to "root = Card([hdr])\nhdr = CardHeader(\"Boutique Stays\")",
                ),
            )).toMutableMap(),
        )
        val settledOverlay = liveUi.overlay(listOf(settledChatMsg))
        assertNull(settledOverlay[settledChatMsg.id])

        val settledBuilt = buildChannelMessage(
            message = settledChatMsg,
            reasoning = LiveReasoning(),
            liveCustomData = settledOverlay[settledChatMsg.id],
            startTimeLookup = { _, _, _ -> null },
            agentId = "a1",
            userId = "u1",
        )
        val settledOpenUi = assertIs<MessagePart.UI>(settledBuilt.parts.first { it is MessagePart.UI })
        assertEquals("openui", settledOpenUi.format)
        assertFalse(settledOpenUi.isStreaming)
        assertEquals("root = Card([hdr])\nhdr = CardHeader(\"Boutique Stays\")", settledOpenUi.content)
        assertEquals(1, settledBuilt.parts.count { it is MessagePart.Source })
    }
}

internal data class RecordedRequest(
    val method: String,
    val path: String,
    val body: String,
)

/**
 * Lightweight local Ktor HTTP + WebSocket server standing in for the router so compose
 * end-to-end tests exercise real HTTP requests, real WebSocket frames, [StreamAgents],
 * and [AgentSessionState].
 */
internal class LocalAgentServer(
    /** The session the router answers a new session with. */
    private val sessionJson: String = E2E_SESSION_JSON,
) : AutoCloseable {
    private val port: Int = ServerSocket(0).use { it.localPort }
    val url: String = "http://127.0.0.1:$port"
    val socketReady: CompletableDeferred<Unit> = CompletableDeferred()
    val requests: CopyOnWriteArrayList<RecordedRequest> = CopyOnWriteArrayList()
    /** How many of the next questions the router refuses with a 503. */
    val refusals: AtomicInteger = AtomicInteger(0)
    private val responseRequests: Channel<RecordedRequest> = Channel(Channel.UNLIMITED)
    private val outbound: Channel<String> = Channel(Channel.UNLIMITED)

    private val engine = embeddedServer(CIO, host = "127.0.0.1", port = port) {
        install(WebSockets)
        routing {
            post("/{...}") {
                val path = call.request.path()
                val body = call.receiveText()
                val recorded = RecordedRequest("POST", path, body)
                requests += recorded
                if (path.endsWith("/responses")) {
                    responseRequests.send(recorded)
                    if (refusals.getAndUpdate { if (it > 0) it - 1 else 0 } > 0) {
                        call.respondText(
                            """{"error":{"message":"try again","type":"server_error","code":"unavailable"}}""",
                            ContentType.Application.Json,
                            HttpStatusCode.ServiceUnavailable,
                        )
                    } else {
                        call.respondText(E2E_RESPONSE_JSON, ContentType.Application.Json, HttpStatusCode.Accepted)
                    }
                } else {
                    call.respondText(sessionJson, ContentType.Application.Json, HttpStatusCode.Created)
                }
            }
            delete("/{...}") {
                requests += RecordedRequest("DELETE", call.request.path(), "")
                call.respond(HttpStatusCode.NoContent)
            }
            webSocket("/v1/agents/sessions/{id}/events") {
                socketReady.complete(Unit)
                val sender = launch {
                    for (frame in outbound) {
                        send(Frame.Text(frame))
                    }
                }
                try {
                    for (frame in incoming) {
                        if (frame is Frame.Text) {
                            requests += RecordedRequest("SOCKET", call.request.path(), frame.readText())
                        }
                    }
                } finally {
                    sender.cancel()
                }
            }
        }
    }.start(wait = false)

    suspend fun awaitResponseRequest(): RecordedRequest = withTimeout(5_000) {
        responseRequests.receive()
    }

    suspend fun send(vararg frames: String) {
        for (frame in frames) {
            outbound.send(frame)
        }
    }

    override fun close() {
        outbound.close()
        responseRequests.close()
        engine.stop(gracePeriodMillis = 100, timeoutMillis = 500)
    }
}
