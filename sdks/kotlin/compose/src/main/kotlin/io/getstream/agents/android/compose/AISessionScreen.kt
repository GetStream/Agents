package io.getstream.agents.android.compose

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.chat.android.ai.compose.conversation.AIAgentError
import io.getstream.chat.android.ai.compose.conversation.AIConversationState
import io.getstream.chat.android.ai.compose.conversation.AIConversationStatus
import io.getstream.chat.android.ai.compose.conversation.AIMessage
import io.getstream.chat.android.ai.compose.ui.component.AIConversation
import io.getstream.chat.android.ai.compose.ui.component.AIConversationAssistantMessageParams
import io.getstream.chat.android.ai.compose.ui.component.AIConversationAttachmentParams
import io.getstream.chat.android.ai.compose.ui.component.AISuggestions
import io.getstream.chat.android.ai.compose.ui.component.ChatAiComponentFactory
import io.getstream.chat.android.ai.compose.ui.component.ChatComposer
import io.getstream.chat.android.ai.compose.ui.component.LocalChatAiComponentFactory

/**
 * Drop-in, edge-to-edge AI chat screen backed by Stream's [AIConversation], [AISuggestions],
 * [AIAudioNoteBubble], and [ChatComposer] components.
 *
 * Handles connection loading/retry states, `WindowInsets.safeDrawing`, `imePadding()`, and
 * `navigationBarsPadding()` out of the box, passes `hasMessages` to [topBar], and exposes slot
 * lambdas plus [componentFactory] so you can customize any message, reply action, attachment, or
 * composer slot.
 */
