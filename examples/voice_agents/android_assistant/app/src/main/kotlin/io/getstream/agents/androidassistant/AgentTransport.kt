package io.getstream.agents.androidassistant

import android.content.Context
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.AudioNotes
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.agents.android.core.LiveUI
import io.getstream.agents.android.core.channelState
import io.getstream.agents.android.core.chat
import io.getstream.agents.android.core.overlay
import io.getstream.agents.android.core.read
import io.getstream.agents.android.core.shownToolCall
import io.getstream.agents.android.core.turnMessages
import io.getstream.chat.android.ai.compose.conversation.AIAgentActivity
import io.getstream.chat.android.ai.compose.conversation.AIConversationFeed
import io.getstream.chat.android.ai.compose.conversation.AIConversationRequest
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
 * Bridges an [AgentSession] to Stream Chat's `AIConversationTransport` for this sample app.
 */
suspend fun AgentTransport(session: AgentSession, context: Context, scope: CoroutineScope): AgentTransport {
    val app = context.applicationContext ?: context
    if (session.session.conversationId.isEmpty()) return AgentTransport(session, app, scope, null)
    val transport = AgentTransport(session, app, scope, session.channelState(app, scope, PAGE_SIZE))
    val events = session.chat(app).subscribe(transport::receive)
    scope.coroutineContext[Job]?.invokeOnCompletion { events.dispose() }
    return transport
}

@OptIn(ExperimentalCoroutinesApi::class)
class AgentTransport internal constructor(
    val session: AgentSession,
    private val context: Context,
    private val scope: CoroutineScope,
    private val channel: StateFlow<ChannelState?>?,
) : AIConversationTransport<AgentMessage> {
    private val reasoning = LiveReasoning()
    private val thinking = MutableStateFlow<Map<String, Int>>(emptyMap())
    private val liveUi = LiveUI()
    private val streamed = MutableStateFlow(0)

    fun approver(signIn: (suspend (url: String) -> Boolean)? = null): AIToolApprover {
        val authorizer = signIn?.let {
            AIToolAuthorizer(connect = { _, url -> it(url) }, decline = { call -> session.declineLogin(call.id) })
        }
        val userId = session.backend.user?.id.orEmpty()
        return AIToolApprover(userId, AIClientIdentity.installId(context), scope, authorizer) { call, allowed ->
            decide(call, allowed)
        }
    }

    override suspend fun follow(feed: AIConversationFeed<AgentMessage>): Unit = coroutineScope {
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
        launch {
            val unanswered = session.events().scan(false) { unanswered, event -> unanswered.after(event) }
            combine(session.conversation, unanswered) { conversation, failed ->
                if (failed) AIAgentActivity(AIAgentActivity.State.Error) else conversation.state.activity
            }.distinctUntilChanged().collect { feed.update(activity = it) }
        }
    }

    override suspend fun send(request: AIConversationRequest<AgentMessage>) {
        val (audioUris, imageUris) = request.attachments.partition { AudioNotes.isAudioUri(context, it) }
        val images = Photos.sources(context, imageUris)
        val audio = audioUris.firstOrNull()?.let { AudioNotes.source(context, it) }
        session.responses.create(request.text, images = images, audio = audio, uiAction = request.uiAction?.json)
    }

    override suspend fun stop() {
        session.interrupt()
    }

    override suspend fun loadOlderMessages() {
        val cid = channel?.value?.cid ?: return
        val page = ChatClient.instance().loadOlderMessages(cid, PAGE_SIZE).await()
        if (page is Result.Failure && !page.isCanceled) throw AgentsException.ChatFailed(page.value.message)
    }

    suspend fun decide(call: AIToolCallPart, allowed: Boolean) {
        val shown = session.shownToolCall(channel?.value?.messages?.value.orEmpty(), call.id)
        if (shown != null) return session.decide(shown, allowed)
        if (session.approvals.value.none { it.id == call.id }) {
            throw AgentsException.Configuration("no reply of the agent's shows tool call ${call.id} waiting for an answer")
        }
        session.decide(call.id, allowed)
    }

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

private const val PAGE_SIZE = 30

private val Conversation.State.activity: AIAgentActivity?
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

private fun Boolean.after(event: AgentEvent): Boolean = when {
    event.error?.context.let { it == AgentEvent.ErrorContext.Llm || it == AgentEvent.ErrorContext.Sts } -> true
    event.kind == AgentEvent.Kind.Responding -> false
    else -> this
}

private val Result.Failure.isCanceled: Boolean
    get() = value == (Call.callCanceledError<Unit>() as Result.Failure).value
