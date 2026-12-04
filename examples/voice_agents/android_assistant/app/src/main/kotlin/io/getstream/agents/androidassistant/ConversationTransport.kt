package io.getstream.agents.androidassistant

import android.content.Context
import io.getstream.agents.android.core.AgentMessage
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentTransport
import io.getstream.agents.android.core.AgentsException
import io.getstream.chat.android.ai.compose.conversation.AIConversationFeed
import io.getstream.chat.android.ai.compose.conversation.AIConversationRequest
import io.getstream.chat.android.ai.compose.conversation.AIConversationTransport
import io.getstream.chat.android.ai.compose.parts.AIToolCallPart
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/**
 * The SDK's [AgentTransport] for a conversation that may have no session yet.
 *
 * A new conversation has no session until it is first used: [open] starts one, through [start],
 * and asking opens it too. [onUsed] hears of each question or action before it goes. Everything
 * else is the SDK's transport, once the session is open.
 */
class ConversationTransport(
    private val context: Context,
    private val scope: CoroutineScope,
    private val start: suspend () -> AgentSession,
    private val onUsed: (AgentSession) -> Unit = {},
) : AIConversationTransport<AgentMessage> {
    private val opened = MutableStateFlow<AgentTransport?>(null)
    private var opening: Deferred<AgentTransport>? = null

    /** The conversation's session, once it is open. */
    val session: StateFlow<AgentSession?> = opened.map { it?.session }.stateIn(scope, SharingStarted.Eagerly, null)

    /** Starts the session, or waits for the one starting. Throws when it cannot start. */
    suspend fun open(): AgentSession = transport().session

    override fun connect(feed: AIConversationFeed<AgentMessage>) {
        scope.launch { opened.filterNotNull().first().connect(feed) }
    }

    override suspend fun send(request: AIConversationRequest<AgentMessage>) {
        val transport = transport()
        onUsed(transport.session)
        transport.send(request)
    }

    override suspend fun stop() {
        opened.value?.stop()
    }

    /**
     * Loads older messages. Their failing is [LoadFailed], which the screen shows apart from a
     * question that went unanswered: Chat failing to connect on a first question is that.
     */
    override suspend fun loadOlderMessages() {
        try {
            opened.value?.loadOlderMessages()
        } catch (e: AgentsException.ChatFailed) {
            throw LoadFailed(e.message.orEmpty())
        }
    }

    /** Answers a tool call's question from the card that shows it. See [AgentTransport.decide]. */
    suspend fun decide(call: AIToolCallPart, allowed: Boolean) {
        transport().decide(call, allowed)
    }

    /** Ends the session. The transport stops following it once [scope] is cancelled. */
    suspend fun close() {
        opened.value?.session?.close()
    }

    private suspend fun transport(): AgentTransport {
        opened.value?.let { return it }
        val task = opening ?: scope.async { AgentTransport(start(), context, scope) }.also { opening = it }
        return try {
            task.await().also { opened.value = it }
        } finally {
            if (opening === task) opening = null
        }
    }
}

/** Older messages could not load. */
class LoadFailed(message: String) : Exception(message)
