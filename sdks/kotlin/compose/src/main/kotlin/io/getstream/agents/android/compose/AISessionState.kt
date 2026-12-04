package io.getstream.agents.android.compose

import android.content.Context
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import io.getstream.agents.android.core.AgentMessage
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentTransport
import io.getstream.agents.android.core.AIConversationState
import io.getstream.agents.android.core.AudioNotes
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.TurnStep
import io.getstream.agents.android.core.VoiceSession
import io.getstream.chat.android.ai.compose.conversation.AIAgentActivity
import io.getstream.chat.android.ai.compose.conversation.AIConversationFeed
import io.getstream.chat.android.ai.compose.conversation.AIConversationRequest
import io.getstream.chat.android.ai.compose.conversation.AIConversationState
import io.getstream.chat.android.ai.compose.conversation.AIConversationTransport
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.conversation.AIMessageAttachment
import io.getstream.chat.android.ai.compose.conversation.AIMessageRole
import io.getstream.chat.android.ai.compose.parts.AIMessagePart
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Lifecycle phase of an [AISessionState] connection. */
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
 * `@Stable` Compose state holder connecting an [AgentSession] to Stream's AI UI components
 * (`AIConversation`, `ChatComposer`, `AISuggestions`, and `AIVoiceScreen`).
 *
 * Exposes [voice] for upgrading the same session onto a live voice call (`VoiceSession.of`),
 * [hasMessages] for adapting top bars and empty states, and [sendAudioNote] for voice-note turns.
 *
 * Designed to live inside **your own** `ViewModel` via [AISessionState.connect] (using
 * `viewModelScope`, with no Android `Context` required when `StreamAgents` was created with
 * `context = applicationContext`), or retained automatically in standalone screens via
 * [rememberAISessionState].
 */
