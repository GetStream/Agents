package io.getstream.agents.android.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.net.Uri
import android.os.Build
import android.util.Base64
import androidx.exifinterface.media.ExifInterface
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.AudioNotes
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.ImageSource
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.agents.android.core.LiveUI
import io.getstream.agents.android.core.TurnMessage
import io.getstream.agents.android.core.channelState
import io.getstream.agents.android.core.chat
import io.getstream.agents.android.core.overlay
import io.getstream.agents.android.core.read
import io.getstream.agents.android.core.shownToolCall
import io.getstream.agents.android.core.turnMessages
import io.getstream.chat.android.client.ChatClient
import io.getstream.chat.android.client.api.state.loadOlderMessages
import io.getstream.chat.android.client.channel.state.ChannelState
import io.getstream.chat.android.client.events.ChatEvent
import io.getstream.chat.android.client.events.MessageUpdatedEvent
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.result.Result
import io.getstream.result.call.Call
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.util.Locale
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** How many channel messages are fetched per page. */
private const val CHANNEL_PAGE_SIZE = 30

/** Longest side (in pixels) for photos encoded inline before sending to the agent. */
private const val PHOTO_LONGEST_SIDE = 1280

/** JPEG compression quality for photos encoded inline. */
private const val PHOTO_JPEG_QUALITY = 70

internal const val PENDING_MESSAGE_ID = "__pending_user_message__"

/**
 * Internal chat runtime backing [AgentSessionState]. Keeps messages, optimistic pending turns,
 * [ThinkingStatus], pagination, tool start times, and tool approvals/authorizations in sync.
 */
internal class ChatEngine(
    val messages: StateFlow<List<AIMessage>>,
    val status: StateFlow<ThinkingStatus>,
    val hasOlderMessages: StateFlow<Boolean>,
    val send: (String, List<Uri>, Map<String, Any?>?) -> Unit,
    val stop: () -> Unit,
    val retry: () -> Unit,
    val clearError: () -> Unit,
    val loadOlderMessages: () -> Unit,
    val decideTool: (String, Boolean) -> Unit,
    val connectTool: (String, String) -> Unit,
    val declineToolAuthorization: (String) -> Unit,
    /** The question whose send failed, which retry() would ask again, or null. */
    val unsent: () -> PendingAttempt? = { null },
    /** Whether a page of older messages is on its way. */
    val isLoadingOlderMessages: StateFlow<Boolean> = MutableStateFlow(false),
    /** Whether a question was sent and no reply to it has started or failed yet. */
    val isSending: StateFlow<Boolean> = MutableStateFlow(false),
    /** Whether the latest stored message carries its reply's tool steps ([carriesToolSteps]). */
    val latestCarriesToolSteps: StateFlow<Boolean> = MutableStateFlow(false),
)

internal data class PendingAttempt(
    val text: String,
    val attachments: List<Uri> = emptyList(),
    val uiAction: Map<String, Any?>? = null,
)

private data class ToolDecisionState(
    val isSending: Boolean = false,
    val failed: Boolean = false,
)

/**
 * Connects [session] to a live [ChatEngine] bound to [scope].
 *
 * Persistent sessions (`session.session.conversationId.isNotEmpty()`) watch their Stream Chat
 * channel, fold live reasoning windows from `MessageUpdatedEvent`, and overlay streaming socket UI
 * onto channel messages with incremental per-id caching. Incognito sessions map `session.turnMessages`
 * directly without opening a Stream Chat channel.
 */
