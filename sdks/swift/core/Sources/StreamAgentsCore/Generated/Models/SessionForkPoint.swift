import Foundation
import StreamCore

/// Where the history that a fork carried from its parent stops.
final class SessionForkPoint: Sendable, Decodable {
    /// If true, the fork carried its parent's history. If false, it carried none.
    let messages: Bool
    /// The parent's response that the carried history ends with. If it is absent and messages is true, the history is the parent's conversation as it was at the fork's created_at.
    let responseId: String?

    init(messages: Bool, responseId: String? = nil) {
        self.messages = messages
        self.responseId = responseId
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: StringCodingKey.self)
        self.messages = try container.decode(Bool.self, forKey: .messages)
        self.responseId = try container.decodeIfPresent(String.self, forKey: .responseId)
    }

}
