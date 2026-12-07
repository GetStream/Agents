package io.getstream.agents.android.core

import android.content.Context
import io.getstream.chat.android.ai.compose.conversation.AIAgentActivity
import io.getstream.chat.android.ai.compose.conversation.AIConversationFeed
import io.getstream.chat.android.ai.compose.conversation.AIConversationRequest
import io.getstream.chat.android.ai.compose.conversation.AIConversationState
import io.getstream.chat.android.ai.compose.conversation.AIConversationTransport
import io.getstream.chat.android.ai.compose.parts.AIClientIdentity
import io.getstream.chat.android.ai.compose.parts.AIToolCallPart
import io.getstream.chat.android.ai.compose.ui.component.AIToolApprover
import io.getstream.chat.android.ai.compose.ui.component.AIToolAuthorizer
import io.getstream.chat.android.client.ChatClient
import io.getstream.chat.android.client.api.state.loadOlderMessages
import io.getstream.chat.android.client.channel.state.ChannelState
import io.getstream.chat.android.client.events.ChatEvent
import io.getstream.chat.android.client.events.MessageUpdatedEvent
import io.getstream.chat.android.client.utils.observable.Disposable
import io.getstream.result.Result
import io.getstream.result.call.Call
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.scan
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * The conversation of [session], for Stream Chat's AI components (`AIConversation` and
 * `ChatComposer`): its messages as the router keeps them, and what the person asks sent to the
 * session. It opens the session's channel first, and throws [AgentsException] if it can't.
 *
 * ```kotlin
 * val conversation = AIConversationState(session, context, viewModelScope)
 *
 * Column {
 *     AIConversation(state = conversation, modifier = Modifier.weight(1f))
 *     ChatComposer(state = conversation)
 * }
 * ```
 *
 * The conversation keeps the person's answers to the tools that ask first, so make it where it
 * outlives the screen, such as in a `ViewModel` with its `viewModelScope`.
 *
 * @param session The session the conversation is with. Closing it stays yours.
 * @param context Any context: the application's is kept.
 * @param scope Where the conversation follows the session and its channel, until it is cancelled.
 * @param signIn Opens a sign-in page for one of the agent's connectors that waits for the person's
 * account, such as in a Custom Tab, and says whether they connected it. Without it, the person is
 * not offered to sign in. Declining it, "Not now", ends the call at the router.
 */
public suspend fun AIConversationState(
    session: AgentSession,
    context: Context,
    scope: CoroutineScope,
    signIn: (suspend (url: String) -> Boolean)? = null,
): AIConversationState<AgentMessage> {
    val transport = AgentTransport(session, context, scope)
    return AIConversationState(transport, scope, transport.approver(signIn))
}

/**
 * How Stream Chat's `AIConversationState` reaches an agent: the session that answers, and the
 * Stream Chat channel the router keeps the conversation in. [AIConversationState] makes one, and
 * you make one yourself to set the conversation up further:
 *
 * ```kotlin
 * val transport = AgentTransport(session, context, viewModelScope)
 * val conversation = AIConversationState(transport, viewModelScope, transport.approver())
 * ```
 *
 * The router writes the conversation into the channel: the person's question, then the reply, with
 * its steps (each round of reasoning and each tool call). The transport shows the channel's
 * messages, each reply with the whole of its thinking and, while it is written, the UI the
 * session's socket streamed for it. It asks through the session, since the agent doesn't answer a
 * message sent to the channel, and says what the agent is doing before its reply shows anything.
 * An incognito session keeps no channel: its messages are its turns, as its socket carries them,
 * gone once it closes.
 *
 * The photos the person picked go with the question, each shrunk to 1280 pixels on its longest
 * side; any other file is refused.
 *
 * Opens the session's channel, unless it is incognito, and follows it and the session in [scope]
 * until [scope] is cancelled. Throws [AgentsException] if the channel can't be opened.
 */
public suspend fun AgentTransport(session: AgentSession, context: Context, scope: CoroutineScope): AgentTransport {
    val app = context.applicationContext ?: context
    if (session.session.conversationId.isEmpty()) return AgentTransport(session, app, scope, null)
    val transport = AgentTransport(session, app, scope, session.channelState(app, scope, PAGE_SIZE))
    // The client's events rather than the channel's state for the thinking: each live update
    // carries its own window of it, and the state folds them into one, losing all but the last.
    val events = session.chat(app).subscribe(transport::receive)
    scope.coroutineContext[Job]?.invokeOnCompletion { events.dispose() }
    return transport
}

