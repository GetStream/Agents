@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.core

import kotlin.test.Test
import kotlin.time.Instant
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

class WireTest {
    @Test
    fun `a ui action goes on the wire as ui_action`() {
        val action = mapOf(
            "v" to 1,
            "message_id" to "m1",
            "format" to "openui",
            "name" to "submit",
            "payload" to mapOf("city" to "Skopje", "nights" to 2, "tags" to listOf("a", true)),
        )
        val request = io.getstream.agents.android.core.generated.CreateResponseRequest(
            text = "Book it",
            uiAction = action.mapValues { (_, value) -> value.toJsonElement() },
        )
        val sent = Json.parseToJsonElement(
            wire.encodeToString(io.getstream.agents.android.core.generated.CreateResponseRequest.serializer(), request),
        ).jsonObject

        val uiAction = sent.getValue("ui_action").jsonObject
        assertEquals("m1", uiAction.getValue("message_id").jsonPrimitive.content)
        assertEquals("submit", uiAction.getValue("name").jsonPrimitive.content)
        assertEquals(2, uiAction.getValue("payload").jsonObject.getValue("nights").jsonPrimitive.int)
    }

    @Test
    fun `an event the SDK does not know still reaches the caller whole`() {
        val event = assertNotNull(AgentEvent.decode("""{"type":"astonished","degree":11,"why":{"because":"yes"}}"""))

        assertEquals("astonished", event.type)
        assertEquals("astonished", event.kind.wire)
        assertNotEquals(AgentEvent.Kind.Heard, event.kind)
        assertEquals(11, event["degree"].jsonPrimitive.int)
        assertEquals("yes", event["why"].jsonObject["because"]?.jsonPrimitive?.content)
    }

    @Test
    fun `a frame that is not an event is skipped rather than fatal`() {
        assertNull(AgentEvent.decode("not json"))
        assertNull(AgentEvent.decode("""["an","array"]"""))
        assertNull(AgentEvent.decode("""{"no":"type"}"""))
        assertNull(AgentEvent.decode("""{"type":7}"""))
    }

    @Test
    fun `an error reads as the part that failed, its code and its words`() {
        val event = assertNotNull(
            AgentEvent.decode("""{"type":"error","context":"llm","code":"provider_error","error":"upstream returned 500"}"""),
        )

        assertEquals(AgentEvent.Error(AgentEvent.ErrorContext.Llm, "provider_error", "upstream returned 500"), event.error)
        assertEquals(AgentEvent.ErrorContext.Sts, AgentEvent.decode("""{"type":"error","context":"sts","error":"x"}""")?.error?.context)
        assertEquals(AgentEvent.ErrorContext.Tts, AgentEvent.decode("""{"type":"error","context":"tts","error":"x"}""")?.error?.context)
    }

    @Test
    fun `an error naming a part the SDK does not know keeps its name`() {
        val error = assertNotNull(AgentEvent.decode("""{"type":"error","context":"sandbox","error":"x"}""")?.error)

        assertEquals("sandbox", error.context.wire)
        assertNotEquals(AgentEvent.ErrorContext.Llm, error.context)
        assertNotEquals(AgentEvent.ErrorContext.Unnamed, error.context)
        assertEquals("", error.code)
    }

    @Test
    fun `an error naming no part reads as unnamed, and other events carry no error`() {
        val error = assertNotNull(AgentEvent.decode("""{"type":"error","error":"x"}""")?.error)
        assertEquals(AgentEvent.ErrorContext.Unnamed, error.context)
        assertEquals("x", error.message)

        assertNull(AgentEvent.decode("""{"type":"responding","context":"llm","error":"x"}""")?.error)
    }

    @Test
    fun `a tool call carries what its answer has to repeat`() {
        val event = assertNotNull(
            AgentEvent.decode(
                """{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{\"order_id\":\"A-1042\"}","request_id":"cmd","turn_id":"t1"}""",
            ),
        )

        val call = assertNotNull(event.toolCall)
        assertEquals("lookup_order", call.name)
        assertEquals("A-1042", call.argumentValues["order_id"]?.jsonPrimitive?.content)
        assertEquals("cmd", call.requestId)
        assertEquals("t1", call.turnId)
    }