@OptIn(ExperimentalCoroutinesApi::class)
internal suspend fun connectChatEngine(
    session: AgentSession,
    context: Context?,
    scope: CoroutineScope,
    observedToolStarts: MutableMap<String, Long>,
    signIn: (suspend (url: String) -> Boolean)? = null,
): ChatEngine {
    val app = context?.applicationContext ?: context
    val isPersistent = session.session.conversationId.isNotEmpty()
    val channel: StateFlow<ChannelState?>? = if (isPersistent) {
        val channelContext = checkNotNull(app) {
            "StreamAgents needs an Android Context to watch a persistent chat channel."
        }
        session.channelState(channelContext, scope, CHANNEL_PAGE_SIZE)
    } else {
        null
    }

    val baseMessagesFlow = MutableStateFlow<List<AIMessage>>(emptyList())
    val pendingAttemptFlow = MutableStateFlow<PendingAttempt?>(null)
    val hasOlderMessagesFlow = MutableStateFlow(false)
    val loadingOlderFlow = MutableStateFlow(false)
    val inFlightFlow = MutableStateFlow(false)
    val sendErrorFlow = MutableStateFlow<Throwable?>(null)
    // Kept apart from sendErrorFlow: a page of older messages that failed is no question to ask again.
    val pagingErrorFlow = MutableStateFlow<Throwable?>(null)
    val agentFailedFlow = MutableStateFlow(false)
    val suppressedStopFlow = MutableStateFlow(false)
    val stoppedMessageIdFlow = MutableStateFlow<String?>(null)
    val pendingDecisionsFlow = MutableStateFlow<Map<String, ToolDecisionState>>(emptyMap())
    val latestCarriesToolStepsFlow = MutableStateFlow(false)

    var pendingAnchor: String? = null
    var lastAttempt: PendingAttempt? = null
    var sawActiveSinceSend = false
    var sendJob: Job? = null
    var loadOlderJob: Job? = null

    fun pruneSettledDecisions(messages: List<AIMessage>) {
        val current = pendingDecisionsFlow.value
        if (current.isEmpty()) return
        val awaitingIds = HashSet<String>()
        for (message in messages) {
            for (part in message.parts) {
                val call = (part as? MessagePart.Tool)?.call ?: continue
                if (call.status.requiresUserAction) {
                    awaitingIds += call.id
                }
            }
        }
        val toRemove = current.keys.filter { it !in awaitingIds }
        if (toRemove.isNotEmpty()) {
            pendingDecisionsFlow.update { it - toRemove.toSet() }
        }
    }

    fun onBaseMessagesUpdated(updated: List<AIMessage>) {
        baseMessagesFlow.value = updated
        pruneSettledDecisions(updated)

        val stoppedId = stoppedMessageIdFlow.value
        if (stoppedId != null) {
            val stoppedStillGenerating = updated.any { it.id == stoppedId && it.isGenerating }
            val newerGenerating = updated.any { it.id != stoppedId && it.isGenerating }
            if (!stoppedStillGenerating || newerGenerating) {
                stoppedMessageIdFlow.value = null
            }
        }

        val anchor = pendingAnchor
        if (pendingAttemptFlow.value != null && sendErrorFlow.value == null) {
            val last = updated.lastOrNull()
            if (last != null && last.id != anchor) {
                pendingAttemptFlow.value = null
                if (last.role == MessageRole.Assistant) {
                    inFlightFlow.value = false
                }
            }
        } else if (inFlightFlow.value) {
            // The first question in an empty conversation has no earlier message to compare with, so any
            // assistant message after it counts as its reply. The reply can start and end between two reads of
            // the conversation state, so the message is the only sign that it came.
            val last = updated.lastOrNull()
            if (last != null && last.id != anchor && last.role == MessageRole.Assistant) {
                inFlightFlow.value = false
            }
        }
    }

    fun lookupToolStart(callId: String, status: ToolCallStatus, durationMs: Long?): Long? {
        observedToolStarts[callId]?.let { return it }
        if (!status.isFinished) {
            val start = System.currentTimeMillis() - (durationMs ?: 0L).coerceAtLeast(0L)
            observedToolStarts[callId] = start
            return start
        }
        return null
    }

    if (channel != null) {
        val reasoning = LiveReasoning()
        val thinking = MutableStateFlow<Map<String, Int>>(emptyMap())
        val liveUi = LiveUI()
        val streamed = MutableStateFlow(0)

        val subscription = session.chat(checkNotNull(app)).subscribe { event: ChatEvent ->
            if (event !is MessageUpdatedEvent) return@subscribe
            val cid = session.session.conversationId
            if (cid.isEmpty() || event.cid != cid) return@subscribe
            reasoning.read(event.message)
            val id = event.message.id
            thinking.update { it + (id to (it[id] ?: 0) + 1) }
        }
        scope.coroutineContext[Job]?.invokeOnCompletion { subscription.dispose() }

        scope.launch {
            session.conversation.collect { conv ->
                if (liveUi.observe(conv)) streamed.update { it + 1 }
            }
        }

        scope.launch {
            channel.flatMapLatest { it?.endOfOlderMessages?.map { end -> !end } ?: flowOf(false) }
                .distinctUntilChanged()
                .collect { hasOlderMessagesFlow.value = it }
        }

        scope.launch {
            channel.flatMapLatest { it?.messages ?: flowOf(emptyList()) }
                .map { list ->
                    list.lastOrNull { it.deletedAt == null }?.let { carriesToolSteps(it.extraData) } == true
                }
                .distinctUntilChanged()
                .collect { latestCarriesToolStepsFlow.value = it }
        }

        scope.launch {
            val kept = channel
                .flatMapLatest { it?.messages ?: flowOf(emptyList()) }
                .map { list -> list.filter { it.deletedAt == null } }
            val cache = HashMap<String, CachedChannelMessage>()
            combine(kept, thinking, streamed) { rawMessages, versions, _ ->
                val live = liveUi.overlay(rawMessages)
                val agentId = session.session.agentId
                val userId = session.backend.user?.id.orEmpty()
                val built = ArrayList<AIMessage>(rawMessages.size)
                for (msg in rawMessages) {
                    val id = msg.id
                    val version = versions[id] ?: 0
                    val liveData = live[id]
                    val existing = cache[id]
                    val item = if (
                        existing != null &&
                        existing.source == msg &&
                        existing.version == version &&
                        existing.live == liveData
                    ) {
                        existing.built
                    } else {
                        buildChannelMessage(msg, reasoning, liveData, ::lookupToolStart, agentId, userId).also {
                            cache[id] = CachedChannelMessage(msg, version, liveData, it)
                        }
                    }
                    built += item
                }
                if (cache.size > rawMessages.size) {
                    val activeIds = HashSet<String>(rawMessages.size)
                    for (msg in rawMessages) activeIds += msg.id
                    cache.keys.retainAll(activeIds)
                }
                built
            }.collect(::onBaseMessagesUpdated)
        }
    } else {
        scope.launch {
            val cache = HashMap<String, CachedTurnMessage>()
            session.turnMessages.collect { turns ->
                val built = ArrayList<AIMessage>(turns.size)
                for (turn in turns) {
                    val existing = cache[turn.id]
                    val item = if (existing != null && existing.source == turn) {
                        existing.built
                    } else {
                        buildTurnMessage(turn, ::lookupToolStart, session.backend.user?.id.orEmpty()).also {
                            cache[turn.id] = CachedTurnMessage(turn, it)
                        }
                    }
                    built += item
                }
                if (cache.size > turns.size) {
                    val activeIds = HashSet<String>(turns.size)
                    for (turn in turns) activeIds += turn.id
                    cache.keys.retainAll(activeIds)
                }
                onBaseMessagesUpdated(built)
            }
        }
    }

    // Track agent conversation state transitions so inFlight settles cleanly once a turn ends.
    scope.launch {
        session.conversation.collect { conv ->
            val active = conv.state is Conversation.State.Responding ||
                conv.state is Conversation.State.Working
            if (active) {
                sawActiveSinceSend = true
            } else if (sawActiveSinceSend && inFlightFlow.value) {
                sawActiveSinceSend = false
                inFlightFlow.value = false
            }
        }
    }

    // Observe model/STS errors and recovery events from the session socket.
    scope.launch {
        session.events().collect { event ->
            val errorContext = event.error?.context
            when {
                errorContext == AgentEvent.ErrorContext.Llm ||
                    errorContext == AgentEvent.ErrorContext.Sts -> {
                    agentFailedFlow.value = true
                    inFlightFlow.value = false
                    suppressedStopFlow.value = false
                }

                event.kind == AgentEvent.Kind.Responding -> {
                    agentFailedFlow.value = false
                    suppressedStopFlow.value = false
                }

                event.kind == AgentEvent.Kind.ToolApprovalIgnored -> {
                    val ignoredId = event.string("tool_call_id").ifEmpty { event.string("id") }
                    if (ignoredId.isNotEmpty()) {
                        pendingDecisionsFlow.update { if (ignoredId in it) it - ignoredId else it }
                    }
                }
            }
        }
    }

    val messagesFlow: StateFlow<List<AIMessage>> = combine(
        baseMessagesFlow,
        pendingAttemptFlow,
        pendingDecisionsFlow,
    ) { base, pending, decisions ->
        val overlaid = if (decisions.isEmpty()) base else overlayToolDecisions(base, decisions)
        if (pending == null) overlaid else overlaid + pending.asPendingMessage()
    }.stateIn(scope, SharingStarted.Eagerly, emptyList())

    val statusFlow: StateFlow<ThinkingStatus> = combine(
        baseMessagesFlow,
        inFlightFlow,
        session.conversation,
        sendErrorFlow,
        agentFailedFlow,
        suppressedStopFlow,
        stoppedMessageIdFlow,
        pagingErrorFlow,
    ) { values ->
        @Suppress("UNCHECKED_CAST")
        val messages = values[0] as List<AIMessage>
        val inFlight = values[1] as Boolean
        val conv = values[2] as Conversation
        val sendErr = values[3] as Throwable?
        val agentFailed = values[4] as Boolean
        val suppressed = values[5] as Boolean
        val stoppedId = values[6] as String?
        val pagingErr = values[7] as Throwable?
        computeThinkingStatus(
            messages = messages,
            inFlight = inFlight,
            conversationState = if (suppressed) Conversation.State.Idle else conv.state,
            sendError = sendErr,
            agentFailed = agentFailed,
            stoppedMessageId = stoppedId,
            pagingError = pagingErr,
        )
    }.distinctUntilChanged().stateIn(scope, SharingStarted.Eagerly, ThinkingStatus.Idle)

    fun doSend(text: String, attachments: List<Uri>, sentAction: Map<String, Any?>?) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        // An empty action says nothing, so only the person's words go.
        val uiAction = sentAction?.takeIf { it.isNotEmpty() }
        val problem = uiAction?.let(::uiActionProblem)
        if (problem != null) {
            // The router would refuse it, and the person's message with it: nothing is sent, and
            // Retry has nothing to send again.
            lastAttempt = null
            pendingAttemptFlow.value = null
            sendErrorFlow.value = AgentsException.Configuration(problem)
            return
        }

        val attempt = PendingAttempt(text = trimmed, attachments = attachments, uiAction = uiAction)
        lastAttempt = attempt
        pendingAnchor = baseMessagesFlow.value.lastOrNull()?.id
        sendErrorFlow.value = null
        pagingErrorFlow.value = null
        agentFailedFlow.value = false
        suppressedStopFlow.value = false
        stoppedMessageIdFlow.value = null
        sawActiveSinceSend = false
        pendingAttemptFlow.value = attempt
        inFlightFlow.value = true

        sendJob?.cancel()
        sendJob = scope.launch {
            try {
                if (attachments.isEmpty()) {
                    session.responses.create(text = trimmed, uiAction = uiAction)
                } else {
                    val attachmentContext = checkNotNull(app) {
                        "StreamAgents needs an Android Context to send photo or audio attachments."
                    }
                    val (audioUris, imageUris) = attachments.partition { AudioNotes.isAudioUri(attachmentContext, it) }
                    val images = encodeImageSources(attachmentContext, imageUris)
                    val audio = audioUris.firstOrNull()?.let { AudioNotes.source(attachmentContext, it) }
                    session.responses.create(text = trimmed, images = images, audio = audio, uiAction = uiAction)
                }
                // Sent: nothing is left for retry() to ask again.
                if (lastAttempt === attempt) lastAttempt = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                inFlightFlow.value = false
                sendErrorFlow.value = e
                pendingAttemptFlow.value = attempt
            }
        }
    }

    fun doClearError() {
        val hadSendError = sendErrorFlow.value != null
        sendErrorFlow.value = null
        pagingErrorFlow.value = null
        agentFailedFlow.value = false
        if (hadSendError) {
            pendingAttemptFlow.value = null
        }
    }

    fun doStop() {
        val hadActiveStatus = statusFlow.value.isBusy
        sendJob?.cancel()
        sendJob = null
        inFlightFlow.value = false
        suppressedStopFlow.value = true
        sawActiveSinceSend = false

        val currentMessages = baseMessagesFlow.value
        val generating = currentMessages.lastOrNull { it.isGenerating }
        if (generating != null) {
            stoppedMessageIdFlow.value = generating.id
            pendingAttemptFlow.value = null
        } else if (
            hadActiveStatus ||
            (pendingAnchor != null && currentMessages.isNotEmpty() && currentMessages.last().id != pendingAnchor)
        ) {
            pendingAttemptFlow.value = null
        }

        scope.launch {
            runCatching { session.interrupt() }
        }
    }

    fun doRetry() {
        val currentStatus = statusFlow.value
        if (currentStatus is ThinkingStatus.Error && !currentStatus.canRetry) {
            agentFailedFlow.value = false
            pagingErrorFlow.value = null
            return
        }
        val attempt = lastAttempt
        if (attempt != null) {
            doSend(attempt.text, attempt.attachments, attempt.uiAction)
        } else {
            doClearError()
        }
    }

    fun doLoadOlderMessages() {
        val cid = channel?.value?.cid ?: return
        if (!hasOlderMessagesFlow.value || loadOlderJob?.isActive == true) return
        loadingOlderFlow.value = true
        loadOlderJob = scope.launch {
            try {
                val page = ChatClient.instance().loadOlderMessages(cid, CHANNEL_PAGE_SIZE).await()
                if (page is Result.Failure) {
                    if (!page.isCanceled) pagingErrorFlow.value = AgentsException.ChatFailed(page.value.message)
                } else {
                    pagingErrorFlow.value = null
                }
            } finally {
                loadingOlderFlow.value = false
            }
        }
    }

    fun doDecideTool(toolCallId: String, allowed: Boolean) {
        if (pendingDecisionsFlow.value[toolCallId]?.isSending == true) return
        pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = true, failed = false)) }
        scope.launch {
            try {
                val rawMessages = channel?.value?.messages?.value.orEmpty()
                val shown = session.shownToolCall(rawMessages, toolCallId)
                if (shown != null) {
                    session.decide(shown, allowed)
                } else {
                    if (session.approvals.value.none { it.id == toolCallId }) {
                        throw AgentsException.Configuration(
                            "no reply of the agent's shows tool call $toolCallId waiting for an answer",
                        )
                    }
                    session.decide(toolCallId, allowed)
                }
            } catch (e: CancellationException) {
                pendingDecisionsFlow.update { it - toolCallId }
                throw e
            } catch (_: Throwable) {
                pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = false, failed = true)) }
            }
        }
    }

    fun doConnectTool(toolCallId: String, url: String) {
        if (pendingDecisionsFlow.value[toolCallId]?.isSending == true) return
        val handler = signIn
        // Anybody in the channel can post a step with a page of their own under a real call's id:
        // only the page the agent's reply asks this person to sign in at opens.
        val page = signInPage(baseMessagesFlow.value, toolCallId)
        if (handler == null || page == null || page != url) {
            pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = false, failed = true)) }
            return
        }
        pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = true, failed = false)) }
        scope.launch {
            try {
                val connected = handler(page)
                if (!connected) {
                    pendingDecisionsFlow.update { it - toolCallId }
                }
            } catch (e: CancellationException) {
                pendingDecisionsFlow.update { it - toolCallId }
                throw e
            } catch (_: Throwable) {
                pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = false, failed = true)) }
            }
        }
    }

    fun doDeclineToolAuthorization(toolCallId: String) {
        if (pendingDecisionsFlow.value[toolCallId]?.isSending == true) return
        // Only a call the agent's reply shows waiting for this person to sign in can be declined.
        if (signInPage(baseMessagesFlow.value, toolCallId) == null) {
            pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = false, failed = true)) }
            return
        }
        pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = true, failed = false)) }
        scope.launch {
            try {
                session.declineLogin(toolCallId)
            } catch (e: CancellationException) {
                pendingDecisionsFlow.update { it - toolCallId }
                throw e
            } catch (_: Throwable) {
                pendingDecisionsFlow.update { it + (toolCallId to ToolDecisionState(isSending = false, failed = true)) }
            }
        }
    }

    return ChatEngine(
        messages = messagesFlow,
        status = statusFlow,
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        send = ::doSend,
        stop = ::doStop,
        retry = ::doRetry,
        clearError = ::doClearError,
        loadOlderMessages = ::doLoadOlderMessages,
        decideTool = ::doDecideTool,
        connectTool = ::doConnectTool,
        declineToolAuthorization = ::doDeclineToolAuthorization,
        unsent = { lastAttempt?.takeIf { sendErrorFlow.value != null } },
        isLoadingOlderMessages = loadingOlderFlow.asStateFlow(),
        isSending = inFlightFlow.asStateFlow(),
        latestCarriesToolSteps = latestCarriesToolStepsFlow.asStateFlow(),
    )
}

