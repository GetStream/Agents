package io.getstream.agents.android.core

import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceAgentState
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

/** The session in writing, before voice starts. */
private const val IN_WRITING = """{"id":"s1","call_id":"","call_type":"agent","user_id":"john","agent_id":"a1","state":"live","modality":"text","created_at":"2026-09-24T04:03:19Z","text":true}"""

/** The session with the agent on its call. */
private const val ON_CALL = """{"id":"s1","call_id":"s1","call_type":"agent","user_id":"john","agent_id":"a1","state":"live","modality":"voice","created_at":"2026-09-24T04:03:19Z","text":true}"""

private const val AGENT_LEFT = """{"type":"joined","at":"2026-10-02T17:00:00Z","on_call":false}"""

/**
 * Talking and hanging up, against a router that answers starting and stopping voice. Joining
 * the call is held at the token Stream Video connects with, which the gate counts: a token let
 * through would build a `StreamVideo`, and that connects to Stream at once.
 */
class AgentVoiceTest {
    private val router = TestRouter()
    private val agents = StreamAgents(url = router.url, customerId = "acme", apiKey = "key")
    private val gate = VideoTokenGate()

    /** The screen's scope, as a `ViewModel`'s would be. */
    private val screen = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** What stopping voice is answered with. */
    @Volatile private var stopped: () -> Reply = { Reply(200, IN_WRITING) }

    init {
        agents.setUser(User("john"), gate)
        answer(opened = IN_WRITING)
    }

    @AfterTest
    fun stop() {
        gate.fail()
        screen.cancel()
        agents.close()
        router.close()
    }

    @Test
    fun `talking puts the agent on the call and joins it`() = runBlocking {
        val voice = AgentVoice(open(), Phone(), screen)

        voice.talk()

        assertTrue(voice.isOnCall.value)
        assertTrue(eventually { gate.asked.get() == 1 }, "the call was not joined")
        assertEquals(1, requests("POST"))
        assertTrue(eventually { voice.voice.value != null })
        assertEquals(
            AIVoiceAgentState.Connecting,
            withTimeoutOrNull(5.seconds) { voice.agentState.first { it == AIVoiceAgentState.Connecting } },
        )
        voice.talk()
        delay(200)
        assertEquals(1, requests("POST"), "talking again started voice again")
    }

    @Test
    fun `talking on a session already on the call joins it without starting voice`() = runBlocking {
        answer(opened = ON_CALL)
        val voice = AgentVoice(open(), Phone(), screen)

        voice.talk()

        assertTrue(eventually { gate.asked.get() == 1 }, "the call was not joined")
        assertEquals(0, requests("POST"))
    }

    @Test
    fun `without the microphone nothing starts, and the failure says why`() = runBlocking {
        val voice = AgentVoice(open(), Phone(granted = false), screen)

        voice.talk()

        assertFalse(voice.isOnCall.value)
        val failure = assertIs<AgentsException.Configuration>(voice.failure.first { it != null })
        assertEquals("talking to the agent needs the microphone, which wasn't allowed", failure.message)
        delay(200)
        assertEquals(0, requests("POST"))
        assertEquals(0, gate.asked.get())
    }

    @Test
    fun `hanging up leaves the call and takes the agent off it`() = runBlocking {
        val voice = AgentVoice(open(), Phone(), screen)
        voice.talk()
        assertTrue(eventually { gate.asked.get() == 1 })

        voice.hangUp()

        assertFalse(voice.isOnCall.value)
        assertNull(voice.voice.value)
        assertTrue(eventually { requests("DELETE") == 1 }, "the agent was not taken off the call")
    }

    @Test
    fun `hanging up is asked again until heard, and given up once talking starts again`() = runBlocking {
        stopped = { Reply(503, envelope("unavailable", "unavailable", "busy")) }
        val voice = AgentVoice(open(), Phone(), screen)
        voice.talk()
        assertTrue(eventually { gate.asked.get() == 1 })

        voice.hangUp()
        assertTrue(eventually { requests("DELETE") == 2 }, "a stop the router was too busy for was not asked again")

        voice.talk()
        // The next ask was due two seconds after the last.
        delay(3_000)
        assertEquals(2, requests("DELETE"), "a stop was asked after talking started again")
        assertTrue(voice.isOnCall.value)
        assertEquals(1, requests("POST"), "the agent still on the call was put on it again")
    }

    @Test
    fun `the agent leaving the call ends it here, with nothing to take it off`() = runBlocking {
        answer(opened = ON_CALL)
        val voice = AgentVoice(open(), Phone(), screen)
        voice.talk()
        assertTrue(eventually { gate.asked.get() == 1 })

        router.script.send(Script.Send(AGENT_LEFT))

        assertTrue(eventually { !voice.isOnCall.value }, "the call stayed on after the agent left it")
        assertNull(voice.voice.value)
        assertNull(voice.failure.value)
        delay(200)
        assertEquals(0, requests("DELETE"))
    }

    @Test
    fun `the screen going away hangs up`() = runBlocking {
        val voice = AgentVoice(open(), Phone(), screen)
        voice.talk()
        assertTrue(eventually { gate.asked.get() == 1 })

        screen.cancel()

        assertTrue(eventually { requests("DELETE") == 1 }, "the agent was left on the call")
        assertFalse(voice.isOnCall.value)
    }

    /** The router's answers: [opened] for reading the session, the call for starting voice. */
    private fun answer(opened: String) {
        router.answer = {
            when (it.method) {
                "POST" -> Reply(200, ON_CALL)
                "DELETE" -> stopped()
                else -> Reply(200, opened)
            }
        }
    }

    private suspend fun open(): AgentSession = agents.sessions.attach("s1")

    /** How many requests to start ([method] POST) or stop (DELETE) voice reached the router. */
    private fun requests(method: String): Int =
        router.requests.count { it.method == method && it.path.endsWith("/voice") }

    /** Whether [done] came to hold within five seconds. */
    private suspend fun eventually(done: () -> Boolean): Boolean =
        withTimeoutOrNull(5.seconds) { while (!done()) delay(10) } != null
}

/** A device that has, or has not, granted every permission. */
private class Phone(private val granted: Boolean = true) : ContextWrapper(null) {
    override fun checkSelfPermission(permission: String): Int =
        if (granted) PackageManager.PERMISSION_GRANTED else PackageManager.PERMISSION_DENIED

    override fun getApplicationContext(): Context = this
}

/** Holds every Stream Video token asked for until the test fails them, counting the asks. */
private class VideoTokenGate : TokenProvider {
    val asked = AtomicInteger()
    private val waiting = CopyOnWriteArrayList<CompletableDeferred<String>>()

    override suspend fun token(): String {
        val token = CompletableDeferred<String>()
        waiting.add(token)
        asked.incrementAndGet()
        return token.await()
    }

    fun fail() {
        for (token in waiting) token.completeExceptionally(IllegalStateException("refused"))
    }
}