@Stable
public class AISessionState internal constructor(
    public val connection: StateFlow<SessionConnectionState>,
    public val conversationState: StateFlow<AIConversationState<out AIMessage>?>,
    public val session: StateFlow<AgentSession?>,
    /** Whether the conversation has at least one message or pending turn. */
    public val hasMessages: StateFlow<Boolean>,
    /** Whether the session or device is currently offline. */
    public val isOffline: StateFlow<Boolean>,
    /**
     * Tool calls for the turn currently thinking/running, including start timestamps and final
     * durations so UIs can render live running timers during the thinking state.
     */
    public val activeToolCalls: StateFlow<List<AIToolCallUIState>>,
    internal val toolCallStartTimes: StateFlow<Map<String, Long>>,
    /** Voice state bound to this session's call so text and voice share one conversation. */
    public val voice: AIVoiceState,
    private val sendAction: (String) -> Unit,
    private val sendAudioNoteAction: (AIAudioNote, String) -> Unit,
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
    public fun sendAudioNote(note: AIAudioNote, text: String = "") {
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
         * Opens a session using [createSession] and binds Stream's [AIConversationState],
         * [AgentTransport], and [voice] (`AIVoiceState`) to [scope].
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
        ): AISessionState {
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

        /** Wraps an already-opened [AgentSession] in an [AISessionState] bound to [scope]. */
        public fun fromSession(
            session: AgentSession,
            scope: CoroutineScope,
            context: Context? = null,
            closeOnDispose: Boolean = false,
            signIn: (suspend (url: String) -> Boolean)? = null,
        ): AISessionState = connect(
            scope = scope,
            context = context,
            closeOnDispose = closeOnDispose,
            signIn = signIn,
            createSession = { session },
        )

        /**
         * Creates an offline [AISessionState] backed by a real in-memory [AIConversationState]
         * and [AIVoiceState] for Android Studio `@Preview`, demos, and Compose UI tests.
         *
         * When [reply] is non-null, sending a message or audio note simulates a realistic thinking
         * indicator and streams the assistant's reply word by word (interruptible with [stop]).
         */
        public fun preview(
            messages: List<AIMessage> = defaultPreviewMessages(),
            activity: AIAgentActivity? = null,
            activeToolCalls: List<AIToolCallUIState> = emptyList(),
            connection: SessionConnectionState = SessionConnectionState.Ready,
            isOffline: Boolean = (connection as? SessionConnectionState.Failed)?.isOffline == true,
            voice: AIVoiceState = AIVoiceState.preview(),
            reply: (suspend (String) -> String)? = ::defaultPreviewReply,
            onCreateResponse: (String) -> Unit = {},
            onSendAudioNote: (AIAudioNote) -> Unit = {},
            onStop: () -> Unit = {},
            onRetry: () -> Unit = {},
        ): AISessionState {
            val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
            val transport = PreviewTransport(
                scope = scope,
                initialMessages = messages,
                initialActivity = activity,
                reply = reply,
                onSend = onCreateResponse,
                onSendAudioNote = onSendAudioNote,
                onStop = onStop,
            )
            val conversation = AIConversationState(transport, scope)
            val hasMessages = combine(conversation.messages, conversation.pendingMessage) { list, pending ->
                list.isNotEmpty() || pending != null
            }.stateIn(scope, SharingStarted.WhileSubscribed(5_000L), messages.isNotEmpty())
            val startTimes = activeToolCalls.mapNotNull { call ->
                call.startedAtMillis?.let { call.id to it }
            }.toMap()
            return AISessionState(
                connection = MutableStateFlow(connection).asStateFlow(),
                conversationState = MutableStateFlow<AIConversationState<out AIMessage>?>(
                    if (connection is SessionConnectionState.Ready) conversation else null,
                ).asStateFlow(),
                session = MutableStateFlow<AgentSession?>(null).asStateFlow(),
                hasMessages = hasMessages,
                isOffline = MutableStateFlow(isOffline).asStateFlow(),
                activeToolCalls = MutableStateFlow(activeToolCalls).asStateFlow(),
                toolCallStartTimes = MutableStateFlow(startTimes).asStateFlow(),
                voice = voice,
                sendAction = { conversation.send(it) },
                sendAudioNoteAction = { note, text -> transport.appendAudioNote(note, text) },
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

/** Simple immutable [AIMessage] implementation for [AISessionState.preview]. */
@Immutable
public data class PreviewAIMessage(
    override val id: String,
    override val role: AIMessageRole,
    override val text: String,
    override val isGenerating: Boolean = false,
    override val parts: List<AIMessagePart> = emptyList(),
    override val attachments: List<AIMessageAttachment> = emptyList(),
) : AIMessage

private fun defaultPreviewMessages(): List<AIMessage> = listOf(
    PreviewAIMessage(
        id = "u-1",
        role = AIMessageRole.User,
        text = "How do I connect Stream Agents to Jetpack Compose?",
    ),
    PreviewAIMessage(
        id = "a-1",
        role = AIMessageRole.Assistant,
        text = """
            Use `rememberAISessionState` with `AISessionScreen`:

            ```kotlin
            val state = rememberAISessionState { startSession() }
            AISessionScreen(state)
            ```
        """.trimIndent(),
    ),
)

private fun defaultPreviewReply(prompt: String): String =
    "Preview reply to \"$prompt\". Add your Stream API key and user token to connect to a live Stream Agent."

private class PreviewTransport(
    private val scope: CoroutineScope,
    initialMessages: List<AIMessage>,
    private val initialActivity: AIAgentActivity?,
    private val reply: (suspend (String) -> String)?,
    private val onSend: (String) -> Unit,
    private val onSendAudioNote: (AIAudioNote) -> Unit,
    private val onStop: () -> Unit,
) : AIConversationTransport<AIMessage> {
    private val items = initialMessages.toMutableList()
    private var feed: AIConversationFeed<AIMessage>? = null
    private var replyJob: Job? = null

    override fun connect(feed: AIConversationFeed<AIMessage>) {
        this.feed = feed
        feed.update(messages = items.toList())
        feed.update(activity = initialActivity)
    }

    override suspend fun send(request: AIConversationRequest<AIMessage>) {
        items += PreviewAIMessage(
            id = "preview-${items.size + 1}",
            role = AIMessageRole.User,
            text = request.text,
        )
        feed?.update(messages = items.toList())
        onSend(request.text)
        streamPreviewReply(request.text)
    }

    fun appendAudioNote(note: AIAudioNote, text: String) {
        items += PreviewAIMessage(
            id = "preview-audio-${items.size + 1}",
            role = AIMessageRole.User,
            text = text,
            attachments = listOf(note.toAttachment()),
        )
        feed?.update(messages = items.toList())
        onSendAudioNote(note)
        streamPreviewReply(text.ifBlank { "voice note" })
    }

    private fun streamPreviewReply(prompt: String) {
        val responder = reply ?: return
        replyJob?.cancel()
        replyJob = scope.launch {
            feed?.update(activity = AIAgentActivity(AIAgentActivity.State.Thinking))
            delay(350L)
            val fullReply = responder(prompt)
            val assistantId = "preview-reply-${items.size + 1}"
            val index = items.size
            val words = fullReply.split(" ")
            val builder = StringBuilder()
            items += PreviewAIMessage(
                id = assistantId,
                role = AIMessageRole.Assistant,
                text = "",
                isGenerating = true,
            )
            feed?.update(activity = null)
            for ((i, word) in words.withIndex()) {
                if (i > 0) builder.append(' ')
                builder.append(word)
                items[index] = PreviewAIMessage(
                    id = assistantId,
                    role = AIMessageRole.Assistant,
                    text = builder.toString(),
                    isGenerating = i < words.lastIndex,
                )
                feed?.update(messages = items.toList())
                delay(28L)
            }
        }
    }

    override suspend fun stop() {
        replyJob?.cancel()
        replyJob = null
        feed?.update(activity = null)
        val lastIndex = items.lastIndex
        val last = items.getOrNull(lastIndex) as? PreviewAIMessage
        if (last != null && last.isGenerating) {
            items[lastIndex] = last.copy(isGenerating = false)
            feed?.update(messages = items.toList())
        }
        onStop()
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
private class LiveSessionController(
    private val explicitContext: Context?,
    private val scope: CoroutineScope,
    private val closeOnDispose: Boolean,
    private val signIn: (suspend (url: String) -> Boolean)?,
    private val createSession: suspend () -> AgentSession,
) {
    private val connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Connecting)
    private val conversationState = MutableStateFlow<AIConversationState<AgentMessage>?>(null)
    private val sessionFlow = MutableStateFlow<AgentSession?>(null)
    private val hasMessagesFlow = MutableStateFlow(false)
    private val isOfflineFlow = MutableStateFlow(false)
    private val activeToolCallsFlow = MutableStateFlow<List<AIToolCallUIState>>(emptyList())
    private val toolCallStartTimesFlow = MutableStateFlow<Map<String, Long>>(emptyMap())
    private val observedToolStarts = HashMap<String, Long>()

    private val voice: AIVoiceState = AIVoiceState.createInternal(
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
                val conversation = AIConversationState(
                    session = session,
                    context = context,
                    scope = scope,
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
                    "when creating StreamAgents, or pass context to AISessionState.connect().",
            )

    fun send(text: String) {
        conversationState.value?.send(text)
    }

    fun sendAudioNote(note: AIAudioNote, text: String) {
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

    fun toPublicState(): AISessionState = AISessionState(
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
