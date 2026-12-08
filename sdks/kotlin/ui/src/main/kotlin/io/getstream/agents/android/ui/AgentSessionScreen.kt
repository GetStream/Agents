package io.getstream.agents.android.ui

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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.chat.android.ai.compose.generativeui.AIUIHost
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map

/**
 * Drop-in, edge-to-edge AI chat screen backed by [AgentSessionState], [MessageList], [Suggestions],
 * and [MessageComposer].
 *
 * Handles connection loading/retry states, `WindowInsets.safeDrawing`, `imePadding()`, and
 * `navigationBarsPadding()` out of the box, passes `hasMessages` to [topBar], and exposes slot
 * lambdas plus [componentFactory] so you can customize any message, reply action, attachment, or
 * composer slot.
 *
 * With [ui], a reply shows the UI the agent wrote for it in place of its text, drawn by the
 * host's renderers, such as `A2UIRenderer` from `stream-chat-android-ai-a2ui` or `OpenUIRenderer`
 * from `stream-chat-android-ai-openui`, and grows as the agent writes it: the screen gives the host
 * every message itself. A [MessageList] in [messageList] uses it too. Keep one host for as long as
 * the conversation shows, and send what the person does in it with
 * `state.createResponse(action.label, uiAction = action.json)`.
 */
@Composable
public fun AgentSessionScreen(
    state: AgentSessionState,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = true,
    emptyContent: @Composable () -> Unit = { DefaultSessionEmptyState() },
    footer: (@Composable () -> Unit)? = null,
    messageList: @Composable (Modifier) -> Unit = { listModifier ->
        MessageList(
            state = state,
            modifier = listModifier,
            showToolCalls = showToolCalls,
            emptyContent = emptyContent,
            footer = {
                if (footer != null) {
                    footer()
                } else {
                    DefaultConversationFooter(
                        state = state,
                        showToolCalls = showToolCalls,
                    )
                }
            },
        )
    },
    messageComposer: @Composable () -> Unit = {
        MessageComposer(state = state)
    },
    suggestions: List<String> = emptyList(),
    suggestionsContent: @Composable (suggestions: List<String>, onSuggestionClick: (String) -> Unit) -> Unit =
        { items, onClick -> Suggestions(suggestions = items, onSuggestionClick = onClick) },
    topBar: @Composable (hasMessages: Boolean) -> Unit = {},
    connectingContent: @Composable () -> Unit = { DefaultSessionConnectingState() },
    connectionFailedContent: @Composable (SessionConnectionState.Failed, onRetry: () -> Unit) -> Unit =
        { failed, onRetry -> DefaultSessionFailedState(failed, onRetry) },
    componentFactory: SessionComponentFactory? = null,
    contentWindowInsets: WindowInsets = WindowInsets.safeDrawing,
    containerColor: Color = MaterialTheme.colorScheme.background,
    ui: AIUIHost? = null,
) {
    val connection by state.connection.collectAsStateWithLifecycle()
    val hasMessages by state.hasMessages.collectAsStateWithLifecycle()
    val sessionOffline by state.isOffline.collectAsStateWithLifecycle()
    val deviceOffline by rememberIsDeviceOffline()
    val isOffline = sessionOffline || deviceOffline
    val onRetry = remember(state) { state::retry }

    CompositionLocalProvider(LocalShowToolCalls provides showToolCalls, LocalAIUIHost provides ui) {
        WithSessionComponentFactory(componentFactory) {
            Scaffold(
                modifier = modifier,
                containerColor = containerColor,
                contentWindowInsets = contentWindowInsets,
                topBar = { topBar(hasMessages) },
                bottomBar = {
                    if (connection is SessionConnectionState.Ready) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .navigationBarsPadding()
                                .imePadding(),
                        ) {
                            if (suggestions.isNotEmpty() && !hasMessages) {
                                val onSuggestionClick = remember(state) {
                                    { text: String -> state.createResponse(text) }
                                }
                                suggestionsContent(suggestions, onSuggestionClick)
                            }
                            messageComposer()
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

                        SessionConnectionState.Ready -> Column(modifier = Modifier.fillMaxSize()) {
                            if (isOffline) {
                                OfflineBanner(onRetry = onRetry)
                            }
                            messageList(Modifier.weight(1f).fillMaxWidth())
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
    state: AgentSessionState,
    showToolCalls: Boolean,
    modifier: Modifier = Modifier,
) {
    Column(modifier = modifier.fillMaxWidth()) {
        if (showToolCalls) {
            PendingThinkingToolCalls(state = state)
        }
        ConversationErrorBanner(state = state)
    }
}

/**
 * Isolated footer section for in-flight tool calls. Only subscribes to the latest message's
 * tool-call IDs (distinct-until-changed) while tool calls are actually active, so plain text
 * streaming triggers zero footer recompositions.
 */
@Composable
private fun PendingThinkingToolCalls(state: AgentSessionState) {
    val activeToolCalls by state.activeToolCalls.collectAsStateWithLifecycle()
    if (activeToolCalls.isEmpty()) return

    val latestRenderedToolIdsFlow = remember(state) {
        state.messages
            .map { messages ->
                val parts = messages.lastOrNull()?.parts
                if (parts.isNullOrEmpty()) {
                    emptySet()
                } else {
                    val ids = HashSet<String>(parts.size)
                    for (part in parts) {
                        (part as? MessagePart.Tool)?.call?.id?.let { ids += it }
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
        ToolCallsPanel(
            toolCalls = pendingThinkingToolCalls,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
            showToolCalls = true,
        )
    }
}

@Composable
private fun ConversationErrorBanner(state: AgentSessionState) {
    val status by state.status.collectAsStateWithLifecycle()
    val error = status as? ThinkingStatus.Error ?: return
    val onRetry = remember(state) { state::retry }
    val onClearError = remember(state) { state::clearError }

    if (isOfflineError(error.cause)) {
        OfflineBanner(
            onRetry = onRetry,
            title = stringResource(R.string.stream_ai_offline_title),
            message = stringResource(R.string.stream_ai_offline_send_message),
        )
    } else {
        val displayMessage = error.message.ifBlank {
            if (error.canRetry) {
                stringResource(R.string.stream_ai_error_generic)
            } else {
                stringResource(R.string.stream_ai_error_agent_could_not_answer)
            }
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 8.dp)
                .semantics { liveRegion = LiveRegionMode.Polite },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = displayMessage,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.error,
                modifier = Modifier.weight(1f, fill = false),
            )
            TextButton(onClick = if (error.canRetry) onRetry else onClearError) {
                Text(
                    stringResource(
                        if (error.canRetry) R.string.stream_ai_action_retry else R.string.stream_ai_action_dismiss,
                    ),
                )
            }
        }
    }
}

@Composable
internal fun DefaultSessionEmptyState(modifier: Modifier = Modifier) {
    Box(
        modifier = modifier
            .fillMaxSize()
            .padding(horizontal = 32.dp),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = stringResource(R.string.stream_ai_empty_title),
                style = MaterialTheme.typography.titleMedium,
                color = MaterialTheme.colorScheme.onSurface,
                textAlign = TextAlign.Center,
            )
            Text(
                text = stringResource(R.string.stream_ai_empty_subtitle),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun DefaultSessionConnectingState() {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        CircularProgressIndicator()
        Text(
            text = stringResource(R.string.stream_ai_session_connecting),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun DefaultSessionFailedState(
    failed: SessionConnectionState.Failed,
    onRetry: () -> Unit,
) {
    SessionErrorState(
        failed = failed,
        onRetry = onRetry,
    )
}
