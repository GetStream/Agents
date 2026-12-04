package io.getstream.agents.android.core

import android.content.Context
import android.content.ContextWrapper
import io.getstream.chat.android.ai.compose.conversation.AIAgentActivity
import io.getstream.chat.android.ai.compose.conversation.AIConversationFeed
import io.getstream.chat.android.ai.compose.conversation.AIConversationRequest
import io.getstream.chat.android.ai.compose.conversation.AIConversationState
import io.getstream.chat.android.ai.compose.conversation.AIConversationTransport
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import io.getstream.chat.android.ai.compose.parts.AIToolCallPart
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceAgentState
import io.getstream.chat.android.client.channel.state.ChannelState
import io.getstream.chat.android.client.events.MessageUpdatedEvent
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User as ChatUser
import java.lang.reflect.Proxy
import java.util.Date
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject

/** Frames exactly as `frameOf` in the router writes them. */
private fun event(json: String): AgentEvent = requireNotNull(AgentEvent.decode(json))

/** An incognito session, which keeps no channel, as the router answers creating one. */
private const val INCOGNITO = """{"id":"s1","call_id":"","call_type":"default","user_id":"jlahey","agent_id":"a1","state":"live","modality":"text","created_at":"2026-12-04T10:00:00Z","text":true,"incognito":true}"""

/** A session that keeps its conversation in channel `messaging:s1`, as the router answers creating one. */
private const val KEPT = """{"id":"s1","call_id":"","call_type":"default","user_id":"jlahey","agent_id":"a1","state":"live","modality":"text","created_at":"2026-12-04T10:00:00Z","text":true,"conversation_id":"messaging:s1"}"""

/** A context whose application is itself, as a test has no application. */
private val context: Context = object : ContextWrapper(null) {
    override fun getApplicationContext(): Context = this
}

/** A round of thinking as the router keeps it in Chat: only its opening. */
private val thought = Attachment(
    type = "ai_reasoning",
    extraData = mapOf("v" to 1.0, "id" to "r1", "status" to "completed", "preview" to "Look up the order first."),
)

/** The refund call as the router keeps its step in Chat, `status` as given. */
private fun refund(status: String) = Attachment(
    type = "ai_tool_call",
    name = "issue_refund",
    extraData = mapOf(
        "v" to 1.0,
        "id" to "c1",
        "status" to status,
        "executor" to "client",
        "target_user_id" to "jlahey",
        "arguments" to mapOf("order_id" to "A-1042"),
        "approval" to mapOf("title" to "Refund order A-1042?"),
    ),
)

/** The agent's reply in the channel, written for request `m1` and turn `t1`. */
private fun reply(id: String = "m2", status: String = "awaiting_approval") = Message(
    id = id,
    text = "I can refund it.",
    user = ChatUser(id = "a1"),
    attachments = listOf(thought, refund(status)),
    extraData = mapOf(
        "ai_generated" to true,
        "generating" to true,
        "support_runtime" to mapOf("role" to "assistant", "command_id" to "m1", "turn_id" to "t1"),
    ),
)

/** A channel as Stream Chat keeps its state: only what the transport reads of it. */
private fun channelOf(cid: String, messages: List<Message>): ChannelState =
    Proxy.newProxyInstance(ChannelState::class.java.classLoader, arrayOf(ChannelState::class.java)) { proxy, method, args ->
        when (method.name) {
            "equals" -> proxy === args?.firstOrNull()
            "hashCode" -> System.identityHashCode(proxy)
            "getCid" -> cid
            "getMessages" -> MutableStateFlow(messages)
            "getEndOfOlderMessages" -> MutableStateFlow(true)
            else -> null
        }
    } as ChannelState

/** A live update of [message] in channel [cid], as Stream Chat delivers it. */
private fun updated(cid: String, message: Message) = MessageUpdatedEvent(
    type = "message.updated",
    createdAt = Date(),
    rawCreatedAt = "",
    user = ChatUser(id = "a1"),
    cid = cid,
    channelType = cid.substringBefore(':'),
    channelId = cid.substringAfter(':'),
    message = message,
)

