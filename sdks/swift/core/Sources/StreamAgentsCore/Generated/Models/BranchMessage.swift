import Foundation
import StreamCore

final class BranchMessage: Sendable, Decodable {
    let attachments: [[String: RawJSON]]
    let createdAt: Date
    /// The message's custom data, as Stream Chat held it, with support_branch saying where it stands among its alternatives now.
    let custom: [String: RawJSON]
    /// The id the message had in Stream Chat.
    let id: String
    /// user or assistant, for a message the router wrote. Absent for one somebody else wrote in the channel.
    let role: String?
    let text: String
    /// Who wrote it: the person, or the agent's Stream user.
    let userId: String

    init(attachments: [[String: RawJSON]], createdAt: Date, custom: [String: RawJSON], id: String, role: String? = nil, text: String, userId: String) {
        self.attachments = attachments
        self.createdAt = createdAt
        self.custom = custom
        self.id = id
        self.role = role
        self.text = text
        self.userId = userId
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: StringCodingKey.self)
        self.attachments = try container.decode([[String: RawJSON]].self, forKey: .attachments)
        self.createdAt = try container.decode(Date.self, forKey: .createdAt)
        self.custom = try container.decode([String: RawJSON].self, forKey: .custom)
        self.id = try container.decode(String.self, forKey: .id)
        self.role = try container.decodeIfPresent(String.self, forKey: .role)
        self.text = try container.decode(String.self, forKey: .text)
        self.userId = try container.decode(String.self, forKey: .userId)
    }

}
