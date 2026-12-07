//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

@available(iOS 15.0, macOS 12.0, *)
extension AIMessage {
    /// The steps the agent took for a reply, in order: its rounds of thinking and its tool calls.
    var steps: [MessagePart] {
        parts.filter { part in
            switch part {
            case .reasoning, .tool: true
            default: false
            }
        }
    }

    /// The UI the agent wrote for a reply, shown in place of its text when the conversation's
    /// `AIUIHost` can.
    var ui: MessagePart.UI? {
        parts.lazy.compactMap { part -> MessagePart.UI? in
            guard case .ui(let ui) = part else { return nil }
            return ui
        }.first
    }

    /// The sources cited by the reply, in order.
    var sources: [MessagePart.Source] {
        parts.compactMap { part in
            guard case .source(let source) = part else { return nil }
            return source
        }
    }

    /// A reply the agent has started with no text, steps or attachments yet. Its generated UI can
    /// still show, when the conversation's host reads it.
    var hasEmptyContent: Bool {
        role != .user && text.isEmpty && steps.isEmpty && sources.isEmpty && attachments.isEmpty
    }
}

@available(iOS 15.0, macOS 12.0, *)
extension MessagePart {
    /// The part's stable identity, for diffing and animating while it streams.
    var id: String {
        switch self {
        case .text(let text): "text-\(text.hashValue)"
        case .reasoning(let round): round.id
        case .tool(let call): call.id
        case .ui(let ui): "ui-\(ui.format)"
        case .source(let source): source.id
        }
    }
}
