//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// What ``AIConversationViewFactory/makeUserMessageView(options:)`` shows.
@available(iOS 15.0, macOS 12.0, *)
public final class AIUserMessageViewOptions {
    /// The message. Nil while it is on its way.
    public let message: AIMessage?
    /// What the person wrote.
    public let text: String
    /// What they sent with it, such as images and files.
    public let attachments: [MessageAttachment]
    /// Puts the message back in the composer to edit. The router keeps a conversation as it was
    /// written, so the conversation's views leave it nil.
    public let onEdit: (@MainActor () -> Void)?

    public init(
        message: AIMessage?,
        text: String,
        attachments: [MessageAttachment],
        onEdit: (@MainActor () -> Void)? = nil
    ) {
        self.message = message
        self.text = text
        self.attachments = attachments
        self.onEdit = onEdit
    }
}

/// What ``AIConversationViewFactory/makeAssistantMessageView(options:)`` shows.
@available(iOS 15.0, macOS 12.0, *)
public final class AIAssistantMessageViewOptions {
    /// The reply.
    public let message: AIMessage
    /// The answer, in Markdown.
    public let text: String
    /// Whether the agent is still writing it.
    public let isGenerating: Bool
    /// The steps the agent took, in order: its rounds of thinking and its tool calls.
    public let parts: [MessagePart]
    /// What the agent sent with it, such as images and files.
    public let attachments: [MessageAttachment]
    /// The conversation, which answers tool calls' questions and sign-ins. Nil when the list
    /// shows messages it was given.
    public let state: AgentSessionState?

    public init(
        message: AIMessage,
        text: String,
        isGenerating: Bool,
        parts: [MessagePart],
        attachments: [MessageAttachment],
        state: AgentSessionState?
    ) {
        self.message = message
        self.text = text
        self.isGenerating = isGenerating
        self.parts = parts
        self.attachments = attachments
        self.state = state
    }
}

/// What ``AIConversationViewFactory/makeReplyActionsView(options:)`` shows actions for.
@available(iOS 15.0, macOS 12.0, *)
public final class AIReplyActionsViewOptions {
    /// The reply.
    public let message: AIMessage
    /// The reply's text, in Markdown, which a reply that answers with generated UI or attachments
    /// may not have.
    public let text: String
    /// Whether it is the latest reply in the conversation, the only one offered to regenerate.
    public let isLatestReply: Bool
    /// What the list offers to do with the reply, as its ``AIConversationActions`` allow: rate
    /// it, and ask its question again while it is the latest.
    public let actions: AIReplyActions?

    public init(message: AIMessage, text: String, isLatestReply: Bool, actions: AIReplyActions? = nil) {
        self.message = message
        self.text = text
        self.isLatestReply = isLatestReply
        self.actions = actions
    }
}

/// What ``AIConversationViewFactory/makeAttachmentView(options:)`` shows.
@available(iOS 15.0, macOS 12.0, *)
public final class AIMessageAttachmentViewOptions {
    /// The attachment.
    public let attachment: MessageAttachment
    /// Who sent the message that carries it.
    public let role: MessageRole

    public init(attachment: MessageAttachment, role: MessageRole) {
        self.attachment = attachment
        self.role = role
    }
}

/// What ``AIConversationViewFactory/makeToolAuthorizationView(options:)`` asks the person.
@available(iOS 15.0, macOS 12.0, *)
public final class AIToolAuthorizationViewOptions {
    /// The tool call that waits for the sign-in.
    public let call: ToolCall
    /// The sign-in, such as "Connect Linear", and where the person's answer is.
    public let authorization: ToolAuthorization
    /// Opens the sign-in page.
    public let connect: @MainActor @Sendable () -> Void
    /// Sends the person's "not now".
    public let decline: @MainActor @Sendable () -> Void

    public init(
        call: ToolCall,
        authorization: ToolAuthorization,
        connect: @escaping @MainActor @Sendable () -> Void,
        decline: @escaping @MainActor @Sendable () -> Void
    ) {
        self.call = call
        self.authorization = authorization
        self.connect = connect
        self.decline = decline
    }
}