/**
 * How Stream Chat's AI components show a session: the channel's messages or an incognito session's
 * turns, what the agent is doing, the questions its tools ask, and what the person sends.
 */
class AgentTransportTest {
    private val router = TestRouter().apply { answer = { Reply(201, INCOGNITO) } }
    private val agents = StreamAgents(url = router.url, customerId = "acme").apply { setUser(User("jlahey"), "unused") }
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @AfterTest
    fun stop() {
        scope.cancel()
        agents.close()
        router.close()
    }

    @Test
    fun `a reply's steps show in order, and the person's message is theirs`() {
        val question = AgentMessage(Message(id = "m1", text = "Can I return order A-1042?"), LiveReasoning(), 0, null)
        val reply = AgentMessage(reply(), LiveReasoning(), 0, null)

        assertEquals(AIMessageRole.User, question.role)
        assertFalse(question.isGenerating)
        assertTrue(question.parts.isEmpty())
        assertEquals(AIMessageRole.Assistant, reply.role)
        assertTrue(reply.isGenerating)
        assertEquals(listOf("r1", null), reply.parts.map { it.reasoning?.id })
        assertEquals(listOf(null, "c1"), reply.parts.map { it.toolCall?.id })
        assertEquals("issue_refund", reply.parts[1].toolCall?.name, "the name Stream Chat lifts out of the step")
        assertEquals(AIToolCallPart.Status.AwaitingApproval, reply.parts[1].toolCall?.status)
        assertEquals("t1", reply.turnId)
    }

    /**
     * A stored step keeps only the opening of its thinking, and the components show that when the
     * message gives no more. The whole of it comes from the live updates, or for an incognito reply
     * from its turns.
     */
    @Test
    fun `a round of thinking shows whole from the live updates or the turns`() {
        val live = LiveReasoning()
        live.add("Look up the order first. It arrived unopened, so the policy allows a refund.", 0, "m2", "r1")
        val step = assertNotNull(AgentMessage(reply(), live, 1, null).parts.first().reasoning)

        assertEquals(
            "Look up the order first. It arrived unopened, so the policy allows a refund.",
            AgentMessage(reply(), live, 1, null).reasoningText(step),
        )
        assertNull(AgentMessage(reply(), LiveReasoning(), 0, null).reasoningText(step))
        assertNull(AgentMessage(reply(id = "m3"), live, 1, null).reasoningText(step), "another reply's r1")
        assertNotEquals(
            AgentMessage(reply(), live, 1, null),
            AgentMessage(reply(), live, 2, null),
            "a reply whose thinking grew is drawn again",
        )

        val conversation = Conversation().said("Is the Belem Tower open on Sunday?")
            .reduce(event("""{"type":"responding","turn_id":"t1","prompt":"Is the Belem Tower open on Sunday?"}"""))
            .reduce(event("""{"type":"reasoning_delta","turn_id":"t1","text":"Look up its hours."}"""))
        val unkept = AgentMessage(TurnMessage.messages(conversation, userId = "jlahey", isConnected = true).last())
        val round = assertNotNull(unkept.parts.first().reasoning)
        assertEquals("Look up its hours.", unkept.reasoningText(round))
    }

    /**
     * A live update redraws the one message it is for, so a streaming reply leaves the rest of the
     * conversation as it was, and an update in another channel of the same client changes nothing.
     */
    @Test
    fun `a live update redraws only its own message, and another channel's none`() = runBlocking {
        router.answer = { Reply(201, KEPT) }
        val session = agents.agent("docs").sessions.create()
        val question = Message(id = "m1", cid = "messaging:s1", text = "Can I return order A-1042?")
        val channel = MutableStateFlow<ChannelState?>(channelOf("messaging:s1", listOf(question, reply())))
        val transport = AgentTransport(session, context, scope, channel)
        val conversation = AIConversationState(transport, scope)
        until { conversation.messages.value.size == 2 }
        val before = conversation.messages.value

        transport.receive(updated("messaging:other", reply()))
        delay(300)
        assertEquals(before, conversation.messages.value, "another channel's update changes nothing")

        transport.receive(updated("messaging:s1", reply()))
        until { conversation.messages.value != before }
        val after = conversation.messages.value
        assertEquals(before[0], after[0], "the question is not drawn again")
        assertNotEquals(before[1], after[1], "the reply whose thinking grew is")
        session.close()
    }