/** [PendingAttempt] as the person's message, shown while it waits to be sent. */
internal fun PendingAttempt.asPendingMessage(id: String = PENDING_MESSAGE_ID): AIMessage = AIMessage(
    id = id,
    role = MessageRole.User,
    text = text,
    attachments = attachments.map { MessageAttachment.image(it) },
)

/** Creates an offline in-memory [ChatEngine] for `@Preview`, demos, and Compose UI tests. */
internal fun createPreviewChatEngine(
    scope: CoroutineScope,
    initialMessages: List<AIMessage>,
    initialStatus: ThinkingStatus,
    reply: (suspend (String) -> String)?,
    onSend: (String) -> Unit,
    onStop: () -> Unit,
): ChatEngine {
    val items = initialMessages.toMutableList()
    val messagesFlow = MutableStateFlow(initialMessages)
    val statusFlow = MutableStateFlow(initialStatus)
    val hasOlderMessagesFlow = MutableStateFlow(false)

    var replyJob: Job? = null
    var lastPrompt: String? = null

    fun streamPreviewReply(prompt: String) {
        val responder = reply ?: return
        lastPrompt = prompt
        replyJob?.cancel()
        replyJob = scope.launch {
            try {
                statusFlow.value = ThinkingStatus.Thinking()
                delay(350L)
                val fullReply = responder(prompt)
                val assistantId = "preview-reply-${items.size + 1}"
                val index = items.size
                val words = fullReply.split(" ")
                val builder = StringBuilder()
                items += AIMessage(
                    id = assistantId,
                    role = MessageRole.Assistant,
                    text = "",
                    isGenerating = true,
                )
                statusFlow.value = ThinkingStatus.Streaming
                for ((i, word) in words.withIndex()) {
                    if (i > 0) builder.append(' ')
                    builder.append(word)
                    val stillGenerating = i < words.lastIndex
                    items[index] = AIMessage(
                        id = assistantId,
                        role = MessageRole.Assistant,
                        text = builder.toString(),
                        isGenerating = stillGenerating,
                    )
                    messagesFlow.value = items.toList()
                    delay(28L)
                }
                statusFlow.value = ThinkingStatus.Idle
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                statusFlow.value = ThinkingStatus.Error(
                    message = e.message.orEmpty(),
                    cause = e,
                )
            }
        }
    }

    fun doSend(text: String, attachments: List<Uri>) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        statusFlow.value = ThinkingStatus.Idle
        val previewAttachments = attachments.map { uri ->
            MessageAttachment.image(uri = uri, name = uri.lastPathSegment)
        }
        items += AIMessage(
            id = "preview-${items.size + 1}",
            role = MessageRole.User,
            text = trimmed,
            attachments = previewAttachments,
        )
        messagesFlow.value = items.toList()
        onSend(trimmed)
        streamPreviewReply(trimmed.ifBlank { "attachment" })
    }

    fun doStop() {
        replyJob?.cancel()
        replyJob = null
        statusFlow.value = ThinkingStatus.Idle
        val lastIndex = items.lastIndex
        val last = items.getOrNull(lastIndex)
        if (last != null && last.isGenerating) {
            items[lastIndex] = last.copy(isGenerating = false)
            messagesFlow.value = items.toList()
        }
        onStop()
    }

    fun doRetry() {
        statusFlow.value = ThinkingStatus.Idle
        val prompt = lastPrompt ?: return
        streamPreviewReply(prompt)
    }

    fun doClearError() {
        if (statusFlow.value is ThinkingStatus.Error) {
            statusFlow.value = ThinkingStatus.Idle
        }
    }

    return ChatEngine(
        messages = messagesFlow.asStateFlow(),
        status = statusFlow.asStateFlow(),
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        send = { text, attachments, _ -> doSend(text, attachments) },
        stop = ::doStop,
        retry = ::doRetry,
        clearError = ::doClearError,
        loadOlderMessages = {},
        decideTool = { _, _ -> },
        connectTool = { _, _ -> },
        declineToolAuthorization = {},
    )
}

