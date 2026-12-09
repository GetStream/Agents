package io.getstream.agents.android.voice

import android.content.ContextWrapper
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.TokenProvider
import io.getstream.agents.android.core.User
import io.getstream.video.android.core.DeviceStatus
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull

private const val VOICE_SESSION = """{"id":"s1","call_id":"s1","call_type":"agent","user_id":"john","agent_id":"a1","state":"live","modality":"voice","created_at":"2026-09-24T04:03:19Z","text":false}"""

/**
 * Joins and leaves that overlap, caught at the first thing [VoiceSession.join] waits for: the
 * token Stream Video connects with, which the gate holds until the test lets it go. It lets go by
 * failing, since a token let through builds a `StreamVideo`, and that connects to Stream at once.
 */
class VoiceSessionTest {
    private val router = TestRouter().apply { answer = { Reply(200, VOICE_SESSION) } }
    private val agents = StreamAgents(url = router.url, customerId = "acme", apiKey = "key")
    private val gate = TokenGate()

    /** Where the joins run, so one held at the gate holds its own job rather than the test. */
    private val joins = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    init {
        agents.setUser(User("john"), gate)
    }

    @AfterTest
    fun stop() {
        gate.fail()
        joins.cancel()
        agents.close()
        router.close()
    }

    @Test
    fun `a join while one is under way returns at once`() = runBlocking {
        val voice = attach()
        val first = joins.launch { voice.join() }
        assertTrue(eventually { gate.asked.get() == 1 })

        val second = joins.launch { voice.join() }
        val returned = finishes(second)
        gate.fail()
        first.join()
        second.join()

        assertTrue(returned)
        assertEquals(1, gate.asked.get())
        assertNull(voice.call.value)
        assertIs<Refused>(assertIs<AgentsException.Transport>(voice.failure.value).cause)
        voice.session.close()
    }

    @Test
    fun `leaving while a join is under way leaves it with nothing joined or failed`() = runBlocking {
        val voice = attach()
        val joining = joins.launch { voice.join() }
        assertTrue(eventually { gate.asked.get() == 1 })

        voice.leave()
        gate.fail()
        joining.join()

        assertNull(voice.call.value)
        assertNull(voice.failure.value)
        assertFalse(voice.isCameraEnabled.value)
        voice.session.close()
    }

    /** A call left is over: the glow rests rather than showing the call connecting again. */
    @Test
    fun `the glow is idle once the call is left, not connecting`() = runBlocking {
        val voice = attach()
        assertEquals(VoiceAgentState.Connecting, withTimeoutOrNull(5.seconds) { voice.agentState.first() })

        voice.leave()

        assertNull(voice.failure.value)
        assertEquals(
            VoiceAgentState.Idle,
            withTimeoutOrNull(5.seconds) { voice.agentState.first { it != VoiceAgentState.Connecting } },
        )
        voice.session.close()
    }

    @Test
    fun `voice agent state maps speakers and conversation states`() {
        val idle = Conversation.State.Idle
        assertEquals(VoiceAgentState.Connecting, voiceAgentState(false, false, emptyList(), idle))
        assertEquals(VoiceAgentState.Speaking, voiceAgentState(false, true, listOf(true, false), idle))
        assertEquals(VoiceAgentState.Listening, voiceAgentState(false, true, listOf(true), idle))
        assertEquals(VoiceAgentState.Listening, voiceAgentState(false, true, emptyList(), Conversation.State.Listening))
        assertEquals(VoiceAgentState.Thinking, voiceAgentState(false, true, emptyList(), Conversation.State.Responding))
        assertEquals(VoiceAgentState.Thinking, voiceAgentState(false, true, emptyList(), Conversation.State.Working(emptyList())))
        assertEquals(VoiceAgentState.Idle, voiceAgentState(false, true, emptyList(), idle))
        assertEquals(VoiceAgentState.Idle, voiceAgentState(true, true, listOf(false), Conversation.State.Responding))
        assertEquals(VoiceAgentState.Idle, voiceAgentState(true, false, emptyList(), idle))
    }

    /** A microphone with none selected yet says nothing, so the mute set before it stays. */
    @Test
    fun `mute follows the call's microphone once it has one`() {
        assertEquals(false, mutedBy(DeviceStatus.Enabled))
        assertEquals(true, mutedBy(DeviceStatus.Disabled))
        assertNull(mutedBy(DeviceStatus.NotSelected))
    }

    @Test
    fun `a join after leaving asks for nothing`() = runBlocking {
        val voice = attach()
        voice.leave()

        val joining = joins.launch { voice.join() }
        val returned = finishes(joining)
        gate.fail()
        joining.join()

        assertTrue(returned)
        assertEquals(0, gate.asked.get())
        assertNull(voice.call.value)
        assertIs<AgentsException.Configuration>(voice.failure.value, "a join after leaving said nothing")
        voice.session.close()
    }

