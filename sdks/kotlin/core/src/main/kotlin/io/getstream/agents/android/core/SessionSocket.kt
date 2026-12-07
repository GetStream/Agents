package io.getstream.agents.android.core

import io.ktor.client.plugins.websocket.DefaultClientWebSocketSession
import io.ktor.client.plugins.websocket.webSocketSession
import io.ktor.client.request.header
import io.ktor.websocket.CloseReason
import io.ktor.websocket.Frame
import io.ktor.websocket.close
import io.ktor.websocket.readBytes
import io.ktor.websocket.readText
import java.io.IOException
import java.net.ProtocolException
import java.util.concurrent.atomic.AtomicReference
import kotlin.coroutines.cancellation.CancellationException
import kotlin.time.Duration
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeMark
import kotlin.time.TimeSource
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.ClosedSendChannelException
import kotlinx.coroutines.completeWith
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.launch
import kotlinx.coroutines.selects.onTimeout
import kotlinx.coroutines.selects.select
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.longOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString

/**
 * The socket carrying one conversation.
 *
 * Hand-written because OpenAPI stops at the upgrade. OkHttp answers the router's pings itself,
 * so there is no keepalive here, and no JSON `"ping"` either. But a connection whose far end
 * went away without a close, out of a network's range or a router node lost, reads as open
 * until TCP gives up, which can take minutes. So a socket opened with `healthcheck=true` takes
 * [HEALTHCHECKS_MISSED] of the router's healthchecks going by with nothing read as the
 * connection lost. Nothing is timed before a socket's first healthcheck: a router that sends
 * none ignored the parameter, and its quiet socket is not a dead one.
 *
 * A socket that drops ends the flow with [AgentsException.SocketClosed], and can then be opened
 * again. Nothing sent is sent again: what reopening it carries on from is the router's to say,
 * through the `cursor` it is opened with, and [AgentSession] says it.
 */