// ---------------------------------------------------------------------------
// Message builders, decision overlay & incremental caches
// ---------------------------------------------------------------------------

private class CachedChannelMessage(
    val source: Message,
    val version: Int,
    val live: Map<String, Any?>?,
    val built: AIMessage,
)

private class CachedTurnMessage(
    val source: TurnMessage,
    val built: AIMessage,
)

/**
 * [message] as the conversation shows it. A tool call on it asks the person [userId] to allow it
 * or to sign in only when the session's agent, [agentId], wrote it, and the call waits for them
 * or for nobody named: anybody in the channel can post a message carrying a tool call step.
 */
internal fun buildChannelMessage(
    message: Message,
    reasoning: LiveReasoning,
    liveCustomData: Map<String, Any?>?,
    startTimeLookup: (callId: String, status: ToolCallStatus, durationMs: Long?) -> Long?,
    agentId: String,
    userId: String,
): AIMessage {
    val customData = if (liveCustomData != null) {
        message.extraData + liveCustomData
    } else {
        message.extraData
    }
    val isAgents = agentId.isNotEmpty() && message.user.id == agentId
    return AIMessage(
        id = message.id,
        role = if (message.isAgentReply) MessageRole.Assistant else MessageRole.User,
        text = message.text,
        isGenerating = message.extraData["generating"] == true,
        parts = parseMessageParts(
            rawSteps = message.attachments.map { attachment ->
                attachment.type.orEmpty() to (attachment.extraData + ("name" to (attachment.name ?: attachment.extraData["name"])))
            },
            text = message.text,
            customData = customData,
            liveReasoningLookup = { stepId -> reasoning[message.id, stepId] },
            startTimeLookup = startTimeLookup,
            asksPerson = { target -> isAgents && (target.isNullOrEmpty() || target == userId) },
        ),
        attachments = parseMediaAttachments(message.attachments),
    )
}

