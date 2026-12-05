package io.getstream.agents.android.compose

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.net.Uri
import android.os.Build
import android.util.Base64
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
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

/**
 * Native Compose conversation state holder bridging an [AgentSession] (either backed by a
 * persistent Stream Chat channel or an incognito session's live turns) to [SessionScreen],
 * [MessageList], and [MessageInput].
 */
@Stable
public class ConversationState internal constructor(
    public val messages: StateFlow<List<ConversationMessage>>,
    public val pendingMessage: StateFlow<PendingMessage?>,
    public val status: StateFlow<ConversationStatus>,
    public val activity: StateFlow<AgentActivity?>,
    public val error: StateFlow<Throwable?>,
    public val hasOlderMessages: StateFlow<Boolean>,
    public val approver: ToolApprover?,
    private val sendAction: (String, List<Uri>) -> Unit,
    private val stopAction: () -> Unit,
    private val retryAction: () -> Unit,
    private val clearErrorAction: () -> Unit,
    private val loadOlderAction: () -> Unit,
) {
    /** Sends [text] and optional local [attachments] (photos and/or audio note) to the agent. */
    public fun send(text: String, attachments: List<Uri> = emptyList()) {
        sendAction(text, attachments)
    }

    /** Stops the response currently in flight (`session.interrupt()`). */
    public fun stop() {
        stopAction()
    }

    /** Retries the last failed send, or dismisses a model-reported [AgentError]. */
    public fun retry() {
        retryAction()
    }

    /** Clears the current error banner state. */
    public fun clearError() {
        clearErrorAction()
    }

    /** Loads the next page of older messages for persistent Stream Chat conversations. */
    public fun loadOlderMessages() {
        loadOlderAction()
    }
}

/**
 * Connects [session] to a live [ConversationState] bound to [scope].
 *
 * Persistent sessions (`session.session.conversationId.isNotEmpty()`) watch their Stream Chat
 * channel, fold live reasoning windows from `MessageUpdatedEvent`, and overlay streaming socket UI
 * onto channel messages with incremental per-id caching. Incognito sessions map `session.turnMessages`
 * directly without opening a Stream Chat channel.
 */
