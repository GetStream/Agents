//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// A row of an ``AIConversationView`` of `AIMessage`s, made by its view factory, whose reply
/// shows the UI the agent generated for it in place of its text, from the renderers of its host.
///
/// Rows are equal when what they show is, so a finished message is not laid out again each
/// time a reply streams a little more.
@available(iOS 15.0, macOS 12.0, *)
public struct AIUIConversationEntryView<Factory: AIConversationViewFactory, Renderers: AIUIRendererList>: View, Equatable {
    let entry: AIConversationEntry
    let factory: Factory
    let host: AIUIHost<Renderers>?
    // The conversation the list shows, which answers tool calls' questions and offers what the
    // person can do with the message.
    let state: AgentSessionState?
    let actions: AIConversationActions
    // Compared rather than the row, whose message, factory and host belong to the main actor.
    nonisolated let shown: AIConversationEntrySnapshot

    init(
        entry: AIConversationEntry,
        factory: Factory,
        host: AIUIHost<Renderers>?,
        state: AgentSessionState?,
        actions: AIConversationActions
    ) {
        self.entry = entry
        self.factory = factory
        self.host = host
        self.state = state
        self.actions = actions
        shown = AIConversationEntrySnapshot(entry: entry, state: state, actions: actions, host: host)
    }

    public var body: some View {
        AIConversationRow(entry: entry, factory: factory, state: state, actions: actions, generated: generated)
    }

    // The UI the agent generated for the reply, when one of the host's renderers shows it.
    var generated: (some View)? {
        content.map { $0.generatedUI(isStreaming: entry.message?.ui?.isStreaming == true) }
    }

    private var content: Renderers.Content? {
        guard let message = entry.message, message.role != .user, let host, let document = message.ui else {
            return nil
        }
        return host.content(for: document, messageID: message.id)
    }

    // SwiftUI compares rows of the same message, so what they show is all that can differ.
    public nonisolated static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.shown == rhs.shown
    }
}
