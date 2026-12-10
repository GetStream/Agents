@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.core

import io.getstream.agents.android.core.generated.AddSessionToolsRequest
import io.getstream.agents.android.core.generated.CreateResponseRequest
import io.ktor.http.HttpMethod
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import kotlin.coroutines.CoroutineContext
import kotlin.io.encoding.Base64
import kotlin.random.Random
import kotlin.time.Clock
import kotlin.time.Duration
import kotlin.time.Duration.Companion.minutes
import kotlin.time.Duration.Companion.seconds
import kotlin.time.Instant
import kotlin.time.TimeMark
import kotlin.time.TimeSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** How many events a slow [AgentSession.events] collector may fall behind before the oldest go. */
private const val EVENT_BUFFER = 256

/** The wait before the second attempt to open a dropped socket again; the first is at once. */
private val FIRST_RETRY = 1.seconds

/** The code the router closes a resumable socket with when it goes down. */
private const val ROUTER_RESTARTING = 1012

/** What a connection lost with no close frame reads as, which RFC 6455 keeps from the wire. */
private const val CONNECTION_LOST = 1006

/** The longest wait between two attempts to open a dropped socket again. */
private val LAST_RETRY = 25.seconds

/**
 * How long a socket stays open to count as having worked, so that the next drop starts the waits
 * over, at once: one healthcheck interval. One dropped sooner is one more failure.
 */
private val STEADY_AFTER = 10.seconds

/**
 * How long after it was asked a question the router stopped answering on its way down is still
 * asked again: one asked longer ago, such as before the phone was put away, is no longer waited on.
 */
private val ASK_AGAIN_WITHIN = 5.minutes

/**
 * What every socket is opened with: to be resumable, and the router's healthchecks, without which
 * a connection that went away without a close reads as open.
 */
private val RESUMABLE = listOf("resumable" to "true", "healthcheck" to "true")

/**
 * A live conversation, as `StateFlow`s a screen can collect.
 *
 * The state is one immutable [Conversation], folded from the socket's events by a single read
 * loop, so a view never sees a transcript and a state that disagree. Collect [conversation]
 * with `collectAsStateWithLifecycle()` in Compose, or build your own view of it: everything a
 * screen needs is in it.
 *
 * The session owns a scope, and [close] ends it. It is not tied to a screen: an `AndroidX`
 * `ViewModel` that holds one and closes it in `onCleared` is the usual home.
 *
 * Always end one with [close], or let go of it with [detach] to leave the conversation running
 * for its other watchers. Nothing ends it for you: one that is dropped without either keeps its
 * socket open, opened again when it drops, and its scope running, and the
 * router counts it as watching the conversation, until the session ends or the process does.
 * Signing out, or setting another user, detaches it.
 *
 * One opened with [SessionOptions.watch] false has no socket: its turns go in through
 * [responses] and come back out of [Responses.items], and what needs the socket throws
 * [AgentsException.Configuration].
 */