    @Test
    fun `a step-up frame reads as the step-up`() {
        val event = assertNotNull(
            AgentEvent.decode(
                """{"type":"connector_scope_required","name":"crm","connector_id":"custom_crm","connection_id":"conn-1","scopes":["files:read","files:write"],"authorization_id":"attempt-1","launch_url":"https://router.example/v1/agents/connectors/oauth/launch/attempt-1","handoff_token":"handoff","expires_at":"2026-10-07T12:00:00Z"}""",
            ),
        )

        assertEquals(
            AgentEvent.ConnectorScopeRequired(
                name = "crm",
                connectorId = "custom_crm",
                connectionId = "conn-1",
                scopes = listOf("files:read", "files:write"),
                authorizationId = "attempt-1",
                launchUrl = "https://router.example/v1/agents/connectors/oauth/launch/attempt-1",
                handoffToken = "handoff",
                expiresAt = Instant.parse("2026-10-07T12:00:00Z"),
            ),
            event.connectorScopeRequired,
        )
        assertNull(assertNotNull(AgentEvent.decode("""{"type":"tool_ran"}""")).connectorScopeRequired)
    }

    /**
     * An app finishes a step-up the way the router's launch page takes a native app's handoff:
     * `launch_url#handoff_token=<handoff_token>`, the token never in the query.
     */
    @Test
    fun `a step-up is opened with its handoff in the fragment`() {
        val event = assertNotNull(
            AgentEvent.decode(
                """{"type":"connector_scope_required","name":"crm","connector_id":"custom_crm","connection_id":"conn-1","scopes":[],"authorization_id":"attempt-1","launch_url":"https://router.example/v1/agents/connectors/oauth/launch/attempt-1","handoff_token":"handoff-token-1","expires_at":"2026-10-07T12:00:00Z"}""",
            ),
        )

        val url = assertNotNull(event.connectorScopeRequired).authorizationUrl

        assertEquals(
            "https://router.example/v1/agents/connectors/oauth/launch/attempt-1#handoff_token=handoff-token-1",
            url,
        )
        assertNull(java.net.URI(url).query)
    }

    @Test
    fun `a step-up whose expiry is not a time reads without it rather than throwing`() {
        val event = assertNotNull(
            AgentEvent.decode("""{"type":"connector_scope_required","name":"crm","authorization_id":"a1","expires_at":"later"}"""),
        )

        val stepUp = assertNotNull(event.connectorScopeRequired)
        assertEquals("a1", stepUp.authorizationId)
        assertNull(stepUp.expiresAt)
    }

    /**
     * What a voice session reports a failure as: a cancellation, a leave or a screen going away,
     * is none; the SDK's own failures keep their kind; anything else is a failure to get through
     * with it inside.
     */
    @Test
    fun `a cancellation is no failure and the SDK's own are not wrapped`() {
        class MicrophoneDenied : Exception("denied")

        assertNull(AgentsException.reporting(kotlinx.coroutines.CancellationException()))
        assertNull(AgentsException.reporting(null))
        val own = AgentsException.Configuration("set a user")
        assertEquals(own, AgentsException.reporting(own), "the SDK's own failure was wrapped")
        val denied = MicrophoneDenied()
        val wrapped = AgentsException.reporting(denied)
        assertTrue(wrapped is AgentsException.Transport, "a failure from elsewhere is not a failure to get through")
        assertEquals(denied, wrapped.cause)
    }

    @Test
    fun `arguments a model mangled decode to nothing rather than throwing`() {
        val call = AgentEvent.ToolCall("c1", "t", "{not json", "", "")

        assertEquals(JsonObject(emptyMap()), call.argumentValues)
    }

    @Test
    fun `commands are the frames readCommands takes`() {
        fun frame(command: Command) = Json.parseToJsonElement(command.encode()).jsonObject

        assertEquals("""{"type":"interrupt"}""", Command.Interrupt().encode())
        assertEquals("""{"type":"interrupt","request_id":"cmd-1"}""", Command.Interrupt("cmd-1").encode())
        assertEquals("""{"type":"close"}""", Command.Close.encode())

        val result = frame(Command.ToolResult("c1", output = "done", turnId = "t1"))
        assertEquals(JsonPrimitive("tool_result"), result["type"])
        assertEquals(JsonPrimitive("c1"), result["tool_call_id"])
        assertEquals(JsonPrimitive("done"), result["output"])
        assertEquals(JsonPrimitive("t1"), result["turn_id"])
        assertNull(result["request_id"])
    }

