package io.getstream.agents.android.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.Stable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource

/** Parameters passed to [AgentSessionComponentFactory.UserMessage]. */
@Immutable
public data class UserMessageParams(
    public val message: AIMessage,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.AssistantMessage]. */
@Immutable
public data class AssistantMessageParams(
    public val message: AIMessage,
    public val onDecideTool: (toolCallId: String, allowed: Boolean) -> Unit = { _, _ -> },
    public val onConnectTool: (toolCallId: String, url: String) -> Unit = { _, _ -> },
    public val onDeclineAuthorization: (toolCallId: String) -> Unit = {},
    public val onRetryAuthorization: (call: ToolCall) -> Unit = {},
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.Attachment]. */
@Immutable
public data class AttachmentParams(
    public val attachment: MessageAttachment,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.ReplyActions]. */
@Immutable
public data class ReplyActionsParams(
    public val message: AIMessage,
    public val isLatestReply: Boolean,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.TopBar]. */
@Stable
public data class TopBarParams(
    public val state: AgentSessionState,
    public val hasMessages: Boolean,
)

/** Parameters passed to [AgentSessionComponentFactory.EmptyContent]. */
@Stable
public data class EmptyContentParams(
    public val state: AgentSessionState,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.ConnectingContent]. */
@Immutable
public data class ConnectingContentParams(
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.ConnectionFailedContent]. */
@Immutable
public data class ConnectionFailedContentParams(
    public val failed: SessionConnectionState.Failed,
    public val onRetry: () -> Unit,
    public val modifier: Modifier = Modifier,
)

/**
 * Parameters passed to [AgentSessionComponentFactory.OfflineBanner]. A `null` [title] or [message]
 * uses the default offline text.
 */
@Immutable
public data class OfflineBannerParams(
    public val onRetry: () -> Unit,
    public val title: String? = null,
    public val message: String? = null,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.Footer]. */
@Stable
public data class FooterParams(
    public val state: AgentSessionState,
    public val showToolCalls: Boolean,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [AgentSessionComponentFactory.Suggestions]. */
@Immutable
public data class SuggestionsParams(
    public val suggestions: List<String>,
    public val onSuggestionClick: (String) -> Unit,
    public val modifier: Modifier = Modifier,
)

/**
 * Parameters passed to [AgentSessionComponentFactory.MessageList]. [ui] is the screen's generated UI
 * host, which a reply's UI is drawn with; a `null` [ui] uses the one [MessageList] is given around it.
 */
@Stable
public data class MessageListParams(
    public val state: AgentSessionState,
    public val showToolCalls: Boolean,
    public val modifier: Modifier = Modifier,
    public val ui: AIUIHost? = null,
)

/** Parameters passed to [AgentSessionComponentFactory.MessageComposer]. */
@Stable
public data class MessageComposerParams(
    public val state: AgentSessionState,
    public val modifier: Modifier = Modifier,
    public val reasoningEffort: String? = null,
)

/** Parameters passed to [AgentSessionComponentFactory.ToolAuthorization]. */
@Immutable
public data class ToolAuthorizationParams(
    public val authorization: ToolAuthorization,
    public val onConnect: () -> Unit,
    public val onDecline: () -> Unit,
    public val modifier: Modifier = Modifier,
)

/**
 * Factory for the pieces of [AgentSessionScreen] and [MessageList]: the top bar, the empty,
 * connecting, and connection-failed states, the offline banner, the list footer, suggestions, the
 * message list, the composer, user and assistant messages, attachments, reply actions, and tool
 * authorization prompts.
 *
 * Every method has a default; override only the ones you want to replace, and provide the factory
 * with `AgentSessionScreen(componentFactory = ...)` or [LocalAgentSessionComponentFactory].
 */
@Stable
public interface AgentSessionComponentFactory {
    @Composable
    public fun UserMessage(params: UserMessageParams) {
        DefaultUserMessage(params = params)
    }

    @Composable
    public fun AssistantMessage(params: AssistantMessageParams) {
        AIMessageItem(params = params, modifier = params.modifier)
    }

    @Composable
    public fun Attachment(params: AttachmentParams) {
        DefaultAttachmentView(params = params)
    }

    @Composable
    public fun ReplyActions(params: ReplyActionsParams) {
        // Hidden in the default UI; override to render custom reply actions (copy, share, thumbs, regenerate).
        // ReplyActions.kt holds a ready row (copy, share, regenerate, thumbs) to expose for this slot.
    }

    /** The screen's top bar. Empty by default. */
    @Composable
    public fun TopBar(params: TopBarParams) {
    }

    /** Shown in place of the message list while the conversation has no messages. */
    @Composable
    public fun EmptyContent(params: EmptyContentParams) {
        DefaultSessionEmptyState(modifier = params.modifier)
    }

    /** Shown while the session connects. */
    @Composable
    public fun ConnectingContent(params: ConnectingContentParams) {
        DefaultSessionConnectingState(modifier = params.modifier)
    }

    /** Shown when the session could not connect, with a retry action. */
    @Composable
    public fun ConnectionFailedContent(params: ConnectionFailedContentParams) {
        SessionErrorState(failed = params.failed, onRetry = params.onRetry, modifier = params.modifier)
    }

    /** Shown above the message list while offline, and below it when a message fails to send offline. */
    @Composable
    public fun OfflineBanner(params: OfflineBannerParams) {
        io.getstream.agents.android.ui.OfflineBanner(
            onRetry = params.onRetry,
            modifier = params.modifier,
            title = params.title ?: stringResource(R.string.stream_ai_offline_title),
            message = params.message ?: stringResource(R.string.stream_ai_offline_message),
        )
    }

    /** Shown below the messages: in-flight tool calls and the error banner. */
    @Composable
    public fun Footer(params: FooterParams) {
        DefaultConversationFooter(state = params.state, showToolCalls = params.showToolCalls, modifier = params.modifier)
    }

    /** Suggestion chips above the composer before the conversation starts. */
    @Composable
    public fun Suggestions(params: SuggestionsParams) {
        io.getstream.agents.android.ui.Suggestions(
            suggestions = params.suggestions,
            onSuggestionClick = params.onSuggestionClick,
            modifier = params.modifier,
        )
    }

    /** The screen's message list. */
    @Composable
    public fun MessageList(params: MessageListParams) {
        io.getstream.agents.android.ui.MessageList(
            state = params.state,
            modifier = params.modifier,
            showToolCalls = params.showToolCalls,
            ui = params.ui ?: LocalAIUIHost.current,
        )
    }

    /** The screen's composer. */
    @Composable
    public fun MessageComposer(params: MessageComposerParams) {
        io.getstream.agents.android.ui.MessageComposer(
            state = params.state,
            modifier = params.modifier,
            reasoningEffort = params.reasoningEffort,
        )
    }

    /** The sign-in prompt for a tool call that needs authorization. */
    @Composable
    public fun ToolAuthorization(params: ToolAuthorizationParams) {
        ToolAuthorizationCard(
            authorization = params.authorization,
            onConnect = params.onConnect,
            onDecline = params.onDecline,
            modifier = params.modifier,
        )
    }

    public companion object {
        public val Default: AgentSessionComponentFactory = object : AgentSessionComponentFactory {}
    }
}

/** Provides the active [AgentSessionComponentFactory] down the composition tree. */
public val LocalAgentSessionComponentFactory: ProvidableCompositionLocal<AgentSessionComponentFactory> =
    staticCompositionLocalOf { AgentSessionComponentFactory.Default }