@Composable
public fun AISessionScreen(
    state: AISessionState,
    modifier: Modifier = Modifier,
    contentWindowInsets: WindowInsets = WindowInsets.safeDrawing,
    containerColor: Color = MaterialTheme.colorScheme.background,
    suggestions: List<String> = emptyList(),
    showToolCalls: Boolean = true,
    componentFactory: ChatAiComponentFactory? = null,
    topBar: @Composable (hasMessages: Boolean) -> Unit = {},
    emptyContent: @Composable () -> Unit = { DefaultSessionEmptyState() },
    connectingContent: @Composable () -> Unit = { DefaultSessionConnectingState() },
    connectionFailedContent: @Composable (SessionConnectionState.Failed, onRetry: () -> Unit) -> Unit =
        { failed, onRetry -> DefaultSessionFailedState(failed, onRetry) },
    footer: (@Composable (AIConversationState<out AIMessage>) -> Unit)? = null,
    messageList: @Composable (AIConversationState<out AIMessage>, Modifier) -> Unit = { conversation, listModifier ->
        val activeToolCalls by state.activeToolCalls.collectAsStateWithLifecycle()
        MessageList(
            conversation = conversation,
            modifier = listModifier,
            showToolCalls = showToolCalls,
            emptyContent = emptyContent,
            footer = {
                if (footer != null) {
                    footer(conversation)
                } else {
                    DefaultConversationFooter(
                        conversation = conversation,
                        activeToolCalls = activeToolCalls,
                        showToolCalls = showToolCalls,
                    )
                }
            },
        )
    },
    messageInput: @Composable (AIConversationState<out AIMessage>) -> Unit = { conversation ->
        MessageInput(conversation = conversation)
    },
) {
    val connection by state.connection.collectAsStateWithLifecycle()
    val conversation by state.conversationState.collectAsStateWithLifecycle()
    val hasMessages by state.hasMessages.collectAsStateWithLifecycle()
    val sessionOffline by state.isOffline.collectAsStateWithLifecycle()
    val deviceOffline by rememberIsDeviceOffline()
    val isOffline = sessionOffline || deviceOffline
    val toolCallStartTimes by state.toolCallStartTimes.collectAsStateWithLifecycle()

    CompositionLocalProvider(
        LocalShowToolCalls provides showToolCalls,
        LocalToolCallStartTimes provides toolCallStartTimes,
    ) {
        WithAudioNoteComponentFactory(componentFactory) {
            Scaffold(
                modifier = modifier,
                containerColor = containerColor,
                contentWindowInsets = contentWindowInsets,
                topBar = { topBar(hasMessages) },
                bottomBar = {
                    val active = conversation
                    if (connection is SessionConnectionState.Ready && active != null) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .navigationBarsPadding()
                                .imePadding(),
                        ) {
                            if (suggestions.isNotEmpty() && !hasMessages) {
                                AISuggestions(
                                    suggestions = suggestions,
                                    onSuggestionClick = { active.send(it) },
                                )
                            }
                            messageInput(active)
                        }
                    }
                },
            ) { innerPadding ->
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                ) {
                    when (val phase = connection) {
                        SessionConnectionState.Connecting -> Box(
                            modifier = Modifier.fillMaxSize(),
                            contentAlignment = Alignment.Center,
                        ) {
                            connectingContent()
                        }

                        is SessionConnectionState.Failed -> Box(
                            modifier = Modifier.fillMaxSize(),
                            contentAlignment = Alignment.Center,
                        ) {
                            connectionFailedContent(
                                phase.copy(isOffline = phase.isOffline || isOffline),
                                state::retry,
                            )
                        }

                        SessionConnectionState.Ready -> {
                            val active = conversation
                            if (active != null) {
                                Column(modifier = Modifier.fillMaxSize()) {
                                    if (isOffline) {
                                        AIOfflineBanner(onRetry = state::retry)
                                    }
                                    messageList(active, Modifier.weight(1f).fillMaxWidth())
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * Scrollable AI message list backed by Stream's [AIConversation]: top-down turn layout,
 * streaming markdown + LaTeX, syntax-highlighted code blocks, tables, collapsible reasoning,
 * tool calls with live running timers & inline approvals, audio notes, OpenUI generative UI,
 * and reply actions.
 */
@Composable
public fun MessageList(
    conversation: AIConversationState<out AIMessage>,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
    componentFactory: ChatAiComponentFactory? = null,
    emptyContent: @Composable () -> Unit = { DefaultSessionEmptyState() },
    footer: @Composable () -> Unit = { DefaultConversationFooter(conversation, emptyList(), showToolCalls) },
) {
    CompositionLocalProvider(LocalShowToolCalls provides showToolCalls) {
        WithAudioNoteComponentFactory(componentFactory) {
            @Suppress("UNCHECKED_CAST")
            AIConversation(
                state = conversation as AIConversationState<AIMessage>,
                modifier = modifier,
                emptyContent = emptyContent,
                footer = footer,
            )
        }
    }
}

/**
 * Composer backed by Stream's [ChatComposer] with send/stop controls, photo picker, and
 * voice dictation.
 */
@Composable
public fun MessageInput(
    conversation: AIConversationState<out AIMessage>,
    modifier: Modifier = Modifier,
    componentFactory: ChatAiComponentFactory? = null,
) {
    WithAudioNoteComponentFactory(componentFactory) {
        @Suppress("UNCHECKED_CAST")
        ChatComposer(
            state = conversation as AIConversationState<AIMessage>,
            modifier = modifier.padding(horizontal = 8.dp, vertical = 8.dp),
        )
    }
}

private val LocalSessionFactoryProvided = staticCompositionLocalOf { false }

@Composable
private fun WithAudioNoteComponentFactory(
    factory: ChatAiComponentFactory?,
    content: @Composable () -> Unit,
) {
    val alreadyProvided = LocalSessionFactoryProvided.current
    if (factory == null && alreadyProvided) {
        content()
        return
    }
    val current = LocalChatAiComponentFactory.current
    val resolved = remember(factory, current) {
        factory ?: AudioNoteDefaultFactory(current)
    }
    CompositionLocalProvider(
        LocalChatAiComponentFactory provides resolved,
        LocalSessionFactoryProvided provides true,
        content = content,
    )
}

/** Default factory enabling [AIAudioNoteBubble] and Markdown + LaTeX ([AIMarkdownMessage]). */
private class AudioNoteDefaultFactory(
    private val delegate: ChatAiComponentFactory,
) : ChatAiComponentFactory by delegate {
    @Composable
    override fun AIConversationAssistantMessage(params: AIConversationAssistantMessageParams) {
        AIMarkdownMessage(params = params, modifier = params.modifier)
    }

    @Composable
    override fun AIConversationAttachment(params: AIConversationAttachmentParams) {
        val note = params.attachment.toAudioNote()
        if (note != null) {
            AIAudioNoteBubble(note = note, modifier = params.modifier)
        } else {
            delegate.AIConversationAttachment(params)
        }
    }
}

@Composable
private fun DefaultConversationFooter(
    conversation: AIConversationState<out AIMessage>,
    activeToolCalls: List<AIToolCallUIState>,
    showToolCalls: Boolean,
    modifier: Modifier = Modifier,
) {
    val status by conversation.status.collectAsStateWithLifecycle()
    val error by conversation.error.collectAsStateWithLifecycle()
    val messages by conversation.messages.collectAsStateWithLifecycle()

    // Deduplicate against tool calls already rendered inside the latest assistant message.
    val latestRenderedToolIds = remember(messages) {
        messages.lastOrNull()?.parts
            ?.mapNotNull { it.toolCall?.id }
            ?.toSet()
            .orEmpty()
    }
    val pendingThinkingToolCalls = remember(activeToolCalls, latestRenderedToolIds) {
        activeToolCalls.filter { it.id !in latestRenderedToolIds }
    }

    Column(modifier = modifier.fillMaxWidth()) {
        if (showToolCalls && pendingThinkingToolCalls.isNotEmpty()) {
            AIThinkingToolCalls(
                toolCalls = pendingThinkingToolCalls,
                showToolCalls = true,
            )
        }

        val activeError = error?.takeIf { status == AIConversationStatus.Error }
        if (activeError != null) {
            if (isOfflineError(activeError)) {
                AIOfflineBanner(
                    onRetry = conversation::retry,
                    title = "You're offline",
                    message = "Couldn't send your message. Check your internet connection and try again.",
                )
            } else {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = if (activeError is AIAgentError) {
                            "The agent couldn't answer."
                        } else {
                            activeError.message ?: "Something went wrong."
                        },
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    TextButton(onClick = conversation::retry) {
                        Text(if (activeError is AIAgentError) "Dismiss" else "Retry")
                    }
                }
            }
        }
    }
}

@Composable
private fun DefaultSessionConnectingState(modifier: Modifier = Modifier) {
    Column(
        modifier = modifier.padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        CircularProgressIndicator()
        Text(
            text = "Connecting to agent...",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun DefaultSessionFailedState(
    failed: SessionConnectionState.Failed,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
) {
    AISessionErrorState(
        failed = failed,
        onRetry = onRetry,
        modifier = modifier,
    )
}

@Composable
private fun DefaultSessionEmptyState(modifier: Modifier = Modifier) {
    Box(
        modifier = modifier
            .fillMaxSize()
            .padding(24.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = "Ask anything to start a conversation.",
            style = MaterialTheme.typography.bodyLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
    }
}
