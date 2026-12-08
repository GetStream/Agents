package io.getstream.agents.android.ui

import android.net.Uri
import androidx.compose.runtime.Immutable
import java.util.Locale

/** High-level chat turn status on [AgentSessionState.status]. */
@Immutable
public sealed interface ThinkingStatus {
    public data object Idle : ThinkingStatus

    public data class Thinking(
        public val label: String? = null,
        public val skills: List<String> = emptyList(),
        public val isWorking: Boolean = false,
    ) : ThinkingStatus

    public data object Streaming : ThinkingStatus

    public data class Error(
        public val message: String = "",
        public val cause: Throwable? = null,
        public val canRetry: Boolean = true,
    ) : ThinkingStatus

    /** Whether the agent is actively thinking or streaming a reply. */
    public val isBusy: Boolean
        get() = this is Thinking || this is Streaming
}

/** Who authored an [AIMessage]. */
@Immutable
public enum class MessageRole {
    User,
    Assistant,
}

/** An attachment on an [AIMessage] (image, audio note, video, or generic file). */
@Immutable
public data class MessageAttachment(
    public val kind: Kind,
    public val uri: Uri? = null,
    public val name: String? = null,
    public val size: Long? = null,
    public val mimeType: String? = null,
    public val extraData: Map<String, Any> = emptyMap(),
) {
    @Immutable
    public enum class Kind {
        Image,
        Audio,
        Video,
        File,
    }

    public companion object {
        public fun image(uri: Uri, name: String? = null): MessageAttachment =
            MessageAttachment(kind = Kind.Image, uri = uri, name = name, mimeType = "image/*")

        public fun file(
            uri: Uri,
            name: String? = null,
            size: Long? = null,
            mimeType: String? = null,
        ): MessageAttachment = MessageAttachment(
            kind = Kind.File,
            uri = uri,
            name = name,
            size = size,
            mimeType = mimeType,
        )
    }
}

/** Lifecycle status of a [ToolCall]. */
@Immutable
public enum class ToolCallStatus {
    Running,
    AwaitingApproval,
    AwaitingAuthorization,
    Completed,
    Failed,
    Cancelled;

    /** Whether the tool call is still in flight and its timer should continue ticking. */
    public val isRunning: Boolean
        get() = this == Running || this == AwaitingApproval || this == AwaitingAuthorization

    /** Whether the tool call has reached a terminal state. */
    public val isFinished: Boolean
        get() = this == Completed || this == Failed || this == Cancelled

    /** Whether the tool call is waiting for an explicit user approval or sign-in action. */
    public val requiresUserAction: Boolean
        get() = this == AwaitingApproval || this == AwaitingAuthorization

    internal companion object {
        fun fromWire(raw: String?): ToolCallStatus = when (raw?.lowercase(Locale.US)) {
            "running", "in_progress", "pending", "awaiting_client" -> Running
            "awaiting_approval", "waiting" -> AwaitingApproval
            "awaiting_authorization" -> AwaitingAuthorization
            "completed", "success", "succeeded" -> Completed
            "failed", "error" -> Failed
            "cancelled", "canceled", "rejected", "declined" -> Cancelled
            else -> Running
        }
    }
}

/** Interactive approval prompt shown by [ToolApprovalCard] in chat and voice. */
@Immutable
public data class ToolApproval(
    public val id: String = "",
    public val title: String = "",
    public val message: String = "",
    public val reason: String? = null,
    public val allowTitle: String = "",
    public val declineTitle: String = "",
    public val isSending: Boolean = false,
    public val failed: Boolean = false,
)

/** Interactive OAuth / connector sign-in prompt shown by [ToolAuthorizationCard]. */
@Immutable
public data class ToolAuthorization(
    public val id: String = "",
    public val title: String = "",
    public val message: String = "",
    public val url: String = "",
    public val connectTitle: String = "",
    public val declineTitle: String = "",
    public val isSending: Boolean = false,
    public val failed: Boolean = false,
    public val canRetry: Boolean = false,
    public val providerName: String? = null,
)

/**
 * Unified model for a tool call shown during thinking ([AgentSessionState.activeToolCalls]) or
 * inside an assistant [AIMessage] ([MessagePart.Tool]).
 */
@Immutable
public data class ToolCall(
    public val id: String,
    public val name: String,
    public val title: String = humanizeToolName(name),
    public val status: ToolCallStatus = ToolCallStatus.Running,
    public val detail: String? = null,
    public val startedAtMillis: Long? = null,
    public val durationMs: Long? = null,
    public val approval: ToolApproval? = null,
    public val authorization: ToolAuthorization? = null,
) {
    /** Whether the tool call is still in flight and its timer should continue ticking. */
    public val isRunning: Boolean
        get() = status.isRunning

    /** Computes the elapsed duration in milliseconds at [nowMillis]. */
    public fun elapsedMs(nowMillis: Long): Long = when {
        !isRunning && durationMs != null -> durationMs.coerceAtLeast(0L)
        startedAtMillis != null -> (nowMillis - startedAtMillis).coerceAtLeast(durationMs ?: 0L)
        else -> (durationMs ?: 0L).coerceAtLeast(0L)
    }
}

/** Ordered structured part of an [AIMessage]. */
@Immutable
public sealed interface MessagePart {
    /** Prose or Markdown text segment of an [AIMessage]. */
    @Immutable
    public data class Text(
        public val text: String,
    ) : MessagePart

    /** Model reasoning or thinking round. */
    @Immutable
    public data class Reasoning(
        public val id: String,
        public val text: String = "",
        public val isStreaming: Boolean = false,
        public val durationMs: Long? = null,
    ) : MessagePart

    /** Running, waiting, or completed tool invocation. */
    @Immutable
    public data class Tool(
        public val call: ToolCall,
    ) : MessagePart

    /** Interactive Generative UI payload (such as `openui` or `a2ui`) streamed with a reply. */
    @Immutable
    public data class UI(
        public val format: String,
        public val content: String,
        public val isStreaming: Boolean = false,
        public val version: String? = null,
        /**
         * The reply's `ai_ui` custom field as it came, in plain Kotlin values, with the fields
         * read above and those they leave out, such as `v`, which [AIUIDocument.from] reads under
         * [AIUIDocument.CUSTOM_DATA_KEY]. Empty for a part made in code.
         */
        public val raw: Map<String, Any?> = emptyMap(),
    ) : MessagePart

    /** Verified search or knowledge source cited by a reply. */
    @Immutable
    public data class Source(
        public val id: String,
        public val title: String,
        public val url: String,
        public val citation: String? = null,
    ) : MessagePart
}

/** A single message in an [AgentSessionState] conversation. */
@Immutable
public data class AIMessage(
    public val id: String,
    public val role: MessageRole,
    public val text: String = "",
    public val isGenerating: Boolean = false,
    public val parts: List<MessagePart> = emptyList(),
    public val attachments: List<MessageAttachment> = emptyList(),
)