/** One of an incognito session's turns, which its socket carried, so the agent's. */
private fun buildTurnMessage(
    turn: TurnMessage,
    startTimeLookup: (callId: String, status: ToolCallStatus, durationMs: Long?) -> Long?,
    userId: String,
): AIMessage = AIMessage(
    id = turn.id,
    role = if (turn.isAgentReply) MessageRole.Assistant else MessageRole.User,
    text = turn.text,
    isGenerating = turn.isGenerating,
    parts = parseMessageParts(
        rawSteps = turn.steps.map { it.type to it.fields },
        text = turn.text,
        customData = turn.customData,
        liveReasoningLookup = { stepId -> turn.reasoning[stepId] },
        startTimeLookup = startTimeLookup,
        asksPerson = { target -> target.isNullOrEmpty() || target == userId },
    ),
)

/**
 * The page the newest of [messages] that asks the person to sign in for call [toolCallId] shows,
 * or null. Only a message built to ask them carries one (see [buildChannelMessage]).
 */
internal fun signInPage(messages: List<AIMessage>, toolCallId: String): String? {
    for (message in messages.asReversed()) {
        for (part in message.parts) {
            val call = (part as? MessagePart.Tool)?.call ?: continue
            if (call.id != toolCallId || call.status != ToolCallStatus.AwaitingAuthorization) continue
            call.authorization?.url?.takeIf { it.isNotBlank() }?.let { return it }
        }
    }
    return null
}

private fun overlayToolDecisions(
    messages: List<AIMessage>,
    decisions: Map<String, ToolDecisionState>,
): List<AIMessage> = messages.map { message ->
    var changed = false
    val updatedParts = message.parts.map { part ->
        val tool = (part as? MessagePart.Tool)?.call
        val decision = tool?.let { decisions[it.id] }
        if (tool == null || decision == null) {
            part
        } else {
            changed = true
            MessagePart.Tool(
                tool.copy(
                    approval = tool.approval?.copy(
                        isSending = decision.isSending,
                        failed = decision.failed,
                    ),
                    authorization = tool.authorization?.copy(
                        isSending = decision.isSending,
                        failed = decision.failed,
                    ),
                ),
            )
        }
    }
    if (changed) message.copy(parts = updatedParts) else message
}

// ---------------------------------------------------------------------------
// Attachment & structured part parsing
// ---------------------------------------------------------------------------

private val Message.isAgentReply: Boolean
    get() = extraData["ai_generated"] == true ||
        (extraData["support_runtime"] as? Map<*, *>)?.get("role") == "assistant"

private fun isReasoningStepType(type: String): Boolean =
    type == "ai_reasoning" || type == "reasoning"

private fun isToolCallStepType(type: String, fields: Map<String, Any?>): Boolean =
    type == "ai_tool_call" || type == "tool_call" || fields["tool_call_id"] != null