@OptIn(ExperimentalCoroutinesApi::class)
internal suspend fun connectConversationState(
    session: AgentSession,
    context: Context,
    scope: CoroutineScope,
    signIn: (suspend (url: String) -> Boolean)? = null,
): ConversationState {
    val app = context.applicationContext ?: context
    val isPersistent = session.session.conversationId.isNotEmpty()
    val channel: StateFlow<ChannelState?>? = if (isPersistent) {
        session.channelState(app, scope, CHANNEL_PAGE_SIZE)
    } else {
        null
    }

    val messagesFlow = MutableStateFlow<List<ConversationMessage>>(emptyList())
    val pendingMessageFlow = MutableStateFlow<PendingMessage?>(null)
    val hasOlderMessagesFlow = MutableStateFlow(false)
    val inFlightFlow = MutableStateFlow(false)
    val sendErrorFlow = MutableStateFlow<Throwable?>(null)
    val agentFailedFlow = MutableStateFlow(false)
    val suppressedStopFlow = MutableStateFlow(false)
    val stoppedMessageIdFlow = MutableStateFlow<String?>(null)

    val approverImpl = SessionToolApprover(
        session = session,
        scope = scope,
        channelMessages = { channel?.value?.messages?.value.orEmpty() },
        signIn = signIn,
    )

    var pendingAnchor: PendingAnchor? = null
    var lastAttempt: PendingMessage? = null
    var sawActiveSinceSend = false
    var sendJob: Job? = null
    var loadOlderJob: Job? = null

    fun onMessagesUpdated(updated: List<ConversationMessage>) {
        messagesFlow.value = updated
        approverImpl.pruneSettled(updated)

        val stoppedId = stoppedMessageIdFlow.value
        if (stoppedId != null) {
            val stoppedStillGenerating = updated.any { it.id == stoppedId && it.isGenerating }
            val newerGenerating = updated.any { it.id != stoppedId && it.isGenerating }
            if (!stoppedStillGenerating || newerGenerating) {
                stoppedMessageIdFlow.value = null
            }
        }

        val anchor = pendingAnchor
        if (pendingMessageFlow.value != null && sendErrorFlow.value == null) {
            val last = updated.lastOrNull()
            if (last != null && last.id != anchor?.previousLastId) {
                pendingMessageFlow.value = null
                if (last.role == MessageRole.Assistant) {
                    inFlightFlow.value = false
                }
            }
        } else if (inFlightFlow.value && anchor != null) {
            val last = updated.lastOrNull()
            if (last != null && last.id != anchor.previousLastId && last.role == MessageRole.Assistant) {
                inFlightFlow.value = false
            }
        }
    }

    if (channel != null) {
        val reasoning = LiveReasoning()
        val thinking = MutableStateFlow<Map<String, Int>>(emptyMap())
        val liveUi = LiveUI()
        val streamed = MutableStateFlow(0)

        val subscription = session.chat(app).subscribe { event: ChatEvent ->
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
            val kept = channel
                .flatMapLatest { it?.messages ?: flowOf(emptyList()) }
                .map { list -> list.filter { it.deletedAt == null } }
            val cache = HashMap<String, CachedChannelMessage>()
            combine(kept, thinking, streamed) { rawMessages, versions, _ ->
                val live = liveUi.overlay(rawMessages)
                val built = ArrayList<ConversationMessage>(rawMessages.size)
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
                        ChannelConversationMessage(msg, reasoning, version, liveData).also {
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
            }.collect(::onMessagesUpdated)
        }
    } else {
        scope.launch {
            val cache = HashMap<String, CachedTurnMessage>()
            session.turnMessages.collect { turns ->
                val built = ArrayList<ConversationMessage>(turns.size)
                for (turn in turns) {
                    val existing = cache[turn.id]
                    val item = if (existing != null && existing.source == turn) {
                        existing.built
                    } else {
                        TurnConversationMessage(turn).also {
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
                onMessagesUpdated(built)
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
                        approverImpl.clearDecision(ignoredId)
                    }
                }
            }
        }
    }

    val activityFlow: StateFlow<AgentActivity?> = combine(
        session.conversation,
        agentFailedFlow,
        suppressedStopFlow,
    ) { conv, failed, suppressed ->
        when {
            failed -> AgentActivity(AgentActivity.State.Error)
            suppressed -> null
            else -> conv.state.toAgentActivity()
        }
    }.distinctUntilChanged().stateIn(scope, SharingStarted.Eagerly, null)

    val errorFlow: StateFlow<Throwable?> = combine(
        sendErrorFlow,
        agentFailedFlow,
    ) { sendErr, agentFailed ->
        sendErr ?: if (agentFailed) AgentError("The agent couldn't answer.") else null
    }.stateIn(scope, SharingStarted.Eagerly, null)

    val statusFlow: StateFlow<ConversationStatus> = combine(
        messagesFlow,
        inFlightFlow,
        activityFlow,
        errorFlow,
        stoppedMessageIdFlow,
    ) { messages, inFlight, activity, error, stoppedId ->
        computeConversationStatus(
            messages = messages,
            inFlight = inFlight,
            activity = activity,
            error = error,
            stoppedMessageId = stoppedId,
        )
    }.distinctUntilChanged().stateIn(scope, SharingStarted.Eagerly, ConversationStatus.Ready)

    fun doSend(text: String, attachments: List<Uri>) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return

        val attempt = PendingMessage(text = trimmed, attachments = attachments)
        lastAttempt = attempt
        pendingAnchor = PendingAnchor(messagesFlow.value.lastOrNull()?.id)
        sendErrorFlow.value = null
        agentFailedFlow.value = false
        suppressedStopFlow.value = false
        stoppedMessageIdFlow.value = null
        sawActiveSinceSend = false
        pendingMessageFlow.value = attempt
        inFlightFlow.value = true

        sendJob?.cancel()
        sendJob = scope.launch {
            try {
                val (audioUris, imageUris) = attachments.partition { AudioNotes.isAudioUri(app, it) }
                val images = encodeImageSources(app, imageUris)
                val audio = audioUris.firstOrNull()?.let { AudioNotes.source(app, it) }
                session.responses.create(text = trimmed, images = images, audio = audio)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                inFlightFlow.value = false
                sendErrorFlow.value = e
                pendingMessageFlow.value = attempt
            }
        }
    }

    fun doClearError() {
        val hadSendError = sendErrorFlow.value != null
        sendErrorFlow.value = null
        agentFailedFlow.value = false
        if (hadSendError) {
            pendingMessageFlow.value = null
        }
    }

    fun doStop() {
        val hadActiveActivity = activityFlow.value != null
        sendJob?.cancel()
        sendJob = null
        inFlightFlow.value = false
        suppressedStopFlow.value = true
        sawActiveSinceSend = false

        val currentMessages = messagesFlow.value
        val generating = currentMessages.lastOrNull { it.isGenerating }
        if (generating != null) {
            stoppedMessageIdFlow.value = generating.id
            pendingMessageFlow.value = null
        } else if (
            hadActiveActivity ||
            (pendingAnchor != null && currentMessages.isNotEmpty() && currentMessages.last().id != pendingAnchor.previousLastId)
        ) {
            pendingMessageFlow.value = null
        }

        scope.launch {
            runCatching { session.interrupt() }
        }
    }

    fun doRetry() {
        val currentError = errorFlow.value
        if (currentError is AgentError) {
            agentFailedFlow.value = false
            return
        }
        val attempt = lastAttempt ?: pendingMessageFlow.value
        if (attempt != null) {
            doSend(attempt.text, attempt.attachments)
        } else {
            doClearError()
        }
    }

    fun doLoadOlderMessages() {
        val cid = channel?.value?.cid ?: return
        if (!hasOlderMessagesFlow.value || loadOlderJob?.isActive == true) return
        loadOlderJob = scope.launch {
            val page = ChatClient.instance().loadOlderMessages(cid, CHANNEL_PAGE_SIZE).await()
            if (page is Result.Failure && !page.isCanceled) {
                sendErrorFlow.value = AgentsException.ChatFailed(page.value.message)
            }
        }
    }

    return ConversationState(
        messages = messagesFlow.asStateFlow(),
        pendingMessage = pendingMessageFlow.asStateFlow(),
        status = statusFlow,
        activity = activityFlow,
        error = errorFlow,
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        approver = approverImpl,
        sendAction = ::doSend,
        stopAction = ::doStop,
        retryAction = ::doRetry,
        clearErrorAction = ::doClearError,
        loadOlderAction = ::doLoadOlderMessages,
    )
}

/**
 * Controller for offline [AgentSessionState.preview] conversations, pairing a real in-memory
 * [ConversationState] with voice-note insertion.
 */
internal class PreviewConversationController(
    val state: ConversationState,
    private val appendAudioNoteAction: (AudioNote, String) -> Unit,
) {
    fun appendAudioNote(note: AudioNote, text: String) {
        appendAudioNoteAction(note, text)
    }
}

/** Creates an offline in-memory [ConversationState] for `@Preview`, demos, and Compose UI tests. */
internal fun createPreviewConversationState(
    scope: CoroutineScope,
    initialMessages: List<ConversationMessage>,
    initialActivity: AgentActivity?,
    reply: (suspend (String) -> String)?,
    onSend: (String) -> Unit,
    onSendAudioNote: (AudioNote) -> Unit,
    onStop: () -> Unit,
): PreviewConversationController {
    val items = initialMessages.toMutableList()
    val messagesFlow = MutableStateFlow(initialMessages)
    val pendingMessageFlow = MutableStateFlow<PendingMessage?>(null)
    val activityFlow = MutableStateFlow(initialActivity)
    val errorFlow = MutableStateFlow<Throwable?>(null)
    val hasOlderMessagesFlow = MutableStateFlow(false)
    val statusFlow = combine(
        messagesFlow,
        activityFlow,
        errorFlow,
    ) { messages, activity, error ->
        computeConversationStatus(
            messages = messages,
            inFlight = false,
            activity = activity,
            error = error,
            stoppedMessageId = null,
        )
    }.distinctUntilChanged().stateIn(
        scope,
        SharingStarted.Eagerly,
        computeConversationStatus(
            messages = initialMessages,
            inFlight = false,
            activity = initialActivity,
            error = null,
            stoppedMessageId = null,
        ),
    )

    var replyJob: Job? = null
    var lastPrompt: String? = null

    fun streamPreviewReply(prompt: String) {
        val responder = reply ?: return
        lastPrompt = prompt
        replyJob?.cancel()
        replyJob = scope.launch {
            try {
                activityFlow.value = AgentActivity(AgentActivity.State.Thinking)
                delay(350L)
                val fullReply = responder(prompt)
                val assistantId = "preview-reply-${items.size + 1}"
                val index = items.size
                val words = fullReply.split(" ")
                val builder = StringBuilder()
                items += PreviewMessage(
                    id = assistantId,
                    role = MessageRole.Assistant,
                    text = "",
                    isGenerating = true,
                )
                activityFlow.value = null
                for ((i, word) in words.withIndex()) {
                    if (i > 0) builder.append(' ')
                    builder.append(word)
                    items[index] = PreviewMessage(
                        id = assistantId,
                        role = MessageRole.Assistant,
                        text = builder.toString(),
                        isGenerating = i < words.lastIndex,
                    )
                    messagesFlow.value = items.toList()
                    delay(28L)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                activityFlow.value = null
                errorFlow.value = e
            }
        }
    }

    fun send(text: String, attachments: List<Uri>) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        errorFlow.value = null
        val previewAttachments = attachments.map { uri ->
            MessageAttachment.image(uri = uri, name = uri.lastPathSegment)
        }
        items += PreviewMessage(
            id = "preview-${items.size + 1}",
            role = MessageRole.User,
            text = trimmed,
            attachments = previewAttachments,
        )
        messagesFlow.value = items.toList()
        onSend(trimmed)
        streamPreviewReply(trimmed.ifBlank { "attachment" })
    }

    fun appendAudioNote(note: AudioNote, text: String) {
        errorFlow.value = null
        items += PreviewMessage(
            id = "preview-audio-${items.size + 1}",
            role = MessageRole.User,
            text = text,
            attachments = listOf(note.toAttachment()),
        )
        messagesFlow.value = items.toList()
        onSendAudioNote(note)
        streamPreviewReply(text.ifBlank { "voice note" })
    }

    fun stop() {
        replyJob?.cancel()
        replyJob = null
        activityFlow.value = null
        val lastIndex = items.lastIndex
        val last = items.getOrNull(lastIndex) as? PreviewMessage
        if (last != null && last.isGenerating) {
            items[lastIndex] = last.copy(isGenerating = false)
            messagesFlow.value = items.toList()
        }
        onStop()
    }

    fun retry() {
        errorFlow.value = null
        val prompt = lastPrompt ?: return
        streamPreviewReply(prompt)
    }

    fun clearError() {
        errorFlow.value = null
    }

    val state = ConversationState(
        messages = messagesFlow.asStateFlow(),
        pendingMessage = pendingMessageFlow.asStateFlow(),
        status = statusFlow,
        activity = activityFlow.asStateFlow(),
        error = errorFlow.asStateFlow(),
        hasOlderMessages = hasOlderMessagesFlow.asStateFlow(),
        approver = null,
        sendAction = ::send,
        stopAction = ::stop,
        retryAction = ::retry,
        clearErrorAction = ::clearError,
        loadOlderAction = {},
    )

    return PreviewConversationController(
        state = state,
        appendAudioNoteAction = ::appendAudioNote,
    )
}

// ---------------------------------------------------------------------------
// Native ConversationMessage implementations & incremental caches
// ---------------------------------------------------------------------------

private class PendingAnchor(
    val previousLastId: String?,
)

private class CachedChannelMessage(
    val source: Message,
    val version: Int,
    val live: Map<String, Any?>?,
    val built: ChannelConversationMessage,
)

private class CachedTurnMessage(
    val source: TurnMessage,
    val built: TurnConversationMessage,
)

@Immutable
internal data class ChannelConversationMessage(
    val message: Message,
    private val reasoning: LiveReasoning,
    private val version: Int,
    private val live: Map<String, Any?>?,
) : ConversationMessage {
    override val id: String = message.id

    override val role: MessageRole =
        if (message.isAgentReply) MessageRole.Assistant else MessageRole.User

    override val text: String = message.text

    override val isGenerating: Boolean = message.extraData["generating"] == true

    override val parts: List<MessagePart> = parseMessageParts(
        rawSteps = message.attachments.map { attachment ->
            attachment.type.orEmpty() to (attachment.extraData + ("name" to (attachment.name ?: attachment.extraData["name"])))
        },
        liveReasoningLookup = { stepId -> reasoning[id, stepId] },
    )

    override val attachments: List<MessageAttachment> = parseMediaAttachments(message.attachments)

    override fun reasoningText(step: ReasoningPart): String? =
        reasoning[id, step.id]?.takeIf { it.isNotEmpty() }
            ?: step.text.takeIf { it.isNotEmpty() }
}

@Immutable
internal data class TurnConversationMessage(
    val turn: TurnMessage,
) : ConversationMessage {
    override val id: String = turn.id

    override val role: MessageRole =
        if (turn.isAgentReply) MessageRole.Assistant else MessageRole.User

    override val text: String = turn.text

    override val isGenerating: Boolean = turn.isGenerating

    override val parts: List<MessagePart> = parseMessageParts(
        rawSteps = turn.steps.map { it.type to it.fields },
        liveReasoningLookup = { stepId -> turn.reasoning[stepId] },
    )

    override val attachments: List<MessageAttachment> = emptyList()

    override fun reasoningText(step: ReasoningPart): String? =
        turn.reasoning[step.id]?.takeIf { it.isNotEmpty() }
            ?: step.text.takeIf { it.isNotEmpty() }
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

internal fun parseMessageParts(
    rawSteps: List<Pair<String, Map<String, Any?>>>,
    liveReasoningLookup: (stepId: String) -> String? = { null },
): List<MessagePart> {
    if (rawSteps.isEmpty()) return emptyList()
    val result = ArrayList<MessagePart>(rawSteps.size)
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
                    ReasoningPart(
                        id = stepId,
                        text = liveText ?: storedText,
                        isStreaming = isStreaming,
                        durationMs = durationMs,
                    ),
                )
            }

            isToolCallStepType(type, fields) -> {
                val id = (fields["id"] as? String ?: fields["tool_call_id"] as? String)
                    ?.takeIf { it.isNotEmpty() }
                    ?: "tool-$index"
                val name = (fields["name"] as? String ?: fields["tool"] as? String).orEmpty()
                val status = ToolCallPart.Status.fromWire(fields["status"] as? String)
                val displayTitle = (fields["display_title"] as? String ?: fields["title"] as? String)
                    ?.takeIf { it.isNotBlank() }
                val summary = (fields["summary"] as? String)?.takeIf { it.isNotBlank() }
                val durationMs = (fields["duration_ms"] as? Number)?.toInt()?.takeIf { it >= 0 }
                val approval = parseToolApproval(fields, status, name, displayTitle, summary)
                val authorization = parseToolAuthorization(fields, status, displayTitle, summary)
                result += MessagePart.ToolCall(
                    ToolCallPart(
                        id = id,
                        name = name,
                        status = status,
                        displayTitle = displayTitle,
                        summary = summary,
                        durationMs = durationMs,
                        approval = approval,
                        authorization = authorization,
                    ),
                )
            }
        }
    }
    return result
}

