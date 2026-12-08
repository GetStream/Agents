@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.core

import android.util.Log
import java.util.Collections
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotSame
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient

/** Stands in for a Stream client: something with an identity of its own, connected as a user. */
private class Peer(val user: String) {
    var connected = true
}

/** What a chat or video module opens and closes: every peer it built, and whether it is still connected. */
private class Peers {
    val built: MutableList<Peer> = Collections.synchronizedList(mutableListOf())

    val open: suspend (StreamCredentials) -> Peer = { Peer(it.user.id).also(built::add) }
    val disconnect: suspend (Peer) -> Unit = { it.connected = false }
}

class StreamClientsTest {
    private fun signedIn(user: String): Backend =
        Backend(apiKey = "key").apply { setUser(User(user), "token-for-$user") }

    @Test
    fun `a token Chat or Video asks for that cannot be had is empty, never thrown into their threads`() = runTest {
        val failing = AtomicInteger()
        val backend = Backend(apiKey = "key")
        backend.setUser(User("john")) {
            when (failing.incrementAndGet()) {
                1 -> throw AgentsException.Transport(java.io.IOException("offline"))
                2 -> error("the app's own provider failed")
                else -> "token-3"
            }
        }

        assertEquals("", backend.refreshedStreamToken(refused = ""))
        assertEquals("", backend.refreshedStreamToken(refused = ""))
        assertEquals("token-3", backend.refreshedStreamToken(refused = ""))
    }

    @Test
    fun `a token Chat or Video cannot be given is empty, and says why in logcat`() = runTest {
        val backend = Backend(apiKey = "key")
        val refusal = AgentsException.Configuration("pass the new guest to setUser")
        backend.setUser(User("john")) { throw refusal }
        val before = Log.logged.size

        assertEquals("", backend.refreshedStreamToken(refused = ""))

        val said = Log.logged.drop(before).single()
        assertEquals(
            Log.Entry(Log.WARN, "StreamAgents", "a token for Stream Chat or Video could not be had, so it is empty (Configuration: pass the new guest to setUser)", null),
            said,
        )
    }

    @Test
    fun `the app's own client must be connected as the user set, and is refused once nobody is`() {
        val backend = signedIn("john")

        backend.checkConnectedAs("chat", "john", "conversation")
        val another = assertFailsWith<AgentsException.Configuration> {
            backend.checkConnectedAs("chat", "jane", "conversation")
        }
        backend.clearUser()
        // Still connected as the user who signed out.
        val signedOut = assertFailsWith<AgentsException.Configuration> {
            backend.checkConnectedAs("video", "john", "call")
        }

        assertTrue("setUser named john" in another.message.orEmpty(), another.message)
        assertTrue("no user is set" in signedOut.message.orEmpty(), signedOut.message)
    }

    @Test
    fun `a token Chat or Video cannot be had for want of the network names no host in logcat`() = runTest {
        val backend = Backend(apiKey = "key")
        // OkHttp's message for a router it could not reach names its host and port.
        backend.setUser(User("john")) { throw AgentsException.Transport(java.net.ConnectException("Failed to connect to /10.0.2.2:8080")) }
        val before = Log.logged.size

        backend.refreshedStreamToken(refused = "")

        val said = Log.logged.drop(before).single()
        assertEquals("a token for Stream Chat or Video could not be had, so it is empty (Transport)", said.message)
        assertEquals(null, said.throwable, "a throwable prints its stack trace, and its causes' messages with it")
    }

    /**
     * What the app's own code threw keeps its message, which is the app's; a failure to reach the
     * network, or one it caused, is its type alone, since OkHttp's message names the host.
     */
    @Test
    fun `a failure is logged with its message unless the network failed under it`() {
        val connecting = java.net.ConnectException("Failed to connect to /10.0.2.2:8080")

        assertEquals("IllegalStateException: no account for this user", described(IllegalStateException("no account for this user")))
        assertEquals("Configuration: pass the new guest to setUser", described(AgentsException.Configuration("pass the new guest to setUser")))
        assertEquals("Transport", described(AgentsException.Transport(connecting)))
        assertEquals("ConnectException", described(connecting))
        assertEquals("RuntimeException", described(RuntimeException(connecting.toString(), connecting)))
        assertEquals("HTTP 500, request r1", described(AgentsException.Http(500, "boom", requestId = "r1")))
        assertEquals("IllegalStateException", described(IllegalStateException()))
    }

    @Test
    fun `an anonymous exception is named by the type it extends`() {
        val anonymous = object : IllegalArgumentException("the card was declined") {}

        assertEquals("IllegalArgumentException: the card was declined", described(anonymous))
    }

    @Test
    fun `the token is asked for once, and again only on a refresh`() = runTest {
        val asked = AtomicInteger()
        val backend = Backend(apiKey = "key")
        backend.setUser(User("john", "John")) { "token-${asked.incrementAndGet()}" }

        val first = backend.streamCredentials()
        val again = backend.streamCredentials()
        val refreshed = backend.streamCredentials(refresh = true)

        assertEquals(StreamCredentials("key", User("john", "John"), "token-1"), first)
        assertEquals("token-1", again.token)
        assertEquals("token-2", refreshed.token)
    }

