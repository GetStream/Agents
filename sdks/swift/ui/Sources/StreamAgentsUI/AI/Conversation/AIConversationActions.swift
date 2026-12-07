//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// What an ``AIConversationView`` offers the person to do with its replies, besides copying and
/// sharing them.
///
/// ```swift
/// AIConversationView(state: state, actions: [.rate, .regenerate])
/// ```
@available(iOS 15.0, macOS 12.0, *)
public struct AIConversationActions: OptionSet, Hashable, Sendable {
    public let rawValue: Int

    public init(rawValue: Int) { self.rawValue = rawValue }

    /// Asking the latest reply's question again. The router writes no reply in place of another,
    /// so the agent answers it after the latest.
    public static let regenerate = AIConversationActions(rawValue: 1 << 1)
    /// Rating replies, on this device: the router keeps no ratings.
    public static let rate = AIConversationActions(rawValue: 1 << 2)

    /// Every action.
    public static let all: AIConversationActions = [.regenerate, .rate]
}