internal class SessionSocket(
    private val backend: Backend,
    private val sessionId: String,
    private val query: List<Pair<String, String>>,
) {
    /**
     * Where the socket is in its life. It opens once, unless opening it failed before it
     * connected or it dropped after, and once closed it stays closed.
     */
    private val phase = AtomicReference(Phase.Idle)
    @Volatile private var connection: DefaultClientWebSocketSession? = null

    /** Why the socket last went away without this closing it, which a send meanwhile fails with. */
    @Volatile private var dropped: AgentsException.SocketClosed? = null

    /** The socket open now, which [drop] lets go of, or null. */
    @Volatile private var current: Opening? = null

    /** How many times this socket was opened, which names the opening a [drop] is meant for. */
    @Volatile var openings: Int = 0
        private set

    /**
     * Whether the socket open now has had nothing from the router for one and a half of its
     * healthcheck intervals: a healthcheck missed, so it may be gone without anything here having
     * heard yet, and what is sent on it may never arrive. One interval would be when the next is
     * due, which a healthy socket passes whenever one is a little late; two would be when the one
     * after is due, the same edge again. False with no healthcheck read on it yet, as nothing says
     * how often they come.
     */
    val isQuiet: Boolean
        get() {
            val opening = current ?: return false
            val every = opening.interval ?: return false
            return opening.lastRead.elapsedNow() >= every * QUIET_AFTER
        }

    /**
     * Connects, and returns the session's events.
     *
     * Returned rather than exposed as a property so that it cannot be read twice: one reader
     * per connection, because two readers take half the frames each. Nothing is missed between
     * connecting and collecting, since the router starts watching before the upgrade and the
     * frames wait in the connection until they are read.
     *
     * The flow completes when the session ends or [close] is called, closing it while it
     * connects included, and throws [AgentsException.SocketClosed] when the socket goes away for
     * any other reason. A socket that failed to connect, or that went away so, can be opened
     * again, with [resuming] added to its query for what only that opening asks, such as where
     * to carry on from.
     */
    @OptIn(ExperimentalCoroutinesApi::class) // select's onTimeout.
    suspend fun open(resuming: List<Pair<String, String>> = emptyList()): Flow<AgentEvent> {
        if (!phase.compareAndSet(Phase.Idle, Phase.Connecting)) {
            throw AgentsException.Configuration("a session socket is opened once")
        }
        // Read once, before the token is: both dials go as this user, so a refusal is dialled again
        // only for whoever it was refused for, and never as somebody set in between.
        val who = backend.acting
        val ws = try {
            try {
                connect(resuming, who)
            } catch (e: AgentsException.Http) {
                // Refused for its token, the likeliest reason being that it expired: dialled once
                // more with a fresh one, as a request is. A second refusal is not the token's age,
                // a socket closed meanwhile is not dialled again, and nor is one whose user was
                // replaced, which would follow their conversation as somebody else.
                if (e.status != 401 || phase.get() == Phase.Closed || !backend.expireToken(null, who?.user?.id)) throw e
                // Checked again as it is dialled: a user set since leaves the refusal the answer.
                connect(resuming, backend.againAs(who) ?: throw e)
            }
        } catch (e: Throwable) {
            // Nothing was opened, so it can be opened again, unless it was closed meanwhile.
            phase.compareAndSet(Phase.Connecting, Phase.Idle)
            throw e
        }
        // Set first, so a [close] that comes after it is connected finds it.
        connection = ws
        val opening = Opening(++openings)
        current = opening
        if (!phase.compareAndSet(Phase.Connecting, Phase.Connected)) {
            // Closed while the upgrade was on its way, before there was anything to close.
            ws.close(CloseReason(CloseReason.Codes.NORMAL, ""))
            return emptyFlow()
        }

        return flow {
            // How long nothing may be read before the connection counts as lost: unknown, and
            // so not timed, until the router's first healthcheck says how often they come.
            // Kept per opening, so a socket opened again onto a router that sends none is not
            // timed by the last one's.
            var silence: Duration? = null
            try {
                while (true) {
                    val read = select {
                        ws.incoming.onReceiveCatching { it }
                        opening.lost.onAwait { null }
                        silence?.let { limit ->
                            onTimeout(limit) {
                                opening.lost.complete("nothing came from the router for ${limit.inWholeSeconds} seconds")
                                null
                            }
                        }
                    }
                    if (read == null) {
                        if (phase.get() == Phase.Closed) return@flow
                        throw letGo(ws, opening)
                    }
                    if (read.isClosed) {
                        read.exceptionOrNull()?.let { throw it }
                        break
                    }
                    opening.lastRead = TimeSource.Monotonic.markNow()
                    val text = when (val frame = read.getOrThrow()) {
                        is Frame.Text -> frame.readText()
                        is Frame.Binary -> frame.readBytes().decodeToString()
                        else -> continue
                    }
                    val event = AgentEvent.decode(text) ?: continue
                    // The socket's, not the conversation's: it says only that the socket is alive,
                    // and carries no cursor, so nothing past here sees it.
                    if (event.kind == AgentEvent.Kind.Healthcheck) {
                        val every = (event["interval_ms"] as? JsonPrimitive)?.longOrNull
                        if (every != null && every > 0) {
                            // Held to a sane range: an interval of a few milliseconds from a node
                            // that got it wrong would drop a healthy socket over and over.
                            val interval = every.milliseconds.coerceIn(HEALTHCHECK_FLOOR, HEALTHCHECK_CEILING)
                            opening.interval = interval
                            silence = interval * HEALTHCHECKS_MISSED
                        }
                        continue
                    }
                    emit(event)
                }
            } catch (e: IOException) {
                if (phase.get() == Phase.Closed) return@flow
                // Gone without the session ending, so it can be opened again.
                phase.compareAndSet(Phase.Connected, Phase.Idle)
                // 1006 is what RFC 6455 reserves for a connection that ended with no close frame.
                throw AgentsException.SocketClosed(1006, e.message.orEmpty()).also { dropped = it }
            }
            // Let go of here as the router's own close came in: still a drop.
            if (opening.lost.isCompleted && phase.get() != Phase.Closed) throw letGo(ws, opening)
            val reason = ws.closeReason.await()
            if (phase.get() != Phase.Closed && reason != null && reason.code !in normalCloses) {
                phase.compareAndSet(Phase.Connected, Phase.Idle)
                throw AgentsException.SocketClosed(reason.code.toInt(), reason.message).also { dropped = it }
            }
            // The router ended the session: nothing sent after this would be read.
            if (phase.compareAndSet(Phase.Connected, Phase.Ended)) {
                dropped = AgentsException.SocketClosed(reason?.code?.toInt() ?: 1005, reason?.message.orEmpty())
            }
        }
    }

    /**
     * Lets the socket of [opening] go as a connection that was lost, for one that looks open but
     * will carry nothing more, such as with the network gone: its events end with
     * [AgentsException.SocketClosed], as any other drop's do, and it can be opened again. An
     * opening since replaced, or a socket closed, is left alone.
     */
    fun drop(opening: Int, reason: String) {
        current?.takeIf { it.number == opening }?.lost?.complete(reason)
    }

    /**
     * Closes [ws], which [opening] decided is lost, and returns the drop its events end with.
     * Going away, rather than normally, so the router does not read it as the session ending.
     */
    @OptIn(ExperimentalCoroutinesApi::class) // getCompleted, read only once it has completed.
    private suspend fun letGo(ws: DefaultClientWebSocketSession, opening: Opening): AgentsException.SocketClosed {
        phase.compareAndSet(Phase.Connected, Phase.Idle)
        try {
            ws.close(CloseReason(CloseReason.Codes.GOING_AWAY, ""))
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // Already gone, which is what this wanted.
        }
        return AgentsException.SocketClosed(0, opening.lost.getCompleted()).also { dropped = it }
    }

    /**
     * Dials the socket with the headers held now, and what the router said if it refuses.
     *
     * Ktor opens the socket on the client's own scope and only waits for it here, so a caller
     * cancelled during the handshake stops waiting while the socket goes on opening, and once
     * open nothing would read or close it. So the dial is handed its own coroutine on the client,
     * and a socket it opens after the caller went away is closed, going away rather than
     * normally, as the caller may only have let go of the session.
     */
    private suspend fun connect(resuming: List<Pair<String, String>>, who: Backend.Identity?): DefaultClientWebSocketSession {
        val headers = backend.headers(who)
        val url = backend.socketUrl("v1", "agents", "sessions", sessionId, "events", query = query + resuming)
        val client = backend.http()
        val dialled = CompletableDeferred<DefaultClientWebSocketSession>()
        client.launch {
            val ws = try {
                Result.success(
                    client.webSocketSession(url) {
                        headers.forEach { (name, value) -> header(name, value) }
                        val bearer = headers["Authorization"]?.removePrefix("Bearer ").orEmpty()
                        if (bearer.isNotEmpty()) {
                            header("Sec-WebSocket-Protocol", "${Backend.WS_PROTOCOL}, ${Backend.WS_AUTH_PREFIX}$bearer")
                        }
                    },
                )
            } catch (_: CancellationException) {
                // Nothing cancels the dial but the client closing, whose engine then refuses with
                // a cancellation, which handed over as it is would look to the caller as if it
                // had been cancelled itself.
                Result.failure(closedClient())
            } catch (e: Throwable) {
                Result.failure(e)
            }
            if (!dialled.completeWith(ws)) ws.getOrNull()?.close(CloseReason(CloseReason.Codes.GOING_AWAY, ""))
        }.invokeOnCompletion { cause ->
            // A client already closed cancels the dial before it runs, which would leave the
            // caller waiting for a socket nobody opens.
            if (cause != null) dialled.completeExceptionally(closedClient())
        }
        return try {
            try {
                dialled.await()
            } catch (e: CancellationException) {
                // Given up on: the dial closes what it opens from now on. One that opened just as
                // the caller went away was handed over too late to be read, and is closed here.
                if (!dialled.completeExceptionally(e)) {
                    @OptIn(ExperimentalCoroutinesApi::class) // getCompleted, read only once it has completed.
                    val ws = runCatching { dialled.getCompleted() }.getOrNull()
                    ws?.let { client.launch { it.close(CloseReason(CloseReason.Codes.GOING_AWAY, "")) } }
                }
                throw e
            }
        } catch (e: HandshakeRefused) {
            throw e.failure
        } catch (e: IOException) {
            throw AgentsException.Transport(e)
        }
    }

    /**
     * Sends one command. Fails with [AgentsException.SocketClosed] if the socket is not open,
     * including one the network dropped.
     */
    @OptIn(ExperimentalCoroutinesApi::class) // getCompleted, read only once it has completed.
    suspend fun send(command: Command) {
        val ws = connection ?: throw AgentsException.SocketClosed(0, "the socket is not open")
        // Gone, ended or being opened again: the last connection may still take a frame into its
        // buffer for a moment, which would then be lost without a word.
        if (phase.get().let { it == Phase.Idle || it == Phase.Connecting || it == Phase.Ended }) {
            val why = dropped
            throw AgentsException.SocketClosed(why?.code ?: 0, why?.reason ?: "the socket is not open")
        }
        try {
            ws.send(Frame.Text(command.encode()))
        } catch (_: ClosedSendChannelException) {
            throw AgentsException.SocketClosed(0, "the socket is closed")
        } catch (_: CancellationException) {
            // OkHttp's engine closes the sending side with a cancellation once the router closes
            // the socket, even normally. One that is not the caller's own is that close, and must
            // not look to the caller as if it had been cancelled.
            currentCoroutineContext().ensureActive()
            val reason = ws.closeReason.takeIf { it.isCompleted }?.getCompleted()
            throw AgentsException.SocketClosed(reason?.code?.toInt() ?: 0, reason?.message ?: "the socket is closed")
        } catch (e: IOException) {
            // A connection that failed closes its sending side with what failed it, which is
            // then what sending throws: the same drop the events end with.
            throw AgentsException.SocketClosed(1006, e.message.orEmpty())
        }
    }

    /** Closes the socket with a normal closure. Safe to call more than once, and while it opens. */
    suspend fun close() {
        if (phase.getAndSet(Phase.Closed) == Phase.Closed) return
        connection?.close(CloseReason(CloseReason.Codes.NORMAL, ""))
    }

    /** [Ended] is a socket the router closed normally, which is not opened again. */
    private enum class Phase { Idle, Connecting, Connected, Ended, Closed }

    /** One opening of the socket, by its number, and why it was let go of once it is. */
    private class Opening(val number: Int) {
        val lost = CompletableDeferred<String>()

        /** When the router last sent anything on it, or when it opened. */
        @Volatile var lastRead: TimeMark = TimeSource.Monotonic.markNow()

        /** How often the router said its healthchecks come on it, once it said. */
        @Volatile var interval: Duration? = null
    }

    private companion object {
        /**
         * The closes that end a conversation normally: 1000, and 1005, which RFC 6455 reserves for a
         * close frame that carried no status code at all.
         */
        val normalCloses = setOf(CloseReason.Codes.NORMAL.code, 1005.toShort())

        /**
         * How many of the router's healthchecks may go by with nothing read before the socket is
         * taken for gone: one late healthcheck, or a frame slow to arrive, is not a dead connection.
         */
        const val HEALTHCHECKS_MISSED = 3

        /** How many healthcheck intervals with nothing read make a socket quiet. See [isQuiet]. */
        const val QUIET_AFTER = 1.5

        /** The shortest healthcheck interval taken as the router said it. */
        val HEALTHCHECK_FLOOR: Duration = 1.seconds

        /** The longest healthcheck interval taken as the router said it. */
        val HEALTHCHECK_CEILING: Duration = 5.minutes
    }
}

