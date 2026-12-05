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
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map

/**
 * Drop-in, edge-to-edge AI chat screen backed by [MessageList], [Suggestions],
 * [AudioNoteBubble], and [MessageInput].
 *
 * Handles connection loading/retry states, `WindowInsets.safeDrawing`, `imePadding()`, and
 * `navigationBarsPadding()` out of the box, passes `hasMessages` to [topBar], and exposes slot
 * lambdas plus [componentFactory] so you can customize any message, reply action, attachment, or
 * composer slot.
 */
@Composable
public fun SessionScreen(
    state: AgentSessionState,
    modifier: Modifier = Modifier,
    contentWindowInsets: WindowInsets = WindowInsets.safeDrawing,
    containerColor: Color = MaterialTheme.colorScheme.background,
    suggestions: List<String> = emptyList(),
    showToolCalls: Boolean = true,
    componentFactory: SessionComponentFactory? = null,
    topBar: @Composable (hasMessages: Boolean) -> Unit = {},
    emptyContent: @Composable () -> Unit = { DefaultSessionEmptyState() },
    connectingContent: @Composable () -> Unit = { DefaultSessionConnectingState() },
    connectionFailedContent: @Composable (SessionConnectionState.Failed, onRetry: () -> Unit) -> Unit =
        { failed, onRetry -> DefaultSessionFailedState(failed, onRetry) },
    footer: (@Composable (ConversationState) -> Unit)? = null,
    messageList: @Composable (ConversationState, Modifier) -> Unit = { conversation, listModifier ->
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
                        activeToolCallsFlow = state.activeToolCalls,
                        showToolCalls = showToolCalls,
                    )
                }
            },
        )
    },
    messageInput: @Composable (ConversationState) -> Unit = { conversation ->
        MessageInput(conversation = conversation)
    },
) {
    val connection by state.connection.collectAsStateWithLifecycle()
    val conversation by state.conversationState.collectAsStateWithLifecycle()
    val hasMessages by state.hasMessages.collectAsStateWithLifecycle()
    val sessionOffline by state.isOffline.collectAsStateWithLifecycle()
    val deviceOffline by rememberIsDeviceOffline()
    val isOffline = sessionOffline || deviceOffline
    val onRetry = remember(state) { state::retry }

    CompositionLocalProvider(
        LocalShowToolCalls provides showToolCalls,
        LocalToolCallStartTimesFlow provides state.toolCallStartTimes,
    ) {
        WithSessionComponentFactory(componentFactory) {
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
                                val onSuggestionClick = remember(active) {
                                    { text: String -> active.send(text) }
                                }
                                Suggestions(
                                    suggestions = suggestions,
                                    onSuggestionClick = onSuggestionClick,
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
                            val effectiveFailed = remember(phase, isOffline) {
                                if (phase.isOffline || !isOffline) phase else phase.copy(isOffline = true)
                            }
                            connectionFailedContent(effectiveFailed, onRetry)
                        }

                        SessionConnectionState.Ready -> {
                            val active = conversation
                            if (active != null) {
                                Column(modifier = Modifier.fillMaxSize()) {
                                    if (isOffline) {
                                        OfflineBanner(onRetry = onRetry)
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

private val LocalSessionFactoryProvided = staticCompositionLocalOf { false }

@Composable
internal fun WithSessionComponentFactory(
    factory: SessionComponentFactory?,
    content: @Composable () -> Unit,
) {
    val alreadyProvided = LocalSessionFactoryProvided.current
    if (factory == null && alreadyProvided) {
        content()
        return
    }
    val resolved = factory ?: LocalSessionComponentFactory.current
    val baseTypography = MaterialTheme.typography
    val chatTypography = remember(baseTypography) { chatMarkdownTypography(baseTypography) }
    CompositionLocalProvider(
        LocalSessionComponentFactory provides resolved,
        LocalSessionFactoryProvided provides true,
        LocalChatMarkdownTypography provides chatTypography,
        content = content,
    )
}

@Composable
internal fun DefaultConversationFooter(
    conversation: ConversationState,
    activeToolCallsFlow: StateFlow<List<ToolCallUIState>>?,
    showToolCalls: Boolean,
    modifier: Modifier = Modifier,
) {
    Column(modifier = modifier.fillMaxWidth()) {
        if (showToolCalls && activeToolCallsFlow != null) {
            PendingThinkingToolCalls(
                conversation = conversation,
                activeToolCallsFlow = activeToolCallsFlow,
            )
        }
        ConversationErrorBanner(conversation = conversation)
    }
}

/**
 * Isolated footer section for in-flight tool calls. Only subscribes to the latest message's
 * tool-call IDs (distinct-until-changed) while tool calls are actually active, so plain text
 * streaming triggers zero footer recompositions.
 */
@Composable
private fun PendingThinkingToolCalls(
    conversation: ConversationState,
    activeToolCallsFlow: StateFlow<List<ToolCallUIState>>,
) {
    val activeToolCalls by activeToolCallsFlow.collectAsStateWithLifecycle()
    if (activeToolCalls.isEmpty()) return

    val latestRenderedToolIdsFlow = remember(conversation) {
        conversation.messages
            .map { messages ->
                val parts = messages.lastOrNull()?.parts
                if (parts.isNullOrEmpty()) {
                    emptySet()
                } else {
                    val ids = HashSet<String>(parts.size)
                    for (part in parts) {
                        part.toolCall?.id?.let { ids += it }
                    }
                    ids
                }
            }
            .distinctUntilChanged()
    }
    val latestRenderedToolIds by latestRenderedToolIdsFlow.collectAsStateWithLifecycle(initialValue = emptySet())

    val pendingThinkingToolCalls = remember(activeToolCalls, latestRenderedToolIds) {
        if (latestRenderedToolIds.isEmpty()) {
            activeToolCalls
        } else {
            activeToolCalls.filter { it.id !in latestRenderedToolIds }
        }
    }

    if (pendingThinkingToolCalls.isNotEmpty()) {
        ThinkingToolCalls(
            toolCalls = pendingThinkingToolCalls,
            showToolCalls = true,
        )
    }
}

@Composable
private fun ConversationErrorBanner(
    conversation: ConversationState,
) {
    val status by conversation.status.collectAsStateWithLifecycle()
    if (status != ConversationStatus.Error) return
    val error by conversation.error.collectAsStateWithLifecycle()
    val activeError = error ?: return
    val onRetry = remember(conversation) { conversation::retry }
    val onClearError = remember(conversation) { conversation::clearError }

    if (isOfflineError(activeError)) {
        OfflineBanner(
            onRetry = onRetry,
            title = "You're offline",
            message = "Couldn't send your message. Check your internet connection and try again.",
        )
    } else {
        val isAgentError = activeError is AgentError
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = if (isAgentError) {
                    activeError.message?.takeIf { it.isNotBlank() } ?: "The agent couldn't answer."
                } else {
                    activeError.message ?: "Something went wrong."
                },
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.weight(1f, fill = false),
            )
            TextButton(onClick = if (isAgentError) onClearError else onRetry) {
                Text(if (isAgentError) "Dismiss" else "Retry")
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
    SessionErrorState(
        failed = failed,
        onRetry = onRetry,
        modifier = modifier,
    )
}

@Composable
internal fun DefaultSessionEmptyState(modifier: Modifier = Modifier) {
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
