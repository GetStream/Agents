package io.getstream.agents.android.compose

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.VoiceSession
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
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
import kotlinx.coroutines.flow.mapNotNull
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
 * components ([SessionScreen], [MessageList], [MessageInput], and [VoiceScreen]).
 *
 * Owns connection lifecycle, observable [messages] (including optimistic pending sends and inline
 * tool approvals), [status] ([ChatStatus]), pagination, offline detection, live [activeToolCalls],
 * and [voice] ([VoiceState]) for upgrading the same session onto a live voice call.
 *
 * Designed to live inside **your own** `ViewModel` via [AgentSessionState.connect] (using
 * `viewModelScope`, with no Android `Context` required when `StreamAgents` was created with
 * `context = applicationContext`), or retained automatically in standalone screens via
 * [rememberAgentSessionState].
 */
@Stable
public class AgentSessionState internal constructor(
    public val connection: StateFlow<SessionConnectionState>,
    public val messages: StateFlow<List<ConversationMessage>>,
    public val status: StateFlow<ChatStatus>,
    /** Whether the conversation has at least one message. */
    public val hasMessages: StateFlow<Boolean>,
    /** Whether older message pages can be fetched via [loadOlderMessages]. */
    public val hasOlderMessages: StateFlow<Boolean>,
    /** Whether the session or device is currently offline. */
    public val isOffline: StateFlow<Boolean>,
    /**
     * Tool calls for the turn currently thinking/running, including start timestamps and final
     * durations so UIs can render live running timers during the thinking state.
     */
    public val activeToolCalls: StateFlow<List<ToolCall>>,
    /** Underlying core [AgentSession] once connected, or `null` while connecting. */
    public val session: StateFlow<AgentSession?>,
    /** Voice state bound to this session's call so text and voice share one conversation. */
    public val voice: VoiceState,
    private val sendAction: (String, List<Uri>) -> Unit,
    private val sendAudioNoteAction: (AudioNote, String) -> Unit,
    private val stopAction: () -> Unit,
    private val retryAction: () -> Unit,
    private val clearErrorAction: () -> Unit,
    private val loadOlderAction: () -> Unit,
    private val decideToolAction: (String, Boolean) -> Unit,
    private val connectToolAction: (String, String) -> Unit,
    private val declineToolAuthAction: (String) -> Unit,
    private val closeAction: () -> Unit,
) {
    /** Sends [text] and optional local [attachments] (photos and/or audio note) to the agent. */
    public fun send(text: String, attachments: List<Uri> = emptyList()) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        sendAction(trimmed, attachments)
    }

    /** Sends a recorded [note] (voice note) to the agent, optionally accompanied by [text]. */
    public fun sendAudioNote(note: AudioNote, text: String = "") {
        sendAudioNoteAction(note, text.trim())
    }

    /** Interrupts the response currently streaming (`session.interrupt()`). */
    public fun stop(): Unit = stopAction()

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

    /** Releases collectors, leaves any active voice call, and closes/detaches the [AgentSession]. */
    public fun close(): Unit = closeAction()

    public companion object {
        /**
         * Opens a session using [createSession] and binds messages, status, and [voice]
         * ([VoiceState]) to [scope].
         *
         * When [scope] cancels (for example, when the owning `ViewModel` clears), the session and
         * any active voice call are automatically closed (or detached when [closeOnDispose] is `false`).
         */
        public fun connect(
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
        ): AgentSessionState = connect(
            scope = scope,
            context = context,
            closeOnDispose = closeOnDispose,
            signIn = signIn,
            createSession = { session },
        )

        /**
         * Creates an offline [AgentSessionState] backed by an in-memory conversation and
         * [VoiceState] for Android Studio `@Preview`, demos, and Compose UI tests.
         *
         * When [reply] is non-null, sending a message or audio note simulates a realistic thinking
         * indicator and streams the assistant's reply word by word (interruptible with [stop]).
         */
        public fun preview(
            messages: List<ConversationMessage> = defaultPreviewMessages(),
            status: ChatStatus = ChatStatus.Idle,
            activeToolCalls: List<ToolCall> = emptyList(),
            connection: SessionConnectionState = SessionConnectionState.Ready,
            isOffline: Boolean = (connection as? SessionConnectionState.Failed)?.isOffline == true,
            voice: VoiceState = VoiceState.preview(),
            reply: (suspend (String) -> String)? = ::defaultPreviewReply,
            onSend: (String) -> Unit = {},
            onSendAudioNote: (AudioNote) -> Unit = {},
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
                onSendAudioNote = onSendAudioNote,
                onStop = onStop,
            )
            val hasMessages = engine.messages
                .map { it.isNotEmpty() }
                .stateIn(scope, SharingStarted.WhileSubscribed(5_000L), messages.isNotEmpty())
            return AgentSessionState(
                connection = MutableStateFlow(connection).asStateFlow(),
                messages = engine.messages,
                status = engine.status,
                hasMessages = hasMessages,
                hasOlderMessages = engine.hasOlderMessages,
                isOffline = MutableStateFlow(isOffline).asStateFlow(),
                activeToolCalls = MutableStateFlow(activeToolCalls).asStateFlow(),
                session = MutableStateFlow<AgentSession?>(null).asStateFlow(),
                voice = voice,
                sendAction = engine.send,
                sendAudioNoteAction = engine.sendAudioNote,
                stopAction = engine.stop,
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

private fun defaultPreviewMessages(): List<ConversationMessage> = listOf(
    ConversationMessage(
        id = "u-1",
        role = MessageRole.User,
        text = "How do I connect Stream Agents to Jetpack Compose?",
    ),
    ConversationMessage(
        id = "a-1",
        role = MessageRole.Assistant,
        text = """
            Use `rememberAgentSessionState` with `SessionScreen`:

            ```kotlin
            val state = rememberAgentSessionState { startSession() }
            SessionScreen(state)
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
    private val observedToolStarts = HashMap<String, Long>()

    private val messagesFlow = MutableStateFlow<List<ConversationMessage>>(emptyList())
    private val statusFlow = MutableStateFlow<ChatStatus>(ChatStatus.Idle)
    private val hasMessagesFlow = MutableStateFlow(false)
    private val hasOlderMessagesFlow = MutableStateFlow(false)

    private val voice: VoiceState = VoiceState.createInternal(
        scope = scope,
        onLeave = {
            val activeSession = sessionFlow.value ?: return@createInternal
            if (activeSession.conversation.value.isOnCall) {
                runCatching { activeSession.stopVoice() }
            }
        },
    ) {
        val activeSession = sessionFlow.value ?: run {
            if (connection.value is SessionConnectionState.Failed) start()
            combine(sessionFlow, connection) { s, conn -> s to conn }
                .mapNotNull { (s, conn) ->
                    when {
                        s != null -> s
                        conn is SessionConnectionState.Failed -> throw IllegalStateException(conn.message)
                        else -> null
                    }
                }
                .first()
        }
        val context = resolveContext(activeSession)
        if (activeSession.session.callId.isEmpty() || !activeSession.conversation.value.isOnCall) {
            activeSession.startVoice()
        }
        VoiceSession.of(context, activeSession)
    }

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
        connectJob?.cancel()
        connection.value = SessionConnectionState.Connecting
        connectJob = scope.launch {
            try {
                if (explicitContext != null && isDeviceCurrentlyOffline(explicitContext)) {
                    isOfflineFlow.value = true
                    connection.value = SessionConnectionState.Failed(
                        message = userFacingErrorMessage(error = null, isOffline = true),
                        isOffline = true,
                    )
                    return@launch
                }
                val session = createSession()
                sessionFlow.value = session
                val context = resolveContext(session)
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
                        messagesFlow.value = msgs
                        hasMessagesFlow.value = msgs.isNotEmpty()
                    }
                }
                childScope.launch {
                    engine.status.collect { statusFlow.value = it }
                }
                childScope.launch {
                    engine.hasOlderMessages.collect { hasOlderMessagesFlow.value = it }
                }
                toolCallsJob?.cancel()
                toolCallsJob = scope.launch {
                    session.conversation.collect { conv ->
                        updateToolCalls(conv)
                    }
                }
                connectivityJob?.cancel()
                connectivityJob = scope.launch {
                    combine(observeNetworkOffline(context), session.failure) { netOffline, failure ->
                        netOffline || isOfflineError(failure)
                    }.collect { isOfflineFlow.value = it }
                }
                isOfflineFlow.value = isDeviceCurrentlyOffline(context)
                connection.value = SessionConnectionState.Ready
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                val deviceOffline = explicitContext?.let(::isDeviceCurrentlyOffline) == true
                val offline = deviceOffline || isOfflineError(e)
                isOfflineFlow.value = offline
                connection.value = SessionConnectionState.Failed(
                    message = userFacingErrorMessage(e, isOffline = offline),
                    cause = e,
                    isOffline = offline,
                )
            }
        }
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

    private fun resolveContext(session: AgentSession): Context =
        explicitContext ?: session.backend.appContext
            ?: throw IllegalStateException(
                "StreamAgents needs an Android Context: pass context = applicationContext " +
                    "when creating StreamAgents, or pass context to AgentSessionState.connect().",
            )

    fun send(text: String, attachments: List<Uri>) {
        engineFlow.value?.send?.invoke(text, attachments)
    }

    fun sendAudioNote(note: AudioNote, text: String) {
        engineFlow.value?.sendAudioNote?.invoke(note, text)
    }

    fun stop() {
        engineFlow.value?.stop?.invoke()
    }

    fun retry() {
        val currentSession = sessionFlow.value
        val activeEngine = engineFlow.value
        when {
            connection.value is SessionConnectionState.Failed -> start()
            currentSession?.failure?.value != null -> start()
            statusFlow.value is ChatStatus.Error -> activeEngine?.retry?.invoke()
            isOfflineFlow.value -> start()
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
        engineFlow.value?.decideTool?.invoke(toolCallId, allowed)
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
        engineScope?.cancel()
        engineScope = null
        toolCallsJob?.cancel()
        connectivityJob?.cancel()
        voice.close()
        val session = sessionFlow.value ?: return
        sessionFlow.value = null
        CoroutineScope(Dispatchers.IO).launch {
            withContext(NonCancellable) {
                if (closeOnDispose) session.close() else session.detach()
            }
        }
    }

    fun toPublicState(): AgentSessionState = AgentSessionState(
        connection = connection.asStateFlow(),
        messages = messagesFlow.asStateFlow(),
        status = statusFlow.asStateFlow(),
        hasMessages = hasMessagesFlow.asStateFlow(),
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        isOffline = isOfflineFlow.asStateFlow(),
        activeToolCalls = activeToolCallsFlow.asStateFlow(),
        session = sessionFlow.asStateFlow(),
        voice = voice,
        sendAction = ::send,
        sendAudioNoteAction = ::sendAudioNote,
        stopAction = ::stop,
        retryAction = ::retry,
        clearErrorAction = ::clearError,
        loadOlderAction = ::loadOlderMessages,
        decideToolAction = ::decideTool,
        connectToolAction = ::connectTool,
        declineToolAuthAction = ::declineToolAuthorization,
        closeAction = ::close,
    )
}
