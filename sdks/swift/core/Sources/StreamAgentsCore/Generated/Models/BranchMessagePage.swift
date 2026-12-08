import Foundation
import StreamCore

final class BranchMessagePage: Sendable, Decodable {
    /// The response is on the conversation, which the channel shows: there are no items.
    let active: Bool
    let hasMore: Bool
    let items: [BranchMessage]
    /// Pass as `cursor` for the next page. Absent on the last one.
    let nextCursor: String?

    init(active: Bool, hasMore: Bool, items: [BranchMessage], nextCursor: String? = nil) {
        self.active = active
        self.hasMore = hasMore
        self.items = items
        self.nextCursor = nextCursor
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: StringCodingKey.self)
        self.active = try container.decode(Bool.self, forKey: .active)
        self.hasMore = try container.decode(Bool.self, forKey: .hasMore)
        self.items = try container.decode([BranchMessage].self, forKey: .items)
        self.nextCursor = try container.decodeIfPresent(String.self, forKey: .nextCursor)
    }

}