    /**
     * A transport written before `follow` that wraps this one connects it: the conversation still
     * shows, and stops following once the transport's scope is cancelled, though the state's lives.
     */
    @Test
    fun `the deprecated connect still shows the conversation until the transport's scope ends`() = runBlocking {
        router.answer = { Reply(201, KEPT) }
        val session = agents.agent("docs").sessions.create()
        val question = Message(id = "m1", cid = "messaging:s1", text = "Can I return order A-1042?")
        val channel = MutableStateFlow<ChannelState?>(channelOf("messaging:s1", listOf(question)))
        val transportScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val transport = AgentTransport(session, context, transportScope, channel)
        val wrapper = object : AIConversationTransport<AgentMessage> {
            @Suppress("DEPRECATION", "OVERRIDE_DEPRECATION") // What an app written before follow does.
            override fun connect(feed: AIConversationFeed<AgentMessage>) = transport.connect(feed)
            override suspend fun send(request: AIConversationRequest<AgentMessage>) = transport.send(request)
            override suspend fun stop() = transport.stop()
        }
        val conversation = AIConversationState(wrapper, scope)
        until { conversation.messages.value.size == 1 }

        channel.value = channelOf("messaging:s1", listOf(question, reply()))
        until { conversation.messages.value.size == 2 }

        transportScope.cancel()
        channel.value = channelOf("messaging:s1", listOf(question, reply(), reply(id = "m3")))
        delay(300)
        assertEquals(2, conversation.messages.value.size, "nothing follows once the transport's scope is cancelled")
        session.close()
    }

    /**
     * The first thinking of a new conversation's reply can arrive before Stream Chat has the
     * channel's state: it is the session's channel all the same, and the reply shows it whole.
     */
    @Test
    fun `thinking that arrives before the channel's state is kept`() = runBlocking {
        router.answer = { Reply(201, KEPT) }
        val session = agents.agent("docs").sessions.create()
        val channel = MutableStateFlow<ChannelState?>(null)
        val transport = AgentTransport(session, context, scope, channel)
        val conversation = AIConversationState(transport, scope)
        val whole = "Look up the order first. It arrived unopened, so the policy allows a refund."
        val window = mapOf("id" to "r1", "offset" to 0, "text" to whole)

        transport.receive(updated("messaging:s1", reply().copy(extraData = reply().extraData + ("reasoning" to window))))
        channel.value = channelOf("messaging:s1", listOf(reply()))
        until { conversation.messages.value.size == 1 }
        val shown = conversation.messages.value.single()
        assertEquals(whole, shown.reasoningText(assertNotNull(shown.parts.first().reasoning)))
        session.close()
    }

    /** While Chat is still writing a reply, the UI its turn streamed on the socket shows. */
    @Test
    fun `a reply shows the UI it is given over its own`() {
        val streamed = reply().extraData + mapOf(
            "ai_ui" to mapOf("v" to 1.0, "format" to "openui", "status" to "streaming", "content" to "root = Card([hdr])"),
        )

        assertNull(AgentMessage(reply(), LiveReasoning(), 0, null).uiDocument)
        val shown = AgentMessage(reply(), LiveReasoning(), 0, streamed)
        assertEquals("root = Card([hdr])", shown.uiDocument?.text)
        // Its custom data stays what Stream Chat keeps, for the app's own views to read.
        assertEquals("t1", (shown.customData["support_runtime"] as Map<*, *>)["turn_id"])
        assertNull(shown.customData["ai_ui"])
    }

