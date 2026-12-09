//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// One step of a reply: a round of reasoning with its preview, a tool call (with its
/// question or its sign-in, when it waits for the person), or a neutral placeholder for a
/// step this SDK doesn't know.
@available(iOS 15.0, macOS 12.0, *)
public struct AIMessagePartView<Factory: AgentSessionComponentFactory>: View {
    var factory: Factory
    var part: MessagePart
    var state: AgentSessionState?
    var font: Font?

    @Environment(\.showToolCalls) private var showToolCalls
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    /// - Parameters:
    ///   - factory: The component factory rendering a tool call's sign-in prompt.
    ///   - part: The message part to display.
    ///   - state: The conversation that answers a tool call's question or sign-in, to ask them.
    ///   - font: The font of the step, `AIAppearance.fonts.messagePart` by default.
    public init(
        factory: Factory = DefaultAgentSessionComponentFactory<NoAIUIRenderers>.shared,
        part: MessagePart,
        state: AgentSessionState? = nil,
        font: Font? = nil
    ) {
        self.factory = factory
        self.part = part
        self.state = state
        self.font = font
    }

    public var body: some View {
        switch part {
        case let .reasoning(reasoning):
            StreamingReasoningView(part: reasoning, font: font)
        case let .tool(call):
            VStack(alignment: .leading, spacing: layout.spacingXs) {
                if call.authorization?.canRetry == true, let state {
                    ToolCallsPanel(toolCalls: [call], showToolCalls: true) { retried in
                        state.retryToolAuthorization(retried)
                    }
                } else if showToolCalls {
                    AIToolCallView(part: call, font: font)
                }
                if let state {
                    AIToolApprovalView(call: call, state: state, font: font)
                    AIToolAuthorizationView(factory: factory, call: call, state: state)
                }
            }
        case let .source(source):
            SourcesRow(sources: [source])
        default:
            UnsupportedPartView(font: font ?? fonts.messagePart)
        }
    }
}
