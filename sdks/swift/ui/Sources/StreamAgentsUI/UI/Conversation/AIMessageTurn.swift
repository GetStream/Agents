//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

// A message the person sent, and the replies after it. Messages before the person's first
// one, such as a greeting, make a turn of their own.
@available(iOS 15.0, macOS 12.0, *)
struct AIMessageTurn: Identifiable {
    var entries: [AIConversationEntry]

    var id: AnyHashable {
        entries[0].id
    }

    static func turns(of entries: [AIConversationEntry]) -> [AIMessageTurn] {
        var turns: [AIMessageTurn] = []
        for entry in entries {
            if turns.isEmpty || entry.isFromUser {
                turns.append(AIMessageTurn(entries: [entry]))
            } else {
                turns[turns.count - 1].entries.append(entry)
            }
        }
        return turns
    }
}
