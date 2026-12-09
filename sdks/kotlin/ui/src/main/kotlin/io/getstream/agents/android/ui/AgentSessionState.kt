package io.getstream.agents.android.ui

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.InternalAgentsApi
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.agents.android.core.parentMessages
import io.getstream.chat.android.models.Message
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Lifecycle phase of an [AgentSessionState] connection. */
@Immutable
public sealed interface SessionConnectionState {
    public data object Connecting : SessionConnectionState

    public data object Ready : SessionConnectionState

    public data class Failed(
        public val message: String,
        public val cause: Throwable? = null,
        public val isOffline: Boolean = false,
    ) : SessionConnectionState
}

/**
 * `@Stable` Compose state holder connecting an [AgentSession] to Stream Agents' native Compose UI
 * components ([AgentSessionScreen], [MessageList], and [MessageComposer]).
 *
 * Owns connection lifecycle, observable [messages] (including optimistic pending sends and inline
 * tool approvals), [status] ([ThinkingStatus]), pagination, offline detection, and live
 * [activeToolCalls]. To upgrade the same session onto a live voice call, pass [session] to
 * `rememberVoiceState` / `VoiceState.forSession` from `stream-agents-android-voice`.
 *
 * Designed to live inside **your own** `ViewModel` via [AgentSessionState.connect] (using
 * `viewModelScope`, with no Android `Context` required when `StreamAgents` was created with
 * `context = applicationContext`), or retained automatically in standalone screens via
 * [rememberAgentSessionState].
 */