    @Test
    fun `the agent thinks or runs skills until its reply shows`() {
        assertEquals(AIAgentActivity(AIAgentActivity.State.Thinking), Conversation.State.Responding.activity)
        assertEquals(
            AIAgentActivity(AIAgentActivity.State.CheckingExternalSources, "Working on trip planning and weather"),
            Conversation.State.Working(listOf("trip_planning", "weather")).activity,
        )
        for (state in listOf(Conversation.State.Idle, Conversation.State.Listening, Conversation.State.Ended)) {
            assertNull(state.activity, "$state")
        }
    }

    /**
     * Only the model failing leaves a reply unwritten: a call's hearing or voice failing ends no
     * reply, and neither does the router refusing a frame it could not read. The next reply
     * starting answers again.
     */
    @Test
    fun `only the model failing leaves the reply unanswered`() {
        val failed = listOf(
            """{"code":"provider_error","context":"llm","error":"upstream returned 500","type":"error"}""" to true,
            """{"code":"prompt_injection","context":"llm","error":"policy: the input reads as a prompt injection","type":"error"}""" to true,
            """{"code":"provider_error","context":"sts","error":"realtime session closed","type":"error"}""" to true,
            """{"code":"provider_error","context":"tts","error":"voice unavailable","type":"error"}""" to false,
            """{"code":"provider_error","context":"stt","error":"transcriber closed","type":"error"}""" to false,
            """{"error":"unreadable frame","type":"error"}""" to false,
        )
        for ((frame, unanswered) in failed) {
            assertEquals(unanswered, false.after(event(frame)), frame)
        }
        assertTrue(true.after(event("""{"pending_work":false,"type":"responded","turn_id":"t1","text":""}""")))
        assertFalse(true.after(event("""{"type":"responding","turn_id":"t2","prompt":"Again?"}""")))
    }