public class AgentSession internal constructor(
    /** Where this conversation is held, and who is holding it. */
    public val backend: Backend,
    session: Session,
    tools: List<AgentTool>,
    context: CoroutineContext = Dispatchers.Default,
    watched: Boolean = true,
) {
    private val scope = CoroutineScope(SupervisorJob() + context)
    private val socket = if (!watched) null else SessionSocket(
        backend,
        session.id,
        // Decisions arrive several times a second and are for somebody watching a call, not
        // for an app holding one.
        listOf("decisions" to "false"),
    )
    /** The tools whose calls are answered here, by name. */
    private val tools = ConcurrentHashMap(tools.associateBy { it.name })
    /**
     * The tools whose adding or removing got neither a 2xx nor a 4xx, such as no answer, so the
     * router may or may not offer them. Read and written holding [changing].
     */
    private val unsettled = mutableSetOf<String>()
    /** Held through a change of tools, so that one runs at a time, in the order they were asked for. */
    private val changing = Mutex()
    private val running = ConcurrentHashMap<String, Job>()
    /**
     * The calls answered or run here, each claimed before its answer is sent, so a call answered
     * twice, by id or as shown, is answered once, and one the router sends again is not asked
     * about or run again.
     */
    private val answered = ConcurrentHashMap.newKeySet<String>()
    /** Calls allowed from the conversation without their arguments, run once the router sends them. */
    private val allowedShown = ConcurrentHashMap.newKeySet<String>()
    /** The calls the router cancelled, which an answer must not run. */
    private val cancelled = ConcurrentHashMap.newKeySet<String>()
    /**
     * Where the session is in its life. It starts once, unless opening its socket failed, and
     * once closed, or once its socket ended, it stays closed. A socket that
     * drops is reconnecting until it is open again. Read and written holding [lifecycle], and
     * [connected] beside it, so a close racing a start never leaves the session showing it is
     * connected.
     */
    private var phase = Phase.Idle

    /**
     * Where the conversation had got to, as the router numbers the frames of a socket that can be
     * resumed: what one that dropped carries on from.
     */
    @Volatile private var cursor = ""

    /** The question asked last through [responses], which a socket carrying on asks the router about. */
    @Volatile private var awaiting: Awaiting? = null

    /**
     * The question being asked again, which closing waits for before it stops the session: the
     * router carries an ended conversation on when it is asked something. Set holding [lifecycle].
     */
    @Volatile private var askingAgain: Job? = null

    /**
     * Results of this session's tools, a declined call's included, by call id, kept until the
     * router says the call settled (`tool_call.finished` or `tool_ran`) or cancels it. A result
     * sent on a socket that was dropping is lost with it, and the router never sends again a call
     * it sent before the cursor, so every one kept is sent again on the socket that carries on.
     * The router takes one result per call, and says a second one is ignored. Oldest first, and
     * no more than [EVENT_BUFFER], in case a router never says. Held with [lifecycle].
     */
    private val kept = LinkedHashMap<String, Command.ToolResult>()

    /**
     * The device's network and the app's state, watched while a session is followed when the
     * client was given a `Context`: what lets its socket go, and holds an attempt to open it again
     * until one could get through. Held with [lifecycle].
     */
    private var watch: DeviceWatch? = null

    /** The opening of the socket followed, which a socket let go of here is let go of for. Held with [lifecycle]. */
    private var opening = 0

    /** When the socket followed opened: how long it stayed open says whether it was working. */
    @Volatile private var openedAt: TimeMark? = null

    /**
     * The wait before the next attempt to open a dropped socket again, kept from one drop to the
     * next and started over only after a socket that stayed open [STEADY_AFTER], so a router that
     * takes the socket and closes it at once is asked again less and less often. Only the read
     * loop uses it.
     */
    private var retryWait = Duration.ZERO

    /** The read loop, which closing waits for, so that no attempt to reopen the socket outlives it. */
    @Volatile private var following: Job? = null

    /** Whether [close] or [delete] has ended the session, after which [close] does nothing. Held with [lifecycle]. */
    private var closing = false
    private val lifecycle = Any()

    /** Seeded with whether the session was opened on its call, which `joined` then follows. */
    private val state = MutableStateFlow(Conversation().onCall(session.callId.isNotEmpty()))
    private val connected = MutableStateFlow(false)
    private val stoppedBy = MutableStateFlow<AgentsException?>(null)
    /** Whether this has stopped following the conversation, which one never started has not. */
    private val hasStopped = MutableStateFlow(false)
    private val held = MutableStateFlow<List<ToolApprovalRequest>>(emptyList())
    /** Each collector of [events], with the events it has yet to take, until it stops or falls behind. */
    private val readers = ConcurrentHashMap.newKeySet<Channel<AgentEvent>>()

    /** Whether the conversation is still followed here, so [events] has more to come. Held with [readers]. */
    private var reading = true
    private val broadcast = MutableSharedFlow<AgentEvent>(
        extraBufferCapacity = EVENT_BUFFER,
        onBufferOverflow = BufferOverflow.DROP_OLDEST,
    )

    /** What the call's camera showed lately while it is on, which answers the router's request for frames. */
    @InternalAgentsApi
    @Volatile
    public var cameraFrames: CameraFrames? = null

    /** The session the router opened, as [update] last left it. */
    @Volatile public var session: Session = session
        private set

    /** What the router holds this session by, which is what addresses it and its socket. */
    public val id: String get() = session.id

    /** The transcript and what the agent is doing. */
    public val conversation: StateFlow<Conversation> = state.asStateFlow()

    /**
     * Whether the agent is on the session's call: voice started here or on another device, and not
     * stopped since. [session]'s `callId` says only what this device last heard from a request.
     * Observe it as [conversation]'s [Conversation.isOnCall].
     */
    public val isOnCall: Boolean get() = state.value.isOnCall

    /**
     * Whether the socket is carrying the conversation. False while a socket that
     * dropped is opened again, when [failure] is still null.
     */
    public val isConnected: StateFlow<Boolean> = connected.asStateFlow()

    /**
     * Why the socket stopped for good, or null. A conversation that ended normally has none, and
     * nor does the socket while it is opened again.
     */
    public val failure: StateFlow<AgentsException?> = stoppedBy.asStateFlow()

    /** Calls of tools that ask first, waiting for the person to answer with [decide], oldest first. */
    public val approvals: StateFlow<List<ToolApprovalRequest>> = held.asStateFlow()

    /**
     * Calls [handler] with every event of [kind], such as [AgentEvent.Kind.ToolCallFinished], on
     * the session's scope until the returned job is cancelled or the session closes. It is
     * subscribed before this returns, so it misses nothing sent after.
     *
     * A handler that throws, an `Error` such as `TODO()`'s included, is not called again for that
     * event, and goes on hearing the next ones: the type of what it threw is written to logcat,
     * tagged `StreamAgents`, and neither stops the session nor crashes the app. So does a
     * `CancellationException` of the handler's own, such as the one `withTimeout` throws:
     * only cancelling the returned job, or closing the session, ends the subscription. Catch inside
     * the handler to deal with a failure yourself, or to see its stack trace.
     */
    public fun on(kind: AgentEvent.Kind, handler: suspend (AgentEvent) -> Unit): Job =
        scope.launch(start = CoroutineStart.UNDISPATCHED) {
            broadcast.filter { it.kind == kind }.collect { event ->
                try {
                    handler(event)
                } catch (e: Throwable) {
                    // Cancelled itself, which is the job or the session ending, this ends it. A
                    // cancellation the handler raised, such as a timeout of its own, is its failure.
                    currentCoroutineContext().ensureActive()
                    // The session's scope has no handler of its own, so a throw left to escape
                    // here would reach the thread's and crash the app over one handler's mistake.
                    warn("a handler of ${kind.wire} events threw, and goes on hearing them (${described(e)})")
                }
            }
        }

    /**
     * The session's turns: asking, reading back and rewinding. What is asked here shows in
     * [conversation] at once, and the reply streams into it; a question the router refused, or
     * one that never left the device, is taken back out.
     */
    public val responses: Responses = Responses(
        backend,
        session.id,
        asked = { text -> UUID.randomUUID().toString().also { id -> state.update { it.asked(id, text).copy(failure = null) } } },
        takeBack = { id -> state.update { it.takenBack(id) } },
        asking = { requestId, again -> awaiting = Awaiting(requestId, Clock.System.now(), again) },
    )

    /**
     * Every event as it arrives, for a caller building on more than [conversation] holds.
     *
     * Each collector gets its own copy from the moment it starts collecting; nothing is
     * replayed. A collector that falls 256 events behind reads the ones it holds, in order, and
     * then throws [AgentsException.FellBehind], rather than going on with a hole in it or
     * stalling the socket: the session goes on, and collecting again reads what comes next. Tool
     * calls are answered here whether or not anybody is collecting. It completes when the
     * session stops being followed here: it ended, was closed or let go of, or its socket stopped
     * for good. Collected after that, it completes at once. Collecting carries on across the socket being
     * opened again, whose [AgentEvent.Kind.Resumed] says what it missed.
     */
    public fun events(): Flow<AgentEvent> = flow {
        val held = Channel<AgentEvent>(EVENT_BUFFER)
        synchronized(readers) { if (reading) readers += held else held.close() }
        try {
            for (event in held) emit(event)
        } finally {
            readers -= held
            held.cancel()
        }
    }

    /**
     * Opens the socket and starts following the conversation. Doing this twice does nothing, and
     * so does doing it after [close]. One whose socket failed to open can be started again.
     *
     * A socket that drops once open is opened again by itself, carrying on after the last event it
     * read, one gone quiet included: it asks for the router's healthchecks, and once one has come,
     * three of their intervals with nothing read is a lost connection. It is tried, as
     * [isConnected] shows, until it opens, the router refuses it for good, which [failure] says,
     * or the session is closed or let go of. One closed normally is the session ending, and is
     * not. A call's socket is not opened again once the router closes it on its way down, which
     * [failure] says, nor once the call ended while it was away: each attempt looks the session
     * up first. Whether a session is on a call is decided as its socket first opens.
     *
     * The calls that return an [AgentSession] have already called it, but [Sessions.attach]
     * with `start = false`.
     */
    public suspend fun start() {
        val socket = held()
        synchronized(lifecycle) {
            if (phase != Phase.Idle) return
            phase = Phase.Connecting
            // Before the socket opens, so a change of user while it opens lets go of it too.
            backend.following(this)
        }
        // Whether it is on a call is decided now: a text session moved onto one later keeps the
        // rules of one in writing, as its conversation outlives the call.
        val call = session.callId.isNotEmpty()
        // Watched from before the socket opens, so nothing the device says meanwhile is missed.
        watching()
        val events = try {
            socket.open(RESUMABLE)
        } catch (e: Throwable) {
            // Nothing was opened, so it can be started again, unless it was closed meanwhile.
            synchronized(lifecycle) { if (phase == Phase.Connecting) phase = Phase.Idle }
            backend.left(this)
            unwatch()
            throw e
        }
        synchronized(lifecycle) {
            // Closed while the socket was opening, which closed what it opened.
            if (phase != Phase.Connecting) return
            phase = Phase.Connected
            connected.value = true
            opening = socket.openings
        }
        openedAt = TimeSource.Monotonic.markNow()
        letGoIfAway()
        following = scope.launch { follow(events, call) }
    }

    /** Abandons the reply in flight, or stops the request named. */
    public suspend fun interrupt(requestId: String = "") {
        held().send(Command.Interrupt(requestId))
    }

    /**
     * Answers a call waiting in [approvals].
     *
     * Allowed, the tool runs and its result goes back as it would have. Declined, it never runs:
     * the model is told the person declined, and the call's step shows [summary]. A call that
     * is not waiting is left alone, so answering twice does nothing; one the conversation shows
     * waiting that this session was never asked is answered with a [ShownToolCall]. If the answer
     * cannot be sent, the call waits again, unless the router cancelled it meanwhile or the
     * session was closed, let go of or ended.
     */
    public suspend fun decide(toolCallId: String, allowed: Boolean, summary: String = "") {
        // A conversation nothing is watching has nowhere to send the answer.
        held()
        if (toolCallId in cancelled || held.value.none { it.id == toolCallId } || !answered.add(toolCallId)) return
        decideHeld(toolCallId, allowed, summary)
    }

    /**
     * Answers the call claimed in [answered] if it is waiting in [approvals], and says whether it
     * was. If the answer cannot be sent, its claim is let go and the call waits again, unless the
     * router cancelled it meanwhile or the session no longer runs.
     */
    private suspend fun decideHeld(toolCallId: String, allowed: Boolean, summary: String): Boolean {
        val socket = held()
        var index = -1
        var request: ToolApprovalRequest? = null
        held.update { waiting ->
            index = waiting.indexOfFirst { it.id == toolCallId }
            request = waiting.getOrNull(index)
            if (index < 0) waiting else waiting.filterIndexed { i, _ -> i != index }
        }
        val decided = request ?: return false
        val call = decided.call
        try {
            socket.send(Command.ToolApproval(call.id, allowed, summary, call.requestId, call.turnId))
        } catch (e: Exception) {
            // Cancelled, the answer is taken as not sent, since a call left claimed can never be
            // answered again. One the router cancelled meanwhile does not wait again: the cancel
            // is remembered before it is taken out of the calls waiting, so it is either seen
            // here or takes the call out after it is put back.
            if (e !is AgentsException && e !is CancellationException) throw e
            // Only while the session still runs: closing it, letting go of it or its ending
            // emptied the calls waiting, and one put back after would wait where nothing can
            // answer it. Decided holding [lifecycle], which the session leaves running under
            // before it empties them.
            synchronized(lifecycle) {
                if (phase == Phase.Connected || phase == Phase.Reconnecting) {
                    held.update { it.toMutableList().apply { add(minOf(index, size), decided) } }
                }
            }
            if (call.id in cancelled) held.update { waiting -> waiting.filterNot { it.id == call.id } }
            answered -= call.id
            throw e
        }
        if (allowed) {
            run(call, decided.tool)
        } else {
            deliver(Command.ToolResult(call.id, error = "The person declined this call.", requestId = call.requestId, turnId = call.turnId))
        }
        return true
    }

    /**
     * Answers a call the conversation shows waiting for the person, such as an approval card
     * restored from the channel after the session was carried on or the app restarted, which this
     * session's socket was never asked. A call waiting in [approvals] is answered as [decide] by
     * id answers it.
     *
     * The router settles a client call only with its result, so a declined one is told the person
     * declined, and an allowed one of this session's tools runs here. One whose arguments the
     * conversation left out runs when the router sends the call, which it does to a session that
     * attaches while the call waits. An allowed call of a tool this session lacks is left to
     * whoever has it. A call answered or run here before is left alone, so answering twice does
     * nothing, and so is one the router cancelled; one answered here is neither asked about nor
     * run again when the router sends it. If the answer cannot be sent, it can be answered again.
     *
     * Read [call] with [shownToolCall], which takes it only from a reply the agent wrote and only
     * from a step still `awaiting_approval` that asks this person: anybody in the channel can post
     * a message carrying a step, and an allowed call runs here with the arguments it shows. A call
     * built any other way must have been checked the same way.
     *
     * Only the agent's own reply asks for a tool: a call whose [ShownToolCall.writtenBy] is not the
     * session's agent, [Session.agentId], is refused with [AgentsException.Configuration], and so
     * is one whose [ShownToolCall.targetUserId] names another person than the user
     * [StreamAgents.setUser] set.
     */
    public suspend fun decide(call: ShownToolCall, allowed: Boolean, summary: String = "") {
        val socket = held()
        val agentId = session.agentId
        if (agentId.isEmpty() || call.writtenBy != agentId) {
            throw AgentsException.Configuration(
                "tool call ${call.id} is shown on a message ${call.writtenBy.ifEmpty { "nobody" }} wrote, not on the " +
                    "agent's reply: only the agent asks for a tool",
            )
        }
        val userId = backend.user?.id.orEmpty()
        if (call.targetUserId.isNotEmpty() && call.targetUserId != userId) {
            throw AgentsException.Configuration(
                "tool call ${call.id} waits for ${call.targetUserId}, whose it is to answer, not ${userId.ifEmpty { "a user not set" }}",
            )
        }
        if (call.id in cancelled || !answered.add(call.id)) return
        if (decideHeld(call.id, allowed, summary) || call.id in cancelled) return
        try {
            socket.send(Command.ToolApproval(call.id, allowed, summary, call.requestId, call.turnId))
        } catch (e: Exception) {
            if (e !is AgentsException && e !is CancellationException) throw e
            answered -= call.id
            throw e
        }
        val tool = tools[call.name]
        when {
            !allowed -> deliver(
                Command.ToolResult(call.id, error = "The person declined this call.", requestId = call.requestId, turnId = call.turnId),
            )
            tool == null -> Unit
            call.arguments == null -> allowedShown.add(call.id)
            else -> run(AgentEvent.ToolCall(call.id, call.name, call.arguments, call.requestId, call.turnId), tool)
        }
    }

    /**
     * Declines the sign-in that a call of one of the agent's connectors waits for, whose step in
     * the conversation is `awaiting_authorization`. The router answers the call itself, so it
     * runs nothing and the agent is told the person did not connect. A call that is not waiting
     * is left alone.
     */
    public suspend fun declineLogin(toolCallId: String) {
        held().send(Command.ToolApproval(toolCallId, allowed = false))
    }

    /** Puts the agent on the session's call, `agent:<session id>`. See [Sessions.startVoice]. */
    public suspend fun startVoice(): Session {
        val reports = state.value.onCallReports
        return took(Sessions(backend).startVoice(session.id), askedAfter = reports)
    }

    /** Takes the agent off the call and carries on in writing. See [Sessions.stopVoice]. */
    public suspend fun stopVoice(): Session {
        val reports = state.value.onCallReports
        return took(Sessions(backend).stopVoice(session.id), askedAfter = reports)
    }

    /** Renames this conversation or relabels it, and returns it as it now is. See [Sessions.update]. */
    public suspend fun update(
        title: String? = null,
        description: String? = null,
        custom: JsonObject? = null,
        pinned: Boolean? = null,
    ): Session {
        val reports = state.value.onCallReports
        return took(Sessions(backend).update(session.id, title, description, custom, pinned), askedAfter = reports)
    }

    /**
     * Holds [answer], the session as the router answered a request sent when the socket had said
     * [askedAfter] times whether the agent is on the call, and what it says of the call, unless a
     * `joined` read since says so more lately.
     */
    private fun took(answer: Session, askedAfter: Int): Session {
        session = answer
        state.update { it.onCall(it.isOnCall(answering = answer.callId, askedAfter = askedAfter)) }
        return answer
    }

    /** Pins this conversation, and returns it with its [Session.pinnedAt]. See [Sessions.pin]. */
    public suspend fun pin(): Session = update(pinned = true)

    /** Unpins this conversation. See [Sessions.unpin]. */
    public suspend fun unpin(): Session = update(pinned = false)

    /**
     * Continues this conversation as a new session, leaving this one as it was.
     *
     * Follow the fork with [Sessions.attach].
     */
    public suspend fun fork(options: ForkOptions = ForkOptions()): Session =
        Sessions(backend).fork(session.id, options)

    /**
     * Gives the agent more of your tools while the conversation runs, such as the ones a card
     * shown in it brings. Their calls are answered here, as those of the tools the session was
     * opened with are, and they are this session's alone.
     *
     * The router waits for the reply in progress, and every call it made, to finish, and the
     * model is offered the tools from the next turn. So never call this from inside one of this
     * session's tools: it waits for that call. A tool named as one this session already has is
     * refused with a 409: to change one, [removeTool] it first, so that no call of it runs half
     * under each. Only the kind of caller that opened the session may change its tools (403
     * otherwise), a name the agent has of its own, such as a connector's tool, is a 409, and a
     * speech-to-speech model whose tools are fixed when it opens is a 400.
     *
     * Only a 4xx is the router refusing them. A request that gets no answer, or any other status,
     * such as a gateway's 502 after the router added them, may or may not have added them, so
     * their calls are still answered here until adding or removing the name again settles it.
     */
    public suspend fun addTools(tools: List<AgentTool>) {
        // A conversation nothing is watching has nowhere to be asked for a call.
        held()
        if (tools.isEmpty()) return
        changing.withLock {
            // A name left unsettled may or may not be the router's: it is withdrawn first, so
            // the router and this session agree on which tool it is.
            for (tool in tools) {
                if (tool.name in unsettled) withdraw(tool.name)
            }
            // Answered from before the router says they are added: the next turn can call one
            // while that answer is still on its way here. A name already answered here keeps
            // its handler, since the router refuses to add it again.
            val added = tools.filter { this.tools.putIfAbsent(it.name, it) == null }
            try {
                backend.send<Unit>(
                    HttpMethod.Post,
                    listOf("v1", "agents", "sessions", id, "tools"),
                    answer = null,
                    body = wire.encodeToString(AddSessionToolsRequest.serializer(), AddSessionToolsRequest(tools.map { it.schema })),
                    once = true,
                )
            } catch (e: Throwable) {
                if (e is AgentsException.Http && e.status in 400..499) {
                    // Refused, so the router offers none of them.
                    added.forEach { this.tools.remove(it.name) }
                } else {
                    // No answer, cancelled waiting for one included, or another status, such as a
                    // gateway's 502 after the router added them: whether the router offers them
                    // is unknown, so they stay answered until a later add or remove of the name
                    // settles it.
                    unsettled += added.map { it.name }
                }
                throw e
            }
        }
    }

    /**
     * Withdraws one of your tools, one the session was opened with or one [addTools] gave it.
     * The router waits for the reply in progress, and every call it made, to finish, as
     * [addTools] does, so once this returns no call of the tool can still arrive and its handler
     * goes; never call it from inside one of this session's tools. A name this session has no
     * tool by is a 404. A name withdrawn can be added again, with another handler.
     *
     * Only a 4xx is the router refusing, which leaves the tool as it was. A request that gets no
     * answer, or any other status, such as a gateway's 502 after the router withdrew it, may or
     * may not have withdrawn it, so its calls are still answered here until removing or adding
     * the name again settles it.
     */
    public suspend fun removeTool(name: String) {
        held()
        changing.withLock { withdraw(name) }
    }

    /**
     * Stops the session and closes the socket. Safe to call more than once: the calls after the
     * first do nothing. What it recorded and remembered is kept; [delete] takes it away, and
     * [detach] lets go of it without stopping it.
     *
     * Everything here is let go of first, whatever happens next: the socket, the scope, the
     * [on] handlers and the tool calls still running. Then the router is told, over the socket
     * while it is carrying the conversation, and over HTTP when it is not, such as before
     * [start], while it starts or is opened again, after [detach], or once the socket stopped.
     * A socket the router has sent nothing on for one and a half of its healthcheck intervals, a
     * healthcheck missed, may be gone unnoticed, so the router is told over both.
     * A question being asked again once the socket was, and an attempt to open it again, are
     * over first, since the router carries an ended conversation on when it is asked something
     * or watched again. Telling it is a best
     * effort: offline, or with the router refusing, this still returns, the failure is written to
     * logcat, and the router ends the session once nobody has watched it for a while.
     */
    public suspend fun close() {
        val was = synchronized(lifecycle) {
            if (closing) return
            closing = true
            // Before anything is awaited, so that a start under way does not go on to connect.
            phase.also { if (it != Phase.Closed) phase = Phase.Closing }
        }
        // Not cancellable, so a caller that goes away while closing still lets go of all of it.
        val told = withContext(NonCancellable) {
            askingAgain?.join()
            // A socket the router has missed a healthcheck on may be gone without anything here
            // having heard: a close sent on it would be taken without ever arriving, so the
            // session is stopped over HTTP as well. Should the close arrive after all, the router
            // answers that stop with a 404, which is not warned about below.
            val quiet = socket?.isQuiet == true
            val sent = socket != null && was == Phase.Connected && try {
                socket.send(Command.Close)
                !quiet
            } catch (_: Exception) {
                false
            }
            end()
            following?.join()
            sent
        }
        if (told) return
        try {
            Sessions(backend).close(session.id)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // A 404 is a session already gone, which is what closing wanted; anything else leaves
            // it to the router's own timeout, as nothing here watches it any more.
            if (!(e is AgentsException.Http && e.status == 404)) {
                warn("session ${session.id} was let go of, but the router could not be told to stop it (${described(e)})")
            }
        }
    }

    /**
     * Stops following the conversation and closes the socket, leaving the session running for
     * whoever else follows it, such as a call's screen following a conversation a chat holds.
     * Calls of this session's tools still running here are stopped, as nothing could answer them.
     * Safe to call more than once, and after [close].
     *
     * Nothing here follows it again: [Sessions.attach] it to. [conversation] keeps the state
     * it last had rather than [Conversation.State.Ended], because the conversation goes on; the
     * router ends it once nobody has watched it for a while.
     */
    public suspend fun detach() {
        // Before anything is awaited, so that a start under way does not go on to connect.
        synchronized(lifecycle) { if (phase != Phase.Closed) phase = Phase.Closing }
        // Not cancellable, so a caller that goes away while detaching still lets go of all of it.
        withContext(NonCancellable) { release() }
    }

    /** Deletes this conversation and closes the socket. See [Sessions.delete]. */
    public suspend fun delete() {
        Sessions(backend).delete(session.id)
        synchronized(lifecycle) { closing = true }
        end()
    }

    /**
     * Asks the router to withdraw a tool, and lets its handler go once it has. For a name left
     * unsettled, the router having no tool by it settles it as well.
     */
    private suspend fun withdraw(name: String) {
        try {
            backend.send<Unit>(HttpMethod.Delete, listOf("v1", "agents", "sessions", id, "tools", name), answer = null, once = true)
        } catch (e: Throwable) {
            val status = (e as? AgentsException.Http)?.status
            if (status != 404 || name !in unsettled) {
                // Any other 4xx is the router refusing, which changes nothing. No answer, cancelled
                // waiting for one included, or another status, such as a gateway's 502 after the
                // router withdrew it: the router may still offer it, so its calls stay answered
                // until a later remove or add of the name settles it.
                if (status !in 400..499) unsettled += name
                throw e
            }
        }
        tools.remove(name)
        unsettled.remove(name)
    }

    /**
     * The socket, or what to do instead of it: a conversation opened with
     * [SessionOptions.watch] false has none, and nothing is watching it to send to.
     */
    private fun held(): SessionSocket = socket ?: throw AgentsException.Configuration(
        "this conversation is not being watched, so there is nothing to send to: open it " +
            "without watch = false, or use responses.create() and read the turn back through " +
            "responses.items()",
    )

    /**
     * Waits until this stops following the conversation, and says why: null for a session that
     * ended, was closed or was let go of, or the failure of a socket that dropped. One that has not
     * started following it yet has not stopped, and is waited for. A `left` event
     * is not this: the router sends one whenever the agent moves between a call and writing, and
     * the socket stays open; a session that ends closes it.
     */
    @InternalAgentsApi
    public suspend fun awaitStop(): AgentsException? {
        hasStopped.first { it }
        return stoppedBy.value
    }

    private suspend fun end() {
        release()
        state.update { it.copy(state = Conversation.State.Ended) }
    }

    /** Lets go of the socket and of everything running here, leaving the conversation as it was. */
    private suspend fun release() {
        synchronized(lifecycle) {
            phase = Phase.Closed
            connected.value = false
        }
        backend.left(this)
        unwatch()
        hasStopped.value = true
        finishReaders()
        // The collector first: the socket's flow completes once it is closed, and the collector
        // would then mark the conversation ended, which a detached one is not.
        scope.cancel()
        socket?.close()
        held.value = emptyList()
        synchronized(lifecycle) { kept.clear() }
    }

    /**
     * Reads the socket until it ends, keeping [cursor] at its last frame, and opens it again after
     * it if it drops without the session ending: a call's not once the router closes it on its way
     * down, which took the call with it, and a watch on the next router would carry the
     * conversation on in writing.
     */
    private suspend fun follow(first: Flow<AgentEvent>, call: Boolean) {
        var events = first
        var reconnected = false
        while (true) {
            try {
                events.collect { read(it, reconnected) }
                // The router closed it normally, which is how it says the session ended.
                return stopped(null)
            } catch (e: AgentsException.SocketClosed) {
                // The reason of a close the router sent, or of a drop decided here (0), says why. A
                // connection lost with none has only the transport's message, which can name the
                // router's host, so its code goes alone.
                val why = e.reason.takeIf { e.code != CONNECTION_LOST && it.isNotEmpty() }
                info("session ${session.id}: socket dropped (${e.code}${why?.let { ": $it" }.orEmpty()})")
                if (call && e.code == ROUTER_RESTARTING) return stopped(e)
                events = reconnect(call) ?: return
                reconnected = true
            } catch (e: AgentsException) {
                return stopped(e)
            } catch (e: CancellationException) {
                // Closed or let go of here, which says nothing went wrong.
                throw e
            } catch (e: Exception) {
                // Anything else the socket ended with, which nothing here can carry on from, is
                // published as the one failure type, not left to end the session unseen.
                return stopped(AgentsException.reporting(e))
            }
        }
    }

    /**
     * Takes one event of a socket. The `resumed` a first socket starts with only says where its
     * frames start, so it is not handed on; a reconnected one's says what the socket missed.
     */
    private suspend fun read(event: AgentEvent, reconnected: Boolean) {
        val resumed = event.kind == AgentEvent.Kind.Resumed
        // A reconnected socket's `resumed` names the newest frame, and the ones the socket missed
        // follow it: its cursor is taken only when they are not coming, so a drop before they are
        // read asks for them again.
        val at = event.string("cursor")
        if (at.isNotEmpty() && (!resumed || !reconnected || event.missedSome)) cursor = at
        if (resumed && !reconnected) return
        if (resumed) info("session ${session.id}: resumed, complete=${!event.missedSome}")
        apply(event)
        if (resumed && event.missedSome) readOnCall()
        // Before the frames after it, which answer the question if it is asked.
        if (resumed) askAgain(event)
    }

    /**
     * Reads the session again after a socket resumed without some of the frames it missed, one of
     * which may have been a `joined` saying voice stopped or started on another device, and takes
     * from it whether the agent is on the call, unless a `joined` read since says so more lately.
     * Not read, as with no network, it stays as it was until the next `joined`.
     */
    private fun readOnCall() {
        val reports = state.value.onCallReports
        synchronized(lifecycle) {
            if (closing) return
            scope.launch {
                val now = try {
                    Sessions(backend).get(session.id)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    return@launch
                }
                state.update { it.onCall(it.isOnCall(answering = now.callId, askedAfter = reports)) }
            }
        }
    }

    /**
     * Opens the socket again after the last frame read, now that it dropped without the session
     * ending, and returns its events: null once there is nothing more to follow, because the
     * router refused it for good, which stops following the conversation, or the session was
     * closed or let go of. A refusal of a token that expired was tried once more with a fresh one,
     * and a rate limit, a 5xx or no answer at all are tried again. The waits between attempts grow,
     * from [FIRST_RETRY] to [LAST_RETRY], each cut to a random point in its second half, and
     * carry on from one drop to the next: only a socket that stayed open [STEADY_AFTER] starts
     * them over, with the first attempt at once. With the device watched, no attempt is made while the
     * network is gone or the app is in the background, unless a call keeps it running, and
     * either coming back cuts the wait short.
     *
     * Meanwhile nothing is let go: collectors of [events] keep collecting, calls waiting for the
     * person keep waiting, and tools running keep running, what they return sent once it is back.
     * Every result the router has not said it settled is sent again on the socket that opens.
     */
    private suspend fun reconnect(call: Boolean): Flow<AgentEvent>? {
        val socket = held()
        synchronized(lifecycle) {
            if (phase != Phase.Connected) return null
            phase = Phase.Reconnecting
            connected.value = false
        }
        val recovery = synchronized(lifecycle) { watch?.recovery }
        // A socket that stayed open a while was working, so this starts over from no failures,
        // at once. One dropped soon after it opened is one more failure, and waits longer.
        if (openedAt?.let { it.elapsedNow() >= STEADY_AFTER } != false) retryWait = Duration.ZERO
        var attempt = 0
        while (true) {
            attempt++
            // Somewhere in the second half of the wait, so phones a restart dropped together
            // don't all ask again at the same moment.
            val pause = retryWait * Random.nextDouble(0.5, 1.0)
            info("session ${session.id}: reconnect attempt $attempt in ${pause.inWholeMilliseconds} ms")
            if (recovery == null) delay(pause) else recovery.pause(pause)
            // None while the network is gone or the app is in the background, unless a call keeps
            // it running: the first after either is back is at once.
            if (recovery?.mayTry(onCall) == false) {
                info("session ${session.id}: reconnect held until the network or the app is back")
            }
            recovery?.untilMayTry { onCall }
            retryWait = (retryWait * 2).coerceIn(FIRST_RETRY, LAST_RETRY)
            if (call) {
                // A call that ended while its socket was away, as when the agent left it, is
                // followed no further: a watch would carry the conversation on in writing.
                val now = try {
                    Sessions(backend).get(session.id)
                } catch (e: AgentsException.Http) {
                    // Who is asking or what the session is, which the router would say again.
                    if (e.status in 400..499 && e.status != 429) return gaveUp(e)
                    continue
                } catch (e: AgentsException.Configuration) {
                    // Nobody to act for any more, as after signing out: no attempt would get through.
                    return gaveUp(e)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    continue
                }
                if (now.state == Session.State.Ended) {
                    if (synchronized(lifecycle) { phase == Phase.Reconnecting }) stopped(null)
                    return null
                }
            }
            val events = try {
                socket.open(resuming())
            } catch (e: AgentsException.Http) {
                // Who is asking or what the session is, which the router would say again.
                if (e.status in 400..499 && e.status != 429) return gaveUp(e)
                info("session ${session.id}: reconnect attempt $attempt failed (HTTP ${e.status})")
                continue
            } catch (e: AgentsException.Configuration) {
                // Nobody to act for any more, or closed meanwhile: no attempt would get through.
                return gaveUp(e)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // No answer at all, or no token to be had, such as with no network: tried again.
                // The type only: a message can name the host.
                info("session ${session.id}: reconnect attempt $attempt failed (${e::class.java.simpleName})")
                continue
            }
            val again = synchronized(lifecycle) {
                // Closed or let go of while it was opened, which closed what it opened.
                if (phase != Phase.Reconnecting) return null
                phase = Phase.Connected
                connected.value = true
                opening = socket.openings
                kept.values.toList()
            }
            openedAt = TimeSource.Monotonic.markNow()
            letGoIfAway()
            again.forEach { send(it) }
            return events
        }
    }

    /**
     * Whether the session is on a call now, which keeps its socket in the background and lets it
     * be opened again there: it has moved onto one, and no `joined` has said since that the
     * agent left it, as when voice stopped here or on another device ([isOnCall]). Unlike what
     * [start] decides once, this follows the call as it goes.
     */
    internal val onCall: Boolean get() = session.callId.isNotEmpty() && state.value.isOnCall

    /**
     * Lets go of a socket that just opened when the app went to the background while it was
     * opening and its grace period there is over: nothing would read it. It is opened again once
     * the app is back.
     */
    private fun letGoIfAway() {
        val recovery = synchronized(lifecycle) { watch?.recovery } ?: return
        if (recovery.letsGoOnOpening(onCall)) lost("the app is in the background")
    }

    /**
     * Watches the device's network and the app's state for this session, when the client was given a `Context`. Made
     * holding [lifecycle] and started after, so a session let go of meanwhile stops it first, and
     * a watch stopped before it started never starts.
     */
    private fun watching() {
        val context = backend.appContext ?: return
        val started = synchronized(lifecycle) {
            if (watch != null || phase != Phase.Connecting) return
            DeviceWatch(context, Recovery(), onCall = { onCall }, lost = ::lost).also { watch = it }
        }
        started.start()
    }

    /** Stops watching the device for this session. */
    private fun unwatch() {
        synchronized(lifecycle) { watch.also { watch = null } }?.stop()
    }

    /**
     * Lets the socket go as lost, as the device's network or the app's state says it can carry
     * nothing more, so that it is opened again once one could get through. Only a socket carrying the conversation now:
     * one being opened, or opened again, is left to that.
     */
    private fun lost(reason: String) {
        val socket = socket ?: return
        val open = synchronized(lifecycle) {
            if (phase != Phase.Connected) return
            opening
        }
        info("session ${session.id}: letting the socket go, as $reason")
        socket.drop(open, reason)
    }

    /** What the socket is opened again with: after the last frame read, asking after the question waited on. */
    private fun resuming(): List<Pair<String, String>> = buildList {
        addAll(RESUMABLE)
        cursor.takeIf { it.isNotEmpty() }?.let { add("cursor" to it) }
        awaiting?.let { add("request_id" to it.requestId) }
    }

    /** Stops following the conversation over [error], unless it was closed or let go of meanwhile. */
    private fun gaveUp(error: AgentsException): Flow<AgentEvent>? {
        warn(
            "session ${session.id}: stopped reconnecting, " + when (error) {
                is AgentsException.Http -> "the router refused it (HTTP ${error.status})"
                else -> "no attempt could get through (${error::class.java.simpleName})"
            },
        )
        if (synchronized(lifecycle) { phase == Phase.Reconnecting }) stopped(error)
        return null
    }

    /**
     * Asks the question waited on once more when the router says it stopped answering it on its
     * way down, which it never answers again, under a request id of its own. Asked once: one
     * interrupted again is left as the router left it, and so is one asked too long ago to be
     * waited on still. [conversation] does not show it again; a conversation kept in Stream Chat
     * shows the person's message once more, as the router writes one for each request.
     */
    private suspend fun askAgain(resumed: AgentEvent) {
        val receipt = resumed["command"] as? JsonObject ?: return
        val waited = awaiting ?: return
        val again = waited.again ?: return
        if (!resumed.missedSome || receipt.text("state") != "interrupted" || receipt.text("request_id") != waited.requestId) return
        if (Clock.System.now() - waited.at >= ASK_AGAIN_WITHIN) return
        val request = again()
        awaiting = Awaiting(request.requestId.orEmpty(), Clock.System.now(), again = null)
        // Asked on nobody's behalf, so nobody to throw to: if it fails, the reply stays as the
        // router left it, interrupted, which the transcript shows. Not cancellable, so that
        // closing, which waits for it, stops the session only once the router has it. Started
        // holding [lifecycle], so a session closing is never asked again, and one closed after
        // finds it to wait for.
        val asking = synchronized(lifecycle) {
            if (closing) return
            scope.launch {
                withContext(NonCancellable) {
                    try {
                        responses.ask(request)
                    } catch (_: Exception) {
                    }
                }
            }.also { askingAgain = it }
        }
        asking.join()
        askingAgain = null
    }

    /**
     * Sends a call's result, and keeps it until the router says the call settled: sent while the
     * socket is opened again, or on one that was dropping, it goes on the socket that carries on,
     * if one does.
     */
    private suspend fun deliver(result: Command.ToolResult) {
        if (socket == null) return
        synchronized(lifecycle) {
            if (phase != Phase.Connected && phase != Phase.Reconnecting) return
            kept.remove(result.id)
            kept[result.id] = result
            if (kept.size > EVENT_BUFFER) kept.remove(kept.keys.first())
            // Sent with the others kept once the socket carries on.
            if (phase == Phase.Reconnecting) return
        }
        send(result)
    }

    /** Sends a kept result on the socket as it is now. Not sent, it goes on the socket that carries on. */
    private suspend fun send(result: Command.ToolResult) {
        try {
            socket?.send(result)
        } catch (_: AgentsException) {
            // Not sent, which the socket's own end says more of.
        }
    }

    /** Lets go of the result kept for the call [id], which the router settled or cancelled. */
    private fun settled(id: String) {
        if (id.isNotEmpty()) synchronized(lifecycle) { kept.remove(id) }
    }

    private fun apply(event: AgentEvent) {
        if (event.kind == AgentEvent.Kind.Resumed && event.missedSome) {
            // The router may have restarted, and then has none of the calls these ask about:
            // allowing one would run it for nothing. The ones it still waits on it asks about
            // again after this, and they wait here again. Nor would it take a result sent again.
            held.value = emptyList()
            synchronized(lifecycle) { kept.clear() }
        }
        state.update { it.reduce(event) }
        when (event.kind) {
            AgentEvent.Kind.ToolCall -> event.toolCall?.let(::answer)
            AgentEvent.Kind.ToolCallFinished -> event.toolCallState?.let { settled(it.id) }
            AgentEvent.Kind.ToolRan -> settled(event.string("tool_call_id"))
            AgentEvent.Kind.ToolCancel -> {
                val id = event.string("id")
                settled(id)
                cancelled += id
                running.remove(id)?.cancel()
                held.update { waiting -> waiting.filterNot { it.id == id } }
            }
            else -> Unit
        }
        broadcast.tryEmit(event)
        for (reader in readers) {
            if (reader.trySend(event).isSuccess) continue
            // Fallen behind: it reads what it holds, then is told so, where going on would leave
            // a silent hole and stalling would hold up the socket.
            readers -= reader
            reader.close(AgentsException.FellBehind(EVENT_BUFFER))
        }
    }

    private fun stopped(error: AgentsException?) {
        synchronized(lifecycle) {
            // A reader that was still running when detach() or close() let go of the session reaches this
            // once its socket closes. The stop that ran first decides the state, so this later one does nothing.
            if (phase == Phase.Closed) return
            // Before isConnected turns false, so a collector of it that reads failure sees why.
            stoppedBy.value = error
            phase = Phase.Closed
            connected.value = false
        }
        backend.left(this)
        unwatch()
        hasStopped.value = true
        held.value = emptyList()
        synchronized(lifecycle) { kept.clear() }
        state.update { it.copy(state = Conversation.State.Ended) }
        running.values.forEach { it.cancel() }
        finishReaders()
    }

    /**
     * Ends every collector of [events] once it has read what it holds, as nothing more is coming:
     * the conversation is no longer followed here. One that starts collecting after ends at once.
     */
    private fun finishReaders() {
        val done = synchronized(readers) {
            reading = false
            readers.toList().also { readers.clear() }
        }
        done.forEach { it.close() }
    }

    /** Runs a tool the model asked for, or holds the call for the person when the tool asks first. */
    private fun answer(call: AgentEvent.ToolCall) {
        // Session events go to every watcher, and another one may own this call. Answering a
        // tool this device never declared would resolve it before its owner could. The request
        // for frames is this device's only while its camera is on; otherwise a video worker in
        // the backend may own it.
        if (!call.run) return
        if (call.name == CameraFrames.TOOL_NAME) {
            cameraFrames?.let { return show(it, call) }
        }
        val tool = tools[call.name] ?: return
        // Allowed from the conversation before its arguments were known: this is the call that
        // answer was waiting for.
        val allowed = allowedShown.remove(call.id)
        // A call this session already answered, is running or is asking about, sent again, as the
        // router does to a socket that attaches while it waits. Asking again would put a settled
        // question back in front of the person, and running it again would do what it does twice.
        if (!allowed && (call.id in answered || running.containsKey(call.id) || held.value.any { it.id == call.id })) return
        val approval = tool.approval
        if (approval != null && !call.approved && !allowed) {
            held.update { it + ToolApprovalRequest(call, approval, tool) }
        } else {
            run(call, tool)
        }
    }

    /**
     * Answers the router's request for frames with the ones the camera showed at the moment it
     * names: what the frames are, then the frames, oldest first. Nothing recent enough is said as
     * the answer rather than as a failure, as the router's own video workers say it, so the agent
     * can ask the person to show it again.
     */
    private fun show(frames: CameraFrames, call: AgentEvent.ToolCall) {
        scope.launch {
            val arguments = call.argumentValues
            val at = (arguments["at_ms"] as? JsonPrimitive)?.doubleOrNull
                ?.let { Instant.fromEpochMilliseconds(it.toLong()) }
                ?: Clock.System.now()
            val limit = (arguments["limit"] as? JsonPrimitive)?.doubleOrNull?.toInt() ?: 1
            val answer = try {
                val selected = frames.select(at, limit)
                val words = buildJsonObject {
                    put("clock", "device_unix_ms")
                    putJsonArray("frames") {
                        selected.forEach { frame ->
                            addJsonObject {
                                put("captured_at_ms", frame.capturedAt.toEpochMilliseconds())
                                put("frame_id", "camera-${frame.id}")
                            }
                        }
                    }
                    put("source", "camera")
                }
                Command.ToolResult(
                    call.id,
                    output = words.toString(),
                    requestId = call.requestId,
                    turnId = call.turnId,
                    images = selected.map { ImageSource("data:image/jpeg;base64," + Base64.encode(it.jpeg)) },
                )
            } catch (e: CameraFrames.NoFrames) {
                Command.ToolResult(call.id, output = e.message.orEmpty(), requestId = call.requestId, turnId = call.turnId)
            }
            deliver(answer)
        }
    }

    /**
     * Runs a tool and sends back what it returned.
     *
     * A coroutine of its own, so a slow tool holds up neither the transcript nor the read loop,
     * which is also what delivers `tool_cancel`.
     */
    private fun run(call: AgentEvent.ToolCall, tool: AgentTool) {
        val job = scope.launch(start = CoroutineStart.LAZY) {
            val result = try {
                val output = tool.run(call.argumentValues)
                Command.ToolResult(
                    call.id,
                    output = output.text,
                    requestId = call.requestId,
                    turnId = call.turnId,
                    images = output.images,
                )
            } catch (e: CancellationException) {
                // The call's own job cancelled, by the session closing or letting go or by the
                // router cancelling the call, which nobody waits on an answer to. A cancellation
                // of the tool's own, such as `withTimeout`'s, is the tool failing.
                currentCoroutineContext().ensureActive()
                failed(call, e)
            } catch (e: Throwable) {
                // An `Error` too, such as `TODO()`'s or a recursion's stack overflow, which would
                // otherwise crash the app and leave the call unanswered; not one the JVM cannot
                // carry on from.
                if (e.isFatal) throw e
                failed(call, e)
            }
            deliver(result)
        }
        running[call.id] = job
        // Answered by this session from here on, also once it has finished and left `running`:
        // the same call sent again afterwards is not run again.
        answered += call.id
        job.invokeOnCompletion { running.remove(call.id, job) }
        job.start()
    }

    /**
     * What the model is told of [call] failing with [error]. The model can only say something
     * useful about a tool that did not work if it is told that it did not work. What it is told
     * is the app's choice (`onToolError`), since it may repeat it.
     */
    private fun failed(call: AgentEvent.ToolCall, error: Throwable): Command.ToolResult =
        Command.ToolResult(call.id, error = toolFailure(call, error, backend.onToolError), requestId = call.requestId, turnId = call.turnId)

    private enum class Phase { Idle, Connecting, Connected, Reconnecting, Closing, Closed }

    /**
     * A question asked through [responses]: the request id it was sent with, when, and how to ask
     * it again under a request id of its own, or null for one already asked again.
     */
    private class Awaiting(val requestId: String, val at: Instant, val again: (() -> CreateResponseRequest)?)
}

