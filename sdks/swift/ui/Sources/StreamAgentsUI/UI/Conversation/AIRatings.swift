//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Combine

/// How the person rated replies on this device, by the reply's id. The router keeps no ratings,
/// so they last as long as the conversation's view.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
final class AIRatings: ObservableObject {
    @Published private(set) var ratings: [String: AIMessageRating] = [:]

    nonisolated init() { /* No ratings yet. */ }

    subscript(_ reply: String) -> AIMessageRating? {
        ratings[reply]
    }

    /// Rates a reply, or takes the rating back with nil.
    func rate(_ reply: String, _ rating: AIMessageRating?) {
        ratings[reply] = rating
    }
}