/** See [AgentTransport]. */
@OptIn(ExperimentalCoroutinesApi::class)
public class AgentTransport internal constructor(
    /** The session the conversation is with. Closing it stays yours. */
    public val session: AgentSession,
    private val context: Context,
    private val scope: CoroutineScope,
    /** The session's channel, or null for an incognito session. */
    private val channel: StateFlow<ChannelState?>?,
) : AIConversationTransport<AgentMessage> {
    /** Each reply's thinking in full, from its live updates. A stored step keeps only its opening. */
    private val reasoning = LiveReasoning()

    /** How many live updates each message had, by its id, so only the message that changed redraws. */
    private val thinking = MutableStateFlow<Map<String, Int>>(emptyMap())

    /** Each reply's UI as the session's socket streams it, which shows before the channel catches up. */
    private val liveUi = LiveUI()
    private val streamed = MutableStateFlow(0)

    /**
     * Answers, as the user `setUser` named, the questions of the tools that ask first, and, with
     * [signIn], the sign-ins the agent's connectors wait for. "Not now" on a sign-in declines it.
     *
     * @param signIn Opens a sign-in page, such as in a Custom Tab, and says whether the person
     * connected their account.
     */
    public fun approver(signIn: (suspend (url: String) -> Boolean)? = null): AIToolApprover {
        val authorizer = signIn?.let {
            AIToolAuthorizer(connect = { _, url -> it(url) }, decline = { call -> session.declineLogin(call.id) })
        }
        val userId = session.backend.user?.id.orEmpty()
        return AIToolApprover(userId, AIClientIdentity.installId(context), scope, authorizer) { call, allowed ->
            decide(call, allowed)
        }
    }

    /**
     * Tells [feed] the conversation until the state's scope is cancelled: the channel's messages,
     * or an incognito session's turns, whether there are older ones, and what the agent is doing.
     */
    override suspend fun follow(feed: AIConversationFeed<AgentMessage>): Unit = coroutineScope {
        // The channel's messages, oldest first, each reply with the whole of its thinking and,
        // while it is written, the UI the socket streamed for it. A new list each time more
        // thinking or UI arrives, so the conversation redraws it. An incognito session's are its
        // turns.
        launch {
            val messages = if (channel == null) {
                session.turnMessages.map { messages -> messages.map(::AgentMessage) }
            } else {
                val kept = channel.flatMapLatest { it?.messages ?: flowOf(emptyList()) }
                    .map { messages -> messages.filter { it.deletedAt == null } }
                val cache = HashMap<String, CachedAgentMessage>()
                combine(kept, thinking, streamed) { messages, versions, _ ->
                    val live = liveUi.overlay(messages)
                    val built = ArrayList<AgentMessage>(messages.size)
                    for (msg in messages) {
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
                            AgentMessage(msg, reasoning, version, liveData).also {
                                cache[id] = CachedAgentMessage(msg, version, liveData, it)
                            }
                        }
                        built += item
                    }
                    if (cache.size > messages.size) {
                        val activeIds = HashSet<String>(messages.size)
                        for (msg in messages) activeIds += msg.id
                        cache.keys.retainAll(activeIds)
                    }
                    built
                }
            }
            messages.collect { feed.update(messages = it) }
        }
        if (channel != null) {
            launch {
                session.conversation.collect { conversation ->
                    if (liveUi.observe(conversation)) streamed.update { it + 1 }
                }
            }
            launch {
                channel.flatMapLatest { it?.endOfOlderMessages?.map { end -> !end } ?: flowOf(false) }
                    .collect { feed.update(hasOlderMessages = it) }
            }
        }
        // What the agent is doing, from the session's socket. A reply that fails ends with nothing
        // written to the channel; only the socket says so, as an error of the model's.
        launch {
            val unanswered = session.events().scan(false) { unanswered, event -> unanswered.after(event) }
            combine(session.conversation, unanswered) { conversation, failed ->
                if (failed) AIAgentActivity(AIAgentActivity.State.Error) else conversation.state.activity
            }.distinctUntilChanged().collect { feed.update(activity = it) }
        }
    }

    /**
     * Tells [feed] the conversation as [follow] does, in this transport's scope rather than the
     * state's, until that scope is cancelled. For a transport that wraps this one and was written
     * before [follow].
     */
    @Deprecated(
        "Follow the feed with follow(feed): the conversation state calls it in its scope.",
        ReplaceWith("follow(feed)"),
    )
    override fun connect(feed: AIConversationFeed<AgentMessage>) {
        scope.launch { follow(feed) }
    }

    /** Asks, with any photos or voice note the person picked and the action of the UI they used. */
    override suspend fun send(request: AIConversationRequest<AgentMessage>) {
        val (audioUris, imageUris) = request.attachments.partition { AudioNotes.isAudioUri(context, it) }
        val images = Photos.sources(context, imageUris)
        val audio = audioUris.firstOrNull()?.let { AudioNotes.source(context, it) }
        session.responses.create(request.text, images = images, audio = audio, uiAction = request.uiAction?.json)
    }

    /** Stops the reply in flight. What was written so far stays. */
    override suspend fun stop() {
        session.interrupt()
    }

    /** Loads the channel's messages before the oldest one loaded. */
    override suspend fun loadOlderMessages() {
        val cid = channel?.value?.cid ?: return
        val page = ChatClient.instance().loadOlderMessages(cid, PAGE_SIZE).await()
        if (page is Result.Failure && !page.isCanceled) throw AgentsException.ChatFailed(page.value.message)
    }

    /**
     * Answers a tool call's question from the card that shows it. A call the router holds itself,
     * such as a connector's that asks first, and a card the channel kept from before this
     * session's socket opened, name a call the socket was never asked, so the answer carries what
     * the agent's reply shows of it ([shownToolCall]). Only the agent's own reply is read: anybody
     * else in the channel can post a step under a real call's id, with arguments they chose.
     * Throws [AgentsException.Configuration] when no reply of the agent's shows the call waiting
     * and the session holds none by its id, so the card can be answered again.
     */
    public suspend fun decide(call: AIToolCallPart, allowed: Boolean) {
        val shown = session.shownToolCall(channel?.value?.messages?.value.orEmpty(), call.id)
        if (shown != null) return session.decide(shown, allowed)
        if (session.approvals.value.none { it.id == call.id }) {
            throw AgentsException.Configuration("no reply of the agent's shows tool call ${call.id} waiting for an answer")
        }
        session.decide(call.id, allowed)
    }

    /**
     * A live update of one of the session channel's messages; other channels' are not this
     * conversation. The channel is the session's from the start, so an update that arrives before
     * Stream Chat has its state is kept.
     */
    internal fun receive(event: ChatEvent) {
        if (event !is MessageUpdatedEvent) return
        val cid = session.session.conversationId
        if (cid.isEmpty() || event.cid != cid) return
        reasoning.read(event.message)
        val id = event.message.id
        thinking.update { it + (id to (it[id] ?: 0) + 1) }
    }
}

