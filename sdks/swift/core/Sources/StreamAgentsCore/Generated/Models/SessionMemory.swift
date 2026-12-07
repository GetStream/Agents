import Foundation
import StreamCore

/// The memory of a session: whether it is on, and whose memories the session keeps. If you do not send it, the session has no memory.
final class SessionMemory: Sendable, Codable, JSONEncodable {
    /// Tells apart two deployments that share one memory account. A device may set it or leave it out. It only narrows what is recalled: it does not keep the user's other memories out of reach.
    let appId: String?
    /// If true, the session recalls and stores memories for one user: the user in a device's token, or the user_id a backend sends. If false, the session has no memory.
    let enabled: Bool
    /// Your own labels, which narrow recall further. A filter never widens recall, because it is applied together with the user id. A device may set it or leave it out, so it does not keep a user's memories apart. To keep memories apart by group, such as workspaces, name a different user id for each group from your backend.
    let filter: [String: String]?
    /// The ID of the user whose memories the session recalls and stores. A backend must send it when enabled is true. Server-side only: a device that sends it gets a 403.
    let userId: String?

    init(appId: String? = nil, enabled: Bool, filter: [String: String]? = nil, userId: String? = nil) {
        self.appId = appId
        self.enabled = enabled
        self.filter = filter
        self.userId = userId
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: StringCodingKey.self)
        self.appId = try container.decodeIfPresent(String.self, forKey: .appId)
        self.enabled = try container.decode(Bool.self, forKey: .enabled)
        self.filter = try container.decodeIfPresent([String: String].self, forKey: .filter)
        self.userId = try container.decodeIfPresent(String.self, forKey: .userId)
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: StringCodingKey.self)
        try container.encodeIfPresent(appId, forKey: .appId)
        try container.encode(enabled, forKey: .enabled)
        try container.encodeIfPresent(filter, forKey: .filter)
        try container.encodeIfPresent(userId, forKey: .userId)
    }

}

extension SessionMemory: Hashable {
    static func == (lhs: SessionMemory, rhs: SessionMemory) -> Bool {
        lhs.appId == rhs.appId &&
        lhs.enabled == rhs.enabled &&
        lhs.filter == rhs.filter &&
        lhs.userId == rhs.userId
    }

    func hash(into hasher: inout Hasher) {
        hasher.combine(appId)
        hasher.combine(enabled)
        hasher.combine(filter)
        hasher.combine(userId)
    }
}