    @Test
    fun `a Stream client refreshing a token the router already renewed gets the renewal, not another`() = runTest {
        val asked = AtomicInteger()
        val backend = Backend(apiKey = "key")
        backend.setUser(User("john")) { "token-${asked.incrementAndGet()}" }
        val chat = backend.streamCredentials().token

        // A router request was refused for it, and renewed it.
        backend.expireToken("Bearer $chat", "john")
        backend.headers()

        assertEquals("token-2", backend.refreshedStreamToken(refused = chat))
        assertEquals(2, asked.get(), "a guest would have been renewed twice")
        assertEquals("token-3", backend.refreshedStreamToken(refused = "token-2"))
    }

    @Test
    fun `credentials printed show the key and the user, never the token`() = runTest {
        val printed = Backend(apiKey = "key").apply { setUser(User("john", "John"), "tok-john-secret") }.streamCredentials().toString()

        assertTrue("tok-john-secret" !in printed, printed)
        assertTrue("key" in printed && "john" in printed && "[redacted]" in printed, printed)
    }

    @Test
    fun `two clients refreshing at once fetch one token`() = runTest {
        val asked = AtomicInteger()
        val backend = Backend(apiKey = "key")
        backend.setUser(User("john")) {
            val count = asked.incrementAndGet()
            delay(50)
            "token-$count"
        }
        backend.streamCredentials()

        val chat = async { backend.streamCredentials(refresh = true) }
        val video = async { backend.streamCredentials(refresh = true) }

        assertEquals(listOf("token-2", "token-2"), listOf(chat.await().token, video.await().token))
        assertEquals(2, asked.get())
    }

    @Test
    fun `refuses without a Stream key or a user`() = runTest {
        assertFailsWith<AgentsException.Configuration> { Backend(apiKey = "key").streamCredentials() }

        val local = Backend(url = "http://localhost:8080", customerId = "acme")
        local.setUser(User("john"), "token")
        assertFailsWith<AgentsException.Configuration> { local.streamCredentials() }
    }

    @Test
    fun `beside a customer id the key is Stream's`() = runTest {
        val local = Backend(url = "http://localhost:8080", customerId = "acme", apiKey = "stream-key")
        local.setUser(User("john"), "token-for-john")

        assertEquals(StreamCredentials("stream-key", User("john"), "token-for-john"), local.streamCredentials())
    }

    @Test
    fun `sessions asking at once share one client`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val asking = List(3) { async { backend.shared("chat", peers.open, peers.disconnect) } }
        val clients = asking.map { it.await() }

