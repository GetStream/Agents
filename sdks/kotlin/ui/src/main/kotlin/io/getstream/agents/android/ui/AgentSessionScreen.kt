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
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map

/**
 * Drop-in, edge-to-edge AI chat screen backed by [AgentSessionState], [MessageList], [Suggestions],
 * and [MessageComposer].
 *
 * Handles connection loading/retry states, `WindowInsets.safeDrawing`, `imePadding()`, and
 * `navigationBarsPadding()` out of the box. Every piece of the screen (top bar, empty, connecting,
 * and connection-failed states, offline banner, footer, suggestions, message list, composer, and
 * each message) comes from [componentFactory], or [LocalAgentSessionComponentFactory] when it is `null`;
 * override the [AgentSessionComponentFactory] methods you want to replace.
 *
 * With [ui], a reply shows the UI the agent wrote for it in place of its text, drawn by the
 * host's renderers, and grows as the agent writes it: the screen gives the host every message.
 * The factory's [MessageList] uses it too. Keep one host for as long as the conversation shows,
 * and send what the person does in it with `state.createResponse(action.label, uiAction = action.json)`.
 */
@Composable
public fun AgentSessionScreen(
    state: AgentSessionState,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = true,
    suggestions: List<String> = emptyList(),
    componentFactory: AgentSessionComponentFactory? = null,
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
        WithAgentSessionComponentFactory(componentFactory) {
            val factory = LocalAgentSessionComponentFactory.current
            Scaffold(
                modifier = modifier,
                containerColor = containerColor,
                contentWindowInsets = contentWindowInsets,
                topBar = { factory.TopBar(TopBarParams(state = state, hasMessages = hasMessages)) },
                bottomBar = {
                    if (showsConversation(connection, hasMessages)) {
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
                                factory.Suggestions(
                                    SuggestionsParams(suggestions = suggestions, onSuggestionClick = onSuggestionClick),
                                )
                            }
                            factory.MessageComposer(MessageComposerParams(state = state))
                        }
                    }
                },
            ) { innerPadding ->
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(innerPadding),
                    contentAlignment = Alignment.Center,
                ) {
                    SessionPhaseContent(
                        connection = connection,
                        isOffline = isOffline,
                        onRetry = onRetry,
                        factory = factory,
                        hasMessages = hasMessages,
                    ) {
                        SessionMessages(
                            state = state,
                            showToolCalls = showToolCalls,
                            isOffline = isOffline,
                            onRetry = onRetry,
                            ui = ui,
                            factory = factory,
                        )
                    }
                }
            }
        }
    }
}

/** The [factory]'s offline banner while [isOffline], above its message list, which gets [ui]. */
@Composable
internal fun SessionMessages(
    state: AgentSessionState,
    showToolCalls: Boolean,
    isOffline: Boolean,
    onRetry: () -> Unit,
    ui: AIUIHost?,
    factory: AgentSessionComponentFactory,
) {
    Column(modifier = Modifier.fillMaxSize()) {
        if (isOffline) {
            factory.OfflineBanner(OfflineBannerParams(onRetry = onRetry))
        }
        factory.MessageList(
            MessageListParams(
                state = state,
                showToolCalls = showToolCalls,
                modifier = Modifier.weight(1f).fillMaxWidth(),
                ui = ui,
            ),
        )
    }
}

/**
 * Whether the conversation and its composer show for [connection]: once connected, and while
 * connecting again with [hasMessages], so the conversation stays in view.
 */
internal fun showsConversation(connection: SessionConnectionState, hasMessages: Boolean): Boolean =
    connection is SessionConnectionState.Ready || (connection is SessionConnectionState.Connecting && hasMessages)

/**
 * Draws the [factory]'s connecting or connection-failed content for [connection], or [ready] once
 * connected. While connecting again with [hasMessages], the connecting content shows over [ready].
 * A failure reads as offline when the device is.
 */
@Composable
internal fun SessionPhaseContent(
    connection: SessionConnectionState,
    isOffline: Boolean,
    onRetry: () -> Unit,
    factory: AgentSessionComponentFactory,
    hasMessages: Boolean = false,
    ready: @Composable () -> Unit,
) {
    if (showsConversation(connection, hasMessages)) {
        // One place for the conversation in both states, so it keeps its scroll as it reconnects.
        Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            ready()
            if (connection is SessionConnectionState.Connecting) {
                factory.ConnectingContent(ConnectingContentParams())
            }
        }
        return
    }
    when (connection) {
        SessionConnectionState.Connecting -> factory.ConnectingContent(ConnectingContentParams())

        is SessionConnectionState.Failed -> {
            val effectiveFailed = remember(connection, isOffline) {
                if (connection.isOffline || !isOffline) connection else connection.copy(isOffline = true)
            }
            factory.ConnectionFailedContent(ConnectionFailedContentParams(failed = effectiveFailed, onRetry = onRetry))
        }

        SessionConnectionState.Ready -> Unit
    }
}

private val LocalSessionFactoryProvided = staticCompositionLocalOf { false }

@Composable
internal fun WithAgentSessionComponentFactory(
    factory: AgentSessionComponentFactory?,
    content: @Composable () -> Unit,
) {
    val alreadyProvided = LocalSessionFactoryProvided.current
    if (factory == null && alreadyProvided) {
        content()
        return
    }
    val resolved = factory ?: LocalAgentSessionComponentFactory.current
    val baseTypography = MaterialTheme.typography
    val chatTypography = remember(baseTypography) { chatMarkdownTypography(baseTypography) }
    CompositionLocalProvider(
        LocalAgentSessionComponentFactory provides resolved,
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
        LocalAgentSessionComponentFactory.current.OfflineBanner(
            OfflineBannerParams(
                onRetry = onRetry,
                message = stringResource(R.string.stream_ai_offline_send_message),
            ),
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
internal fun DefaultSessionConnectingState(modifier: Modifier = Modifier) {
    Column(
        modifier = modifier,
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