private class CachedAgentMessage(
    val source: io.getstream.chat.android.models.Message,
    val version: Int,
    val live: Map<String, Any?>?,
    val built: AgentMessage,
)

/** How many of the channel's messages load at a time. */
private const val PAGE_SIZE = 30

/** What the agent says it is doing while the session works on a reply, before it shows anything. */
internal val Conversation.State.activity: AIAgentActivity?
    get() = when (this) {
        Conversation.State.Responding -> AIAgentActivity(AIAgentActivity.State.Thinking)
        is Conversation.State.Working -> AIAgentActivity(
            AIAgentActivity.State.CheckingExternalSources,
            skills.takeIf { it.isNotEmpty() }?.let { skills ->
                "Working on " + skills.joinToString(" and ") { it.replace('_', ' ') }
            },
        )
        else -> null
    }

/**
 * Whether the latest question is left unanswered once [event] is in: the model, or the
 * speech-to-speech model on a call, failing leaves it unanswered, and the next reply starting means
 * the agent is answering again. The router's reason is the provider's own error, which isn't for
 * people to read, so the conversation says it in words of its own.
 */
internal fun Boolean.after(event: AgentEvent): Boolean = when {
    event.error?.context.let { it == AgentEvent.ErrorContext.Llm || it == AgentEvent.ErrorContext.Sts } -> true
    event.kind == AgentEvent.Kind.Responding -> false
    else -> this
}

/**
 * Whether the call was cancelled rather than failed: Stream Chat cancels a load of older messages
 * when a newer one for the same channel takes its place, and the newer one loads them.
 */
private val Result.Failure.isCanceled: Boolean
    get() = value == (Call.callCanceledError<Unit>() as Result.Failure).value
