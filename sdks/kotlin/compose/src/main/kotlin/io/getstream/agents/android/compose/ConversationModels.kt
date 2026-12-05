package io.getstream.agents.android.compose

import android.net.Uri
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import kotlinx.coroutines.flow.StateFlow
import java.util.Locale

/** Who authored a [ConversationMessage]. */
@Immutable
public enum class MessageRole {
    User,
    Assistant,
}

/** An attachment on a [ConversationMessage] (image, audio note, video, or generic file). */
@Immutable
public data class MessageAttachment(
    public val kind: Kind,
    public val uri: Uri? = null,
    public val name: String? = null,
    public val size: Long? = null,
    public val mimeType: String? = null,
    public val extraData: Map<String, Any> = emptyMap(),
) {
    @JvmInline
    @Immutable
    public value class Kind(public val rawValue: String)

    public companion object {
        public val Image: Kind = Kind("image")
        public val Audio: Kind = Kind("audio")
        public val Video: Kind = Kind("video")
        public val File: Kind = Kind("file")

        public fun image(uri: Uri, name: String? = null): MessageAttachment =
            MessageAttachment(kind = Image, uri = uri, name = name, mimeType = "image/*")

        public fun file(
            uri: Uri,
            name: String? = null,
            size: Long? = null,
            mimeType: String? = null,
        ): MessageAttachment = MessageAttachment(
            kind = File,
            uri = uri,
            name = name,
            size = size,
            mimeType = mimeType,
        )
    }
}

/** Reasoning/thinking step inside an assistant [ConversationMessage]. */
@Immutable
public data class ReasoningPart(
    public val id: String,
    public val text: String = "",
    public val isStreaming: Boolean = false,
    public val durationMs: Long? = null,
)

/** Interactive approval prompt attached to a [ToolCallPart]. */
@Immutable
public data class ToolApproval(
    public val title: String,
    public val message: String = "",
    public val reason: String? = null,
    public val allowTitle: String = "Allow",
    public val declineTitle: String = "Decline",
)

/** Interactive OAuth / connector sign-in prompt attached to a [ToolCallPart]. */
@Immutable
public data class ToolAuthorization(
    public val title: String,
    public val message: String = "",
    public val url: String = "",
    public val connectTitle: String = "Connect",
    public val declineTitle: String = "Not now",
)

/** A tool call step inside an assistant [ConversationMessage]. */
@Immutable
public data class ToolCallPart(
    public val id: String,
    public val name: String,
    public val status: Status = Status.Running,
    public val displayTitle: String? = null,
    public val summary: String? = null,
    public val durationMs: Int? = null,
    public val approval: ToolApproval? = null,
    public val authorization: ToolAuthorization? = null,
) {
    @JvmInline
    @Immutable
    public value class Status(public val rawValue: String) {
        public val isFinished: Boolean
            get() = this == Completed || this == Failed || this == Cancelled

        public companion object {
            public val Running: Status = Status("running")
            public val AwaitingClient: Status = Status("awaiting_client")
            public val AwaitingApproval: Status = Status("awaiting_approval")
            public val AwaitingAuthorization: Status = Status("awaiting_authorization")
            public val Completed: Status = Status("completed")
            public val Failed: Status = Status("failed")
            public val Cancelled: Status = Status("cancelled")

            public fun fromWire(raw: String?): Status = when (raw?.lowercase(Locale.US)) {
                "running", "in_progress", "pending" -> Running
                "awaiting_client" -> AwaitingClient
                "awaiting_approval", "waiting" -> AwaitingApproval
                "awaiting_authorization" -> AwaitingAuthorization
                "completed", "success", "succeeded" -> Completed
                "failed", "error" -> Failed
                "cancelled", "canceled", "rejected", "declined" -> Cancelled
                null, "" -> Running
                else -> Status(raw)
            }
        }
    }
}

/** Ordered structured part of an assistant [ConversationMessage] (reasoning or tool call). */
@Immutable
public sealed interface MessagePart {
    public val reasoning: ReasoningPart? get() = null
    public val toolCall: ToolCallPart? get() = null

    @Immutable
    public data class Reasoning(override val reasoning: ReasoningPart) : MessagePart

    @Immutable
    public data class ToolCall(override val toolCall: ToolCallPart) : MessagePart
}

/** A single message in a [ConversationState]. */
@Immutable
public interface ConversationMessage {
    public val id: String
    public val role: MessageRole
    public val text: String
    public val isGenerating: Boolean
    public val parts: List<MessagePart>
    public val attachments: List<MessageAttachment>
    public fun reasoningText(step: ReasoningPart): String? = step.text.ifEmpty { null }
}

/** Optimistic user message shown immediately after sending until the backend echoes it. */
@Immutable
public data class PendingMessage(
    public val text: String,
    public val attachments: List<Uri> = emptyList(),
)

/** High-level exchange phase of a [ConversationState]. */
@Immutable
public enum class ConversationStatus {
    Ready,
    Submitted,
    Streaming,
    Error,
}

/** What the agent is doing before streamed assistant text appears. */
@Immutable
public data class AgentActivity(
    public val state: State,
    public val label: String? = null,
) {
    @Immutable
    public enum class State {
        Thinking,
        CheckingExternalSources,
        Error,
    }
}

/** Error raised when the agent itself fails or times out answering a prompt. */
public class AgentError(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause)

/** UI state of an inline [ToolApprovalCard] or [ToolAuthorizationCard]. */
@Immutable
public data class ToolApprovalUIState(
    public val isSending: Boolean = false,
    public val failed: Boolean = false,
)

/** Handles user approval and OAuth sign-in decisions for [ToolCallPart]s in a conversation. */
@Stable
public interface ToolApprover {
    public val pendingDecisions: StateFlow<Map<String, ToolApprovalUIState>>
    public fun decide(call: ToolCallPart, allowed: Boolean)
    public fun connect(call: ToolCallPart, url: String)
    public fun declineAuthorization(call: ToolCallPart)
}
