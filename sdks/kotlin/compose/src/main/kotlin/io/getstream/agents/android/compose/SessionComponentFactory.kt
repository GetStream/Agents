package io.getstream.agents.android.compose

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.Stable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier

/** Parameters passed to [SessionComponentFactory.UserMessage]. */
@Immutable
public data class UserMessageParams(
    public val message: ConversationMessage,
    public val text: String = message.text,
    public val attachments: List<MessageAttachment> = message.attachments,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [SessionComponentFactory.AssistantMessage]. */
@Immutable
public data class AssistantMessageParams(
    public val message: ConversationMessage,
    public val text: String = message.text,
    public val isGenerating: Boolean = message.isGenerating,
    public val parts: List<MessagePart> = message.parts,
    public val attachments: List<MessageAttachment> = message.attachments,
    public val approver: ToolApprover? = null,
    public val reasoningText: (ReasoningPart) -> String? = message::reasoningText,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [SessionComponentFactory.Attachment]. */
@Immutable
public data class AttachmentParams(
    public val attachment: MessageAttachment,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [SessionComponentFactory.ReplyActions]. */
@Immutable
public data class ReplyActionsParams(
    public val message: ConversationMessage,
    public val isLatestReply: Boolean,
    public val modifier: Modifier = Modifier,
)

/**
 * Slot-override factory for customizing individual pieces of [SessionScreen] and [MessageList]
 * (user bubbles, assistant bubbles, attachments, and reply action rows) without rebuilding the
 * scrollable message list.
 *
 * All methods have sensible defaults (including hiding reply actions by default); override only
 * the slots you want to replace.
 */
@Stable
public interface SessionComponentFactory {
    @Composable
    public fun UserMessage(params: UserMessageParams) {
        DefaultUserMessage(params = params)
    }

    @Composable
    public fun AssistantMessage(params: AssistantMessageParams) {
        MarkdownMessage(params = params, modifier = params.modifier)
    }

    @Composable
    public fun Attachment(params: AttachmentParams) {
        DefaultAttachmentView(params = params)
    }

    @Composable
    public fun ReplyActions(params: ReplyActionsParams) {
        // Hidden in the default UI; override to render custom reply actions (copy, share, thumbs, regenerate).
    }

    public companion object {
        public val Default: SessionComponentFactory = object : SessionComponentFactory {}
    }
}

/** Provides the active [SessionComponentFactory] down the composition tree. */
public val LocalSessionComponentFactory: ProvidableCompositionLocal<SessionComponentFactory> =
    staticCompositionLocalOf { SessionComponentFactory.Default }