private fun parseToolApproval(
    fields: Map<String, Any?>,
    status: ToolCallPart.Status,
    name: String,
    displayTitle: String?,
    summary: String?,
): ToolApproval? {
    val map = fields["approval"] as? Map<*, *>
    if (map != null) {
        return ToolApproval(
            title = (map["title"] as? String)?.takeIf { it.isNotBlank() }
                ?: displayTitle
                ?: humanizeToolName(name),
            message = (map["message"] as? String).orEmpty(),
            reason = (map["reason"] as? String)?.takeIf { it.isNotBlank() },
            allowTitle = (map["allow_title"] as? String)?.takeIf { it.isNotBlank() } ?: "Allow",
            declineTitle = (map["decline_title"] as? String)?.takeIf { it.isNotBlank() } ?: "Decline",
        )
    }
    if (status == ToolCallPart.Status.AwaitingApproval) {
        return ToolApproval(
            title = displayTitle ?: humanizeToolName(name),
            message = summary.orEmpty(),
        )
    }
    return null
}

private fun parseToolAuthorization(
    fields: Map<String, Any?>,
    status: ToolCallPart.Status,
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
        val providerTitle = (map["provider_name"] as? String ?: map["provider"] as? String)
            ?.takeIf { it.isNotBlank() }
            ?.let { "Connect $it" }
        return ToolAuthorization(
            title = (map["title"] as? String)?.takeIf { it.isNotBlank() }
                ?: providerTitle
                ?: displayTitle
                ?: "Connect account",
            message = (map["message"] as? String).orEmpty(),
            url = fullUrl,
            connectTitle = (map["connect_title"] as? String)?.takeIf { it.isNotBlank() } ?: "Connect",
            declineTitle = (map["decline_title"] as? String)?.takeIf { it.isNotBlank() } ?: "Not now",
        )
    }
    if (status == ToolCallPart.Status.AwaitingAuthorization) {
        return ToolAuthorization(
            title = displayTitle ?: "Connect account",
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
        if (isReasoningStepType(type) || isToolCallStepType(type, attachment.extraData)) {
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
                    kind = MessageAttachment.Audio,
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
                        kind = MessageAttachment.Image,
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
                        kind = MessageAttachment.Video,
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
// Tool approval & authorization handler
// ---------------------------------------------------------------------------

@Stable
private class SessionToolApprover(
    private val session: AgentSession,
    private val scope: CoroutineScope,
    private val channelMessages: () -> List<Message>,
    private val signIn: (suspend (url: String) -> Boolean)?,
) : ToolApprover {
    private val _pendingDecisions = MutableStateFlow<Map<String, ToolApprovalUIState>>(emptyMap())
    override val pendingDecisions: StateFlow<Map<String, ToolApprovalUIState>> = _pendingDecisions.asStateFlow()

    override fun decide(call: ToolCallPart, allowed: Boolean) {
        if (_pendingDecisions.value[call.id]?.isSending == true) return
        _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = true, failed = false)) }
        scope.launch {
            try {
                val shown = session.shownToolCall(channelMessages(), call.id)
                if (shown != null) {
                    session.decide(shown, allowed)
                } else {
                    if (session.approvals.value.none { it.id == call.id }) {
                        throw AgentsException.Configuration(
                            "no reply of the agent's shows tool call ${call.id} waiting for an answer",
                        )
                    }
                    session.decide(call.id, allowed)
                }
            } catch (e: CancellationException) {
                _pendingDecisions.update { it - call.id }
                throw e
            } catch (_: Throwable) {
                _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = false, failed = true)) }
            }
        }
    }

    override fun connect(call: ToolCallPart, url: String) {
        if (_pendingDecisions.value[call.id]?.isSending == true) return
        val handler = signIn
        if (handler == null || url.isBlank()) {
            _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = false, failed = true)) }
            return
        }
        _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = true, failed = false)) }
        scope.launch {
            try {
                val connected = handler(url)
                if (!connected) {
                    _pendingDecisions.update { it - call.id }
                }
            } catch (e: CancellationException) {
                _pendingDecisions.update { it - call.id }
                throw e
            } catch (_: Throwable) {
                _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = false, failed = true)) }
            }
        }
    }

    override fun declineAuthorization(call: ToolCallPart) {
        if (_pendingDecisions.value[call.id]?.isSending == true) return
        _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = true, failed = false)) }
        scope.launch {
            try {
                session.declineLogin(call.id)
            } catch (e: CancellationException) {
                _pendingDecisions.update { it - call.id }
                throw e
            } catch (_: Throwable) {
                _pendingDecisions.update { it + (call.id to ToolApprovalUIState(isSending = false, failed = true)) }
            }
        }
    }

    fun clearDecision(callId: String) {
        _pendingDecisions.update { if (callId in it) it - callId else it }
    }

    fun pruneSettled(messages: List<ConversationMessage>) {
        val current = _pendingDecisions.value
        if (current.isEmpty()) return
        val awaitingIds = HashSet<String>()
        for (message in messages) {
            for (part in message.parts) {
                val call = part.toolCall ?: continue
                if (
                    call.status == ToolCallPart.Status.AwaitingApproval ||
                    call.status == ToolCallPart.Status.AwaitingAuthorization
                ) {
                    awaitingIds += call.id
                }
            }
        }
        val toRemove = current.keys.filter { it !in awaitingIds }
        if (toRemove.isNotEmpty()) {
            _pendingDecisions.update { map -> map - toRemove.toSet() }
        }
    }
}