@Stable
public class AgentSessionState internal constructor(
    public val connection: StateFlow<SessionConnectionState>,
    public val messages: StateFlow<List<AIMessage>>,
    /**
     * For a fork, the conversation it was forked from, oldest first, up to where the fork's
     * history stops: shown above [messages], and read-only, since the person goes on in the
     * fork. A fork's own conversation starts empty; its agent was handed this. Empty for a
     * session that is not a fork, a fork made without history, one whose parent cannot be read,
     * and while older messages of the fork's own are still to load. One level: a fork of a fork
     * shows its parent's turns, not its grandparent's, as its agent was handed.
     */
    public val parentMessages: StateFlow<List<AIMessage>>,
    public val status: StateFlow<ThinkingStatus>,
    /** Whether the conversation has at least one message, its parent's included. */
    public val hasMessages: StateFlow<Boolean>,
    /** Whether older message pages can be fetched via [loadOlderMessages]. */
    public val hasOlderMessages: StateFlow<Boolean>,
    /** Whether the session or device is currently offline. */
    public val isOffline: StateFlow<Boolean>,
    /**
     * Tool calls for the turn currently thinking/running, including start timestamps and final
     * durations so UIs can render live running timers during the thinking state. All of them
     * until the agent starts to talk; then only those running, waiting on the person, or failed;
     * none once the answer is done.
     */
    public val activeToolCalls: StateFlow<List<ToolCall>>,
    /** Underlying core [AgentSession] once connected, or `null` while connecting. */
    public val session: StateFlow<AgentSession?>,
    private val sendAction: (String, List<Uri>, Map<String, Any?>?) -> Unit,
    private val interruptAction: () -> Unit,
    private val retryAction: () -> Unit,
    private val clearErrorAction: () -> Unit,
    private val loadOlderAction: () -> Unit,
    private val decideToolAction: (String, Boolean) -> Unit,
    private val connectToolAction: (String, String) -> Unit,
    private val declineToolAuthAction: (String) -> Unit,
    private val closeAction: () -> Unit,
    /** Whether a page of older messages is on its way. */
    internal val isLoadingOlderMessages: StateFlow<Boolean> = MutableStateFlow(false).asStateFlow(),
    /** Whether the latest stored message carries its reply's tool steps ([carriesToolSteps]). */
    internal val latestCarriesToolSteps: StateFlow<Boolean> = MutableStateFlow(false),
) {
    /**
     * Creates an agent response for [text] and optional local [attachments] (photos and/or audio).
     *
     * [uiAction] is what the person did in the UI an earlier reply showed, such as an
     * [AIUIAction]'s `json`, which [text] says in their words, such as its `label`. It is sent as
     * `ui_action`.
     */
    public fun createResponse(
        text: String,
        attachments: List<Uri> = emptyList(),
        uiAction: Map<String, Any?>? = null,
    ) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        sendAction(trimmed, attachments, uiAction)
    }

    /** Interrupts the response currently streaming (`session.interrupt()`). */
    public fun interrupt(): Unit = interruptAction()

    /** Retries either a failed initial session connection or the last failed turn. */
    public fun retry(): Unit = retryAction()

    /** Dismisses the current turn error banner. */
    public fun clearError(): Unit = clearErrorAction()

    /** Loads the next page of older messages for persistent Stream Chat conversations. */
    public fun loadOlderMessages(): Unit = loadOlderAction()

    /** Answers a pending tool approval prompt for [toolCallId]. */
    public fun decideTool(toolCallId: String, allowed: Boolean): Unit =
        decideToolAction(toolCallId, allowed)

    /** Launches OAuth / connector sign-in for [toolCallId] at [url]. */
    public fun connectTool(toolCallId: String, url: String): Unit =
        connectToolAction(toolCallId, url)

    /** Declines a pending OAuth / connector sign-in prompt for [toolCallId]. */
    public fun declineToolAuthorization(toolCallId: String): Unit =
        declineToolAuthAction(toolCallId)

    /**
     * Retries a connector sign-in that expired or failed.
     *
     * If [call] is still waiting for authorization with a launch URL, re-opens that sign-in flow;
     * otherwise sends a follow-up asking the agent to start a fresh sign-in for the connector.
     */
    public fun retryToolAuthorization(call: ToolCall) {
        val authorization = call.authorization ?: return
        if (call.status == ToolCallStatus.AwaitingAuthorization && authorization.url.isNotBlank()) {
            connectTool(call.id, authorization.url)
            return
        }
        if (!authorization.canRetry) return
        val target = authorization.providerName?.takeIf { it.isNotBlank() }
            ?: authorization.title.takeIf { it.isNotBlank() }?.let { title ->
                val prefix = "connect "
                if (title.startsWith(prefix, ignoreCase = true)) {
                    title.drop(prefix.length).trim().takeIf { it.isNotEmpty() } ?: title
                } else {
                    title
                }
            }
            ?: call.title
        createResponse("Please try connecting $target again.")
    }

    /** Releases collectors and closes/detaches the [AgentSession]. */
    public fun close(): Unit = closeAction()

    public companion object {
        /**
         * Opens a session using [createSession] and binds messages and status to [scope].
         *
         * When [scope] cancels (for example, when the owning `ViewModel` clears), the session is
         * automatically closed (or detached when [closeOnDispose] is `false`).
         */
        public fun create(
            scope: CoroutineScope,
            context: Context? = null,
            closeOnDispose: Boolean = true,
            signIn: (suspend (url: String) -> Boolean)? = null,
            createSession: suspend () -> AgentSession,
        ): AgentSessionState {
            val controller = LiveSessionController(
                explicitContext = context?.applicationContext ?: context,
                scope = scope,
                closeOnDispose = closeOnDispose,
                signIn = signIn,
                createSession = createSession,
            )
            controller.start()
            return controller.toPublicState()
        }

        /** Wraps an already-opened [AgentSession] in an [AgentSessionState] bound to [scope]. */
        public fun fromSession(
            session: AgentSession,
            scope: CoroutineScope,
            context: Context? = null,
            closeOnDispose: Boolean = false,
            signIn: (suspend (url: String) -> Boolean)? = null,
        ): AgentSessionState = create(
            scope = scope,
            context = context,
            closeOnDispose = closeOnDispose,
            signIn = signIn,
            createSession = { session },
        )

        /**
         * Creates an offline [AgentSessionState] backed by an in-memory conversation for Android
         * Studio `@Preview`, demos, and Compose UI tests.
         *
         * When [reply] is non-null, sending a message or audio note simulates a realistic thinking
         * indicator and streams the assistant's reply word by word (interruptible with [interrupt]).
         */
        public fun preview(
            messages: List<AIMessage> = defaultPreviewMessages(),
            status: ThinkingStatus = ThinkingStatus.Idle,
            activeToolCalls: List<ToolCall> = emptyList(),
            connection: SessionConnectionState = SessionConnectionState.Ready,
            isOffline: Boolean = (connection as? SessionConnectionState.Failed)?.isOffline == true,
            reply: (suspend (String) -> String)? = ::defaultPreviewReply,
            onSend: (String) -> Unit = {},
            onStop: () -> Unit = {},
            onRetry: () -> Unit = {},
        ): AgentSessionState {
            val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
            val engine = createPreviewChatEngine(
                scope = scope,
                initialMessages = messages,
                initialStatus = status,
                reply = reply,
                onSend = onSend,
                onStop = onStop,
            )
            val hasMessages = engine.messages
                .map { it.isNotEmpty() }
                .stateIn(scope, SharingStarted.WhileSubscribed(5_000L), messages.isNotEmpty())
            return AgentSessionState(
                connection = MutableStateFlow(connection).asStateFlow(),
                messages = engine.messages,
                parentMessages = MutableStateFlow(emptyList<AIMessage>()).asStateFlow(),
                status = engine.status,
                hasMessages = hasMessages,
                hasOlderMessages = engine.hasOlderMessages,
                isOffline = MutableStateFlow(isOffline).asStateFlow(),
                activeToolCalls = MutableStateFlow(activeToolCalls).asStateFlow(),
                session = MutableStateFlow<AgentSession?>(null).asStateFlow(),
                sendAction = engine.send,
                interruptAction = engine.stop,
                retryAction = {
                    onRetry()
                    engine.retry()
                },
                clearErrorAction = engine.clearError,
                loadOlderAction = engine.loadOlderMessages,
                decideToolAction = engine.decideTool,
                connectToolAction = engine.connectTool,
                declineToolAuthAction = engine.declineToolAuthorization,
                closeAction = {},
            )
        }
    }
}