    @Test
    fun `a join that failed can be tried again`() = runBlocking {
        val voice = attach()
        val first = joins.launch { voice.join() }
        assertTrue(eventually { gate.asked.get() == 1 })
        gate.fail()
        first.join()
        assertIs<Refused>(assertIs<AgentsException.Transport>(voice.failure.value).cause)

        val again = joins.launch { voice.join() }
        val askedAgain = eventually { gate.asked.get() == 2 }
        gate.fail()
        again.join()

        assertTrue(askedAgain)
        assertNull(voice.call.value)
        voice.session.close()
    }

    @Test
    fun `a mute set before joining is kept, through a join that failed too`() = runBlocking {
        val voice = attach()

        voice.setMuted(true)
        assertTrue(voice.isMuted.value, "a mute before joining was dropped")

        val joining = joins.launch { voice.join() }
        assertTrue(eventually { gate.asked.get() == 1 })
        gate.fail()
        joining.join()

        assertTrue(voice.isMuted.value)
        voice.setMuted(false)
        assertFalse(voice.isMuted.value)
        voice.session.close()
    }

    @Test
    fun `leaving a voice session this device attached to lets go of its session without stopping it`() = runBlocking {
        val voice = attach()
        assertTrue(voice.session.isConnected.value)

        voice.leave()

        assertFalse(voice.session.isConnected.value, "the attached session still watches after leaving")
        assertTrue(eventually { router.socketsClosed.isNotEmpty() })
        assertNull(router.sent.tryReceive().getOrNull(), "leaving an attached session told the router to close it")
        assertEquals(emptyList(), router.requests.filter { it.path.endsWith("/stop") }.map { it.path })
    }

    @Test
    fun `a voice session on a chat's own session leaves the call only, and ending it closes the chat`() = runBlocking {
        val chat = agents.sessions.resume("s1")
        val voice = VoiceSession.of(ContextWrapper(null), chat)

        voice.leave()

        assertTrue(chat.isConnected.value, "leaving the call let go of the chat's session")
        delay(200)
        assertEquals(emptyList(), router.socketsClosed.toList())
        assertNull(router.sent.tryReceive().getOrNull(), "leaving the call told the router to close the chat")
        router.script.send(Script.Send("""{"type":"heard","turn_id":"p1","text":"Still here?"}"""))
        assertTrue(eventually { chat.conversation.value.turns.any { it.text == "Still here?" } })

        VoiceSession.of(ContextWrapper(null), chat).end()

        assertFalse(chat.isConnected.value)
        assertTrue(router.nextSent().contains("\"close\""), "ending did not close the session")
    }

    @Test
    fun `a chat held in writing has no call to join`() = runBlocking<Unit> {
        router.answer = { Reply(200, VOICE_SESSION.replace("\"call_id\":\"s1\"", "\"call_id\":\"\"")) }
        val chat = agents.sessions.resume("s1", start = false)

        assertFailsWith<AgentsException.Configuration> { VoiceSession.of(ContextWrapper(null), chat) }
        chat.close()
    }

    @Test
    fun `leaving or ending with the router out of reach does not throw, and leaves for good`() = runBlocking {
        for (ending in listOf<suspend (VoiceSession) -> Unit>({ it.leave() }, { it.end() })) {
            val voice = VoiceSession.start(ContextWrapper(null), agents)
            router.script.send(Script.Close(1012, "the router is restarting"))
            assertTrue(eventually { voice.session.failure.value != null })
            router.answer = { Reply(hangUp = true) }

            ending(voice)

            voice.join()
            assertTrue(voice.failure.value?.message.orEmpty().contains("has left its call"), "${voice.failure.value}")
            router.answer = { Reply(200, VOICE_SESSION) }
        }
    }

    /** A voice session on a session this device attached to, so leaving stops nothing. */
    private suspend fun attach(): VoiceSession = VoiceSession.resume(ContextWrapper(null), agents, "s1")

    /** Whether [job] finished within five seconds. */
    private suspend fun finishes(job: Job): Boolean = withTimeoutOrNull(5.seconds) { job.join() } != null

    /** Whether [done] came to hold within five seconds. */
    private suspend fun eventually(done: () -> Boolean): Boolean =
        withTimeoutOrNull(5.seconds) { while (!done()) delay(10) } != null
}

/** Holds every Stream Video token asked for until the test fails them, counting the asks. */
private class TokenGate : TokenProvider {
    val asked = AtomicInteger()
    private val waiting = CopyOnWriteArrayList<CompletableDeferred<String>>()

    override suspend fun token(): String {
        val token = CompletableDeferred<String>()
        waiting.add(token)
        asked.incrementAndGet()
        return token.await()
    }

    fun fail() {
        for (token in waiting) token.completeExceptionally(Refused())
    }
}

private class Refused : Exception("refused")
