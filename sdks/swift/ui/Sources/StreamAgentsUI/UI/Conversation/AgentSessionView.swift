//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Drop-in text chat view backed by an ``AgentSessionState``.
///
/// Orchestrates connection lifecycle (connecting, ready, offline banner, failed with retry),
/// message list, quick-start suggestions, and the prompt composer. Customize any slot by
/// conforming to ``AgentSessionComponentFactory``.
@available(iOS 15.0, macOS 12.0, *)
public struct AgentSessionView<Factory: AgentSessionComponentFactory>: View {
    @ObservedObject public var state: AgentSessionState
    public let ui: AIUIHost<Factory.Renderers>?
    public let containerColor: Color?
    public let suggestions: [String]
    public let showToolCalls: Bool
    public let componentFactory: Factory

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

    public init(
        state: AgentSessionState,
        ui: AIUIHost<Factory.Renderers>? = nil,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true,
        componentFactory: Factory
    ) {
        self.state = state
        self.ui = ui
        self.containerColor = containerColor
        self.suggestions = suggestions
        self.showToolCalls = showToolCalls
        self.componentFactory = componentFactory
    }

    public var body: some View {
        let bg = containerColor ?? Color(tokenColors.backgroundCoreApp)

        VStack(spacing: 0) {
            componentFactory.makeTopBar(options: .init(hasMessages: state.hasMessages))

            switch state.connection {
            case .connecting where !state.hasMessages:
                componentFactory.makeConnectingView(options: .init())
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            case let .failed(message, cause, isOffline):
                componentFactory.makeConnectionFailedView(
                    options: .init(
                        failed: SessionConnectionState.Failed(message: message, cause: cause, isOffline: isOffline),
                        onRetry: { state.retry() }
                    )
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .idle, .ready, .connecting:
                if state.isOffline {
                    componentFactory.makeOfflineBanner(options: .init(onRetry: { state.retry() }))
                }

                ZStack {
                    componentFactory.makeMessageList(
                        options: .init(
                            state: state,
                            ui: ui,
                            showToolCalls: showToolCalls
                        )
                    )
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                    if state.connection == .connecting {
                        componentFactory.makeConnectingView(options: .init())
                    }
                }

                SessionComposer(state: state, suggestions: suggestions, componentFactory: componentFactory)
            }
        }
        .background(bg.ignoresSafeArea())
        .environment(\.showToolCalls, showToolCalls)
    }
}

/// The suggestions and the composer, which share the person's draft. The draft is kept here
/// rather than in ``AgentSessionView``, so typing doesn't redraw the message list.
@available(iOS 15.0, macOS 12.0, *)
private struct SessionComposer<Factory: AgentSessionComponentFactory>: View {
    @ObservedObject var state: AgentSessionState
    let suggestions: [String]
    let componentFactory: Factory

    @StateObject private var draft = MessageComposerState()

    var body: some View {
        if draft.showsSuggestions(suggestions, hasMessages: state.hasMessages) {
            componentFactory.makeSuggestionsView(
                options: .init(suggestions: suggestions) { suggestion in
                    state.createResponse(suggestion)
                }
            )
        }

        componentFactory.makeMessageComposer(options: .init(state: state, composerState: draft))
    }
}

@available(iOS 15.0, macOS 12.0, *)
extension MessageComposerState {
    /// Whether the suggestions over the composer show: while the conversation is empty and
    /// nothing is written or attached.
    func showsSuggestions(_ suggestions: [String], hasMessages: Bool) -> Bool {
        !suggestions.isEmpty && !hasMessages && text.isEmpty && attachments.isEmpty
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionView where Factory == DefaultAgentSessionComponentFactory<NoAIUIRenderers> {
    init(
        state: AgentSessionState,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true
    ) {
        self.init(
            state: state,
            ui: nil,
            containerColor: containerColor,
            suggestions: suggestions,
            showToolCalls: showToolCalls,
            componentFactory: .shared
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionView {
    init<Renderers: AIUIRendererList>(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true
    ) where Factory == DefaultAgentSessionComponentFactory<Renderers> {
        self.init(
            state: state,
            ui: ui,
            containerColor: containerColor,
            suggestions: suggestions,
            showToolCalls: showToolCalls,
            componentFactory: DefaultAgentSessionComponentFactory<Renderers>()
        )
    }
}
