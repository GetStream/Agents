@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.core

import android.content.ContextWrapper
import android.util.Log
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User as ChatUser
import io.ktor.websocket.CloseReason
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFails
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Clock
import kotlin.time.Instant
import kotlin.time.Duration.Companion.microseconds
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

private const val SESSION = """{"id":"s1","call_id":"","call_type":"default","user_id":"u1","agent_id":"a1","state":"live","modality":"text","created_at":"2026-09-24T04:03:19Z","text":true}"""

/** The session as voice holds it, on the call named after it, whose socket ends with the call. */
private const val CALL = """{"id":"s1","call_id":"s1","call_type":"default","user_id":"u1","agent_id":"a1","state":"live","modality":"voice","created_at":"2026-09-24T04:03:19Z"}"""
@Serializable
private data class WeatherLookup(val location: String)

private const val ASKED = """{"id":"r1","session_id":"s1","status":"running","created_at":"2026-09-24T04:03:19Z"}"""

/** Socket tests run in real time, because what they wait for is a real connection. */
class AgentSessionTest {
    private val router = TestRouter().apply {
        answer = { if (it.path.endsWith("/responses")) Reply(202, ASKED) else Reply(201, SESSION) }
    }
    private val agents = StreamAgents(url = router.url, customerId = "acme")
    private val deviceZone = deviceZoneId

    /** A session on a call, which the router answers creating as it does a voice one. */
    private suspend fun call(): AgentSession {
        router.answer = { if (it.path.endsWith("/responses")) Reply(202, ASKED) else Reply(201, CALL) }
        return agents.voice()
    }

    @AfterTest
    fun stop() {
        deviceZoneId = deviceZone
        agents.close()
        router.close()
    }

    @Test
    fun `an agent's chat is opened in the device's zone`() = runBlocking {
        deviceZoneId = { "Asia/Kolkata" }

        val chat = agents.agent("docs").chat(SessionOptions(title = "Billing"))

        val created = router.requests.single { it.method == "POST" && it.path == "/v1/agents/sessions" }
        assertEquals(JsonPrimitive("Asia/Kolkata"), Json.parseToJsonElement(created.body).jsonObject["timezone"])
        chat.close()
    }

    @Test
    fun `an agent's voice session that asks for no zone is opened without one`() = runBlocking {
        deviceZoneId = { "Asia/Kolkata" }

        val voice = agents.agent("docs").voice(SessionOptions(timezone = null))

        val created = router.requests.single { it.method == "POST" && it.path == "/v1/agents/sessions" }
        assertEquals(setOf("agent", "start_voice"), Json.parseToJsonElement(created.body).jsonObject.keys)
        voice.close()
    }

    @Test
    fun `a voice session is on the call and watched whatever its options say`() = runBlocking {
        val off = SessionOptions(startVoice = false, watch = false)

        val voices = listOf(agents.voice(off), agents.agent("docs").voice(off))

        val created = router.requests.filter { it.method == "POST" && it.path == "/v1/agents/sessions" }
        assertEquals(listOf(true, true), created.map { Json.parseToJsonElement(it.body).jsonObject["start_voice"]?.jsonPrimitive?.boolean })
        assertEquals(2, router.handshakes.size, "both are watched by the time they return, so their transcript and tools reach the app")
        voices.forEach { it.close() }
    }

    @Test
    fun `the handshake carries the device's headers and no credential in the url`() = runBlocking {
        agents.setUser(User("jlahey"), "unused")
        val chat = agents.chat()

        val handshake = router.handshakes.single()
        val expectedToken = Backend.unsignedToken("acme", "jlahey")
        assertEquals("/v1/agents/sessions/s1/events", handshake.path)
        assertNull(handshake.header("Stream-Auth-Type"))
        assertNull(handshake.header("X-Customer-Id"))
        assertNull(handshake.header("X-Stream-User-Id"))
        assertEquals("Bearer $expectedToken", handshake.header("Authorization"))
        assertEquals("stream-agents.v1, stream-auth.$expectedToken", handshake.header("Sec-WebSocket-Protocol"))
        assertEquals(Backend.CLIENT, handshake.header("X-Stream-Client"))
        assertEquals("stream-agents-kotlin/${SDK_VERSION}", handshake.header("User-Agent"))
        assertEquals(
            mapOf("decisions" to listOf("false"), "resumable" to listOf("true"), "healthcheck" to listOf("true")),
            handshake.query,
        )
        assertTrue(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `a question asked through the session puts the last failure behind it`() = runBlocking {
        val chat = agents.agent("docs").chat()
        router.script.send(Script.Send("""{"type":"error","context":"llm","error":"overloaded"}"""))
        until { chat.conversation.value.failure != null }

        chat.responses.create("Again?")

        assertNull(chat.conversation.value.failure)
        chat.close()
    }

    @Test
    fun `voice started or stopped here says whether the agent is on the call`() = runBlocking {
        val chat = agents.agent("docs").chat()
        assertEquals(false, chat.isOnCall, "as the session was opened")
        router.answer = { if (it.method == "POST") Reply(200, CALL) else Reply(200, SESSION) }

        chat.startVoice()
        assertTrue(chat.isOnCall)
        assertTrue(chat.conversation.value.isOnCall)

        chat.stopVoice()
        assertEquals(false, chat.isOnCall)
        chat.close()
    }

    /**
     * Voice started or stopped on another device reaches this one as a `joined` that says whether
     * the agent is on the call, which the session's record here never learns of. Voice started
     * here afterwards is said by its answer, which was read after that `joined`.
     */
    @Test
    fun `voice stopped elsewhere takes the agent off the call here`() = runBlocking {
        val onCall = call()
        assertTrue(onCall.isOnCall, "as the session was opened")

        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":false}"""))
        until { !onCall.isOnCall }
        assertEquals("s1", onCall.session.callId, "its record is as it was opened")

        onCall.startVoice()
        assertTrue(onCall.isOnCall)
        onCall.close()
    }