private fun isSourceStepType(type: String): Boolean =
    type == "ai_source" || type == "source"

internal fun parseMessageParts(
    rawSteps: List<Pair<String, Map<String, Any?>>>,
    text: String = "",
    customData: Map<String, Any?> = emptyMap(),
    liveReasoningLookup: (stepId: String) -> String? = { null },
    startTimeLookup: (callId: String, status: ToolCallStatus, durationMs: Long?) -> Long? = { _, _, _ -> null },
    asksPerson: (targetUserId: String?) -> Boolean = { false },
): List<MessagePart> {
    val result = ArrayList<MessagePart>(rawSteps.size + 3)
    val seenSources = HashSet<String>()
    var reasoningIndex = 0
    rawSteps.forEachIndexed { index, (type, fields) ->
        when {
            isReasoningStepType(type) -> {
                reasoningIndex += 1
                val stepId = (fields["id"] as? String)?.takeIf { it.isNotEmpty() } ?: "r$reasoningIndex"
                val storedText = (fields["text"] as? String)?.takeIf { it.isNotEmpty() }
                    ?: (fields["preview"] as? String)?.takeIf { it.isNotEmpty() }
                    ?: (fields["summary"] as? String).orEmpty()
                val liveText = liveReasoningLookup(stepId)?.takeIf { it.isNotEmpty() }
                val rawStatus = (fields["status"] as? String)?.lowercase(Locale.US)
                val isStreaming = rawStatus == "streaming" || rawStatus == "in_progress" || rawStatus == "running"
                val durationMs = (fields["duration_ms"] as? Number)?.toLong()?.takeIf { it >= 0L }
                result += MessagePart.Reasoning(
                    id = stepId,
                    text = liveText ?: storedText,
                    isStreaming = isStreaming,
                    durationMs = durationMs,
                )
            }

            isToolCallStepType(type, fields) -> {
                val id = (fields["id"] as? String ?: fields["tool_call_id"] as? String)
                    ?.takeIf { it.isNotEmpty() }
                    ?: "tool-$index"
                val name = (fields["name"] as? String ?: fields["tool"] as? String).orEmpty()
                val status = ToolCallStatus.fromWire(fields["status"] as? String)
                val displayTitle = (fields["display_title"] as? String ?: fields["title"] as? String)
                    ?.takeIf { it.isNotBlank() }
                val summary = (fields["summary"] as? String)?.takeIf { it.isNotBlank() }
                val durationMs = (fields["duration_ms"] as? Number)?.toLong()?.takeIf { it >= 0L }
                val title = displayTitle ?: humanizeToolName(name)
                val detail = summary?.takeIf { it != title }
                // A call asks to be allowed, or for a sign-in, only where it is this person's to answer.
                val asks = asksPerson(fields["target_user_id"] as? String)
                val approval = if (asks) parseToolApproval(id, fields, status, name, displayTitle, summary) else null
                val authorization = if (asks) parseToolAuthorization(id, fields, status, displayTitle, summary) else null
                result += MessagePart.Tool(
                    ToolCall(
                        id = id,
                        name = name,
                        title = title,
                        status = status,
                        detail = detail,
                        startedAtMillis = startTimeLookup(id, status, durationMs),
                        durationMs = durationMs,
                        approval = approval,
                        authorization = authorization,
                    ),
                )
            }

            isSourceStepType(type) -> {
                parseSourcePart(fields, fallbackId = "source-$index")?.let { source ->
                    if (seenSources.add(source.id)) {
                        result += source
                    }
                }
            }
        }
    }

    if (text.isNotEmpty()) {
        result += MessagePart.Text(text = text)
    }

    parseUIPart(customData["ai_ui"])?.let { ui ->
        result += ui
    }

    parseCustomSources(customData).forEach { source ->
        if (seenSources.add(source.id)) {
            result += source
        }
    }

    return result
}

private fun parseUIPart(raw: Any?): MessagePart.UI? {
    val map = raw as? Map<*, *> ?: return null
    val content = (map["content"] as? String)?.takeIf { it.isNotBlank() } ?: return null
    // Like the document a reply's UI shows from, a field that names no format carries none.
    val format = (map["format"] as? String)?.takeIf { it.isNotBlank() } ?: return null
    val status = (map["status"] as? String)?.lowercase(Locale.US)
    val version = (map["version"] as? String)?.takeIf { it.isNotBlank() }
    return MessagePart.UI(
        format = format,
        content = content,
        isStreaming = status == "streaming",
        version = version,
        raw = map.entries.associate { (key, value) -> key.toString() to value },
    )
}

private fun parseCustomSources(customData: Map<String, Any?>): List<MessagePart.Source> {
    val supportMessage = customData["support_message"] as? Map<*, *>
    val rawList = (supportMessage?.get("sources") as? List<*>)
        ?: (customData["sources"] as? List<*>)
        ?: return emptyList()
    if (rawList.isEmpty()) return emptyList()
    return rawList.mapIndexedNotNull { index, entry ->
        val map = entry as? Map<*, *> ?: return@mapIndexedNotNull null
        parseSourcePart(map, fallbackId = "source-$index")
    }
}

private fun parseSourcePart(fields: Map<*, *>, fallbackId: String): MessagePart.Source? {
    val url = (fields["url"] as? String)?.trim()?.takeIf { it.isNotEmpty() } ?: return null
    val title = (fields["title"] as? String)?.trim()?.takeIf { it.isNotEmpty() } ?: url
    val id = (fields["id"] as? String)?.trim()?.takeIf { it.isNotEmpty() } ?: fallbackId
    val citation = (fields["citation"] as? String)?.trim()?.takeIf { it.isNotEmpty() }
    return MessagePart.Source(
        id = id,
        title = title,
        url = url,
        citation = citation,
    )
}