    /**
     * An incognito session keeps no channel: the conversation shows its turns as the socket carries
     * them, says what the agent is doing, and a tool that asks first is answered over the socket,
     * which then runs it.
     */
    @Test
    fun `an incognito conversation shows the session's turns and answers its tools`() = runBlocking {
        val refund = AgentTool(
            "issue_refund",
            "Refund an order",
            approval = AgentTool.Approval(title = "Refund order A-1042?"),
        ) { "Refunded ${it["order_id"]}" }
        val session = agents.agent("docs").sessions.create(SessionOptions(tools = listOf(refund)))
        val transport = AgentTransport(session, context, scope)
        val conversation = AIConversationState(transport, scope)

        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","prompt":"Can I return order A-1042?"}"""))
        until { conversation.activity.value?.state == AIAgentActivity.State.Thinking }

        router.script.send(Script.Send("""{"type":"response_delta","turn_id":"t1","text":"Let me refund it."}"""))
        router.script.send(
            Script.Send("""{"type":"tool_call.started","tool_call_id":"c1","tool":"issue_refund","turn_id":"t1","status":"in_progress","started_at":"2026-12-04T10:00:03Z","duration_ms":0}"""),
        )
        router.script.send(
            Script.Send("""{"type":"tool_call","id":"c1","name":"issue_refund","arguments":"{\"order_id\":\"A-1042\"}","request_id":"m1","turn_id":"t1"}"""),
        )
        until { conversation.messages.value.lastOrNull()?.parts?.firstOrNull()?.toolCall?.status == AIToolCallPart.Status.AwaitingApproval }
        val reply = conversation.messages.value.last()
        assertEquals(AIMessageRole.Assistant, reply.role)
        assertEquals("Let me refund it.", reply.text)
        assertTrue(reply.isGenerating)

        transport.decide(assertNotNull(reply.parts.first().toolCall), allowed = true)

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_approval"), answer["type"])
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(JsonPrimitive(true), answer["allowed"])
        val result = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), result["type"])
        assertEquals(JsonPrimitive("Refunded \"A-1042\""), result["output"])
        session.close()
    }

    /** A card nothing holds is refused rather than answered, so it can be answered again. */
    @Test
    fun `a call no reply of the agent's shows waiting is refused`() = runBlocking {
        val session = agents.agent("docs").sessions.create()
        val transport = AgentTransport(session, context, scope)
        val call = assertNotNull(AgentMessage(reply(), LiveReasoning(), 0, null).parts[1].toolCall)

        assertFailsWith<AgentsException.Configuration> { transport.decide(call, allowed = true) }
        session.close()
    }

    /**
     * The model failing leaves nothing in a channel to say so, so the conversation hears it from
     * the session, and offers to ask again.
     */
    @Test
    fun `a reply the model could not write shows as the agent not answering`() = runBlocking {
        val session = agents.agent("docs").sessions.create()
        val conversation = AIConversationState(AgentTransport(session, context, scope), scope)

        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","prompt":"Where is order A-1042?"}"""))
        // The conversation hears the session's events from when it connects to the transport.
        until { conversation.activity.value?.state == AIAgentActivity.State.Thinking }
        // The events reader behind the error has no replay, and the thinking above doesn't show it
        // listening yet: the error is sent again until it is heard.
        until {
            router.script.send(Script.Send("""{"code":"provider_error","context":"llm","error":"upstream returned 500","type":"error"}"""))
            delay(100)
            conversation.activity.value?.state == AIAgentActivity.State.Error
        }
        session.close()
    }

    /** A photo is sent at most 1280 pixels on its longest side, and a small one as it is. */
    @Test
    fun `a photo is shrunk to what a model needs`() {
        val scale = Photos.scale(3000, 2000)
        assertEquals(1280 to 853, (3000 * scale).toInt() to Math.round(2000 * scale))
        assertEquals(1f, Photos.scale(800, 600))
    }

    /** Only the model, or the model speaking on a call, failing leaves the question unanswered. */
    @Test
    fun `a failure of the model leaves the question unanswered until the next reply starts`() {
        fun event(frame: String) = assertNotNull(AgentEvent.decode(frame))

        assertTrue(false.after(event("""{"type":"error","context":"llm","error":"x"}""")))
        assertTrue(false.after(event("""{"type":"error","context":"sts","error":"x"}""")))
        assertFalse(false.after(event("""{"type":"error","context":"tts","error":"x"}""")))
        assertFalse(false.after(event("""{"type":"error","context":"sandbox","error":"x"}""")))
        assertFalse(false.after(event("""{"type":"error","error":"x"}""")))
        assertTrue(true.after(event("""{"type":"error","context":"tool","error":"x"}""")))
        assertFalse(true.after(event("""{"type":"responding","turn_id":"t1"}""")))
    }

    @Test
    fun `the glow shows the agent connecting, listening, thinking and speaking`() {
        val idle = Conversation.State.Idle
        assertEquals(AIVoiceAgentState.Connecting, voiceAgentState(false, false, emptyList(), idle))
        assertEquals(AIVoiceAgentState.Speaking, voiceAgentState(false, true, listOf(true, false), idle))
        assertEquals(AIVoiceAgentState.Listening, voiceAgentState(false, true, listOf(true), idle))
        assertEquals(AIVoiceAgentState.Listening, voiceAgentState(false, true, emptyList(), Conversation.State.Listening))
        assertEquals(AIVoiceAgentState.Thinking, voiceAgentState(false, true, emptyList(), Conversation.State.Responding))
        assertEquals(AIVoiceAgentState.Thinking, voiceAgentState(false, true, emptyList(), Conversation.State.Working(emptyList())))
        assertEquals(AIVoiceAgentState.Idle, voiceAgentState(false, true, emptyList(), idle))
        assertEquals(AIVoiceAgentState.Idle, voiceAgentState(true, true, listOf(false), Conversation.State.Responding))
        // Left: over before joining again, not connecting.
        assertEquals(AIVoiceAgentState.Idle, voiceAgentState(true, false, emptyList(), idle))
    }
}