    /**
     * A session the agent has left the call of, which its record still names, is in writing again:
     * in the background its socket is let go once the grace period is over, as a text session's is.
     */
    @Test
    fun `a session whose voice stopped lets its socket go in the background`() = runBlocking {
        val voice = call()
        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":false}"""))
        until { !voice.isOnCall }
        val recovery = Recovery()
        recovery.on(Recovery.Signal.Background)

        assertTrue(recovery.letsGo(recovery.on(Recovery.Signal.GraceOver), voice.onCall))
        assertTrue(recovery.letsGoOnOpening(voice.onCall))
        assertFalse(recovery.mayTry(voice.onCall))
        voice.close()
    }

    @Test
    fun `a session still on its call keeps its socket in the background`() = runBlocking {
        val voice = call()
        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":true}"""))
        until { voice.conversation.value.onCallReports == 1 }
        val recovery = Recovery()
        recovery.on(Recovery.Signal.Background)

        assertFalse(recovery.letsGo(recovery.on(Recovery.Signal.GraceOver), voice.onCall))
        assertFalse(recovery.letsGoOnOpening(voice.onCall))
        assertTrue(recovery.mayTry(voice.onCall))
        voice.close()
    }

    /**
     * The session a request's answer brings back was read when the request arrived, so voice
     * stopped elsewhere while it was on its way stands over the call that answer still names.
     */
    @Test
    fun `a joined read while a request is on its way outranks its answer`() = runBlocking {
        val chat = agents.agent("docs").chat()
        val answering = CountDownLatch(1)
        router.answer = {
            if (it.method == "PATCH") answering.await(5, TimeUnit.SECONDS)
            Reply(200, CALL)
        }
        val renaming = async { chat.update(title = "Billing") }
        until { router.requests.any { it.method == "PATCH" } }

        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":false}"""))
        until { chat.conversation.value.onCallReports == 1 }
        answering.countDown()
        renaming.await()

        assertEquals("s1", chat.session.callId)
        assertEquals(false, chat.isOnCall)
        chat.close()
    }

    /**
     * A socket that resumes without some of what it missed may have missed the `joined` saying
     * voice stopped on another device, so the session is read again for whether it still is.
     */
    @Test
    fun `a resume that missed frames reads again whether the agent is on the call`() = runBlocking {
        val chat = agents.agent("docs").chat()
        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":true}"""))
        until { chat.isOnCall }
        val before = router.requests.size

        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        router.script.send(Script.Send("""{"type":"resumed","cursor":"c2","complete":false}"""))

        until { !chat.isOnCall }
        assertTrue(router.requests.drop(before).any { it.method == "GET" && it.path.endsWith("/sessions/s1") })
        chat.close()
    }

    @Test
    fun `a joined read while the session is read again after a resume outranks it`() = runBlocking {
        val chat = agents.agent("docs").chat()
        val answering = CountDownLatch(1)
        router.answer = {
            if (it.method == "GET") answering.await(5, TimeUnit.SECONDS)
            Reply(200, SESSION)
        }
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        router.script.send(Script.Send("""{"type":"resumed","cursor":"c2","complete":false}"""))
        until { router.requests.any { it.method == "GET" } }

        router.script.send(Script.Send("""{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":true}"""))
        until { chat.conversation.value.onCallReports == 1 }
        answering.countDown()
        delay(200)

        assertTrue(chat.isOnCall)
        chat.close()
    }

    @Test
    fun `what is typed shows at once and the reply streams into the same transcript`() = runBlocking {
        val chat = agents.agent("docs").chat()

        val asked = chat.responses.create("What are your hours?")
        val request = router.requests.last()
        assertEquals("POST /v1/agents/sessions/s1/responses", "${request.method} ${request.path}")
        val body = Json.parseToJsonElement(request.body).jsonObject
        assertEquals(setOf("text", "request_id"), body.keys)
        assertEquals(JsonPrimitive("What are your hours?"), body["text"])
        assertEquals("r1", asked.id)
        assertEquals(listOf("What are your hours?"), chat.conversation.value.turns.map { it.text })
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","prompt":"What are your hours?"}"""))
        router.script.send(Script.Send("""{"type":"response_delta","turn_id":"t1","text":"Nine "}"""))
        router.script.send(Script.Send("""{"type":"response_delta","turn_id":"t1","text":"to five."}"""))
        router.script.send(Script.Send("""{"pending_work":false,"type":"responded","turn_id":"t1","text":"Nine to five.","time_to_first_token_ms":80}"""))

        val done = chat.conversation.first { it.state == Conversation.State.Idle && it.turns.size == 2 }
        assertEquals(listOf("What are your hours?", "Nine to five."), done.turns.map { it.text })
        assertTrue(done.turns.last().isAgent)
        chat.close()
    }

    @Test
    fun `a question the router refused is taken back, and one that may have started a turn stays`() = runBlocking {
        val refused = Reply(400, envelope("invalid_request", "validation_failed", "text is too long"))
        val gateway = Reply(502, "<html>bad gateway</html>")
        val dropped = Reply(202, ASKED, hangUp = true)
        for ((reply, kept) in listOf(refused to false, gateway to true, dropped to true)) {
            router.answer = { if (it.path.endsWith("/responses")) reply else Reply(201, SESSION) }
            val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())

            assertFailsWith<AgentsException> { chat.responses.create("Where is order 1042?") }

            assertEquals("/v1/agents/sessions/s1/responses", router.requests.last().path)
            assertEquals(if (kept) listOf("Where is order 1042?") else emptyList(), chat.conversation.value.turns.map { it.text }, "${reply.status}")
            chat.close()
        }
    }

    @Test
    fun `a question that never left the device is taken back`() = runBlocking {
        val session = agents.sessions.get("s1")
        val nobodyThere = Backend("http://127.0.0.1:1", customerId = "acme")
        val nobodySignedIn = Backend("http://127.0.0.1:1", apiKey = "key")
        for (backend in listOf(nobodyThere, nobodySignedIn)) {
            val chat = AgentSession(backend, session, emptyList())

            assertFailsWith<AgentsException> { chat.responses.create("Where is order 1042?") }

            assertEquals(emptyList(), chat.conversation.value.turns)
            chat.close()
            backend.close()
        }
    }

    @Test
    fun `a question whose connection timed out or whose TLS handshake failed is taken back`() = runBlocking {
        val session = agents.sessions.get("s1")
        val failures = listOf(
            // What OkHttp throws when connecting takes longer than its connect timeout.
            java.net.SocketTimeoutException("connect timed out"),
            javax.net.ssl.SSLHandshakeException("PKIX path building failed"),
            javax.net.ssl.SSLPeerUnverifiedException("Hostname router.example not verified"),
        )
        for (failure in failures) {
            val failing = okhttp3.OkHttpClient.Builder().addInterceptor { throw failure }.build()
            val backend = Backend(router.url, customerId = "acme", okHttpClient = failing)
            val chat = AgentSession(backend, session, emptyList())

            assertFailsWith<AgentsException.Transport> { chat.responses.create("Where is order 1042?") }

            assertEquals(emptyList(), chat.conversation.value.turns, "$failure")
            chat.close()
            backend.close()
        }
    }

    @Test
    fun `a session started on a closed client fails at once`() = runBlocking {
        val session = agents.sessions.get("s1")
        val backend = Backend(router.url, customerId = "acme")
        backend.http()
        backend.close()
        val chat = AgentSession(backend, session, emptyList())

        withTimeout(5.seconds) { assertFailsWith<AgentsException.Configuration> { chat.start() } }

        assertFalse(chat.isConnected.value)
    }

    @Test
    fun `a question whose answer timed out after it was sent is kept`() = runBlocking {
        val session = agents.sessions.get("s1")
        val failing = okhttp3.OkHttpClient.Builder()
            .addInterceptor { throw java.net.SocketTimeoutException("timeout") }
            .build()
        val backend = Backend(router.url, customerId = "acme", okHttpClient = failing)
        val chat = AgentSession(backend, session, emptyList())

        assertFailsWith<AgentsException.Transport> { chat.responses.create("Where is order 1042?") }

        assertEquals(listOf("Where is order 1042?"), chat.conversation.value.turns.map { it.text })
        chat.close()
        backend.close()
    }

    @Test
    fun `a question whose connection drops before the answer is sent once and kept`() = runBlocking {
        router.answer = { if (it.path.endsWith("/responses")) Reply(202, ASKED, hangUp = true) else Reply(201, SESSION) }
        val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())

        assertFailsWith<AgentsException.Transport> { chat.responses.create("Where is order 1042?") }

        assertEquals(1, router.requests.count { it.path.endsWith("/responses") }, "the question was sent again after the drop")
        assertEquals(listOf("Where is order 1042?"), chat.conversation.value.turns.map { it.text })
        chat.close()
    }

    @Test
    fun `a question whose token the app could not give is taken back`() = runBlocking {
        val session = agents.sessions.get("s1")
        router.answer = {
            if (it.path.endsWith("/responses")) Reply(401, envelope("authentication", "unauthenticated", "token expired")) else Reply(201, SESSION)
        }
        // Failing at once, and failing when asked again after the router refused the first token.
        for (failsOn in listOf(1, 2)) {
            val asked = AtomicInteger()
            val backend = Backend(router.url, apiKey = "key")
            backend.setUser(User("john")) {
                if (asked.incrementAndGet() == failsOn) throw IllegalStateException("the app's token backend broke")
                "token-${asked.get()}"
            }
            val chat = AgentSession(backend, session, emptyList())

            assertFailsWith<IllegalStateException> { chat.responses.create("Where is order 1042?") }

            assertEquals(emptyList(), chat.conversation.value.turns, "failing on ask $failsOn")
            chat.close()
            backend.close()
        }
    }

    @Test
    fun `a question cancelled before it left the device is taken back`() = runBlocking {
        val session = agents.sessions.get("s1")
        val waiting = CompletableDeferred<Unit>()
        val backend = Backend(router.url, apiKey = "key")
        val asked = AtomicInteger()
        backend.setUser(User("john")) {
            // Held only the first time: closing the session afterwards may ask for a token too.
            if (asked.incrementAndGet() > 1) return@setUser "token"
            waiting.complete(Unit)
            awaitCancellation()
        }
        val chat = AgentSession(backend, session, emptyList())
        val asking = launch { chat.responses.create("Where is order 1042?") }
        waiting.await()
        assertEquals(1, chat.conversation.value.turns.size)

        asking.cancelAndJoin()

        assertEquals(emptyList(), chat.conversation.value.turns)
        chat.close()
        backend.close()
    }

    @Test
    fun `every question carries a fresh request id, one showing the agent something too`() = runBlocking {
        val chat = agents.chat()

        chat.responses.create("first")
        chat.responses.create("first")
        chat.responses.create("what is this", listOf(ImageSource("data:image/png;base64,AAAA")))

        val bodies = router.requests.filter { it.path.endsWith("/responses") }
            .map { Json.parseToJsonElement(it.body).jsonObject }
        val ids = bodies.map { it["request_id"]!!.jsonPrimitive.content }
        assertTrue(ids.all { Regex("[A-Za-z0-9_-]{1,128}").matches(it) })
        assertEquals(3, ids.toSet().size)
        chat.close()
    }

    @Test
    fun `one answer can be capped and told how long to think, still as a text question`() = runBlocking {
        val chat = agents.chat()

        chat.responses.create("think hard", maxOutputTokens = 512, reasoningEffort = "high")

        val body = Json.parseToJsonElement(router.requests.last { it.path.endsWith("/responses") }.body).jsonObject
        assertEquals(setOf("text", "request_id", "max_output_tokens", "reasoning_effort"), body.keys)
        assertEquals(JsonPrimitive(512), body["max_output_tokens"])
        assertEquals(JsonPrimitive("high"), body["reasoning_effort"])
        chat.close()
    }

    @Test
    fun `a tool's own timeout is declared in milliseconds, and one without leaves it to the session`() = runBlocking {
        val refund = AgentTool("issue_refund", "Refund an order.", timeout = 5.minutes) { "Refunded." }
        val ping = AgentTool("ping", "Check the line.", timeout = 400.microseconds) { "pong" }
        val lookup = AgentTool.typed<WeatherLookup>("weather_lookup", "Look up the weather.", timeout = 90.seconds) { "Sunny." }
        val plain = AgentTool("lookup_order", "Look up an order.") { "Order A-1042." }
        val chat = agents.chat(SessionOptions(tools = listOf(refund, ping, lookup, plain)))

        val declared = Json.parseToJsonElement(router.requests.single().body).jsonObject["tools"]!!.jsonArray
            .associate { it.jsonObject["name"]!!.jsonPrimitive.content to it.jsonObject["timeout_ms"] }
        assertEquals(
            mapOf(
                "issue_refund" to JsonPrimitive(300_000),
                // Under a millisecond is still a time of its own, not the router's default of 0.
                "ping" to JsonPrimitive(1),
                "weather_lookup" to JsonPrimitive(90_000),
                "lookup_order" to null,
            ),
            declared,
        )
        chat.close()
    }

    @Test
    fun `a tool call is answered with nobody collecting events, repeating its turn and request`() = runBlocking {
        val asked = CopyOnWriteArrayList<String>()
        val lookup = AgentTool(
            "lookup_order",
            "Look up an order.",
            AgentTool.strings(mapOf("order_id" to "the order")),
            executor = AgentTool.Executor.Client,
            displayTitle = "Looking up your order",
        ) {
            asked += it["order_id"]!!.jsonPrimitive.content
            "Order A-1042: two wool throws."
        }
        val chat = agents.chat(SessionOptions(tools = listOf(lookup)))

        val declared = Json.parseToJsonElement(router.requests.single().body).jsonObject["tools"].toString()
        assertEquals(
            """[{"description":"Look up an order.","name":"lookup_order","display_title":"Looking up your order",""" +
                """"executor":"client","parameters":{"type":"object","properties":{"order_id":{"type":"string","description":"the order"}},"required":[]}}]""",
            declared,
        )

        router.script.send(
            Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{\"order_id\":\"A-1042\"}","request_id":"r1","turn_id":"t1"}"""),
        )

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), answer["type"])
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(JsonPrimitive("Order A-1042: two wool throws."), answer["output"])
        assertEquals(JsonPrimitive("r1"), answer["request_id"])
        assertEquals(JsonPrimitive("t1"), answer["turn_id"])
        assertEquals(listOf("A-1042"), asked)
        chat.close()
    }

    @Test
    fun `opening a session watches it and answers its tools`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "Order A-1042: two wool throws." }

        val chat = agents.agent("docs").sessions.create(SessionOptions(tools = listOf(lookup)))

        assertTrue(chat.isConnected.value)
        assertEquals("/v1/agents/sessions/s1/events", router.handshakes.single().path)
        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"r1","turn_id":"t1"}"""))
        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(JsonPrimitive("Order A-1042: two wool throws."), answer["output"])
        chat.close()
    }

    @Test
    fun `an agent's chat with tools still answers them`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "Order A-1042: two wool throws." }

        val chat = agents.agent("docs").chat(lookup)

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"r1","turn_id":"t1"}"""))
        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("Order A-1042: two wool throws."), answer["output"])
        chat.close()
    }

    @Test
    fun `a session opened unwatched has no socket, and its turns go through responses`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "" }

        val chat = agents.agent("docs").sessions.create(SessionOptions(tools = listOf(lookup), watch = false))

        val created = router.requests.single { it.path == "/v1/agents/sessions" }
        assertFalse("tools" in Json.parseToJsonElement(created.body).jsonObject.keys)
        assertTrue(router.handshakes.isEmpty())
        assertFalse(chat.isConnected.value)
        val refused = assertFailsWith<AgentsException.Configuration> { chat.interrupt() }
        assertTrue("watch = false" in refused.message.orEmpty(), refused.message)
        assertTrue("responses.create" in refused.message.orEmpty(), refused.message)
        assertFailsWith<AgentsException.Configuration> { chat.addTools(listOf(lookup)) }

        val asked = chat.responses.create("What are your hours?")
        assertEquals("r1", asked.id)
        assertEquals("POST /v1/agents/sessions/s1/responses", router.requests.last().let { "${it.method} ${it.path}" })

        chat.close()
        assertEquals("POST /v1/agents/sessions/s1/stop", router.requests.last().let { "${it.method} ${it.path}" })
        assertTrue(router.handshakes.isEmpty())
    }

    @Test
    fun `a tool that throws tells the model it did not work, since it is mid-sentence waiting`() = runBlocking {
        val broken = AgentTool("lookup_order", "Look up an order.") { error("the orders database is down") }
        val chat = agents.chat(SessionOptions(tools = listOf(broken)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"","turn_id":""}"""))

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("the orders database is down"), answer["error"])
        assertEquals(JsonPrimitive(""), answer["output"])
        chat.close()
    }

    @Test
    fun `a tool that times out tells the model so, and one the router cancels is not answered`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val slow = AgentTool("slow", "Takes too long.") { withTimeout(10) { delay(5_000); "late" } }
        val waiting = AgentTool("waiting", "Waits.") {
            started.complete(Unit)
            delay(5_000)
            "late"
        }
        val chat = agents.chat(SessionOptions(tools = listOf(slow, waiting)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"slow","arguments":"{}","request_id":"","turn_id":""}"""))
        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertTrue(answer["error"]?.jsonPrimitive?.content.orEmpty().contains("Timed out"), "$answer")

        router.script.send(Script.Send("""{"type":"tool_call","id":"c2","name":"waiting","arguments":"{}","request_id":"","turn_id":""}"""))
        withTimeout(5.seconds) { started.await() }
        router.script.send(Script.Send("""{"type":"tool_cancel","id":"c2"}"""))
        delay(300)
        assertNull(router.sent.tryReceive().getOrNull(), "a call the router cancelled was answered")
        chat.close()
    }

    @Test
    fun `a tool left unwritten, or recursing without end, tells the model so without crashing the app`() = runBlocking {
        val crashed = CopyOnWriteArrayList<Throwable>()
        val before = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { _, e -> crashed += e }
        try {
            fun deeper(n: Int): Int = deeper(n + 1) + 1
            val todo = AgentTool("todo", "Not written yet.") { TODO("not written") }
            val recursing = AgentTool("recursing", "Never stops.") { deeper(0).toString() }
            val chat = agents.chat(SessionOptions(tools = listOf(todo, recursing)))

            router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"todo","arguments":"{}","request_id":"","turn_id":""}"""))
            router.script.send(Script.Send("""{"type":"tool_call","id":"c2","name":"recursing","arguments":"{}","request_id":"","turn_id":""}"""))

            val answers = List(2) { Json.parseToJsonElement(router.nextSent()).jsonObject }
                .associateBy { it["tool_call_id"]?.jsonPrimitive?.content }
            assertEquals(JsonPrimitive("An operation is not implemented: not written"), answers["c1"]?.get("error"))
            assertTrue(answers["c2"]?.get("error")?.jsonPrimitive?.content.orEmpty().isNotEmpty(), "$answers")
            assertEquals(emptyList(), crashed.toList())
            chat.close()
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(before)
        }
    }

    @Test
    fun `only a failure of the JVM itself is left to end the app`() {
        assertTrue(OutOfMemoryError().isFatal)
        assertTrue(InternalError().isFatal)
        assertFalse(StackOverflowError().isFatal, "the stack is unwound by the time it is caught")
        assertFalse(NotImplementedError().isFatal)
        assertFalse(AssertionError().isFatal)
    }

    @Test
    fun `a tool's long failure is cut to 1 KiB before the model is told it`() = runBlocking {
        val broken = AgentTool("lookup_order", "Look up an order.") { error("x".repeat(5000)) }
        val chat = agents.chat(SessionOptions(tools = listOf(broken)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"","turn_id":""}"""))

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("x".repeat(1024) + "…"), answer["error"])
        chat.close()
    }

    @Test
    fun `the app's onToolError says what the model is told of a failure`() = runBlocking {
        class ToolError(message: String) : Exception(message)
        val seen = CopyOnWriteArrayList<String>()
        agents.onToolError = { call, error ->
            seen += "${call.id} ${call.name}"
            if (error is ToolError) error.message.orEmpty() else "${call.name} failed"
        }
        val leaky = AgentTool("lookup_order", "Look up an order.") { error("postgres://admin:hunter2@db.internal/orders refused") }
        val polite = AgentTool("cancel_order", "Cancel an order.") { throw ToolError("That order has already shipped.") }
        val chat = agents.chat(SessionOptions(tools = listOf(leaky, polite)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"","turn_id":""}"""))
        assertEquals(JsonPrimitive("lookup_order failed"), Json.parseToJsonElement(router.nextSent()).jsonObject["error"])
        router.script.send(Script.Send("""{"type":"tool_call","id":"c2","name":"cancel_order","arguments":"","request_id":"","turn_id":""}"""))
        assertEquals(JsonPrimitive("That order has already shipped."), Json.parseToJsonElement(router.nextSent()).jsonObject["error"])
        assertEquals(listOf("c1 lookup_order", "c2 cancel_order"), seen)
        chat.close()
    }

    @Test
    fun `an onToolError that throws tells the model only that the tool failed`() = runBlocking {
        agents.onToolError = { _, error -> throw IllegalStateException("hook broke on ${error.message}") }
        val broken = AgentTool("lookup_order", "Look up an order.") { error("the orders database at db.internal is down") }
        val chat = agents.chat(SessionOptions(tools = listOf(broken)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"","request_id":"","turn_id":""}"""))

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("lookup_order failed"), answer["error"])
        chat.close()
    }

    @Test
    fun `a typed tool called without a required argument tells the model which one`() = runBlocking {
        val ran = AtomicBoolean(false)
        val weather = AgentTool.typed<WeatherLookup>("weather_lookup", "Look up the weather.") {
            ran.set(true)
            "sunny in ${it.location}"
        }
        val chat = agents.chat(SessionOptions(tools = listOf(weather)))

        router.script.send(
            Script.Send("""{"type":"tool_call","id":"c1","name":"weather_lookup","arguments":"{\"city\":\"Boulder\"}","request_id":"","turn_id":""}"""),
        )

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertTrue("'location'" in answer["error"]!!.jsonPrimitive.content, answer.toString())
        assertEquals(JsonPrimitive(""), answer["output"])
        assertFalse(ran.get())
        chat.close()
    }

    @Test
    fun `a tool's pictures go back beside its words`() = runBlocking {
        val photograph = AgentTool.withPictures("photograph_room", "Photograph the room.") {
            ToolOutput("the kitchen", listOf(ImageSource("data:image/png;base64,iVBORw0KGgo=")))
        }
        val chat = agents.chat(SessionOptions(tools = listOf(photograph)))

        router.script.send(
            Script.Send("""{"type":"tool_call","id":"c1","name":"photograph_room","arguments":"{}","request_id":"r1","turn_id":"t1"}"""),
        )

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(
            Json.parseToJsonElement(
                """[{"type":"text","text":"the kitchen"},{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]""",
            ),
            answer["output"],
        )
        assertEquals(JsonPrimitive(""), answer["error"])
        chat.close()
    }

    @Test
    fun `a tool this device never declared is left for whoever owns it`() = runBlocking {
        val chat = agents.chat()

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"somebody_elses","arguments":"{}"}"""))
        chat.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        chat.close()
    }

    @Test
    fun `a call meant for another watcher is not run, and one already approved is not asked again`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "found" }
        val refund = AgentTool("issue_refund", "Refund an order.", approval = AgentTool.Approval("Refund it?")) { "refunded" }
        val chat = agents.chat(SessionOptions(tools = listOf(lookup, refund)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"elsewhere","name":"lookup_order","arguments":"{}","run":false}"""))
        router.script.send(Script.Send("""{"type":"tool_call","id":"approved","name":"issue_refund","arguments":"{}","approved":true}"""))
        router.script.send(Script.Send("""{"type":"tool_call","id":"here","name":"lookup_order","arguments":"{}"}"""))

        val answered = setOf(router.nextSent(), router.nextSent())
            .map { Json.parseToJsonElement(it).jsonObject["tool_call_id"]?.jsonPrimitive?.content }
            .toSet()
        assertEquals(setOf("approved", "here"), answered)
        assertTrue(chat.approvals.value.isEmpty())
        chat.close()
    }

    @Test
    fun `each turn shows its calls' last state, and a handler hears its kind until cancelled`() = runBlocking {
        val chat = agents.chat()
        val progress = CopyOnWriteArrayList<String>()
        val finished = CopyOnWriteArrayList<String>()
        lateinit var first: kotlinx.coroutines.Job
        first = chat.on(AgentEvent.Kind.ToolCallProgress) {
            progress += it.string("progress")
            first.cancel()
        }
        chat.on(AgentEvent.Kind.ToolCallFinished) { finished += it.string("tool_call_id") }
        val later = CopyOnWriteArrayList<String>()
        chat.on(AgentEvent.Kind("added_later")) { later += it.turnId }
        val call = """"tool_call_id":"c1","tool":"search_flights","turn_id":"t1","display_title":"Searching flights","started_at":"2026-11-18T12:00:00Z""""

        router.script.send(Script.Send("""{"type":"tool_call.started",$call,"status":"waiting","duration_ms":0}"""))
        router.script.send(Script.Send("""{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":100,"progress":"Searching for flights","approved_at":"2026-11-18T12:00:00.1Z"}"""))
        router.script.send(Script.Send("""{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":200,"progress":"Comparing prices","custom":{"cheapest":129},"approved_at":"2026-11-18T12:00:00.1Z"}"""))
        router.script.send(Script.Send("""{"type":"tool_call.finished",$call,"status":"success","duration_ms":300,"custom":{"cheapest":129},"approved_at":"2026-11-18T12:00:00.1Z"}"""))
        until { chat.calls("t1").firstOrNull()?.status?.isFinished == true }

        val last = chat.calls("t1").single()
        assertEquals(AgentEvent.ToolCallState.Status.Success, last.status)
        assertEquals(300, last.durationMs)
        assertEquals("Searching flights", last.displayTitle)
        assertEquals("t1", last.turnId)
        assertEquals("", last.progress, "the finished frame carries the whole state")
        assertEquals(Instant.parse("2026-11-18T12:00:00.1Z"), last.approvedAt)
        assertEquals(buildJsonObject { put("cheapest", 129) }, last.custom)

        // An event the router added after this SDK shipped, which a handler can still ask for.
        router.script.send(Script.Send("""{"type":"added_later","turn_id":"t2"}"""))
        router.script.send(Script.Send("""{"type":"tool_call.started","tool_call_id":"c2","tool":"list_issues","turn_id":"t2","status":"in_progress","started_at":"2026-11-18T12:00:01Z","duration_ms":0}"""))
        router.script.send(Script.Send("""{"type":"tool_call.progress","tool_call_id":"c3","tool":"read_issues","turn_id":"t2","display_title":"Reading issues","status":"in_progress","progress":"Reading 12 issues","started_at":"2026-11-18T12:00:02Z","duration_ms":0}"""))
        until { chat.calls("t2").size == 2 }
        assertEquals(listOf("Searching flights"), chat.calls("t1").map { it.title })
        assertEquals(listOf("list_issues", "Reading 12 issues"), chat.calls("t2").map { it.title })
        assertEquals(emptyList<AgentEvent.ToolCallState>(), chat.calls("t3"))
        assertEquals(JsonObject(emptyMap()), chat.calls("t2").last().custom)
        until { finished.isNotEmpty() }
        assertEquals(listOf("Searching for flights"), progress.toList())
        assertEquals(listOf("c1"), finished.toList())
        until { later.isNotEmpty() }
        assertEquals(listOf("t2"), later.toList(), "a kind this SDK has no constant for is heard too")
        chat.close()
    }

    @Test
    fun `a handler that throws neither crashes the app nor stops hearing its kind`() = runBlocking {
        val crashed = CopyOnWriteArrayList<Throwable>()
        val before = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { _, e -> crashed += e }
        try {
            val chat = agents.chat()
            val heard = CopyOnWriteArrayList<String>()
            chat.on(AgentEvent.Kind.Heard) {
                heard += it.text
                if (it.text == "first") error("the app's handler failed")
            }

            router.script.send(Script.Send("""{"type":"heard","text":"first"}"""))
            router.script.send(Script.Send("""{"type":"heard","text":"second"}"""))

            until { heard.size == 2 }
            assertEquals(listOf("first", "second"), heard.toList())
            assertEquals(emptyList(), crashed.toList())
            assertTrue(chat.isConnected.value)
            chat.close()
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(before)
        }
    }

    @Test
    fun `a handler that times out or is left unwritten goes on hearing its kind without crashing the app`() = runBlocking {
        val crashed = CopyOnWriteArrayList<Throwable>()
        val before = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { _, e -> crashed += e }
        try {
            val chat = agents.chat()
            val heard = CopyOnWriteArrayList<String>()
            chat.on(AgentEvent.Kind.Heard) {
                heard += it.text
                when (it.text) {
                    "first" -> withTimeout(10) { delay(1_000) }
                    "second" -> TODO("the app never wrote this")
                }
            }

            for (text in listOf("first", "second", "third")) {
                router.script.send(Script.Send("""{"type":"heard","text":"$text"}"""))
            }

            until { heard.size == 3 }
            assertEquals(listOf("first", "second", "third"), heard.toList())
            assertEquals(emptyList(), crashed.toList())
            chat.close()
        } finally {
            Thread.setDefaultUncaughtExceptionHandler(before)
        }
    }

    @Test
    fun `a request for frames with no camera on is left for the video worker that owns it`() = runBlocking {
        val voice = agents.chat()

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"get_video_frames","arguments":"{}"}"""))
        voice.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        voice.close()
    }

    @Test
    fun `a camera on a call answers the request to look with what it showed lately`() = runBlocking {
        val voice = agents.chat()
        val shown = Clock.System.now()
        voice.cameraFrames = CameraFrames().apply { record(byteArrayOf(0xff.toByte(), 0xd8.toByte(), 0xff.toByte()), shown) }

        router.script.send(
            Script.Send("""{"type":"tool_call","id":"c1","name":"get_video_frames","arguments":"{\"limit\":2}","request_id":"r1","turn_id":"t1"}"""),
        )

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(JsonPrimitive("r1"), answer["request_id"])
        assertEquals(JsonPrimitive(""), answer["error"])
        val parts = answer["output"]!!.jsonArray
        assertEquals(2, parts.size, "what the frame is, then the frame")
        assertEquals(
            Json.parseToJsonElement(
                """{"clock":"device_unix_ms","frames":[{"captured_at_ms":${shown.toEpochMilliseconds()},"frame_id":"camera-1"}],"source":"camera"}""",
            ),
            Json.parseToJsonElement(parts[0].jsonObject["text"]!!.jsonPrimitive.content),
        )
        assertEquals(
            JsonPrimitive("data:image/jpeg;base64,/9j/"),
            parts[1].jsonObject["image_url"]!!.jsonObject["url"],
        )
        voice.close()
    }

    @Test
    fun `a camera that showed nothing lately says so as the answer, not as a failure`() = runBlocking {
        val voice = agents.chat()
        voice.cameraFrames = CameraFrames().apply { record(byteArrayOf(1), Clock.System.now() - 60.seconds) }

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"get_video_frames","arguments":"{}"}"""))

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertTrue(answer["output"]!!.jsonPrimitive.content.contains("point it at what they mean again"))
        assertEquals(JsonPrimitive(""), answer["error"])
        voice.close()
    }

    @Test
    fun `a cancelled tool call stops the tool rather than answering it`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val stopped = CompletableDeferred<Unit>()
        val slow = AgentTool("slow", "Takes forever.") {
            started.complete(Unit)
            try {
                awaitCancellation()
            } finally {
                stopped.complete(Unit)
            }
        }
        val chat = agents.chat(SessionOptions(tools = listOf(slow)))

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}"""))
        started.await()
        router.script.send(Script.Send("""{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}"""))
        stopped.await()
        chat.interrupt()

        assertEquals("""{"type":"interrupt"}""", router.nextSent())
        chat.close()
    }

    @Test
    fun `interrupts go out in the order asked, naming a request only when given one`() = runBlocking {
        val chat = agents.chat()

        chat.interrupt()
        chat.interrupt("cmd-1")

        assertEquals("""{"type":"interrupt"}""", router.nextSent())
        assertEquals("""{"type":"interrupt","request_id":"cmd-1"}""", router.nextSent())
        chat.close()
        assertEquals("""{"type":"close"}""", router.nextSent())
    }

    private val refundCall =
        """{"type":"tool_call","id":"c1","name":"issue_refund","arguments":"{\"order_id\":\"A-1042\",\"reason\":\"it arrived unopened\"}","request_id":"m1","turn_id":"t1"}"""

    private fun refund(ran: MutableList<String>) = AgentTool(
        "issue_refund",
        "Refund an order.",
        approval = AgentTool.Approval("Refund order A-1042?", reasonArgument = "reason", allowTitle = "Refund"),
    ) {
        ran += it["order_id"]!!.jsonPrimitive.content
        "Refunded ${it["order_id"]!!.jsonPrimitive.content}"
    }

    @Test
    fun `a tool that asks first declares its question and waits for the person before it runs`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        val declared = Json.parseToJsonElement(router.requests.single().body).jsonObject["tools"].toString()
        assertTrue(""""approval":{"title":"Refund order A-1042?","allow_title":"Refund","reason_argument":"reason"}""" in declared, declared)

        router.script.send(Script.Send(refundCall))
        val waiting = chat.approvals.first { it.isNotEmpty() }.single()
        assertEquals("Refund order A-1042?", waiting.approval.title)
        assertEquals("it arrived unopened", waiting.reason)
        assertEquals(emptyList(), ran)

        chat.decide("c1", allowed = true)

        assertEquals(emptyList(), chat.approvals.value)
        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        val result = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), result["type"])
        assertEquals(JsonPrimitive("Refunded A-1042"), result["output"])
        assertEquals(JsonPrimitive("m1"), result["request_id"])
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    @Test
    fun `a declined call never runs, the model is told so, and answering again does nothing`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        chat.decide("c1", allowed = false, summary = "Kept the order")
        chat.decide("c1", allowed = true)

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":false,"summary":"Kept the order","request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        val result = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), result["type"])
        assertEquals(JsonPrimitive(""), result["output"])
        assertEquals(JsonPrimitive("The person declined this call."), result["error"])
        chat.interrupt("still-there")
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `an answer that cannot be sent while the socket is opened again puts its call back`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))
        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        val reopening = CompletableDeferred<Unit>()
        router.holdHandshake = reopening
        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 && !chat.isConnected.value }

        assertFailsWith<AgentsException> { chat.decide("c1", allowed = true) }

        assertEquals(listOf("c1"), chat.approvals.value.map { it.id })
        reopening.complete(Unit)
        chat.close()
    }

    /**
     * The session is closed as the answer goes out, once the call has left [AgentSession.approvals]
     * and before the answer fails on the dropped socket: closing emptied the calls waiting, and
     * nothing could answer one put back.
     */
    @Test
    fun `an answer that cannot be sent once the session is closed does not put its call back`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))
        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        val reopening = CompletableDeferred<Unit>()
        router.holdHandshake = reopening
        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 && !chat.isConnected.value }
        // Unconfined, so it runs the moment the call leaves the calls waiting, and blocking, so the
        // session is closed all the way before the answer is sent.
        val closing = launch(Dispatchers.Unconfined) {
            chat.approvals.first { it.isEmpty() }
            runBlocking { chat.close() }
        }

        assertFailsWith<AgentsException> { chat.decide("c1", allowed = true) }

        closing.join()
        reopening.complete(Unit)
        assertEquals(emptyList(), chat.approvals.value)
    }

    /** `c1` as an approval card restored from the channel shows it, which this session's socket was never asked. */
    private val shownRefund = ShownToolCall(
        "c1",
        "issue_refund",
        """{"order_id":"A-1042","reason":"it arrived unopened"}""",
        writtenBy = "a1",
        requestId = "m1",
        turnId = "t1",
    )

    @Test
    fun `a call shown from the conversation, allowed, is answered on its turn and runs here`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund, allowed = true)

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":"Refunded A-1042","error":"","request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    @Test
    fun `a call shown from the conversation, declined, never runs and the model is told so`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund, allowed = false, summary = "Kept the order")

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":false,"summary":"Kept the order","request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":"","error":"The person declined this call.","request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `a call shown on a message somebody else wrote is refused and nothing is sent`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        val refused = assertFailsWith<AgentsException.Configuration> { chat.decide(shownRefund.copy(writtenBy = "mallory"), allowed = true) }
        chat.interrupt("still-there")

        assertTrue(refused.message.orEmpty().contains("only the agent asks for a tool"), refused.message)
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `a call shown waiting for somebody else is refused and nothing is sent`() = runBlocking {
        agents.setUser(User("ana"), "token-for-ana")
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        val refused = assertFailsWith<AgentsException.Configuration> { chat.decide(shownRefund.copy(targetUserId = "bob"), allowed = true) }
        chat.interrupt("still-there")

        assertTrue(refused.message.orEmpty().contains("waits for bob"), refused.message)
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `a call read from the agent's reply in the channel is answered and runs here`() = runBlocking {
        agents.setUser(User("ana"), "token-for-ana")
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))
        val reply = Message(
            id = "m1",
            user = ChatUser(id = "a1"),
            attachments = listOf(
                Attachment(
                    type = "ai_tool_call",
                    name = "issue_refund",
                    extraData = mapOf(
                        "id" to "c1",
                        "status" to "awaiting_approval",
                        "target_user_id" to "ana",
                        "arguments" to mapOf("order_id" to "A-1042", "reason" to "it arrived unopened"),
                    ),
                ),
            ),
            extraData = mapOf("support_runtime" to mapOf("command_id" to "m1", "turn_id" to "t1")),
        )

        chat.decide(assertNotNull(chat.shownToolCall(listOf(reply), "c1")), allowed = true)

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(JsonPrimitive("Refunded A-1042"), Json.parseToJsonElement(router.nextSent()).jsonObject["output"])
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    @Test
    fun `a call shown waiting for this person is answered`() = runBlocking {
        agents.setUser(User("ana"), "token-for-ana")
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))

        chat.decide(shownRefund.copy(targetUserId = "ana"), allowed = false)

        assertEquals(JsonPrimitive("tool_approval"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        chat.close()
    }

    @Test
    fun `a call shown from the conversation of a tool this session lacks, allowed, is left to whoever has it`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))

        chat.decide(shownRefund.copy(name = "get_location"), allowed = true)
        chat.interrupt("still-there")

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        chat.close()
    }

    @Test
    fun `a call shown without its arguments, allowed, runs once the router sends it`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund.copy(arguments = null), allowed = true)
        assertEquals(JsonPrimitive("tool_approval"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        router.script.send(Script.Send(refundCall))

        assertEquals(
            """{"type":"tool_result","tool_call_id":"c1","output":"Refunded A-1042","error":"","request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(listOf("A-1042"), ran)
        assertEquals(emptyList(), chat.approvals.value)
        chat.close()
    }

    @Test
    fun `a call shown from the conversation, allowed, is neither asked about nor run again when the router sends it`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund, allowed = true)
        assertEquals(JsonPrimitive("tool_approval"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        assertEquals(JsonPrimitive("Refunded A-1042"), Json.parseToJsonElement(router.nextSent()).jsonObject["output"])

        router.script.send(Script.Send(refundCall))
        router.script.send(Script.Send(refundCall.dropLast(1) + ""","approved":true}"""))
        readPast(chat)
        chat.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(listOf("A-1042"), ran)
        assertEquals(emptyList(), chat.approvals.value)
        chat.close()
    }

    @Test
    fun `a call shown from the conversation, declined, is not asked about again when the router sends it`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund, allowed = false)
        assertEquals(JsonPrimitive("tool_approval"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        assertEquals(JsonPrimitive("tool_result"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])

        router.script.send(Script.Send(refundCall))
        readPast(chat)
        chat.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(emptyList(), chat.approvals.value)
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `a call shown from the conversation that already ran here is not run again`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        // Allowed out loud, so the router sent it as already approved and it ran at once.
        router.script.send(Script.Send(refundCall.dropLast(1) + ""","approved":true}"""))
        assertEquals(JsonPrimitive("Refunded A-1042"), Json.parseToJsonElement(router.nextSent()).jsonObject["output"])
        chat.decide(shownRefund, allowed = true)
        chat.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    /** Waits until the session has read every frame the router sent before, and answered what it could. */
    private suspend fun readPast(chat: AgentSession) = coroutineScope {
        val seen = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "read_past" } }
        router.script.send(Script.Send("""{"type":"read_past"}"""))
        seen.await()
    }

    @Test
    fun `a call shown from the conversation answered twice, such as a double tap, is answered and run once`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        chat.decide(shownRefund, allowed = true)
        chat.decide(shownRefund, allowed = true)
        chat.decide(shownRefund, allowed = false)

        assertEquals(JsonPrimitive("tool_approval"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        assertEquals(JsonPrimitive("tool_result"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        chat.interrupt("still-there")
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    @Test
    fun `a call shown from the conversation that the session holds is answered as the one it holds, once`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        chat.decide(shownRefund.copy(arguments = null, requestId = "", turnId = ""), allowed = true)

        assertEquals(emptyList(), chat.approvals.value)
        // The request and turn, and the arguments it runs with, are the socket's own.
        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(JsonPrimitive("Refunded A-1042"), Json.parseToJsonElement(router.nextSent()).jsonObject["output"])
        chat.decide(shownRefund, allowed = true)
        chat.interrupt("still-there")
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    @Test
    fun `a call the router cancelled while its card showed is not answered from the card`() = runBlocking {
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(tools = listOf(refund(ran))))

        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        router.script.send(Script.Send("""{"type":"tool_cancel","id":"c1","request_id":"m1","turn_id":"t1"}"""))
        chat.approvals.first { it.isEmpty() }
        chat.decide(shownRefund, allowed = true)
        chat.interrupt("still-there")

        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        assertEquals(emptyList(), ran)
        chat.close()
    }

    @Test
    fun `a call the session holds, answered at once by id and as shown, is approved once`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))

        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        coroutineScope {
            repeat(8) { i ->
                launch(Dispatchers.Default) {
                    if (i % 2 == 0) chat.decide("c1", allowed = true) else chat.decide(shownRefund, allowed = true)
                }
            }
        }
        chat.interrupt("still-there")

        var approvals = 0
        while (true) {
            val sent = router.nextSent()
            if (sent == """{"type":"interrupt","request_id":"still-there"}""") break
            if (Json.parseToJsonElement(sent).jsonObject["type"] == JsonPrimitive("tool_approval")) approvals++
        }
        assertEquals(1, approvals)
        chat.close()
    }

    @Test
    fun `an incognito session's reply shows from its socket, and its call asks the signed-in person on its step`() = runBlocking {
        agents.setUser(User("jlahey"), "token")
        val ran = CopyOnWriteArrayList<String>()
        val chat = agents.chat(SessionOptions(incognito = true, tools = listOf(refund(ran))))
        val created = router.requests.single { it.method == "POST" && it.path == "/v1/agents/sessions" }
        assertEquals(JsonPrimitive(true), Json.parseToJsonElement(created.body).jsonObject["incognito"])
        chat.responses.create("Refund A-1042, it arrived unopened")

        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1"}"""))
        router.script.send(Script.Send("""{"type":"reasoning_delta","turn_id":"t1","text":"They want a refund."}"""))
        router.script.send(
            Script.Send("""{"type":"tool_started","tool_call_id":"c1","tool":"issue_refund","turn_id":"t1","started_at":"2026-11-19T10:00:03Z"}"""),
        )
        router.script.send(
            Script.Send(
                """{"type":"tool_call.started","tool_call_id":"c1","tool":"issue_refund","turn_id":"t1","status":"waiting","started_at":"2026-11-19T10:00:03Z","duration_ms":0}""",
            ),
        )
        router.script.send(Script.Send(refundCall))
        val asking = withTimeout(5.seconds) {
            chat.turnMessages.first { it.lastOrNull()?.steps?.lastOrNull()?.fields?.get("status") == "awaiting_approval" }
        }

        assertEquals(listOf(false, true), asking.map { it.isAgentReply })
        assertEquals("Refund A-1042, it arrived unopened", asking.first().text)
        val reply = asking.last()
        assertTrue(reply.isGenerating)
        assertEquals(listOf("ai_reasoning", "ai_tool_call"), reply.steps.map { it.type })
        assertEquals(mapOf("r1" to "They want a refund."), reply.reasoning)
        val step = reply.steps.last().fields
        // The person signed in here, whom Stream's approver matches, not the agent on the session.
        assertEquals("jlahey", step["target_user_id"])
        assertEquals(
            mapOf("title" to "Refund order A-1042?", "reason" to "it arrived unopened", "allow_title" to "Refund"),
            step["approval"],
        )

        chat.decide("c1", allowed = true)

        assertEquals(
            """{"type":"tool_approval","tool_call_id":"c1","allowed":true,"request_id":"m1","turn_id":"t1"}""",
            router.nextSent(),
        )
        assertEquals(JsonPrimitive("tool_result"), Json.parseToJsonElement(router.nextSent()).jsonObject["type"])
        val answered = chat.turnMessages.first()
        assertEquals("running", answered.last().steps.last().fields["status"], "no longer waiting once answered")
        assertEquals(listOf("A-1042"), ran)
        chat.close()
    }

    /** A tool that asks first, so whether a call of it is answered here shows in [AgentSession.approvals] at once. */
    private fun reserve(title: String) = AgentTool("reserve_table", "Reserve a table.", approval = AgentTool.Approval(title)) { "Reserved." }

    /**
     * The question a call of `reserve_table` waits on here, or null when no tool here answers it.
     * Read once the session has seen the call, which it holds for the person before passing it on.
     * A call answered here is not asked about again, so a later probe after one was answered names
     * another [id].
     */
    private suspend fun heldFor(chat: AgentSession, id: String = "c1"): String? = coroutineScope {
        val seen = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "tool_call" } }
        router.script.send(
            Script.Send("""{"type":"tool_call","id":"$id","name":"reserve_table","arguments":"{}","request_id":"r1","turn_id":"t1"}"""),
        )
        seen.await()
        chat.approvals.value.singleOrNull()?.approval?.title
    }

    private fun AgentSession.toolRequests() =
        router.requests.filter { it.path.startsWith("/v1/agents/sessions/$id/tools") }.map { "${it.method} ${it.path}" }

    /**
     * Answers the session's tool requests as the router does for `reserve_table`, which it offers
     * to begin with when [offered]. The first request [losing] names is acted on and answered with
     * [lost], by default hung up on before its answer, and a copy of it sent after is answered as
     * one would be: 409 or 404.
     */
    private fun offering(offered: Boolean, losing: String, lost: Reply = Reply(hangUp = true)): (Arrived) -> Reply {
        val offers = AtomicBoolean(offered)
        val answered = AtomicBoolean(false)
        return {
            val adding = it.method == "POST"
            when {
                !offers.compareAndSet(!adding, adding) ->
                    if (adding) {
                        Reply(409, envelope("conflict", "conflict", "the session has a tool named reserve_table"))
                    } else {
                        Reply(404, envelope("not_found", "not_found", "no tool by that name"))
                    }
                it.method == losing && !answered.getAndSet(true) -> lost
                else -> Reply(204)
            }
        }
    }

    @Test
    fun `a tool the router refused is not answered here`() = runBlocking {
        val chat = agents.chat()
        router.answer = { Reply(400, envelope("invalid_request", "invalid_request", "this model's tools are fixed")) }

        val refused = assertFailsWith<AgentsException.Http> { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }

        assertEquals(400, refused.status)
        assertNull(heldFor(chat))
        chat.close()
    }

    @Test
    fun `an add whose answer is lost is not sent again, and its tool is still answered since the router may offer it`() = runBlocking {
        val chat = agents.chat()
        router.answer = offering(offered = false, losing = "POST")

        assertFailsWith<AgentsException.Transport> { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }

        assertEquals(listOf("POST /v1/agents/sessions/s1/tools"), chat.toolRequests())
        assertEquals("Reserve at Chez Nous?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `a tool added under a name the session has leaves the one it has answering`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Reserve at Chez Nous?"))))
        router.answer = { Reply(409, envelope("conflict", "conflict", "the session has a tool named reserve_table")) }

        assertFailsWith<AgentsException.Http> { chat.addTools(listOf(reserve("Reserve at the Ritz?"))) }

        assertEquals("Reserve at Chez Nous?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `a name whose adding got no answer is withdrawn before another tool takes it`() = runBlocking {
        val chat = agents.chat()
        router.answer = { Reply(hangUp = true) }
        assertFailsWith<AgentsException.Transport> { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }
        router.answer = { if (it.method == "DELETE") Reply(404, envelope("not_found", "not_found", "no tool by that name")) else Reply(204) }

        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(
            listOf(
                "POST /v1/agents/sessions/s1/tools",
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "POST /v1/agents/sessions/s1/tools",
            ),
            chat.toolRequests(),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `an add cancelled while it waits for its answer leaves the name to be withdrawn before another tool takes it`() = runBlocking {
        val chat = agents.chat()
        val answering = CountDownLatch(1)
        router.answer = {
            answering.await(5, TimeUnit.SECONDS)
            Reply(204)
        }
        val adding = async { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }
        until { chat.toolRequests().isNotEmpty() }

        adding.cancelAndJoin()
        answering.countDown()
        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(
            listOf(
                "POST /v1/agents/sessions/s1/tools",
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "POST /v1/agents/sessions/s1/tools",
            ),
            chat.toolRequests(),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `a name whose adding a gateway answered with a 502 is withdrawn before another tool takes it`() = runBlocking {
        val chat = agents.chat()
        router.answer = offering(offered = false, losing = "POST", lost = Reply(502, "Bad Gateway"))

        val failed = assertFailsWith<AgentsException.Http> { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }
        assertEquals(502, failed.status)
        assertEquals("Reserve at Chez Nous?", heldFor(chat))
        chat.decide("c1", allowed = false)

        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(
            listOf(
                "POST /v1/agents/sessions/s1/tools",
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "POST /v1/agents/sessions/s1/tools",
            ),
            chat.toolRequests(),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat, id = "c2"))
        chat.close()
    }

    @Test
    fun `a name whose removal a gateway answered with a 502 is withdrawn before another tool takes it`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Reserve at Chez Nous?"))))
        router.answer = offering(offered = true, losing = "DELETE", lost = Reply(502, "Bad Gateway"))

        val failed = assertFailsWith<AgentsException.Http> { chat.removeTool("reserve_table") }
        assertEquals(502, failed.status)
        assertEquals("Reserve at Chez Nous?", heldFor(chat))
        chat.decide("c1", allowed = false)

        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(
            listOf(
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "POST /v1/agents/sessions/s1/tools",
            ),
            chat.toolRequests(),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat, id = "c2"))
        chat.close()
    }

    @Test
    fun `removing a name whose adding got no answer settles it, the router having none included`() = runBlocking {
        val chat = agents.chat()
        router.answer = { Reply(hangUp = true) }
        assertFailsWith<AgentsException.Transport> { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }
        router.answer = { Reply(404, envelope("not_found", "not_found", "no tool by that name")) }

        chat.removeTool("reserve_table")

        assertNull(heldFor(chat))
        chat.close()
    }

    @Test
    fun `a removal whose answer is lost is not sent again, and removing the name again settles it though the router has none`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Reserve at Chez Nous?"))))
        router.answer = offering(offered = true, losing = "DELETE")

        assertFailsWith<AgentsException.Transport> { chat.removeTool("reserve_table") }
        assertEquals(listOf("DELETE /v1/agents/sessions/s1/tools/reserve_table"), chat.toolRequests())
        assertEquals("Reserve at Chez Nous?", heldFor(chat))
        chat.decide("c1", allowed = false)

        chat.removeTool("reserve_table")

        assertNull(heldFor(chat))
        chat.close()
    }

    @Test
    fun `a name whose removal got no answer is withdrawn before another tool takes it`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Reserve at Chez Nous?"))))
        router.answer = offering(offered = true, losing = "DELETE")
        assertFailsWith<AgentsException.Transport> { chat.removeTool("reserve_table") }

        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(
            listOf(
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "DELETE /v1/agents/sessions/s1/tools/reserve_table",
                "POST /v1/agents/sessions/s1/tools",
            ),
            chat.toolRequests(),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `a tool the session opened with can be withdrawn and added again with another handler`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Reserve at Chez Nous?"))))
        router.answer = { Reply(204) }

        chat.removeTool("reserve_table")
        chat.addTools(listOf(reserve("Reserve at the Ritz?")))

        assertEquals(listOf("DELETE /v1/agents/sessions/s1/tools/reserve_table", "POST /v1/agents/sessions/s1/tools"), chat.toolRequests())
        assertEquals(
            Json.parseToJsonElement("""{"tools":[{"description":"Reserve a table.","name":"reserve_table","approval":{"title":"Reserve at the Ritz?"}}]}"""),
            Json.parseToJsonElement(router.requests.last().body),
        )
        assertEquals("Reserve at the Ritz?", heldFor(chat))
        chat.close()
    }

    @Test
    fun `a change of tools waits for the one before it to be answered`() = runBlocking {
        val chat = agents.chat()
        val removing = CountDownLatch(1)
        val overlapped = AtomicBoolean(false)
        router.answer = {
            // The add's answer is held until the removal arrives, or a second goes by without it.
            if (it.method == "POST") overlapped.set(removing.await(1, TimeUnit.SECONDS)) else removing.countDown()
            Reply(204)
        }
        val adding = async { chat.addTools(listOf(reserve("Reserve at Chez Nous?"))) }
        until { chat.toolRequests().isNotEmpty() }

        chat.removeTool("reserve_table")
        adding.await()

        assertFalse(overlapped.get(), "the removal was sent while the add waited for its answer")
        assertEquals(listOf("POST /v1/agents/sessions/s1/tools", "DELETE /v1/agents/sessions/s1/tools/reserve_table"), chat.toolRequests())
        assertNull(heldFor(chat))
        chat.close()
    }

    @Test
    fun `declining a sign-in tells the router the call is not allowed`() = runBlocking {
        val chat = agents.chat(SessionOptions())

        chat.declineLogin("c9")

        assertEquals("""{"type":"tool_approval","tool_call_id":"c9","allowed":false}""", router.nextSent())
        chat.close()
    }

    @Test
    fun `a cancelled call stops waiting for the person`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(refund(CopyOnWriteArrayList()))))

        router.script.send(Script.Send(refundCall))
        chat.approvals.first { it.isNotEmpty() }
        router.script.send(Script.Send("""{"type":"tool_cancel","id":"c1","request_id":"m1","turn_id":"t1"}"""))

        chat.approvals.first { it.isEmpty() }
        chat.decide("c1", allowed = true)
        chat.interrupt("still-there")
        assertEquals("""{"type":"interrupt","request_id":"still-there"}""", router.nextSent())
        chat.close()
    }

    @Test
    fun `a collector that falls behind reads what it holds in order, then is told so, and the session goes on`() = runBlocking {
        val chat = agents.chat()
        val stalled = CompletableDeferred<Unit>()
        val read = CopyOnWriteArrayList<Int>()
        val reading = async(start = CoroutineStart.UNDISPATCHED) {
            runCatching {
                chat.events().collect {
                    stalled.await()
                    read += it.string("n").toInt()
                }
            }.exceptionOrNull()
        }
        val keepingUp = CopyOnWriteArrayList<Int>()
        val alongside = launch(start = CoroutineStart.UNDISPATCHED) {
            chat.events().collect { event -> event.string("n").toIntOrNull()?.let { keepingUp += it } }
        }

        repeat(300) { router.script.send(Script.Send("""{"type":"astonished","n":"$it"}""")) }
        until { keepingUp.size == 300 }
        stalled.complete(Unit)

        val fellBehind = assertIs<AgentsException.FellBehind>(withTimeout(5.seconds) { reading.await() })
        assertEquals(256, fellBehind.events)
        // The first is taken as the collector stalls on it, and 256 more are held behind it.
        assertEquals((0..256).toList(), read)
        assertEquals((0 until 300).toList(), keepingUp, "one collector falling behind cost another")
        val next = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.string("n") == "next" } }
        router.script.send(Script.Send("""{"type":"astonished","n":"next"}"""))
        withTimeout(5.seconds) { next.await() }
        assertTrue(chat.isConnected.value)
        assertNull(chat.failure.value)
        alongside.cancel()
        chat.close()
    }

    @Test
    fun `events end with the session, once what was sent before is read`() = runBlocking {
        val ended = agents.chat()
        val read = async(start = CoroutineStart.UNDISPATCHED) { ended.events().toList().map { it.type } }
        router.script.send(Script.Send("""{"type":"astonished"}"""))
        router.script.send(Script.Close(1000, "the session ended"))
        assertEquals(listOf("astonished"), withTimeout(5.seconds) { read.await() })

        val closed = agents.chat()
        val reading = async(start = CoroutineStart.UNDISPATCHED) { closed.events().toList() }
        closed.close()
        withTimeout(5.seconds) { reading.await() }
        assertEquals(emptyList(), withTimeout(5.seconds) { closed.events().toList() }, "collected after it closed")
    }

    @Test
    fun `a frame that cannot be read is skipped and the conversation carries on`() = runBlocking {
        val chat = agents.chat()
        val seen = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "astonished" } }
        until { router.handshakes.isNotEmpty() }

        router.script.send(Script.Send("not json"))
        router.script.send(Script.Send("""{"type":"astonished","degree":11}"""))

        assertEquals(JsonPrimitive(11), seen.await()["degree"])
        assertTrue(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `a session the router ends closes the socket without a failure`() = runBlocking {
        val chat = agents.chat()

        router.script.send(Script.Send("""{"type":"left","at":"2026-09-24T04:03:20Z"}"""))
        router.script.send(Script.Close(1000, "the session ended"))

        until { !chat.isConnected.value }
        assertNull(chat.failure.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
        delay(300)
        assertEquals(1, router.handshakes.size, "a session that ended had its socket opened again")
    }

    @Test
    fun `sending after the router ended the session says the socket closed, not that the caller was cancelled`() = runBlocking {
        val chat = agents.chat()

        router.script.send(Script.Close(1000, "the session ended"))
        until { !chat.isConnected.value }

        assertFailsWith<AgentsException.SocketClosed> { chat.interrupt() }
        assertTrue(isActive, "the caller was not cancelled")
        chat.close()
    }

    @Test
    fun `a session not yet watching has not stopped, and stops once the router ends it`() = runBlocking {
        val chat = agents.sessions.resume("s1", start = false)

        val stop = async { chat.awaitStop() }
        delay(200)
        assertTrue(stop.isActive, "a session that never connected read as ended")

        chat.start()
        router.script.send(Script.Close(1000, "the session ended"))

        assertNull(withTimeout(5_000) { stop.await() })
    }

    @Test
    fun `a frame with a timestamp it cannot read loses that time, not the conversation`() = runBlocking {
        val chat = agents.chat()

        router.script.send(
            Script.Send(
                """{"type":"tool_call.started","tool_call_id":"c1","tool":"lookup","status":"in_progress","started_at":"soon","turn_id":"t1"}""",
            ),
        )
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1"}"""))

        until { chat.conversation.value.state == Conversation.State.Responding }
        assertTrue(chat.isConnected.value)
        assertNull(chat.failure.value)
        val call = chat.calls("t1").single()
        assertEquals("lookup", call.tool)
        assertNull(call.startedAt)
        chat.close()
    }

    @Test
    fun `a socket closed with no status code ends the session without a failure`() = runBlocking {
        val chat = agents.chat()

        router.script.send(Script.CloseWithoutCode)

        until { !chat.isConnected.value }
        assertNull(chat.failure.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
        delay(300)
        assertEquals(1, router.handshakes.size, "a session that ended had its socket opened again")
    }

    @Test
    fun `a call's socket the router closes on its way down says why`() = runBlocking {
        val chat = call()

        router.script.send(Script.Close(1012, "the router is restarting"))

        until { chat.failure.value != null }
        val failure = assertIs<AgentsException.SocketClosed>(chat.failure.value)
        assertEquals(1012, failure.code)
        assertEquals("the router is restarting", failure.reason)
        assertFalse(chat.isConnected.value)
    }

    @Test
    fun `a call's socket the network dropped refuses what is sent with the socket's failure, and closing it still ends it`() = runBlocking {
        val chat = call()
        val listening = chat.on(AgentEvent.Kind.Heard) {}
        // Kept from opening again, so what is sent meets the socket that dropped.
        router.refuseHandshake = Reply(503, envelope("api", "unavailable", "restarting"))

        router.script.send(Script.HangUp)

        until { !chat.isConnected.value }
        // The drop the socket went away with, not a frame taken into the dead connection's buffer.
        assertEquals(1006, assertIs<AgentsException.SocketClosed>(assertFails { chat.interrupt() }).code)
        chat.close()
        assertTrue(listening.isCancelled)
    }

    @Test
    fun `what is sent while the socket is opened again fails with why it went`() = runBlocking {
        val chat = agents.chat()
        val reopening = CompletableDeferred<Unit>()
        router.holdHandshake = reopening

        router.script.send(Script.Close(1011, "the session's node went away"))
        until { router.handshakes.size == 2 }

        val failure = assertIs<AgentsException.SocketClosed>(assertFails { chat.interrupt() })
        assertEquals(1011, failure.code)
        assertEquals("the session's node went away", failure.reason)
        assertNull(router.sent.tryReceive().getOrNull())
        reopening.complete(Unit)
        chat.close()
    }

    @Test
    fun `a socket the router refuses to open says what the router said`() = runBlocking {
        router.refuseHandshake = Reply(
            403,
            envelope("permission", "forbidden", "not your session"),
            mapOf("X-Request-Id" to "req-3"),
        )

        val refused = assertFailsWith<AgentsException.Http> { agents.chat() }

        assertEquals(403, refused.status)
        assertEquals("permission", refused.type)
        assertEquals("forbidden", refused.code)
        assertEquals("not your session", refused.reason)
        assertEquals("https://getstream.io/agents/docs/api/errors/#forbidden", refused.docUrl)
        assertEquals("req-3", refused.requestId)
    }

    @Test
    fun `a session whose socket is refused is stopped, and the refusal is what the caller hears`() = runBlocking {
        router.refuseHandshake = Reply(403, envelope("permission", "forbidden", "not your session"))

        val refused = assertFailsWith<AgentsException.Http> { agents.agent("docs").sessions.create() }

        assertEquals(403, refused.status)
        assertEquals("forbidden", refused.code)
        assertEquals(
            listOf("POST /v1/agents/sessions", "POST /v1/agents/sessions/s1/stop"),
            router.requests.map { "${it.method} ${it.path}" },
        )
    }

    @Test
    fun `a socket refused for its credential is a status too, not a transport failure`() = runBlocking {
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))

        val refused = assertFailsWith<AgentsException.Http> { agents.chat() }

        assertEquals(401, refused.status)
        assertEquals("unauthenticated", refused.code)
        assertEquals("token expired", refused.reason)
    }

    @Test
    fun `a socket refused for an expired token opens once more with a fresh one`() = runBlocking {
        val asked = AtomicInteger()
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("john")) { "token-${asked.incrementAndGet()}" }
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))
        router.refuseOnce = true

        val chat = signedIn.chat()

        assertTrue(chat.isConnected.value)
        assertEquals(
            listOf("Bearer token-1", "Bearer token-2"),
            router.handshakes.map { it.header("Authorization") },
        )
        assertEquals(
            listOf("stream-agents.v1, stream-auth.token-1", "stream-agents.v1, stream-auth.token-2"),
            router.handshakes.map { it.header("Sec-WebSocket-Protocol") },
        )
        assertEquals(
            listOf(listOf("key"), listOf("key")),
            router.handshakes.map { it.query["api_key"] },
        )
        chat.close()
        signedIn.close()
    }

    @Test
    fun `a socket refused for its token after another user signed in is not dialled again as them`() = runBlocking {
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("ada")) { "ada" }
        val upgrade = CompletableDeferred<Unit>()
        router.holdHandshake = upgrade
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))
        router.refuseOnce = true
        // The socket on its own, as no session follows it: one would be detached by the sign-in.
        val socket = SessionSocket(signedIn.backend, "s1", emptyList())
        val opening = async { runCatching { socket.open() } }
        until { router.handshakes.isNotEmpty() }

        signedIn.setUser(User("bob")) { "bob" }
        upgrade.complete(Unit)

        assertEquals(401, assertIs<AgentsException.Http>(opening.await().exceptionOrNull()).status)
        assertEquals(listOf("Bearer ada"), router.handshakes.map { it.header("Authorization") })
        socket.close()
        signedIn.close()
    }

    @Test
    fun `a socket refused twice for its token says so rather than asking again`() = runBlocking {
        val asked = AtomicInteger()
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("john")) { "token-${asked.incrementAndGet()}" }
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))

        val refused = assertFailsWith<AgentsException.Http> { signedIn.agent("docs").sessions.create() }

        assertEquals(401, refused.status)
        assertEquals(2, router.handshakes.size)
        signedIn.close()
    }

    @Test
    fun `a socket closed while its handshake is refused for its token is not dialled again`() = runBlocking {
        val asked = AtomicInteger()
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("john")) { "token-${asked.incrementAndGet()}" }
        val chat = AgentSession(signedIn.backend, signedIn.sessions.get("s1"), emptyList())
        val upgrade = CompletableDeferred<Unit>()
        router.holdHandshake = upgrade
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))
        val starting = async { runCatching { chat.start() } }
        until { router.handshakes.isNotEmpty() }

        chat.close()
        upgrade.complete(Unit)
        starting.await()

        assertEquals(1, router.handshakes.size, "a closed socket is not dialled again")
        assertEquals(1, asked.get(), "nor is the token provider asked again for it")
        signedIn.close()
    }

    @Test
    fun `a session whose socket was refused can be started again`() = runBlocking {
        val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())
        router.refuseHandshake = Reply(503, envelope("unavailable", "unavailable", "draining"))
        assertFailsWith<AgentsException.Http> { chat.start() }
        router.refuseHandshake = null

        chat.start()

        assertTrue(chat.isConnected.value)
        assertEquals(2, router.handshakes.size)
        chat.close()
    }

    @Test
    fun `a session closed while its socket opens closes that socket, never connects, and stays closed`() = runBlocking {
        val upgrade = CompletableDeferred<Unit>()
        router.holdHandshake = upgrade
        val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())
        val starting = async { chat.start() }
        until { router.handshakes.isNotEmpty() }

        chat.close()
        upgrade.complete(Unit)
        starting.await()

        assertFalse(chat.isConnected.value)
        until { router.socketsClosed.isNotEmpty() }
        assertEquals(CloseReason.Codes.NORMAL.code, router.socketsClosed.single()?.code)
        chat.start()
        assertEquals(1, router.handshakes.size)
        assertFalse(chat.isConnected.value)
    }

    @Test
    fun `a start cancelled during the handshake closes the socket once it opens, and nothing on it is read`() = runBlocking {
        val upgrade = CompletableDeferred<Unit>()
        router.holdHandshake = upgrade
        val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())
        val seen = CopyOnWriteArrayList<AgentEvent>()
        val reading = launch(start = CoroutineStart.UNDISPATCHED) { chat.events().collect { seen += it } }
        val starting = launch { chat.start() }
        until { router.handshakes.isNotEmpty() }

        starting.cancelAndJoin()
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","prompt":"Still there?"}"""))
        upgrade.complete(Unit)

        // Ktor opens the socket on the client's scope, so cancelling the caller alone left it open.
        until { router.socketsClosed.isNotEmpty() }
        assertEquals(CloseReason.Codes.GOING_AWAY.code, router.socketsClosed.single()?.code)
        assertTrue(seen.isEmpty(), "a socket nobody started reached the events: $seen")
        assertFalse(chat.isConnected.value)
        reading.cancel()
        chat.close()
    }

    @Test
    fun `a session whose opening is cancelled while its socket connects is stopped, not left running`() = runBlocking {
        router.holdHandshake = CompletableDeferred()
        val opening = launch { agents.voice() }
        until { router.handshakes.isNotEmpty() }

        opening.cancelAndJoin()

        // Sent in the background, since the caller went away.
        until { router.requests.size >= 2 }
        assertEquals(
            listOf("POST /v1/agents/sessions", "POST /v1/agents/sessions/s1/stop"),
            router.requests.map { "${it.method} ${it.path}" },
        )
    }

    @Test
    fun `a screen cancelled while its session opens is not held up by a slow stop`() = runBlocking {
        router.holdHandshake = CompletableDeferred()
        router.answer = {
            if (it.path.endsWith("/stop")) Thread.sleep(3_000)
            Reply(201, SESSION)
        }
        val opening = launch { agents.voice() }
        until { router.handshakes.isNotEmpty() }

        val waited = kotlin.time.measureTime { opening.cancelAndJoin() }

        assertTrue(waited < 1.seconds, "the cancelled caller waited $waited for the stop")
        until { router.requests.any { it.path == "/v1/agents/sessions/s1/stop" } }
    }

    @Test
    fun `closing a call whose socket dropped lets go of everything here, offline too, and only once`() = runBlocking {
        val chat = call()
        val listening = chat.on(AgentEvent.Kind.Heard) {}
        router.answer = { Reply(hangUp = true) }
        router.script.send(Script.HangUp)
        until { !chat.isConnected.value }

        chat.close()

        assertTrue(listening.isCancelled, "the session's handlers outlived closing it")
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
        val asked = router.requests.size
        chat.close()
        assertEquals(asked, router.requests.size, "a second close went to the router again")
    }

    @Test
    fun `closing a session never started does not throw with the router out of reach`() = runBlocking {
        val nobodyThere = Backend("http://127.0.0.1:1", customerId = "acme")
        val chat = AgentSession(nobodyThere, agents.sessions.get("s1"), emptyList())
        val listening = chat.on(AgentEvent.Kind.Heard) {}

        chat.close()

        assertTrue(listening.isCancelled)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
        nobodyThere.close()
    }

    @Test
    fun `a voice change's left is not the session stopping, and the socket the router ends is`() = runBlocking {
        val chat = agents.chat()
        val stopping = async { chat.awaitStop() }

        router.script.send(Script.Send("""{"type":"left","at":"2026-11-30T10:00:00Z"}"""))
        until { chat.conversation.value.state == Conversation.State.Ended }
        delay(200)
        assertFalse(stopping.isCompleted, "the agent leaving the call for writing read as the session stopping")

        router.script.send(Script.Close(1000, "the session ended"))
        assertNull(withTimeout(5.seconds) { stopping.await() })
    }

    @Test
    fun `a call's socket that drops, with no close or with one, is opened again once the call is looked up`() = runBlocking {
        val chat = call()
        val stopping = async { chat.awaitStop() }
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))
        until { chat.conversation.value.state == Conversation.State.Responding }

        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 && chat.isConnected.value }
        router.script.send(Script.Close(1011, "the session's node went away"))
        until { router.handshakes.size == 3 && chat.isConnected.value }

        assertEquals(listOf("c1"), router.handshakes[1].query["cursor"])
        assertEquals(2, router.requests.count { it.method == "GET" && it.path == "/v1/agents/sessions/s1" })
        assertNull(chat.failure.value)
        assertTrue(stopping.isActive, "a call's socket opened again read as the session stopping")
        chat.close()
    }

    @Test
    fun `a call that ended while its socket was away is not carried on`() = runBlocking {
        val chat = call()
        val stopping = async { chat.awaitStop() }
        router.answer = { Reply(200, CALL.replace("\"live\"", "\"ended\"")) }

        router.script.send(Script.HangUp)

        assertNull(withTimeout(5.seconds) { stopping.await() })
        assertTrue(router.requests.any { it.method == "GET" && it.path == "/v1/agents/sessions/s1" })
        delay(300)
        assertEquals(1, router.handshakes.size, "an ended call's socket was opened again")
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `a call whose session the router refuses to look up stops with the refusal`() = runBlocking {
        val chat = call()
        router.answer = { Reply(403, envelope("permission", "forbidden", "not your session")) }

        router.script.send(Script.HangUp)

        until { chat.failure.value != null }
        assertEquals(403, assertIs<AgentsException.Http>(chat.failure.value).status)
        delay(300)
        assertEquals(1, router.handshakes.size)
    }

    @Test
    fun `a text session's socket that drops carries on after the last cursor, and collectors read on`() = runBlocking {
        val chat = agents.chat()
        val seen = CopyOnWriteArrayList<String>()
        val reading = launch(start = CoroutineStart.UNDISPATCHED) { chat.events().collect { seen += it.type } }

        router.script.send(Script.Send("""{"type":"resumed","cursor":"c0","complete":true}"""))
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))
        // The one frame the router numbers no cursor on.
        router.script.send(Script.Send("""{"type":"hearing"}"""))
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        router.script.send(Script.Send("""{"type":"resumed","cursor":"c2","complete":true}"""))
        router.script.send(Script.Send("""{"type":"responded","turn_id":"t1","text":"Hi.","cursor":"c3"}"""))

        until { "responded" in seen }
        assertEquals(listOf("c1"), router.handshakes[1].query["cursor"])
        assertEquals(listOf("true"), router.handshakes[1].query["resumable"])
        assertEquals(listOf("responding", "hearing", "resumed", "responded"), seen, "the first socket's resumed is no news")
        assertEquals("Hi.", chat.conversation.value.turns.last().text)
        assertTrue(chat.isConnected.value)
        assertNull(chat.failure.value)
        reading.cancel()
        chat.close()
    }

    @Test
    fun `a socket that drops and resumes says so in logcat, without the token or the url`() = runBlocking {
        val chat = agents.chat()
        val before = Log.logged.size
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        router.script.send(Script.Send("""{"type":"resumed","cursor":"c2","complete":false}"""))
        until { Log.logged.drop(before).any { it.message.orEmpty().contains("resumed") } }

        val said = Log.logged.drop(before).filter { it.tag == "StreamAgents" }
        val id = chat.session.id
        assertTrue(
            said.any { it.priority == Log.INFO && it.message == "session $id: socket dropped (1012: the router is restarting)" },
            "no drop line in $said",
        )
        assertTrue(said.any { it.priority == Log.INFO && it.message.orEmpty().startsWith("session $id: reconnect attempt 1 in ") })
        assertTrue(
            said.any { it.priority == Log.INFO && it.message == "session $id: resumed, complete=false" },
            "no resume line in $said",
        )
        assertTrue(said.none { "http" in it.message.orEmpty() || "token" in it.message.orEmpty() || "c1" in it.message.orEmpty() })
        chat.close()
    }

    @Test
    fun `a connection lost without a close says only its code in logcat, not the url its error names`() = runBlocking {
        // OkHttp's message for a connection that ended mid-read names where it was connected to.
        val lost = "unexpected end of stream on ${router.url}/v1/agents/sessions/s1/events"
        val client = okhttp3.OkHttpClient.Builder().socketFactory(EndsSaying(lost)).build()
        StreamAgents(url = router.url, customerId = "acme", okHttpClient = client).use { own ->
            val chat = own.chat()
            val before = Log.logged.size

            router.script.send(Script.HangUp)
            until { router.handshakes.size == 2 && chat.isConnected.value }

            val said = Log.logged.drop(before).filter { it.tag == "StreamAgents" }.map { it.message.orEmpty() }
            assertTrue("session ${chat.session.id}: socket dropped (1006)" in said, "no drop line in $said")
            assertTrue(said.none { router.url.substringAfter("://") in it || "unexpected end" in it }, "$said")
            chat.close()
        }
    }

    @Test
    fun `a session closed with the router out of reach names no host in logcat`() = runBlocking {
        val session = agents.sessions.get("s1")
        val gone = java.net.ServerSocket(0).use { "127.0.0.1:${it.localPort}" }
        StreamAgents(url = "http://$gone", customerId = "acme").use { offline ->
            val chat = AgentSession(offline.backend, session, emptyList())
            val before = Log.logged.size

            chat.close()

            val said = Log.logged.drop(before).single { it.tag == "StreamAgents" && it.priority == Log.WARN }
            assertEquals("session s1 was let go of, but the router could not be told to stop it (Transport)", said.message)
            assertNull(said.throwable, "a throwable prints its stack trace, and OkHttp's message in it names $gone")
        }
    }

    @Test
    fun `a socket the router refuses back says it stopped reconnecting in logcat`() = runBlocking {
        val chat = agents.chat()
        val before = Log.logged.size
        router.refuseHandshake = Reply(403, envelope("permission", "forbidden", "not your session"))

        router.script.send(Script.Close(1012, "the router is restarting"))
        until { chat.failure.value != null }

        val said = Log.logged.drop(before).filter { it.tag == "StreamAgents" && it.priority == Log.WARN }
        assertEquals(
            listOf("session ${chat.session.id}: stopped reconnecting, the router refused it (HTTP 403)"),
            said.map { it.message },
        )
    }

    @Test
    fun `a text session's connection lost without a close is opened again`() = runBlocking {
        val chat = agents.chat()
        val stopping = async { chat.awaitStop() }
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))
        until { chat.conversation.value.state == Conversation.State.Responding }

        router.script.send(Script.HangUp)

        until { router.handshakes.size == 2 && chat.isConnected.value }
        assertEquals(listOf("c1"), router.handshakes[1].query["cursor"])
        assertNull(chat.failure.value)
        assertTrue(stopping.isActive, "a socket opened again read as the session stopping")
        chat.close()
    }

    /** The router's healthcheck, every [everyMs] milliseconds. */
    private fun healthcheck(everyMs: Int) = Script.Send("""{"type":"healthcheck","interval_ms":$everyMs}""")

    @Test
    fun `a text session's socket gone quiet after its healthchecks is opened again, and none reach events`() = runBlocking {
        val chat = agents.chat()
        val seen = CopyOnWriteArrayList<String>()
        val reading = launch(start = CoroutineStart.UNDISPATCHED) { chat.events().collect { seen += it.type } }
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))
        repeat(3) {
            router.script.send(healthcheck(1_000))
            delay(50)
        }

        // Nothing more: no close, as a connection that went away says nothing.
        until(seconds = 10) { router.handshakes.size == 2 && chat.isConnected.value }
        assertEquals(listOf("c1"), router.handshakes[1].query["cursor"], "a healthcheck moved the cursor")
        assertEquals(listOf("true"), router.handshakes[1].query["healthcheck"])
        assertEquals(listOf("responding"), seen, "a healthcheck reached events()")
        assertNull(chat.failure.value)
        reading.cancel()
        chat.close()
    }

    @Test
    fun `a healthcheck interval too short to keep up with is held to a second`() = runBlocking {
        val chat = agents.chat()

        // Taken as it was, three of these would go by in 3 ms, and the socket would be dropped.
        router.script.send(healthcheck(1))
        delay(1_500)

        assertEquals(1, router.handshakes.size, "a healthy socket was dropped for a 1 ms interval")
        assertTrue(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `a socket whose healthchecks keep coming is kept, however long it carries nothing else`() = runBlocking {
        val chat = agents.chat()

        repeat(6) {
            router.script.send(healthcheck(1_000))
            delay(700)
        }

        assertEquals(1, router.handshakes.size, "a socket the router kept saying was alive was dropped")
        assertTrue(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `a socket opened again onto a router that sends no healthchecks is not timed by the last one's`() = runBlocking {
        val chat = agents.chat()
        router.script.send(healthcheck(1_000))
        delay(50)

        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 && chat.isConnected.value }
        delay(3_500)

        assertEquals(2, router.handshakes.size, "a quiet socket that never had a healthcheck was dropped")
        assertTrue(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `a call's socket asks to be resumed, but not across the router going down`() = runBlocking {
        val chat = call()

        router.script.send(Script.Close(1012, "the router is restarting"))

        until { chat.failure.value != null }
        assertEquals(1012, assertIs<AgentsException.SocketClosed>(chat.failure.value).code)
        delay(300)
        assertEquals(
            mapOf("decisions" to listOf("false"), "resumable" to listOf("true"), "healthcheck" to listOf("true")),
            router.handshakes.single().query,
        )
    }

    @Test
    fun `a socket the router refuses back for who is asking stops for good, with the refusal`() = runBlocking {
        val chat = agents.chat()
        router.refuseHandshake = Reply(403, envelope("permission", "forbidden", "not your session"))

        router.script.send(Script.Close(1012, "the router is restarting"))

        until { chat.failure.value != null }
        assertEquals(403, assertIs<AgentsException.Http>(chat.failure.value).status)
        assertFalse(chat.isConnected.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
        delay(1_500)
        assertEquals(2, router.handshakes.size, "a refusal for good was tried again")
    }

    @Test
    fun `a socket the router cannot take back yet, or asks to slow down, is tried again`() = runBlocking {
        val chat = agents.chat()
        router.refuseHandshake = Reply(503, envelope("api", "unavailable", "restarting"))

        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        router.refuseHandshake = Reply(429, envelope("rate_limit", "rate_limited", "slow down"))
        until { router.handshakes.size == 3 }
        router.refuseHandshake = null

        until(10) { chat.isConnected.value }
        assertNull(chat.failure.value)
        chat.close()
    }

    @Test
    fun `a socket refused back for its token is tried once more with a fresh one`() = runBlocking {
        val tokens = AtomicInteger()
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("john")) { "token-${tokens.incrementAndGet()}" }
        val chat = signedIn.agent("docs").chat()
        val unauthorized = Reply(401, envelope("authentication", "unauthenticated", "token expired"))

        router.refuseHandshake = unauthorized
        router.refuseOnce = true
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { chat.isConnected.value && router.handshakes.size == 3 }
        assertNotEquals(router.handshakes[1].header("Authorization"), router.handshakes[2].header("Authorization"))
        assertNull(chat.failure.value)

        // Refused again with a fresh one: that is not the token's age.
        router.refuseOnce = false
        router.refuseHandshake = unauthorized
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { chat.failure.value != null }
        assertEquals(401, assertIs<AgentsException.Http>(chat.failure.value).status)
        delay(1_500)
        assertEquals(5, router.handshakes.size)
        signedIn.close()
    }

    @Test
    fun `a tool's result that could not be sent while the socket was opened again goes on the new one`() = runBlocking {
        val ran = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        val lookup = AgentTool("lookup_order", "Look up an order.") {
            ran.complete(Unit)
            release.await()
            "Order A-1042."
        }
        val chat = agents.chat(SessionOptions(tools = listOf(lookup)))
        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))
        withTimeout(5.seconds) { ran.await() }
        val reopening = CompletableDeferred<Unit>()
        router.holdHandshake = reopening

        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 }
        assertFalse(chat.isConnected.value)
        assertNull(chat.failure.value)
        release.complete(Unit)
        // Nothing shows the result failing to go on the dropped socket, so it is given the time to.
        delay(500)
        reopening.complete(Unit)

        val answer = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), answer["type"])
        assertEquals(JsonPrimitive("c1"), answer["tool_call_id"])
        assertEquals(JsonPrimitive("Order A-1042."), answer["output"])
        chat.close()
    }

    @Test
    fun `a tool's result sent on a socket that drops before the router has it goes again on the new one`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "Order A-1042." }
        val chat = agents.chat(SessionOptions(tools = listOf(lookup)))
        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))
        assertEquals(JsonPrimitive("c1"), Json.parseToJsonElement(router.nextSent()).jsonObject["tool_call_id"])

        // Written into a socket that went away with no word of the call settling.
        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 }

        val again = Json.parseToJsonElement(router.nextSent()).jsonObject
        assertEquals(JsonPrimitive("tool_result"), again["type"])
        assertEquals(JsonPrimitive("c1"), again["tool_call_id"])
        assertEquals(JsonPrimitive("Order A-1042."), again["output"])
        chat.close()
    }

    @Test
    fun `a tool's result the router settled, ran or cancelled is not sent again on the new socket`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "Order A-1042." }
        val chat = agents.chat(SessionOptions(tools = listOf(lookup)))
        for (id in listOf("c1", "c2", "c3")) {
            router.script.send(Script.Send("""{"type":"tool_call","id":"$id","name":"lookup_order","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))
            assertEquals(JsonPrimitive(id), Json.parseToJsonElement(router.nextSent()).jsonObject["tool_call_id"])
        }
        router.script.send(Script.Send("""{"type":"tool_call.finished","tool_call_id":"c1","tool":"lookup_order","turn_id":"t1","status":"success"}"""))
        router.script.send(Script.Send("""{"type":"tool_ran","tool_call_id":"c2","tool":"lookup_order","turn_id":"t1"}"""))
        router.script.send(Script.Send("""{"type":"tool_cancel","id":"c3","turn_id":"t1"}"""))
        val read = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "astonished" } }
        router.script.send(Script.Send("""{"type":"astonished"}"""))
        read.await()

        router.script.send(Script.HangUp)
        until { router.handshakes.size == 2 && chat.isConnected.value }
        router.script.send(Script.Send("""{"type":"tool_call","id":"c4","name":"lookup_order","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))

        // The first sent on the new socket is the newest call's.
        assertEquals(JsonPrimitive("c4"), Json.parseToJsonElement(router.nextSent()).jsonObject["tool_call_id"])
        chat.close()
    }

    @Test
    fun `a question the router stopped answering on its way down is asked once more, and only once`() = runBlocking {
        val chat = agents.chat()
        val asked = { router.requests.filter { it.path == "/v1/agents/sessions/s1/responses" }.map { Json.parseToJsonElement(it.body).jsonObject } }
        chat.responses.create("What's on today?")
        val first = asked().single()["request_id"]!!.jsonPrimitive.content

        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }
        assertEquals(listOf(first), router.handshakes[1].query["request_id"])
        router.script.send(
            Script.Send("""{"type":"resumed","cursor":"c5","complete":false,"command":{"request_id":"$first","state":"interrupted"}}"""),
        )

        until { asked().size == 2 }
        val again = asked()[1]
        assertEquals(JsonPrimitive("What's on today?"), again["text"])
        val second = again["request_id"]!!.jsonPrimitive.content
        assertNotEquals(first, second)

        // Interrupted again: left as the router left it.
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 3 }
        assertEquals(listOf(second), router.handshakes[2].query["request_id"])
        val after = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "astonished" } }
        router.script.send(
            Script.Send("""{"type":"resumed","cursor":"c6","complete":false,"command":{"request_id":"$second","state":"interrupted"}}"""),
        )
        router.script.send(Script.Send("""{"type":"astonished"}"""))
        after.await()
        assertEquals(2, asked().size, "a question was asked again twice")
        chat.close()
    }

    @Test
    fun `a session closed as the router says it stopped answering is not carried on by the question asked again`() = runBlocking {
        val chat = agents.chat()
        val asked = { router.requests.count { it.path == "/v1/agents/sessions/s1/responses" } }
        chat.responses.create("What's on today?")
        val first = router.requests.single { it.path.endsWith("/responses") }.body.let { Json.parseToJsonElement(it).jsonObject }["request_id"]!!.jsonPrimitive.content
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }

        // Closing waits on a question being asked again: one stands in for it, so that the close
        // below is held past its look at what is being asked while the `resumed` is still read.
        val inFlight = Job()
        AgentSession::class.java.getDeclaredField("askingAgain").apply { isAccessible = true }.set(chat, inFlight)
        val isClosing = AgentSession::class.java.getDeclaredField("closing").apply { isAccessible = true }
        val test = this
        lateinit var closing: Job
        // Unconfined, so the reading thread waits here, after the `resumed` is taken and before
        // the question would be asked again, until the session is closing.
        val reading = launch(Dispatchers.Unconfined) {
            chat.events().first { it.kind == AgentEvent.Kind.Resumed }
            closing = test.launch(Dispatchers.Default) { chat.close() }
            val until = System.nanoTime() + 5_000_000_000
            while (!(isClosing.get(chat) as Boolean) && System.nanoTime() < until) Thread.yield()
        }
        router.script.send(
            Script.Send("""{"type":"resumed","cursor":"c5","complete":false,"command":{"request_id":"$first","state":"interrupted"}}"""),
        )
        try {
            withTimeout(5.seconds) { reading.join() }
            delay(500)
        } finally {
            inFlight.complete()
        }
        withTimeout(5.seconds) { closing.join() }
        delay(200)

        assertEquals(1, asked(), "the session the person closed was carried on")
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `calls waiting for the person are let go when the socket missed frames, and kept when it did not`() = runBlocking {
        val chat = agents.chat(SessionOptions(tools = listOf(reserve("Book it?"))))
        assertEquals("Book it?", heldFor(chat))

        suspend fun reopened(resumed: String) {
            val handshakes = router.handshakes.size
            router.script.send(Script.Close(1012, "the router is restarting"))
            until { router.handshakes.size == handshakes + 1 }
            val after = async(start = CoroutineStart.UNDISPATCHED) { chat.events().first { it.type == "astonished" } }
            router.script.send(Script.Send(resumed))
            router.script.send(Script.Send("""{"type":"astonished"}"""))
            after.await()
        }

        reopened("""{"type":"resumed","cursor":"c2","complete":true}""")
        assertEquals(listOf("c1"), chat.approvals.value.map { it.id })
        reopened("""{"type":"resumed","cursor":"c3","complete":false}""")
        assertEquals(emptyList(), chat.approvals.value)
        chat.close()
    }

    @Test
    fun `a socket that drops before the frames it missed arrive asks for them again`() = runBlocking {
        val chat = agents.chat()
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","cursor":"c1"}"""))

        suspend fun reopened(vararg frames: String): String? {
            val handshakes = router.handshakes.size
            frames.forEach { router.script.send(Script.Send(it)) }
            router.script.send(Script.Close(1012, "the router is restarting"))
            until { router.handshakes.size == handshakes + 1 }
            return router.handshakes.last().query["cursor"]?.single()
        }

        assertEquals("c1", reopened())
        // The newest frame, with the ones missed still to follow it.
        assertEquals("c1", reopened("""{"type":"resumed","cursor":"c9","complete":true}"""))
        // The newest frame, with nothing to follow it.
        assertEquals("c9", reopened("""{"type":"resumed","cursor":"c9","complete":false}"""))
        chat.close()
    }

    @Test
    fun `a socket that drops after it stayed open a while is opened again at once, however long the last time took`() = runBlocking {
        val chat = agents.chat()
        router.refuseHandshake = Reply(503, envelope("api", "unavailable", "restarting"))
        router.refuseOnce = true
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { chat.isConnected.value && router.handshakes.size == 3 }
        // One healthcheck interval: a socket open that long was working.
        delay(10_500)

        val took = kotlin.time.measureTime {
            router.script.send(Script.Close(1012, "the router is restarting"))
            until { router.handshakes.size == 4 }
        }

        assertTrue(took < 800.milliseconds, "the reconnect after a working socket waited $took")
        chat.close()
    }

    @Test
    fun `a router that takes the socket and closes it at once is asked again less and less often`() = runBlocking {
        val chat = agents.chat()
        // Every socket from here on is closed as soon as it opens.
        repeat(200) { router.script.send(Script.Close(1011, "the session's node went away")) }

        delay(3_000)

        // At once, then about 1 s and 2 s: a wait started over on every accepted socket would
        // have dialled every one of them.
        assertTrue(router.handshakes.size in 2..6, "dialled ${router.handshakes.size} times in 3 s")
        assertNull(chat.failure.value)
        chat.close()
    }

    @Test
    fun `closing while the socket is opened again stops the session over HTTP and opens nothing more`() = runBlocking {
        val chat = agents.chat()
        val reopening = CompletableDeferred<Unit>()
        router.holdHandshake = reopening
        router.script.send(Script.Close(1012, "the router is restarting"))
        until { router.handshakes.size == 2 }

        withTimeout(5.seconds) { chat.close() }

        assertTrue(router.requests.any { it.path == "/v1/agents/sessions/s1/stop" })
        reopening.complete(Unit)
        delay(1_500)
        assertEquals(2, router.handshakes.size)
        assertFalse(chat.isConnected.value)
        assertNull(chat.failure.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `a session whose socket fails to open with anything at all is stopped, not left running`() = runBlocking {
        val asked = AtomicInteger()
        val signedIn = StreamAgents(url = router.url, apiKey = "key")
        signedIn.setUser(User("john")) {
            if (asked.incrementAndGet() == 2) throw IllegalStateException("the app's token backend broke")
            "token-${asked.get()}"
        }
        router.refuseHandshake = Reply(401, envelope("authentication", "unauthenticated", "token expired"))
        router.refuseOnce = true

        assertFailsWith<IllegalStateException> { signedIn.agent("docs").sessions.create() }

        assertEquals(
            listOf("POST /v1/agents/sessions", "POST /v1/agents/sessions/s1/stop"),
            router.requests.map { "${it.method} ${it.path}" },
        )
        signedIn.close()
    }

    @Test
    fun `closing tells the router to end the session and is safe twice`() = runBlocking {
        val chat = agents.chat()

        chat.close()
        chat.close()

        assertEquals("""{"type":"close"}""", router.nextSent())
        assertFalse(chat.isConnected.value)
        assertNull(chat.failure.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `closing a socket the router has gone quiet on stops the session over HTTP as well`() = runBlocking {
        val chat = agents.chat()
        router.script.send(healthcheck(1_000))
        until { router.handshakes.size == 1 }
        // Past a healthcheck missed with nothing read, short of the three that would drop it.
        delay(2_000)
        assertTrue(chat.isConnected.value)

        chat.close()

        assertEquals("""{"type":"close"}""", router.nextSent())
        assertEquals(
            listOf("POST /v1/agents/sessions", "POST /v1/agents/sessions/s1/stop"),
            router.requests.map { "${it.method} ${it.path}" },
            "a close sent on a socket that may be dead was taken for the session stopping",
        )
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `closing a socket whose healthcheck is a little late stops the session over it alone`() = runBlocking {
        val chat = agents.chat()
        router.script.send(healthcheck(1_000))
        // Read once the frame after it is: the interval is known from here on.
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1"}"""))
        until { chat.conversation.value.state == Conversation.State.Responding }
        // The next healthcheck is due, and a little late: not a missed one.
        delay(1_100)

        chat.close()

        assertEquals("""{"type":"close"}""", router.nextSent())
        assertEquals(listOf("POST /v1/agents/sessions"), router.requests.map { "${it.method} ${it.path}" })
    }

    @Test
    fun `detaching lets go of the session without ending it`() = runBlocking {
        val chat = agents.chat()

        chat.detach()
        chat.detach()

        until { router.socketsClosed.isNotEmpty() }
        assertEquals(CloseReason.Codes.NORMAL.code, router.socketsClosed.single()?.code)
        assertTrue(router.sent.tryReceive().isFailure, "no frame, so no close, reaches the router")
        assertEquals(listOf("POST /v1/agents/sessions"), router.requests.map { "${it.method} ${it.path}" })
        assertFalse(chat.isConnected.value)
        assertNull(chat.failure.value)
        assertNotEquals(Conversation.State.Ended, chat.conversation.value.state)
        chat.start()
        assertEquals(1, router.handshakes.size)
    }

    @Test
    fun `a detached conversation keeps the state it had, however its socket's close lands`() = runBlocking {
        repeat(50) {
            val chat = agents.chat()
            val before = chat.conversation.value.state

            chat.detach()
            delay(50)

            assertEquals(before, chat.conversation.value.state, "detach $it ended the conversation")
        }
    }

    @Test
    fun `a socket the router closes while it restarts shows its failure as soon as the session reads disconnected`() = runBlocking {
        val chat = call()
        val seen = CompletableDeferred<AgentsException?>()
        val watcher = launch(Dispatchers.Unconfined) {
            chat.isConnected.first { !it }
            seen.complete(chat.failure.value)
        }

        router.script.send(Script.Close(1012, "the router is restarting"))

        withTimeout(5.seconds) { watcher.join() }
        assertEquals(1012, assertIs<AgentsException.SocketClosed>(withTimeout(5.seconds) { seen.await() }).code)
    }

    @Test
    fun `a reader busy with a frame when the session is detached does not end the conversation`() = runBlocking {
        val chat = agents.chat()
        val inside = CountDownLatch(1)
        val hold = CountDownLatch(1)
        // Unconfined, so this runs on the session's reader thread and holds it in the middle of a frame.
        val watcher = launch(Dispatchers.Unconfined) {
            chat.conversation.first { it.state == Conversation.State.Responding }
            inside.countDown()
            hold.await(5, TimeUnit.SECONDS)
        }
        try {
            router.script.send(Script.Send("""{"type":"responding","turn_id":"t1"}"""))
            withContext(Dispatchers.IO) { assertTrue(inside.await(5, TimeUnit.SECONDS)) }

            chat.detach()
            // The router's connection ends once the client has read its close frame, so the reader has a closed socket to reach.
            until { router.socketsGone.get() > 0 }
        } finally {
            hold.countDown()
        }
        withTimeout(5.seconds) { watcher.join() }

        val ended = withTimeoutOrNull(1_000) { chat.conversation.first { it.state == Conversation.State.Ended } }
        assertNull(ended, "the reader held mid-frame ended a detached conversation")
        assertNull(chat.failure.value)
    }

    @Test
    fun `a drop the reader was handling when the session is detached leaves no failure and keeps the state`() = runBlocking {
        val chat = call()
        val before = chat.conversation.value.state
        val handling = CountDownLatch(1)
        val detached = CountDownLatch(1)
        // The reader logs the drop before it stops the session, so holding it there holds it with the error in hand.
        Log.beforeLogged = { entry ->
            if (entry.message.orEmpty().startsWith("session ${chat.session.id}: socket dropped")) {
                handling.countDown()
                detached.await(5, TimeUnit.SECONDS)
            }
        }
        try {
            router.script.send(Script.Close(1012, "the router is restarting"))
            withContext(Dispatchers.IO) { assertTrue(handling.await(5, TimeUnit.SECONDS)) }

            chat.detach()
            detached.countDown()

            val ended = withTimeoutOrNull(1_000) { chat.conversation.first { it.state == Conversation.State.Ended } }
            assertNull(ended, "the reader holding a drop ended a detached conversation")
            assertEquals(before, chat.conversation.value.state)
            assertNull(chat.failure.value)
        } finally {
            Log.beforeLogged = null
            detached.countDown()
        }
    }

    @Test
    fun `closing a detached session stops it over HTTP`() = runBlocking {
        val chat = agents.chat()
        chat.detach()

        chat.close()
        chat.close()

        assertTrue(router.sent.tryReceive().isFailure, "the socket is gone, so nothing goes over it")
        assertEquals(
            listOf("POST /v1/agents/sessions", "POST /v1/agents/sessions/s1/stop"),
            router.requests.map { "${it.method} ${it.path}" },
        )
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `a session detached while its socket opens never connects`() = runBlocking {
        val upgrade = CompletableDeferred<Unit>()
        router.holdHandshake = upgrade
        val chat = AgentSession(agents.backend, agents.sessions.get("s1"), emptyList())
        val starting = async { chat.start() }
        until { router.handshakes.isNotEmpty() }

        chat.detach()
        upgrade.complete(Unit)
        starting.await()

        assertFalse(chat.isConnected.value)
        until { router.socketsClosed.isNotEmpty() }
        assertTrue(router.sent.tryReceive().isFailure)
        assertTrue(router.requests.none { it.path.endsWith("/stop") })
    }

    @Test
    fun `signing out detaches a live session, closing its socket and stopping its conversation and tools`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val finish = CompletableDeferred<Unit>()
        val slow = AgentTool("slow", "Takes a while.") {
            started.complete(Unit)
            finish.await()
            "done"
        }
        agents.setUser(User("john"), "t1")
        val chat = agents.chat(SessionOptions(tools = listOf(slow)))
        router.script.send(Script.Send("""{"type":"responding","turn_id":"t1","prompt":"What are your hours?"}"""))
        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"slow","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))
        started.await()
        val before = chat.conversation.value

        agents.clearUser()

        // Before the fix the socket stayed open and kept streaming the last user's conversation.
        until { router.socketsClosed.isNotEmpty() }
        assertFalse(chat.isConnected.value)
        finish.complete(Unit)
        delay(300)
        assertTrue(router.sent.tryReceive().isFailure, "a tool answered for the user who signed out")
        assertEquals(before.state, chat.conversation.value.state, "detached, the conversation is not ended")
        assertEquals(before.turns, chat.conversation.value.turns)
        assertTrue(router.requests.none { it.path.endsWith("/stop") }, "the conversation stays on the router")
    }

    @Test
    fun `setting another user detaches a live session, and the same user with a new token keeps it`() = runBlocking {
        val lookup = AgentTool("lookup_order", "Look up an order.") { "Order A-1042." }
        agents.setUser(User("john"), "t1")
        val chat = agents.chat(SessionOptions(tools = listOf(lookup)))

        agents.setUser(User("john"), "t2")

        router.script.send(Script.Send("""{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{}","request_id":"r1","turn_id":"t1"}"""))
        assertEquals(JsonPrimitive("Order A-1042."), Json.parseToJsonElement(router.nextSent()).jsonObject["output"])
        assertTrue(chat.isConnected.value, "a new token for the same user let the session go")
        assertTrue(router.socketsClosed.isEmpty())

        agents.setUser(User("jane"), "t3")

        until { router.socketsClosed.isNotEmpty() }
        assertFalse(chat.isConnected.value)
        chat.close()
    }

    @Test
    fun `deleting asks the router to delete the session and ends the conversation here`() = runBlocking {
        router.answer = { if (it.method == "DELETE") Reply(204) else Reply(201, SESSION) }
        val chat = agents.chat()

        chat.delete()

        assertEquals("DELETE /v1/agents/sessions/s1", router.requests.last().let { "${it.method} ${it.path}" })
        assertFalse(chat.isConnected.value)
        assertEquals(Conversation.State.Ended, chat.conversation.value.state)
    }

    @Test
    fun `updating renames the session and the handle holds the new one`() = runBlocking {
        val renamed = SESSION.replace("\"text\":true", "\"text\":true,\"title\":\"Hours\"")
        router.answer = { if (it.method == "PATCH") Reply(200, renamed) else Reply(201, SESSION) }
        val chat = agents.chat()

        val updated = chat.update(title = "Hours")

        val request = router.requests.last()
        assertEquals("PATCH /v1/agents/sessions/s1", "${request.method} ${request.path}")
        assertEquals("""{"title":"Hours"}""", request.body)
        assertEquals("Hours", updated.title)
        assertEquals("Hours", chat.session.title)
        chat.close()
    }

    @Test
    fun `pinning and unpinning go through the handle, which holds the session as it now is`() = runBlocking {
        val pinned = SESSION.replace("\"text\":true", "\"text\":true,\"pinned_at\":\"2026-11-10T09:00:00Z\"")
        router.answer = {
            when {
                it.method != "PATCH" -> Reply(201, SESSION)
                it.body.contains("true") -> Reply(200, pinned)
                else -> Reply(200, SESSION)
            }
        }
        val chat = agents.chat()

        val held = chat.pin()
        assertEquals("""{"pinned":true}""", router.requests.last().body)
        assertEquals(Instant.parse("2026-11-10T09:00:00Z"), held.pinnedAt)
        assertEquals(held.pinnedAt, chat.session.pinnedAt)

        chat.unpin()
        assertEquals("PATCH /v1/agents/sessions/s1", router.requests.last().let { "${it.method} ${it.path}" })
        assertEquals("""{"pinned":false}""", router.requests.last().body)
        assertNull(chat.session.pinnedAt)
        chat.close()
    }

    @Test
    fun `a session that keeps no transcript has no channel to open or watch`() = runBlocking {
        val chat = agents.chat()
        val context = ContextWrapper(null)

        val opening = assertFailsWith<AgentsException.Configuration> { chat.chat(context) }
        val watching = assertFailsWith<AgentsException.Configuration> { chat.channelState(context, this) }
        assertEquals(opening.message, watching.message)
        assertTrue(opening.message.orEmpty().contains("keeps no transcript"))
        chat.close()
    }

    @Test
    fun `a tool declared twice is refused before a session is opened`() = runBlocking {
        val tool = AgentTool("t", "a tool") { "" }

        assertFailsWith<AgentsException.Configuration> { agents.chat(SessionOptions(tools = listOf(tool, tool))) }
        assertTrue(router.requests.isEmpty())
    }

    @Test
    fun `attaching follows a session that is already open`() = runBlocking {
        router.answer = { Reply(200, SESSION) }

        val chat = agents.sessions.resume("s1")

        assertEquals("GET /v1/agents/sessions/s1", router.requests.single().let { "${it.method} ${it.path}" })
        until { router.handshakes.isNotEmpty() }
        assertEquals("s1", chat.id)
        chat.close()
    }

    @Test
    fun `attaching without starting comes back before the socket opens`() = runBlocking {
        router.answer = { Reply(200, SESSION) }

        val chat = agents.sessions.resume("s1", start = false)

        assertEquals("s1", chat.id)
        assertTrue(router.handshakes.isEmpty())
        assertFalse(chat.isConnected.value)
        chat.start()
        assertTrue(chat.isConnected.value)
        assertEquals(1, router.handshakes.size)
        chat.close()
    }

    @Test
    fun `a session whose socket is refused on attaching is left running, and the refusal is what the caller hears`() = runBlocking {
        router.answer = { Reply(200, SESSION) }
        router.refuseHandshake = Reply(403, envelope("permission", "forbidden", "not your session"))

        val refused = assertFailsWith<AgentsException.Http> { agents.sessions.resume("s1") }

        assertEquals(403, refused.status)
        assertEquals(listOf("GET /v1/agents/sessions/s1"), router.requests.map { "${it.method} ${it.path}" })
        assertTrue(router.sent.tryReceive().isFailure)
    }
}

/** The calls an agent turn shows as its steps, in the order they began. */
private fun AgentSession.calls(turn: String): List<AgentEvent.ToolCallState> =
    conversation.value.turns.firstOrNull { it.id == turn && it.isAgent }?.steps.orEmpty()
        .filterIsInstance<TurnStep.ToolCall>().map { it.call }

/**
 * Sockets whose reads, once the far end has gone, fail saying [message] rather than whatever the
 * JVM says, as OkHttp's own "unexpected end of stream on <url>" does.
 */
private class EndsSaying(private val message: String) : javax.net.SocketFactory() {
    override fun createSocket(): java.net.Socket = object : java.net.Socket() {
        override fun getInputStream(): java.io.InputStream {
            val raw = super.getInputStream()
            return object : java.io.FilterInputStream(raw) {
                override fun read(): Int = ended { super.read() }

                override fun read(b: ByteArray, off: Int, len: Int): Int = ended { super.read(b, off, len) }
            }
        }
    }

    private inline fun ended(read: () -> Int): Int {
        val got = try {
            read()
        } catch (_: java.io.IOException) {
            -1
        }
        if (got < 0) throw java.io.IOException(message)
        return got
    }

    override fun createSocket(host: String, port: Int): java.net.Socket = throw UnsupportedOperationException()

    override fun createSocket(host: String, port: Int, localHost: java.net.InetAddress, localPort: Int): java.net.Socket =
        throw UnsupportedOperationException()

    override fun createSocket(host: java.net.InetAddress, port: Int): java.net.Socket = throw UnsupportedOperationException()

    override fun createSocket(address: java.net.InetAddress, port: Int, localAddress: java.net.InetAddress, localPort: Int): java.net.Socket =
        throw UnsupportedOperationException()
}