private fun parseToolApproval(
    id: String,
    fields: Map<String, Any?>,
    status: ToolCallStatus,
    name: String,
    displayTitle: String?,
    summary: String?,
): ToolApproval? {
    val map = fields["approval"] as? Map<*, *>
    if (map != null) {
        return ToolApproval(
            id = id,
            title = (map["title"] as? String)?.takeIf { it.isNotBlank() }
                ?: displayTitle
                ?: humanizeToolName(name),
            message = (map["message"] as? String).orEmpty(),
            reason = (map["reason"] as? String)?.takeIf { it.isNotBlank() },
            allowTitle = (map["allow_title"] as? String)?.takeIf { it.isNotBlank() }.orEmpty(),
            declineTitle = (map["decline_title"] as? String)?.takeIf { it.isNotBlank() }.orEmpty(),
        )
    }
    if (status == ToolCallStatus.AwaitingApproval) {
        return ToolApproval(
            id = id,
            title = displayTitle ?: humanizeToolName(name),
            message = summary.orEmpty(),
        )
    }
    return null
}

private fun parseToolAuthorization(
    id: String,
    fields: Map<String, Any?>,
    status: ToolCallStatus,
    displayTitle: String?,
    summary: String?,
): ToolAuthorization? {
    val map = (fields["authorization"] ?: fields["oauth"]) as? Map<*, *>
    if (map != null) {
        val rawUrl = (map["url"] as? String ?: map["launch_url"] as? String).orEmpty()
        val handoff = (map["handoff_token"] as? String).orEmpty()
        val fullUrl = if (rawUrl.isNotEmpty() && handoff.isNotEmpty() && "#handoff_token=" !in rawUrl) {
            "$rawUrl#handoff_token=$handoff"
        } else {
            rawUrl
        }
        val providerName = (map["provider_name"] as? String ?: map["provider"] as? String)
            ?.takeIf { it.isNotBlank() }
        val explicitTitle = (map["title"] as? String)?.takeIf { it.isNotBlank() }
        val authStatus = (map["status"] as? String)?.lowercase(Locale.US)
        val isRetryableFailure =
            (status == ToolCallStatus.Cancelled || status == ToolCallStatus.Failed) &&
                (authStatus == "failed" ||
                    authStatus == "expired" ||
                    (authStatus == null &&
                        (summary == "The sign-in did not go through" || summary == "The sign-in expired")))
        return ToolAuthorization(
            id = id,
            title = explicitTitle ?: if (providerName == null) displayTitle.orEmpty() else "",
            message = (map["message"] as? String).orEmpty(),
            url = fullUrl,
            connectTitle = (map["connect_title"] as? String)?.takeIf { it.isNotBlank() }.orEmpty(),
            declineTitle = (map["decline_title"] as? String)?.takeIf { it.isNotBlank() }.orEmpty(),
            failed = isRetryableFailure,
            canRetry = isRetryableFailure,
            providerName = providerName,
        )
    }
    if (status == ToolCallStatus.AwaitingAuthorization) {
        return ToolAuthorization(
            id = id,
            title = displayTitle.orEmpty(),
            message = summary.orEmpty(),
            url = (fields["url"] as? String ?: fields["launch_url"] as? String).orEmpty(),
        )
    }
    return null
}

private fun parseMediaAttachments(attachments: List<Attachment>): List<MessageAttachment> {
    if (attachments.isEmpty()) return emptyList()
    return attachments.mapNotNull { attachment ->
        val type = attachment.type.orEmpty()
        if (isReasoningStepType(type) || isToolCallStepType(type, attachment.extraData) || isSourceStepType(type)) {
            return@mapNotNull null
        }

        val mime = attachment.mimeType
        val isAudio = type == "audio" ||
            type == "voiceRecording" ||
            mime?.startsWith("audio/") == true
        val isImage = type == "image" || mime?.startsWith("image/") == true
        val isVideo = type == "video" || mime?.startsWith("video/") == true
        val size = attachment.fileSize.toLong().takeIf { it > 0L }
        val name = attachment.title ?: attachment.name

        when {
            isAudio -> (attachment.assetUrl ?: attachment.titleLink)?.takeIf { it.isNotBlank() }?.let { url ->
                val extras = buildMap<String, Any> {
                    attachment.extraData["duration"]?.let { put("duration", it) }
                    attachment.extraData["waveform_data"]?.let { put("waveform", it) }
                    attachment.extraData["waveform"]?.let { put("waveform", it) }
                }
                MessageAttachment(
                    kind = MessageAttachment.Kind.Audio,
                    uri = Uri.parse(url),
                    name = name,
                    size = size,
                    mimeType = mime ?: "audio/mp4",
                    extraData = extras,
                )
            }

            isImage -> (attachment.imageUrl ?: attachment.thumbUrl ?: attachment.assetUrl)
                ?.takeIf { it.isNotBlank() }
                ?.let { url ->
                    MessageAttachment(
                        kind = MessageAttachment.Kind.Image,
                        uri = Uri.parse(url),
                        name = name,
                        size = size,
                        mimeType = mime ?: "image/*",
                    )
                }

            isVideo -> (attachment.assetUrl ?: attachment.titleLink ?: attachment.thumbUrl)
                ?.takeIf { it.isNotBlank() }
                ?.let { url ->
                    val extras = buildMap<String, Any> {
                        attachment.thumbUrl?.takeIf { it.isNotBlank() }?.let { put("thumb_url", it) }
                        attachment.extraData["duration"]?.let { put("duration", it) }
                    }
                    MessageAttachment(
                        kind = MessageAttachment.Kind.Video,
                        uri = Uri.parse(url),
                        name = name,
                        size = size,
                        mimeType = mime ?: "video/*",
                        extraData = extras,
                    )
                }

            type == "file" -> (attachment.assetUrl ?: attachment.titleLink)
                ?.takeIf { it.isNotBlank() }
                ?.let { url ->
                    MessageAttachment.file(
                        uri = Uri.parse(url),
                        name = name,
                        size = size,
                        mimeType = mime,
                    )
                }

            else -> null
        }
    }
}

// ---------------------------------------------------------------------------
// ThinkingStatus derivation & local photo encoding
// ---------------------------------------------------------------------------

