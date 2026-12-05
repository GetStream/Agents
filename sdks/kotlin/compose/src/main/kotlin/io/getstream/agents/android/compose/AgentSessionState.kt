package io.getstream.agents.android.compose

import android.content.Context
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AudioNotes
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
 * Exposes [voice] for upgrading the same session onto a live voice call (`VoiceSession.of`),
 * [hasMessages] for adapting top bars and empty states, and [sendAudioNote] for voice-note turns.
 *
 * Designed to live inside **your own** `ViewModel` via [AgentSessionState.connect] (using
 * `viewModelScope`, with no Android `Context` required when `StreamAgents` was created with
 * `context = applicationContext`), or retained automatically in standalone screens via
 * [rememberAgentSessionState].
 */
@Stable
public class AgentSessionState internal constructor(
    public val connection: StateFlow<SessionConnectionState>,
    public val conversationState: StateFlow<ConversationState?>,
    public val session: StateFlow<AgentSession?>,
    /** Whether the conversation has at least one message or pending turn. */
    public val hasMessages: StateFlow<Boolean>,
    /** Whether the session or device is currently offline. */
    public val isOffline: StateFlow<Boolean>,
    /**
     * Tool calls for the turn currently thinking/running, including start timestamps and final
     * durations so UIs can render live running timers during the thinking state.
     */
    public val activeToolCalls: StateFlow<List<ToolCallUIState>>,
    internal val toolCallStartTimes: StateFlow<Map<String, Long>>,
    /** Voice state bound to this session's call so text and voice share one conversation. */
    public val voice: VoiceState,
    private val sendAction: (String) -> Unit,
    private val sendAudioNoteAction: (AudioNote, String) -> Unit,
    private val stopAction: () -> Unit,
    private val retryAction: () -> Unit,
    private val closeAction: () -> Unit,
) {
    /** Sends [text] to the agent via `session.responses.create(...)`. */
    public fun createResponse(text: String) {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) return
        sendAction(trimmed)
    }

    /** Sends a recorded [note] (voice note) to the agent, optionally accompanied by [text]. */
    public fun sendAudioNote(note: AudioNote, text: String = "") {
        sendAudioNoteAction(note, text.trim())
    }

    /** Interrupts the response currently streaming (`session.interrupt()`). */
    public fun stop(): Unit = stopAction()

    /** Retries either a failed initial session connection or the last failed turn. */
    public fun retry(): Unit = retryAction()

    /** Releases collectors, leaves any active voice call, and closes/detaches the [AgentSession]. */
    public fun close(): Unit = closeAction()

    public companion object {
        /**
         * Opens a session using [createSession] and binds [ConversationState] and [voice]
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
         * Creates an offline [AgentSessionState] backed by a real in-memory [ConversationState]
         * and [VoiceState] for Android Studio `@Preview`, demos, and Compose UI tests.
         *
         * When [reply] is non-null, sending a message or audio note simulates a realistic thinking
         * indicator and streams the assistant's reply word by word (interruptible with [stop]).
         */
        public fun preview(
            messages: List<ConversationMessage> = defaultPreviewMessages(),
            activity: AgentActivity? = null,
            activeToolCalls: List<ToolCallUIState> = emptyList(),
            connection: SessionConnectionState = SessionConnectionState.Ready,
            isOffline: Boolean = (connection as? SessionConnectionState.Failed)?.isOffline == true,
            voice: VoiceState = VoiceState.preview(),
            reply: (suspend (String) -> String)? = ::defaultPreviewReply,
            onCreateResponse: (String) -> Unit = {},
            onSendAudioNote: (AudioNote) -> Unit = {},
            onStop: () -> Unit = {},
            onRetry: () -> Unit = {},
        ): AgentSessionState {
            val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
            val controller = createPreviewConversationState(
                scope = scope,
                initialMessages = messages,
                initialActivity = activity,
                reply = reply,
                onSend = onCreateResponse,
                onSendAudioNote = onSendAudioNote,
                onStop = onStop,
            )
            val conversation = controller.state
            val hasMessages = combine(conversation.messages, conversation.pendingMessage) { list, pending ->
                list.isNotEmpty() || pending != null
            }.stateIn(scope, SharingStarted.WhileSubscribed(5_000L), messages.isNotEmpty())
            val startTimes = activeToolCalls.mapNotNull { call ->
                call.startedAtMillis?.let { call.id to it }
            }.toMap()
            return AgentSessionState(
                connection = MutableStateFlow(connection).asStateFlow(),
                conversationState = MutableStateFlow<ConversationState?>(
                    if (connection is SessionConnectionState.Ready) conversation else null,
                ).asStateFlow(),
                session = MutableStateFlow<AgentSession?>(null).asStateFlow(),
                hasMessages = hasMessages,
                isOffline = MutableStateFlow(isOffline).asStateFlow(),
                activeToolCalls = MutableStateFlow(activeToolCalls).asStateFlow(),
                toolCallStartTimes = MutableStateFlow(startTimes).asStateFlow(),
                voice = voice,
                sendAction = { conversation.send(it) },
                sendAudioNoteAction = { note, text -> controller.appendAudioNote(note, text) },
                stopAction = { conversation.stop() },
                retryAction = {
                    onRetry()
                    conversation.retry()
                },
                closeAction = {},
            )
        }
    }
}

