import Foundation
import StreamCore

/// Who the session's memories are about. Without a user id nothing is recalled or stored, which is the case for a call with nobody identified on it.
final class SessionMemory: Sendable, Codable, JSONEncodable {
    /// Tells apart two deployments that share one memory account. A device may set it or leave it out. It only narrows what is recalled: it does not keep the user's other memories out of reach.
    let appId: String?
    /// Your own labels, which narrow recall further. A filter never widens recall, because it is applied together with the user id. A device may set it or leave it out, so it does not keep a user's memories apart. To keep memories apart by group, such as workspaces, name a different user id for each group from your backend.
    let filter: [String: String]?
    /// The user the memories belong to. A backend may name any of its users, and if it sends none the session remembers nothing. A device may send only its own user id: its session always uses the user of its token, and an anonymous caller gets no memory.
    let userId: String?

    init(appId: String? = nil, filter: [String: String]? = nil, userId: String? = nil) {
        self.appId = appId
        self.filter = filter
        self.userId = userId
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: StringCodingKey.self)
        self.appId = try container.decodeIfPresent(String.self, forKey: .appId)
        self.filter = try container.decodeIfPresent([String: String].self, forKey: .filter)
        self.userId = try container.decodeIfPresent(String.self, forKey: .userId)
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: StringCodingKey.self)
        try container.encodeIfPresent(appId, forKey: .appId)
        try container.encodeIfPresent(filter, forKey: .filter)
        try container.encodeIfPresent(userId, forKey: .userId)
    }

}

extension SessionMemory: Hashable {
    static func == (lhs: SessionMemory, rhs: SessionMemory) -> Bool {
        lhs.appId == rhs.appId &&
        lhs.filter == rhs.filter &&
        lhs.userId == rhs.userId
    }

    func hash(into hasher: inout Hasher) {
        hasher.combine(appId)
        hasher.combine(filter)
        hasher.combine(userId)
    }
}