/** A string field of a receipt, or null when it has none. */
private fun JsonObject.text(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull

/**
 * A tool call as the conversation shows it waiting for the person: the call's step on the reply,
 * and the request and turn the reply was written for (its `support_runtime`), for
 * [AgentSession.decide] to answer a call this session's socket was never asked.
 */
public data class ShownToolCall(
    /** The model provider's id for the call, the step's `id`. */
    val id: String,
    /** The tool's name, the step's `name`. */
    val name: String,
    /** The arguments as JSON, or null when they were too long for the step to keep. */
    val arguments: String?,
    /**
     * Who wrote the message that shows the call: its author's user id. A channel can hold other
     * people, and a step one of them posted would run a tool here with arguments they chose, so
     * only a call on the agent's own reply, [Session.agentId], is answered.
     */
    val writtenBy: String,
    /**
     * Whom the call waits for, the step's `target_user_id`. Empty when the step names nobody,
     * which is the person the conversation is with.
     */
    val targetUserId: String = "",
    /** The request the call is part of, `support_runtime.command_id`. Empty when the reply has none. */
    val requestId: String = "",
    /** The turn the call is part of, `support_runtime.turn_id`. Empty when the reply has none. */
    val turnId: String = "",
)

/** A call of one of your tools, waiting for the person to allow it. */
public class ToolApprovalRequest internal constructor(
    /** The call waiting: which tool, and what the model gave it. */
    public val call: AgentEvent.ToolCall,
    /** The question the tool asks. */
    public val approval: AgentTool.Approval,
    internal val tool: AgentTool,
) {
    /** The call's id, which [AgentSession.decide] answers it by. */
    public val id: String get() = call.id

    /** The model's own words for why it wants the call, from the argument the approval names, or the empty string. */
    public val reason: String
        get() = approval.reasonArgument?.let { (call.argumentValues[it] as? JsonPrimitive)?.contentOrNull }.orEmpty()
}