/** Simple immutable [ConversationMessage] implementation for [AgentSessionState.preview]. */
@Immutable
public data class PreviewMessage(
    override val id: String,
    override val role: MessageRole,
    override val text: String,
    override val isGenerating: Boolean = false,
    override val parts: List<MessagePart> = emptyList(),
    override val attachments: List<MessageAttachment> = emptyList(),
) : ConversationMessage

private fun defaultPreviewMessages(): List<ConversationMessage> = listOf(
    PreviewMessage(
        id = "u-1",
        role = MessageRole.User,
        text = "How do I connect Stream Agents to Jetpack Compose?",
    ),
    PreviewMessage(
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
    private val conversationState = MutableStateFlow<ConversationState?>(null)
    private val sessionFlow = MutableStateFlow<AgentSession?>(null)
    private val hasMessagesFlow = MutableStateFlow(false)
    private val isOfflineFlow = MutableStateFlow(false)
    private val activeToolCallsFlow = MutableStateFlow<List<ToolCallUIState>>(emptyList())
    private val toolCallStartTimesFlow = MutableStateFlow<Map<String, Long>>(emptyMap())
    private val observedToolStarts = HashMap<String, Long>()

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
    private var conversationScope: CoroutineScope? = null
    private var messagesJob: Job? = null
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
                conversationScope?.cancel()
                val childScope = CoroutineScope(
                    scope.coroutineContext.minusKey(Job) + SupervisorJob(scope.coroutineContext[Job]),
                )
                conversationScope = childScope
                val conversation = connectConversationState(
                    session = session,
                    context = context,
                    scope = childScope,
                    signIn = signIn,
                )
                conversationState.value = conversation
                messagesJob?.cancel()
                messagesJob = scope.launch {
                    combine(conversation.messages, conversation.pendingMessage) { messages, pending ->
                        messages.isNotEmpty() || pending != null
                    }.collect { hasMessagesFlow.value = it }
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

        val previousStartCount = observedToolStarts.size
        val activeCalls = extractActiveExchangeToolCalls(
            turns = turns,
            isActive = isActive,
            observedStarts = observedToolStarts,
            nowMillis = System.currentTimeMillis(),
        )
        if (observedToolStarts.size != previousStartCount) {
            toolCallStartTimesFlow.value = observedToolStarts.toMap()
        }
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

    fun send(text: String) {
        conversationState.value?.send(text)
    }

    fun sendAudioNote(note: AudioNote, text: String) {
        val activeSession = sessionFlow.value ?: return
        val uri = note.uri ?: return
        val context = resolveContext(activeSession)
        scope.launch {
            runCatching {
                val audio = AudioNotes.source(context, uri, note.mimeType)
                activeSession.responses.create(text = text, audio = audio)
            }
        }
    }

    fun stop() {
        conversationState.value?.stop()
    }

    fun retry() {
        val currentSession = sessionFlow.value
        val activeConversation = conversationState.value
        when {
            connection.value is SessionConnectionState.Failed -> start()
            currentSession?.failure?.value != null -> start()
            activeConversation?.error?.value != null -> activeConversation.retry()
            isOfflineFlow.value -> start()
            else -> activeConversation?.retry()
        }
    }

    fun close() {
        if (closed) return
        closed = true
        connectJob?.cancel()
        conversationScope?.cancel()
        conversationScope = null
        messagesJob?.cancel()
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
        conversationState = conversationState.asStateFlow(),
        session = sessionFlow.asStateFlow(),
        hasMessages = hasMessagesFlow.asStateFlow(),
        isOffline = isOfflineFlow.asStateFlow(),
        activeToolCalls = activeToolCallsFlow.asStateFlow(),
        toolCallStartTimes = toolCallStartTimesFlow.asStateFlow(),
        voice = voice,
        sendAction = ::send,
        sendAudioNoteAction = ::sendAudioNote,
        stopAction = ::stop,
        retryAction = ::retry,
        closeAction = ::close,
    )
}
