//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// A row of an ``AIConversationView`` of `AIMessage`s, made by its view factory.
///
/// Rows are equal when what they show is, so a finished message is not laid out again each
/// time a reply streams a little more.
@available(iOS 15.0, macOS 12.0, *)
public struct AIConversationEntryView<Factory: AIConversationViewFactory>: View, Equatable {
    let entry: AIConversationEntry
    let factory: Factory
    // The conversation the list shows, which answers tool calls' questions and offers what the
    // person can do with the message.
    let state: AgentSessionState?
    let actions: AIConversationActions
    // Compared rather than the row, whose message and factory belong to the main actor.
    nonisolated let shown: AIConversationEntrySnapshot

    init(entry: AIConversationEntry, factory: Factory, state: AgentSessionState?, actions: AIConversationActions) {
        self.entry = entry
        self.factory = factory
        self.state = state
        self.actions = actions
        shown = AIConversationEntrySnapshot(entry: entry, state: state, actions: actions)
    }

    public var body: some View {
        AIConversationRow<Factory, Never>(entry: entry, factory: factory, state: state, actions: actions, generated: nil)
    }

    // SwiftUI compares rows of the same message, so what they show is all that can differ.
    public nonisolated static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.shown == rhs.shown
    }
}

/// What a row shows, compared off the main actor.
@available(iOS 15.0, macOS 12.0, *)
final class AIConversationEntrySnapshot: Equatable, Sendable {
    let isPending: Bool
    let message: AIMessage?
    let text: String
    let attachments: [MessageAttachment]
    let isLatestReply: Bool
    let host: ObjectIdentifier?
    let state: ObjectIdentifier?
    let actions: AIConversationActions

    @MainActor
    init(entry: AIConversationEntry, state: AgentSessionState?, actions: AIConversationActions, host: AnyObject? = nil) {
        isLatestReply = entry.isLatestReply
        self.host = host.map(ObjectIdentifier.init)
        self.state = state.map(ObjectIdentifier.init)
        self.actions = actions
        message = entry.message
        if let message = entry.message {
            isPending = false
            text = message.text
            attachments = entry.sentAttachments + message.attachments
        } else {
            isPending = true
            text = entry.pending?.text ?? ""
            attachments = entry.sentAttachments + (entry.pending?.attachments ?? [])
        }
    }

    static func == (lhs: AIConversationEntrySnapshot, rhs: AIConversationEntrySnapshot) -> Bool {
        lhs.isPending == rhs.isPending
            && lhs.message == rhs.message
            && lhs.text == rhs.text
            && lhs.attachments == rhs.attachments
            && lhs.isLatestReply == rhs.isLatestReply
            && lhs.host == rhs.host
            && lhs.state == rhs.state
            && lhs.actions == rhs.actions
    }
}
