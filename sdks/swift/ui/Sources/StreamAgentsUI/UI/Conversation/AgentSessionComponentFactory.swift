//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// Parameters passed to ``AgentSessionComponentFactory/makeUserMessage(params:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct UserMessageParams {
    public let message: AIMessage?
    public let text: String
    public let attachments: [MessageAttachment]

    public init(message: AIMessage?, text: String, attachments: [MessageAttachment] = []) {
        self.message = message
        self.text = text
        self.attachments = attachments
    }

    public init(message: AIMessage) {
        self.init(message: message, text: message.text, attachments: message.attachments)
    }
}

/// Parameters passed to ``AgentSessionComponentFactory/makeAssistantMessage(params:)`` and
/// ``AssistantMessageItem``.
@available(iOS 15.0, macOS 12.0, *)
public struct AssistantMessageParams {
    public let message: AIMessage
    public let text: String
    public let isGenerating: Bool
    public let parts: [MessagePart]
    public let attachments: [MessageAttachment]
    public let state: AgentSessionState?
    public let onDecideTool: @MainActor @Sendable (_ toolCallID: String, _ allowed: Bool) -> Void
    public let onConnectTool: @MainActor @Sendable (_ toolCallID: String, _ url: URL) -> Void
    public let onDeclineAuthorization: @MainActor @Sendable (_ toolCallID: String) -> Void
    public let onRetryAuthorization: @MainActor @Sendable (_ call: ToolCall) -> Void

    public init(
        message: AIMessage,
        text: String? = nil,
        isGenerating: Bool? = nil,
        parts: [MessagePart]? = nil,
        attachments: [MessageAttachment]? = nil,
        state: AgentSessionState? = nil,
        onDecideTool: (@MainActor @Sendable (_ toolCallID: String, _ allowed: Bool) -> Void)? = nil,
        onConnectTool: (@MainActor @Sendable (_ toolCallID: String, _ url: URL) -> Void)? = nil,
        onDeclineAuthorization: (@MainActor @Sendable (_ toolCallID: String) -> Void)? = nil,
        onRetryAuthorization: (@MainActor @Sendable (_ call: ToolCall) -> Void)? = nil
    ) {
        self.message = message
        self.text = text ?? message.text
        self.isGenerating = isGenerating ?? message.isGenerating
        self.parts = parts ?? message.parts
        self.attachments = attachments ?? message.attachments
        self.state = state
        self.onDecideTool = onDecideTool ?? { id, allowed in state?.decideTool(id, allowed: allowed) }
        self.onConnectTool = onConnectTool ?? { id, url in state?.connectTool(id, url: url) }
        self.onDeclineAuthorization = onDeclineAuthorization ?? { id in state?.declineToolAuthorization(id) }
        self.onRetryAuthorization = onRetryAuthorization ?? { call in state?.retryToolAuthorization(call) }
    }
}

/// Parameters passed to ``AgentSessionComponentFactory/makeAttachment(params:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct AttachmentParams {
    public let attachment: MessageAttachment
    public let role: MessageRole

    public init(attachment: MessageAttachment, role: MessageRole) {
        self.attachment = attachment
        self.role = role
    }
}

/// Parameters passed to ``AgentSessionComponentFactory/makeReplyActions(params:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct ReplyActionsParams {
    public let message: AIMessage
    public let text: String
    public let isLatestReply: Bool
    public let actions: AIReplyActions?

    public init(message: AIMessage, text: String? = nil, isLatestReply: Bool = false, actions: AIReplyActions? = nil) {
        self.message = message
        self.text = text ?? message.text
        self.isLatestReply = isLatestReply
        self.actions = actions
    }
}

/// Parameters passed to ``AgentSessionComponentFactory/makeToolAuthorization(params:)``.
@available(iOS 15.0, macOS 12.0, *)
public struct ToolAuthorizationParams {
    public let call: ToolCall
    public let authorization: ToolAuthorization
    public let onConnect: @MainActor @Sendable () -> Void
    public let onDecline: @MainActor @Sendable () -> Void

    public init(
        call: ToolCall,
        authorization: ToolAuthorization,
        onConnect: @escaping @MainActor @Sendable () -> Void,
        onDecline: @escaping @MainActor @Sendable () -> Void
    ) {
        self.call = call
        self.authorization = authorization
        self.onConnect = onConnect
        self.onDecline = onDecline
    }
}