    @Test
    fun `a tool result with pictures sends its output as parts, and one without as words`() {
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":"20 degrees","error":""}""",
            Command.ToolResult("c1", output = "20 degrees").encode(),
        )
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":"","error":"no such order"}""",
            Command.ToolResult("c1", error = "no such order").encode(),
        )
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":[{"type":"text","text":"the kitchen"},""" +
                """{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo=","detail":"low"}}],""" +
                """"error":""}""",
            Command.ToolResult(
                "c1",
                output = "the kitchen",
                images = listOf(ImageSource("data:image/png;base64,iVBORw0KGgo=", ImageSource.Detail.Low)),
            ).encode(),
        )
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}],""" +
                """"error":""}""",
            Command.ToolResult("c1", images = listOf(ImageSource("https://example.com/a.png"))).encode(),
        )
    }

    @Test
    fun `timestamps are read however many fractional digits Go wrote`() {
        assertEquals(instant("2026-09-24T04:03:19Z"), instant("2026-09-24T04:03:19.000000000Z"))
        assertEquals(979138000, instant("2026-09-24T04:03:19.979138Z").nanosecondsOfSecond)
        assertEquals(instant("2026-09-24T04:03:19.5Z"), instant("2026-09-24T06:03:19.5+02:00"))
        assertFailsWith<AgentsException.Unreadable> { instant("yesterday") }
    }

    @Test
    fun `a tool whose arguments are all strings gets a schema without writing one`() {
        val schema = AgentTool.strings(mapOf("order_id" to "the order number"), required = listOf("order_id"))

        assertEquals(
            """{"type":"object","properties":{"order_id":{"type":"string","description":"the order number"}},"required":["order_id"]}""",
            schema.toString(),
        )
    }

    /**
     * Every value the router documents has a constant spelled as the router spells it, read
     * against the generated client, which is generated from the spec.
     */
    @Test
    fun `every value the router documents has a constant spelled as it is`() {
        fun documented(values: List<String>) = values.toSet() - "unknown_default_open_api"
        val named = listOf(
            Triple(
                "Session.State",
                documented(io.getstream.agents.android.core.generated.SessionState.entries.map { it.value }),
                listOf(Session.State.Live, Session.State.Ended).map { it.wire },
            ),
            Triple(
                "Session.Modality",
                documented(io.getstream.agents.android.core.generated.SessionModality.entries.map { it.value }),
                listOf(Session.Modality.Text, Session.Modality.Voice, Session.Modality.Video).map { it.wire },
            ),
            Triple(
                "AgentResponse.Status",
                documented(io.getstream.agents.android.core.generated.AgentResponse.Status.entries.map { it.value }),
                listOf(
                    AgentResponse.Status.Running,
                    AgentResponse.Status.Completed,
                    AgentResponse.Status.Failed,
                    AgentResponse.Status.Cancelled,
                    AgentResponse.Status.Refused,
                ).map { it.wire },
            ),
            Triple(
                "ResponseItem.Kind",
                documented(io.getstream.agents.android.core.generated.AgentResponseItem.Kind.entries.map { it.value }),
                listOf(
                    ResponseItem.Kind.Said,
                    ResponseItem.Kind.Thought,
                    ResponseItem.Kind.ToolCall,
                    ResponseItem.Kind.ToolResult,
                    ResponseItem.Kind.Answer,
                    ResponseItem.Kind.Blocked,
                    ResponseItem.Kind.Error,
                ).map { it.wire },
            ),
            Triple(
                "ScheduledTask.State",
                documented(io.getstream.agents.android.core.generated.ScheduledTask.State.entries.map { it.value }),
                listOf(
                    ScheduledTask.State.Active,
                    ScheduledTask.State.Paused,
                    ScheduledTask.State.Completed,
                    ScheduledTask.State.Failed,
                ).map { it.wire },
            ),
            Triple(
                "ScheduledTask.CreatedBy",
                documented(io.getstream.agents.android.core.generated.ScheduledTask.CreatedBy.entries.map { it.value }),
                listOf(ScheduledTask.CreatedBy.Agent, ScheduledTask.CreatedBy.Api).map { it.wire },
            ),
            Triple(
                "ScheduledTaskRun.Trigger",
                documented(io.getstream.agents.android.core.generated.ScheduledTaskRun.Trigger.entries.map { it.value }),
                listOf(ScheduledTaskRun.Trigger.Schedule, ScheduledTaskRun.Trigger.Manual).map { it.wire },
            ),
            Triple(
                "ScheduledTaskRun.State",
                documented(io.getstream.agents.android.core.generated.ScheduledTaskRun.State.entries.map { it.value }),
                listOf(
                    ScheduledTaskRun.State.Running,
                    ScheduledTaskRun.State.Delivered,
                    ScheduledTaskRun.State.Failed,
                    ScheduledTaskRun.State.Missed,
                ).map { it.wire },
            ),
        )

        for ((type, values, constants) in named) {
            assertTrue(values.isNotEmpty(), "$type was not read from the generated client")
            assertEquals(values, constants.toSet(), "$type: the router documents $values, the SDK names $constants")
        }
    }

    /**
     * Every frame the router's `frameOf` writes has a constant here with the same name, so an
     * event added there, or a constant spelled differently, fails this. A frame the router stops
     * writing keeps its constant, since older routers still send it.
     */
    @Test
    fun `every frame the router writes is a kind named here`() {
        val repo = java.io.File("../../..").canonicalFile
        val router = repo.resolve("acceleration/internal/api/sessionws.go").readText()
        // `"tool_call." + phase` is written whole as each phase `tool_call_state.go` declares.
        val phases = Regex("""ToolCallPhase = "([a-z_]+)"""")
            .findAll(repo.resolve("acceleration/internal/session/tool_call_state.go").readText())
            .map { "tool_call.${it.groupValues[1]}" }
            .toSet()
        val written = Regex(""""type":\s*"([A-Za-z0-9_.]+)"""").findAll(router).map { it.groupValues[1] }.toSet() -
            "tool_call." + phases
        val named = with(AgentEvent.Kind) {
            listOf(
                Joined, ParticipantJoined, ParticipantLeft, SpeechStarted, SpeechStopped, Hearing, Heard, Decision, Responding, ResponseDelta,
                ReasoningDelta, Responded, UiDelta, UiCompleted, Blocked, Spoke, Turn, Delegated, TaskSettled,
                TaskCancelled, ToolCall, ToolCancel, ToolHeld, ToolStarted, ToolUpdated, ToolRan, ToolCallStarted,
                ToolCallProgress, ToolCallFinished, Transferred, Pressed, LookedUp, Backchannel, Interrupted,
                OverlapDecided, ConversationCompacted, ConversationUpdated, ConnectorScopeRequired,
                CommandAccepted, CommandStopped, ModelsChanged, Error, Left, Said, Speaking, ModelCall,
                ToolApprovalIgnored, ToolResultIgnored, ConnectorUnavailable, Resumed, Healthcheck,
            ).map { it.wire }.toSet()
        }

        assertTrue(written.size > 40, "frameOf was not read: ${written.sorted()}")
        assertEquals(3, phases.size, "tool_call_state.go's phases were not read: $phases")
        val unnamed = written - named
        assertTrue(unnamed.isEmpty(), "the router writes frames AgentEvent.Kind does not name: ${unnamed.sorted()}")
    }

    @Test
    fun `a tool call status the router added later keeps its name and is not finished`() {
        val event = assertNotNull(
            AgentEvent.decode("""{"type":"tool_call.progress","tool_call_id":"c1","tool":"pay","status":"paused","duration_ms":0}"""),
        )

        val state = assertNotNull(event.toolCallState)

        assertEquals("paused", state.status.wire)
        assertEquals(AgentEvent.ToolCallState.Status("paused"), state.status)
        assertFalse(state.status.isFinished)
    }

    /** Every status the router's `tool_call_state.go` declares has a constant spelled as it is. */
    @Test
    fun `every tool call status the router declares is named here`() {
        val declared = Regex("""ToolCallStatus = "([a-z_]+)"""")
            .findAll(java.io.File("../../../acceleration/internal/session/tool_call_state.go").readText())
            .map { it.groupValues[1] }
            .toSet()
        val named = with(AgentEvent.ToolCallState.Status) { listOf(InProgress, Waiting, Success, Failed, Cancelled) }
            .map { it.wire }
            .toSet()

        assertTrue(declared.size >= 5, "tool_call_state.go was not read: $declared")
        assertEquals(declared, named)
    }
}