/**
 * Opens sockets on the app's client, keeping what the router said when it refuses one.
 *
 * Ktor hands a refused upgrade on as an exception that holds no response, so its status, body
 * and request id are read here, in OkHttp's `onFailure`, while the response is still open.
 * Redirects stay off, as in Ktor's own client: a handshake answered with one is refused.
 */
internal class Handshakes(client: OkHttpClient) : WebSocket.Factory {
    private val client = client.newBuilder().followRedirects(false).followSslRedirects(false).build()

    override fun newWebSocket(request: Request, listener: WebSocketListener): WebSocket =
        client.newWebSocket(request, Refusals(listener))
}

/** A handshake answered with something other than an upgrade, and the error it is. */
internal class HandshakeRefused(val failure: AgentsException.Http) : ProtocolException(failure.message)

private class Refusals(private val next: WebSocketListener) : WebSocketListener() {
    override fun onOpen(webSocket: WebSocket, response: Response) = next.onOpen(webSocket, response)

    override fun onMessage(webSocket: WebSocket, text: String) = next.onMessage(webSocket, text)

    override fun onMessage(webSocket: WebSocket, bytes: ByteString) = next.onMessage(webSocket, bytes)

    override fun onClosing(webSocket: WebSocket, code: Int, reason: String) = next.onClosing(webSocket, code, reason)

    override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = next.onClosed(webSocket, code, reason)

    override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
        if (response == null || response.code == 101) {
            next.onFailure(webSocket, t, response)
            return
        }
        val body = try {
            response.body.string()
        } catch (_: IOException) {
            ""
        }
        // Handed on without the response: given a 401 with one, Ktor reads it as an answer and
        // throws an exception of its own that says nothing.
        next.onFailure(webSocket, HandshakeRefused(refusal(response.code, body) { response.header(it) }), null)
    }
}