internal fun computeThinkingStatus(
    messages: List<AIMessage>,
    inFlight: Boolean,
    conversationState: Conversation.State,
    sendError: Throwable?,
    agentFailed: Boolean,
    stoppedMessageId: String?,
    pagingError: Throwable? = null,
): ThinkingStatus {
    val isStreaming = messages.any { it.isGenerating && it.id != stoppedMessageId }
    if (isStreaming) return ThinkingStatus.Streaming

    if (conversationState is Conversation.State.Working) {
        return ThinkingStatus.Thinking(
            skills = conversationState.skills,
            isWorking = true,
        )
    }
    if (inFlight || conversationState is Conversation.State.Responding) {
        return ThinkingStatus.Thinking()
    }

    if (sendError != null) {
        return ThinkingStatus.Error(
            message = sendError.message?.takeIf { it.isNotBlank() }.orEmpty(),
            cause = sendError,
            canRetry = true,
        )
    }
    // Shown, but retry() only dismisses it: it is no question to ask again.
    if (pagingError != null) {
        return ThinkingStatus.Error(
            message = pagingError.message?.takeIf { it.isNotBlank() }.orEmpty(),
            cause = pagingError,
            canRetry = false,
        )
    }
    if (agentFailed) {
        return ThinkingStatus.Error(
            message = "",
            canRetry = false,
        )
    }
    return ThinkingStatus.Idle
}

/**
 * Encodes local photo [uris] to JPEG data URIs shrunk to at most [PHOTO_LONGEST_SIDE] px on the
 * longest side (quality [PHOTO_JPEG_QUALITY]). Uses [ImageDecoder] on API 28+ and [BitmapFactory]
 * with [ExifInterface] orientation correction on older Android versions.
 */
private suspend fun encodeImageSources(
    context: Context,
    uris: Collection<Uri>,
): List<ImageSource> {
    if (uris.isEmpty()) return emptyList()
    return withContext(Dispatchers.IO) {
        uris.map { uri ->
            val bitmap = decodePhotoBitmap(context, uri) ?: throw AgentsException.Configuration(
                "${uri.lastPathSegment ?: uri} is not a photo: the agent takes only photos",
            )
            val jpeg = ByteArrayOutputStream().use { out ->
                bitmap.compress(Bitmap.CompressFormat.JPEG, PHOTO_JPEG_QUALITY, out)
                out.toByteArray()
            }
            bitmap.recycle()
            ImageSource("data:image/jpeg;base64," + Base64.encodeToString(jpeg, Base64.NO_WRAP))
        }
    }
}

private fun decodePhotoBitmap(context: Context, uri: Uri): Bitmap? = try {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { decoder, info, _ ->
            val scale = photoScale(info.size.width, info.size.height)
            decoder.setTargetSize(
                (info.size.width * scale).roundToInt().coerceAtLeast(1),
                (info.size.height * scale).roundToInt().coerceAtLeast(1),
            )
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
        }
    } else {
        decodePhotoBitmapLegacy(context, uri)
    }
} catch (_: IOException) {
    null
} catch (_: SecurityException) {
    null
}

private fun decodePhotoBitmapLegacy(context: Context, uri: Uri): Bitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null

    val sample = Integer.highestOneBit(max(1, (1f / photoScale(bounds.outWidth, bounds.outHeight)).toInt()))
    val decoded = context.contentResolver.openInputStream(uri)?.use {
        BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = sample })
    } ?: return null

    val scaled = run {
        val scale = photoScale(decoded.width, decoded.height)
        if (scale >= 1f) {
            decoded
        } else {
            val targetW = (decoded.width * scale).roundToInt().coerceAtLeast(1)
            val targetH = (decoded.height * scale).roundToInt().coerceAtLeast(1)
            Bitmap.createScaledBitmap(decoded, targetW, targetH, true).also {
                if (it !== decoded) decoded.recycle()
            }
        }
    }

    val orientation = try {
        context.contentResolver.openInputStream(uri)?.use { stream ->
            ExifInterface(stream).getAttributeInt(
                ExifInterface.TAG_ORIENTATION,
                ExifInterface.ORIENTATION_NORMAL,
            )
        } ?: ExifInterface.ORIENTATION_NORMAL
    } catch (_: Exception) {
        ExifInterface.ORIENTATION_NORMAL
    }

    return applyExifOrientation(scaled, orientation)
}

private fun applyExifOrientation(bitmap: Bitmap, orientation: Int): Bitmap {
    val matrix = Matrix()
    when (orientation) {
        ExifInterface.ORIENTATION_FLIP_HORIZONTAL -> matrix.setScale(-1f, 1f)
        ExifInterface.ORIENTATION_ROTATE_180 -> matrix.setRotate(180f)
        ExifInterface.ORIENTATION_FLIP_VERTICAL -> matrix.setScale(1f, -1f)
        ExifInterface.ORIENTATION_TRANSPOSE -> {
            matrix.setRotate(90f)
            matrix.postScale(-1f, 1f)
        }
        ExifInterface.ORIENTATION_ROTATE_90 -> matrix.setRotate(90f)
        ExifInterface.ORIENTATION_TRANSVERSE -> {
            matrix.setRotate(-90f)
            matrix.postScale(-1f, 1f)
        }
        ExifInterface.ORIENTATION_ROTATE_270 -> matrix.setRotate(270f)
        else -> return bitmap
    }
    return Bitmap.createBitmap(bitmap, 0, 0, bitmap.width, bitmap.height, matrix, true).also {
        if (it !== bitmap) bitmap.recycle()
    }
}

private fun photoScale(width: Int, height: Int): Float =
    if (width <= 0 || height <= 0) 1f else minOf(1f, PHOTO_LONGEST_SIDE.toFloat() / max(width, height))

private val Result.Failure.isCanceled: Boolean
    get() = (value as? io.getstream.result.Error.ThrowableError)?.cause is CancellationException

private suspend fun <T : Any> Call<T>.await(): Result<T> =
    withContext(Dispatchers.IO) { execute() }