private fun defaultPreviewMessages(): List<AIMessage> = listOf(
    AIMessage(
        id = "u-1",
        role = MessageRole.User,
        text = "How do I connect Stream Agents to Jetpack Compose?",
    ),
    AIMessage(
        id = "a-1",
        role = MessageRole.Assistant,
        text = """
            Use `rememberAgentSessionState` with `AgentSessionScreen`:

            ```kotlin
            val state = rememberAgentSessionState { startSession() }
            AgentSessionScreen(state)
            ```
        """.trimIndent(),
    ),
)

private fun defaultPreviewReply(prompt: String): String =
    "Preview reply to \"$prompt\". Add your Stream API key and user token to connect to a live Stream Agent."

private class LiveSessionController(
    private val explicitContext: Context?,
    private val scope: CoroutineScope,
    private val closeOnDispose: Boolean,
    private val signIn: (suspend (url: String) -> Boolean)?,
    private val createSession: suspend () -> AgentSession,
) {
    private val connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Connecting)
    private val engineFlow = MutableStateFlow<ChatEngine?>(null)
    private val sessionFlow = MutableStateFlow<AgentSession?>(null)
    private val isOfflineFlow = MutableStateFlow(false)
    private val activeToolCallsFlow = MutableStateFlow<List<ToolCall>>(emptyList())
    private val latestCarriesToolStepsFlow = MutableStateFlow(false)
    private val observedToolStarts = HashMap<String, Long>()

    private val messagesFlow = MutableStateFlow<List<AIMessage>>(emptyList())
    private val parentMessagesFlow = MutableStateFlow<List<AIMessage>>(emptyList())
    private val statusFlow = MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle)
    private val hasMessagesFlow = MutableStateFlow(false)
    private val hasOlderMessagesFlow = MutableStateFlow(false)
    private val loadingOlderFlow = MutableStateFlow(false)

    /** The engine's messages, as last shown, before [unsent] is added. */
    private var engineMessages: List<AIMessage> = emptyList()

    /**
     * Questions asked while no session was ready, oldest first, each with the id it is shown
     * under: shown at once, and sent in order once one is.
     */
    private val unsent = ArrayDeque<Pair<String, PendingAttempt>>()
    private var unsentCount = 0

    /** Tool approvals answered while no session was ready, sent once one is. */
    private val unsentDecisions = LinkedHashMap<String, Boolean>()

    @Volatile private var closed = false
    private var connectJob: Job? = null
    private var engineScope: CoroutineScope? = null
    private var toolCallsJob: Job? = null
    private var connectivityJob: Job? = null

    init {
        scope.coroutineContext[Job]?.invokeOnCompletion {
            close()
        }
    }

    fun start() {
        if (closed) return
        connectJob?.cancel()
        stopFollowing()
        connection.value = SessionConnectionState.Connecting
        connectJob = scope.launch {
            try {
                // A session still open with its socket going is kept: only its conversation is
                // followed again.
                val current = sessionFlow.value
                val session = if (current != null && current.failure.value == null) {
                    current
                } else {
                    val made = createSession()
                    if (closed) {
                        release(made)
                        return@launch
                    }
                    // The session an earlier attempt opened, unless this one is it again. One the
                    // new session carries on is only detached, so the conversation goes on.
                    if (current != null && current !== made) {
                        release(current, detachOnly = current.session.id == made.session.id)
                    }
                    sessionFlow.value = made
                    made
                }
                val context = if (session.session.conversationId.isNotEmpty()) {
                    resolveContext(session)
                } else {
                    optionalContext(session)
                }
                engineScope?.cancel()
                val childScope = CoroutineScope(
                    scope.coroutineContext.minusKey(Job) + SupervisorJob(scope.coroutineContext[Job]),
                )
                engineScope = childScope
                val engine = connectChatEngine(
                    session = session,
                    context = context,
                    scope = childScope,
                    observedToolStarts = observedToolStarts,
                    signIn = signIn,
                )
                engineFlow.value = engine
                childScope.launch {
                    engine.messages.collect { msgs ->
                        engineMessages = msgs
                        publishMessages()
                    }
                }
                val history = MutableStateFlow<List<AIMessage>>(emptyList())
                if (context != null) {
                    childScope.launch { history.value = readHistory(session, context) }
                }
                childScope.launch {
                    // Shown once nothing older of the fork's own is left to load in between.
                    combine(history, engine.hasOlderMessages) { read, older -> if (older) emptyList() else read }
                        .collect {
                            parentMessagesFlow.value = it
                            publishMessages()
                        }
                }
                childScope.launch {
                    engine.status.collect { statusFlow.value = it }
                }
                childScope.launch {
                    engine.hasOlderMessages.collect { hasOlderMessagesFlow.value = it }
                }
                childScope.launch {
                    engine.isLoadingOlderMessages.collect { loadingOlderFlow.value = it }
                    engine.latestCarriesToolSteps.collect { latestCarriesToolStepsFlow.value = it }
                }
                toolCallsJob?.cancel()
                toolCallsJob = scope.launch {
                    session.conversation.collect { conv ->
                        updateToolCalls(conv)
                    }
                }
                connectivityJob?.cancel()
                connectivityJob = scope.launch {
                    if (context != null) {
                        combine(observeNetworkOffline(context).wentOffline(), session.failure) { netOffline, failure ->
                            netOffline || isOfflineError(failure)
                        }.collect { isOfflineFlow.value = it }
                    } else {
                        session.failure.collect { failure ->
                            isOfflineFlow.value = isOfflineError(failure)
                        }
                    }
                }
                connection.value = SessionConnectionState.Ready
                sendUnsent(engine, childScope)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                // A first reading of no network is not believed, as when a router on this device
                // can still be reached: only what the attempt ran into says it is offline.
                val offline = isOfflineError(e)
                isOfflineFlow.value = offline
                connection.value = SessionConnectionState.Failed(
                    message = userFacingErrorMessage(e, isOffline = offline),
                    cause = e,
                    isOffline = offline,
                )
            }
        }
    }

    /**
     * What [session], if it is a fork, carried of its parent's conversation. Nothing to answer in
     * it: its calls ask nobody. One that cannot be read shows none, and the fork goes on.
     */
    @OptIn(InternalAgentsApi::class)
    private suspend fun readHistory(session: AgentSession, context: Context): List<AIMessage> = try {
        session.parentMessages(context).map(::historyMessage)
    } catch (e: CancellationException) {
        throw e
    } catch (e: Throwable) {
        emptyList()
    }

    private fun updateToolCalls(conv: Conversation) {
        val turns = conv.turns
        var isActive = conv.state is Conversation.State.Responding ||
            conv.state is Conversation.State.Working
        if (!isActive) {
            var i = turns.lastIndex
            while (i >= 0 && turns[i].isAgent) {
                if (!turns[i].isDone) {
                    isActive = true
                    break
                }
                i--
            }
        }

        val activeCalls = extractActiveExchangeToolCalls(
            turns = turns,
            isActive = isActive,
            observedStarts = observedToolStarts,
            nowMillis = System.currentTimeMillis(),
        )
        if (activeCalls != activeToolCallsFlow.value) {
            activeToolCallsFlow.value = activeCalls
        }
    }

    private fun optionalContext(session: AgentSession): Context? =
        explicitContext ?: session.backend.appContext

    private fun resolveContext(session: AgentSession): Context =
        optionalContext(session)
            ?: throw IllegalStateException(
                "StreamAgents needs an Android Context: pass context = applicationContext " +
                    "when creating StreamAgents, or pass context to AgentSessionState.create().",
            )

    fun send(text: String, attachments: List<Uri>, uiAction: Map<String, Any?>?) {
        val engine = engineFlow.value
        if (closed && engine == null) return
        // Shown at once, and asked once the session is open; one that could not be is opened again.
        // Behind questions still waiting their turn, a new one waits too.
        val queued = synchronized(unsent) {
            if (engine != null && unsent.isEmpty()) {
                false
            } else {
                enqueueUnsent(PendingAttempt(text = text, attachments = attachments, uiAction = uiAction))
                true
            }
        }
        if (!queued) {
            engine?.send(text, attachments, uiAction)
            return
        }
        publishMessages()
        if (connection.value is SessionConnectionState.Failed) start()
    }

    private fun enqueueUnsent(attempt: PendingAttempt, first: Boolean = false) = synchronized(unsent) {
        // Apart from the engine's own, which shows the question it is sending.
        val id = "$PENDING_MESSAGE_ID-${unsentCount++}"
        if (first) unsent.addFirst(id to attempt) else unsent.addLast(id to attempt)
    }

    /** Sends what was asked or answered while no session was ready through [engine]. */
    private fun sendUnsent(engine: ChatEngine, engineScope: CoroutineScope) {
        if (synchronized(unsent) { unsent.isNotEmpty() }) {
            // The first is asked at once, before the tool approvals, as it was asked first.
            engineScope.launch(start = CoroutineStart.UNDISPATCHED) { sendUnsentInOrder(engine) }
        }
        val decisions = unsentDecisions.toList()
        unsentDecisions.clear()
        decisions.forEach { (toolCallId, allowed) -> engine.decideTool(toolCallId, allowed) }
    }

    /** Asks each unsent question in turn, the next once the reply to the last has ended. */
    private suspend fun sendUnsentInOrder(engine: ChatEngine) {
        while (true) {
            val (_, attempt) = synchronized(unsent) { unsent.removeFirstOrNull() } ?: return
            publishMessages()
            engine.send(attempt.text, attempt.attachments, attempt.uiAction)
            if (synchronized(unsent) { unsent.isEmpty() }) return
            // A question the engine failed to send stays with it, and retry() asks it again; the
            // rest wait until it is answered or dismissed.
            do {
                engine.isSending.first { !it }
                engine.status.first { !it.isBusy && it !is ThinkingStatus.Error }
            } while (engine.isSending.value)
        }
    }

    /** Takes over the question [engine] failed to send, so the next session asks it before the rest. */
    private fun keepUnsent(engine: ChatEngine?) {
        engine?.unsent?.invoke()?.let {
            enqueueUnsent(it, first = true)
            engineMessages = engineMessages.filter { message -> message.id != PENDING_MESSAGE_ID }
            publishMessages()
        }
    }

    private fun publishMessages() {
        val queued = synchronized(unsent) { unsent.map { (id, attempt) -> attempt.asPendingMessage(id) } }
        val msgs = if (queued.isEmpty()) engineMessages else engineMessages + queued
        messagesFlow.value = msgs
        hasMessagesFlow.value = msgs.isNotEmpty() || parentMessagesFlow.value.isNotEmpty()
    }

    fun stop() {
        engineFlow.value?.stop?.invoke()
    }

    fun retry() {
        val currentSession = sessionFlow.value
        val activeEngine = engineFlow.value
        when {
            // A question that could not be sent for want of the session goes once it opens.
            connection.value is SessionConnectionState.Failed -> start()
            currentSession?.failure?.value != null -> {
                keepUnsent(activeEngine)
                start()
            }
            statusFlow.value is ThinkingStatus.Error -> activeEngine?.retry?.invoke()
            isOfflineFlow.value -> {
                keepUnsent(activeEngine)
                start()
            }
            else -> activeEngine?.retry?.invoke()
        }
    }

    fun clearError() {
        engineFlow.value?.clearError?.invoke()
    }

    fun loadOlderMessages() {
        engineFlow.value?.loadOlderMessages?.invoke()
    }

    fun decideTool(toolCallId: String, allowed: Boolean) {
        val engine = engineFlow.value
        if (engine != null) {
            engine.decideTool(toolCallId, allowed)
            return
        }
        if (closed) return
        unsentDecisions[toolCallId] = allowed
        if (connection.value is SessionConnectionState.Failed) start()
    }

    fun connectTool(toolCallId: String, url: String) {
        engineFlow.value?.connectTool?.invoke(toolCallId, url)
    }

    fun declineToolAuthorization(toolCallId: String) {
        engineFlow.value?.declineToolAuthorization?.invoke(toolCallId)
    }

    fun close() {
        if (closed) return
        closed = true
        connectJob?.cancel()
        stopFollowing()
        val session = sessionFlow.value ?: return
        sessionFlow.value = null
        release(session)
    }

    /** Stops following the current session, leaving it open. */
    private fun stopFollowing() {
        engineScope?.cancel()
        engineScope = null
        engineFlow.value = null
        loadingOlderFlow.value = false
        toolCallsJob?.cancel()
        connectivityJob?.cancel()
    }

    /** Closes (or detaches) [session] in the background. */
    private fun release(session: AgentSession, detachOnly: Boolean = false) {
        CoroutineScope(Dispatchers.IO).launch {
            withContext(NonCancellable) {
                if (closeOnDispose && !detachOnly) session.close() else session.detach()
            }
        }
    }

    fun toPublicState(): AgentSessionState = AgentSessionState(
        connection = connection.asStateFlow(),
        messages = messagesFlow.asStateFlow(),
        parentMessages = parentMessagesFlow.asStateFlow(),
        status = statusFlow.asStateFlow(),
        hasMessages = hasMessagesFlow.asStateFlow(),
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        isOffline = isOfflineFlow.asStateFlow(),
        activeToolCalls = activeToolCallsFlow.asStateFlow(),
        session = sessionFlow.asStateFlow(),
        sendAction = ::send,
        interruptAction = ::stop,
        retryAction = ::retry,
        clearErrorAction = ::clearError,
        loadOlderAction = ::loadOlderMessages,
        decideToolAction = ::decideTool,
        connectToolAction = ::connectTool,
        declineToolAuthAction = ::declineToolAuthorization,
        closeAction = ::close,
        isLoadingOlderMessages = loadingOlderFlow.asStateFlow(),
        latestCarriesToolSteps = latestCarriesToolStepsFlow.asStateFlow(),
    )
}

/**
 * A message of a fork's parent's conversation, as the fork shows it: read-only, so it is not being
 * written and, as no agent of the fork wrote it, none of its tool calls asks to be allowed or
 * connected.
 */
internal fun historyMessage(message: Message): AIMessage = buildChannelMessage(
    message,
    LiveReasoning(),
    null,
    startTimeLookup = { _, _, _ -> null },
    agentId = "",
    userId = "",
).copy(isGenerating = false)