        assertEquals(1, peers.built.size)
        assertTrue(clients.all { it === clients.first() })
    }

    @Test
    fun `chat and video are a client each`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val chat = backend.shared("chat", peers.open, peers.disconnect)
        val video = backend.shared("video", peers.open, peers.disconnect)

        assertNotSame(chat, video)
        assertEquals(2, peers.built.size)
    }

    @Test
    fun `a client that failed to open is opened again`() = runTest {
        val tries = AtomicInteger()
        val backend = signedIn("john")
        val open: suspend (StreamCredentials) -> Peer = {
            if (tries.incrementAndGet() == 1) throw IllegalStateException("offline")
            Peer(it.user.id)
        }

        assertFailsWith<IllegalStateException> { backend.shared("chat", open) {} }
        val peer = backend.shared("chat", open) {}

        assertEquals("john", peer.user)
        assertEquals(2, tries.get())
    }

    @Test
    fun `another user gets a client of their own`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val john = backend.shared("chat", peers.open, peers.disconnect)
        backend.setUser(User("jane"), "token-for-jane")
        val jane = backend.shared("chat", peers.open, peers.disconnect)

        assertEquals("john", john.user)
        assertEquals("jane", jane.user)
    }

    @Test
    fun `signing out disconnects what was built`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val chat = backend.shared("chat", peers.open, peers.disconnect)
        val video = backend.shared("video", peers.open, peers.disconnect)
        backend.clearUser()
        backend.setUser(User("john"), "token-for-john")
        val again = backend.shared("chat", peers.open, peers.disconnect)

        assertFalse(chat.connected)
        assertFalse(video.connected)
        assertNotSame(chat, again)
        assertTrue(again.connected)
    }

    @Test
    fun `forgetting the guest disconnects what was built`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")
        val store = object : GuestStore {
            override fun read(): String? = null
            override fun write(value: String) {}
            override fun clear() {}
        }

        val john = backend.shared("chat", peers.open, peers.disconnect)
        StreamAgents(backend).forgetGuest(store)
        backend.setUser(User("john"), "token-for-john")
        val again = backend.shared("chat", peers.open, peers.disconnect)

        assertFalse(john.connected)
        assertNotSame(john, again)
    }

    @Test
    fun `another user's client opens once the last user's is disconnected`() = runTest {
        val connected = Collections.synchronizedList(mutableListOf<String>())
        val overlapped = AtomicInteger()
        val open: suspend (StreamCredentials) -> Peer = {
            if (connected.isNotEmpty()) overlapped.incrementAndGet()
            connected += it.user.id
            Peer(it.user.id)
        }
        val disconnect: suspend (Peer) -> Unit = {
            // A Stream client says goodbye over the network before it is disconnected.
            delay(50)
            connected -= it.user
            it.connected = false
        }
        val backend = signedIn("john")

        val john = backend.shared("video", open, disconnect)
        backend.setUser(User("jane"), "token-for-jane")
        val jane = backend.shared("video", open, disconnect)

        assertFalse(john.connected)
        assertTrue(jane.connected)
        assertEquals(listOf("jane"), connected.toList())
        assertEquals(0, overlapped.get())
    }

    // A token fetch or a Chat connect can hang, offline or with a provider that never answers;
    // the next user waits for the last one's client no longer than a request would.
    @Test
    fun `the next user's client opens when the last one's never finishes opening`() = runTest {
        val quick = OkHttpClient.Builder()
            .connectTimeout(50, TimeUnit.MILLISECONDS)
            .readTimeout(50, TimeUnit.MILLISECONDS)
            .build()
        val backend = Backend(apiKey = "key", okHttpClient = quick).apply { setUser(User("john"), "token-for-john") }
        val asked = CompletableDeferred<Unit>()
        val hangs: suspend (StreamCredentials) -> Peer = {
            if (it.user.id == "john") {
                asked.complete(Unit)
                awaitCancellation()
            }
            Peer(it.user.id)
        }
        val disconnect: suspend (Peer) -> Unit = { it.connected = false }
        val john = backgroundScope.async(Dispatchers.Default) { backend.shared("chat", hangs, disconnect) }
        withContext(Dispatchers.Default) { withTimeout(2_000) { asked.await() } }

        backend.setUser(User("jane"), "token-for-jane")
        val jane = withContext(Dispatchers.Default) {
            withTimeout(2_000) { backend.shared("chat", hangs, disconnect) }
        }
        withContext(Dispatchers.Default) { withTimeout(2_000) { backend.disconnectStream() } }

        assertEquals("jane", jane.user)
        assertTrue(john.isActive, "john's client is still opening, and is disconnected whenever it opens")
        backend.close()
    }

    @Test
    fun `signing out goes on past a client that failed to disconnect, and says so in logcat`() = runTest {
        val backend = signedIn("john")
        val video = Peers()
        val gone = java.util.concurrent.CancellationException("the socket was already gone")
        val offline = java.io.IOException("offline")
        val failing: suspend (Peer) -> Unit = { throw gone }
        val refusing: suspend (Peer) -> Unit = { throw offline }
        val before = Log.logged.size
        backend.shared("chat", Peers().open, failing)
        backend.shared("feeds", Peers().open, refusing)
        val left = backend.shared("video", video.open, video.disconnect)
        backend.clearUser()
        backend.setUser(User("jane"), "token-for-jane")
        withContext(Dispatchers.Default) {
            withTimeout(2_000) { backend.shared("video", video.open, video.disconnect) }
        }

        assertFalse(left.connected, "a client after the one that failed was never disconnected")
        val said = Log.logged.drop(before).filter { it.tag == "StreamAgents" }
        assertEquals(
            setOf(
                Log.Entry(Log.WARN, "StreamAgents", "a Stream client could not be disconnected (CancellationException: the socket was already gone)", null),
                Log.Entry(Log.WARN, "StreamAgents", "a Stream client could not be disconnected (IOException)", null),
            ),
            said.toSet(),
        )
        assertEquals(2, said.size)
    }

    @Test
    fun `a new token for the same user keeps their clients`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val first = backend.shared("chat", peers.open, peers.disconnect)
        backend.setUser(User("john"), "another-token")
        val second = backend.shared("chat", peers.open, peers.disconnect)

        assertSame(first, second)
        assertTrue(first.connected)
    }

    @Test
    fun `the app's own client is used, kept, and left connected`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")
        val mine = Peer("john")
        backend.give("chat", mine)

        val first = backend.shared("chat", peers.open, peers.disconnect)
        backend.setUser(User("john"), "another-token")
        val second = backend.shared("chat", peers.open, peers.disconnect)
        StreamAgents(backend).disconnect()

        assertSame(mine, first)
        assertSame(mine, second)
        assertTrue(peers.built.isEmpty())
        assertTrue(mine.connected)
    }

    @Test
    fun `disconnecting closes what was built, and the next session opens anew`() = runTest {
        val peers = Peers()
        val backend = signedIn("john")

        val first = backend.shared("chat", peers.open, peers.disconnect)
        StreamAgents(backend).disconnect()
        val second = backend.shared("chat", peers.open, peers.disconnect)

        assertNotSame(first, second)
        assertEquals(listOf(false, true), peers.built.map { it.connected })
    }
}