/// Customizes every visual slot of ``AgentSessionView`` and ``MessageList``.
///
/// Every method has a default implementation so you only override the slots you want to customize.
/// ``makeReplyActions(params:)`` returns nothing by default; override it to render
/// ``AIReplyActionsView`` or custom actions.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public protocol AgentSessionComponentFactory {
    /// The generative-UI renderer list passed to ``makeMessageList(state:ui:showToolCalls:)``.
    associatedtype Renderers: AIUIRendererList = NoAIUIRenderers

    // MARK: - Screen & List Chrome

    associatedtype TopBarView: View
    func makeTopBar(hasMessages: Bool) -> TopBarView

    associatedtype EmptyStateView: View
    func makeEmptyView() -> EmptyStateView

    associatedtype ConnectingView: View
    func makeConnectingView() -> ConnectingView

    associatedtype ConnectionFailedView: View
    func makeConnectionFailedView(
        failed: SessionConnectionState.Failed,
        onRetry: @escaping @MainActor () -> Void
    ) -> ConnectionFailedView

    associatedtype OfflineBannerView: View
    func makeOfflineBanner(onRetry: @escaping @MainActor () -> Void) -> OfflineBannerView

    associatedtype FooterView: View
    func makeFooter(state: AgentSessionState, showToolCalls: Bool?) -> FooterView

    associatedtype SuggestionsContentView: View
    func makeSuggestionsView(
        suggestions: [String],
        onSuggestionTap: @escaping @MainActor (String) -> Void
    ) -> SuggestionsContentView

    associatedtype MessageListView: View
    func makeMessageList(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        showToolCalls: Bool?
    ) -> MessageListView

    associatedtype MessageComposerView: View
    func makeMessageComposer(state: AgentSessionState) -> MessageComposerView

    associatedtype MessageComposerContentView: View
    func makeMessageComposer(
        state: AgentSessionState,
        composerState: MessageComposerState
    ) -> MessageComposerContentView

    // MARK: - Message Components

    associatedtype UserMessageView: View
    func makeUserMessage(params: UserMessageParams) -> UserMessageView

    associatedtype AssistantMessageView: View
    func makeAssistantMessage(params: AssistantMessageParams) -> AssistantMessageView

    associatedtype AttachmentView: View
    func makeAttachment(params: AttachmentParams) -> AttachmentView

    associatedtype ReplyActionsView: View
    func makeReplyActions(params: ReplyActionsParams) -> ReplyActionsView

    associatedtype ToolAuthorizationView: View
    func makeToolAuthorization(params: ToolAuthorizationParams) -> ToolAuthorizationView
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionComponentFactory {
    func makeTopBar(hasMessages: Bool) -> some View {
        EmptyView()
    }

    func makeEmptyView() -> some View {
        DefaultSessionEmptyState()
    }

    func makeConnectingView() -> some View {
        DefaultSessionConnectingState()
    }

    func makeConnectionFailedView(
        failed: SessionConnectionState.Failed,
        onRetry: @escaping @MainActor () -> Void
    ) -> some View {
        SessionErrorState(failed: failed, onRetry: onRetry)
    }

    func makeOfflineBanner(onRetry: @escaping @MainActor () -> Void) -> some View {
        OfflineBanner(onRetry: onRetry)
    }

    func makeFooter(state: AgentSessionState, showToolCalls: Bool?) -> some View {
        DefaultSessionFooter(state: state, showToolCalls: showToolCalls)
    }

    func makeSuggestionsView(
        suggestions: [String],
        onSuggestionTap: @escaping @MainActor (String) -> Void
    ) -> some View {
        SuggestionsView(suggestions: suggestions) { onSuggestionTap($0.text) }
    }

    func makeMessageList(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        showToolCalls: Bool?
    ) -> some View {
        MessageList(
            state: state,
            ui: ui,
            showToolCalls: showToolCalls,
            componentFactory: self
        )
    }

    func makeMessageComposer(state: AgentSessionState) -> MessageComposer<DefaultMessageComposerFactory> {
        MessageComposer(state: state)
    }

    @ViewBuilder
    func makeMessageComposer(
        state: AgentSessionState,
        composerState: MessageComposerState
    ) -> some View {
        if MessageComposerView.self == MessageComposer<DefaultMessageComposerFactory>.self {
            MessageComposer(state: state, composerState: composerState)
        } else {
            makeMessageComposer(state: state)
        }
    }

    func makeUserMessage(params: UserMessageParams) -> some View {
        UserMessageItem(
            factory: self,
            text: params.text,
            attachments: params.attachments
        )
    }

    func makeAssistantMessage(params: AssistantMessageParams) -> some View {
        AssistantMessageItem(
            params: params,
            factory: self
        )
    }

    func makeAttachment(params: AttachmentParams) -> some View {
        AIMessageAttachmentView(attachment: params.attachment)
    }

    func makeReplyActions(params: ReplyActionsParams) -> some View {
        EmptyView()
    }

    func makeToolAuthorization(params: ToolAuthorizationParams) -> some View {
        ToolAuthorizationCard(
            authorization: params.authorization,
            onConnect: params.onConnect,
            onDecline: params.onDecline
        )
    }
}

/// Default ``AgentSessionComponentFactory`` used by ``AgentSessionView`` and ``MessageList``.
@available(iOS 15.0, macOS 12.0, *)
public final class DefaultAgentSessionComponentFactory<Renderers: AIUIRendererList>: AgentSessionComponentFactory {
    public init() {}
}

@available(iOS 15.0, macOS 12.0, *)
public extension DefaultAgentSessionComponentFactory where Renderers == NoAIUIRenderers {
    static let shared = DefaultAgentSessionComponentFactory<NoAIUIRenderers>()
}