// ---------------------------------------------------------------------------
// Activity, status, and local image encoding helpers
// ---------------------------------------------------------------------------

private fun Conversation.State.toAgentActivity(): AgentActivity? = when (this) {
    Conversation.State.Responding -> AgentActivity(AgentActivity.State.Thinking)
    is Conversation.State.Working -> AgentActivity(
        state = AgentActivity.State.CheckingExternalSources,
        label = skills.takeIf { it.isNotEmpty() }?.let { names ->
            "Working on " + names.joinToString(" and ") { it.replace('_', ' ') }
        },
    )
    else -> null
}

private fun computeConversationStatus(
    messages: List<ConversationMessage>,
    inFlight: Boolean,
    activity: AgentActivity?,
    error: Throwable?,
    stoppedMessageId: String?,
): ConversationStatus {
    val isStreaming = messages.any { it.isGenerating && it.id != stoppedMessageId }
    val isActiveActivity = activity?.state == AgentActivity.State.Thinking ||
        activity?.state == AgentActivity.State.CheckingExternalSources
    return when {
        isStreaming -> ConversationStatus.Streaming
        inFlight || isActiveActivity -> ConversationStatus.Submitted
        error != null -> ConversationStatus.Error
        else -> ConversationStatus.Ready
    }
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
            // A hardware bitmap cannot be compressed to JPEG.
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
    get() = value == (Call.callCanceledError<Unit>() as Result.Failure).value
