//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// The steps an AI agent took while replying, in order. Show it before the reply's text.
///
/// ```swift
/// AIMessagePartsView(parts: message.steps, state: state)
/// ```
///
/// Each step shows through `AIMessagePartView`: reasoning, tool calls, and a neutral
/// placeholder for kinds this SDK doesn't know. With the conversation's `AgentSessionState`, a
/// call waiting for this person's approval shows its question under it, and a call waiting for
/// them to sign in shows the sign-in. To show some steps your own way, render each part yourself
/// and fall back to `AIMessagePartView` for the rest:
///
/// ```swift
/// AIMessagePartsView(parts: message.steps) { part in
///     if case let .tool(call) = part, call.name == "get_weather" {
///         WeatherStepView(call: call)
///     } else {
///         AIMessagePartView(part: part, state: state)
///     }
/// }
/// ```
@available(iOS 15.0, macOS 12.0, *)
public struct AIMessagePartsView<Content: View>: View {
    var parts: [MessagePart]
    var content: (MessagePart) -> Content

    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(parts: [MessagePart], @ViewBuilder content: @escaping (MessagePart) -> Content) {
        self.parts = parts
        self.content = content
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: layout.spacingXs) {
            ForEach(parts, id: \.id) { part in
                content(part)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AIMessagePartsView where Content == AIMessagePartView<DefaultAgentSessionComponentFactory<NoAIUIRenderers>> {
    /// Shows every step with `AIMessagePartView`.
    /// - Parameter state: The conversation that answers calls' questions, to ask them.
    init(parts: [MessagePart], state: AgentSessionState? = nil, font: Font? = nil) {
        self.init(parts: parts) { part in
            AIMessagePartView(part: part, state: state, font: font)
        }
    }
}
