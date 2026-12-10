import Foundation
import StreamCore

/// A running or finished conversation.
public struct Session: Sendable, Hashable, Identifiable {
    /// What the router holds this session by. This addresses the session and its socket, and
    /// it is not the call id.
    public let id: String
    /// The Stream call the agent joined, which is what a video SDK joins. Empty for a text
    /// session.
    public let callID: String
    public let callType: String
    /// Keys the transcript, and names the chat channel it is written to.
    public let agentID: String
    /// The name the agent was addressed as, as its config was synced under. Kept on the session,
    /// so renaming the config later does not rename what older sessions were opened against.
    public let agent: String
    /// The agent config the session ran under. Empty for one that spelled itself out.
    public let configID: String
    /// The session this one continued from, as a fork. Empty for one opened fresh.
    public let forkedFrom: String
    /// Whether the session writes nothing down: no transcript, no memory.
    public let isIncognito: Bool
    public let isText: Bool
    public let state: State
    /// How the user took part. It only moves up, from text or voice to video.
    public let modality: Modality
    /// The Stream Chat channel the session is kept in, typed or spoken. Empty for an incognito one.
    public let conversationID: String
    /// The Stream user the agent joins the session's call as. It is not the person the session is
    /// with: that is the user `Backend.setUser` named.
    public let userID: String
    public let projectID: String
    /// The team the session's usage is counted under. Empty for none.
    public let team: String
    public let title: String
    public let description: String
    /// The caller's own labels.
    public let custom: [String: RawJSON]
    public let instructions: String
    public let llm: String
    public let createdAt: Date
    /// When the agent last answered, or nil when it has not. The order `query` lists sessions in
    /// by default, `SessionSort.lastMessageAt`, is this, or `createdAt` for one never answered.
    public let lastResponseAt: Date?
    /// When the session ended. Nil while it is still held.
    public let closedAt: Date?
    /// When the conversation was pinned. Nil for one that is not pinned.
    public let pinnedAt: Date?

    /// Whether the session is still held. A state the router added after this SDK shipped is
    /// kept as it came.
    public struct State: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let live = State(rawValue: "live")
        public static let ended = State(rawValue: "ended")
    }

    /// How the user took part. A modality the router added after this SDK shipped is kept as
    /// it came.
    public struct Modality: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let text = Modality(rawValue: "text")
        public static let voice = Modality(rawValue: "voice")
        public static let video = Modality(rawValue: "video")
    }

    init(_ schema: SessionPayload) {
        id = schema.id
        callID = schema.callId
        callType = schema.callType
        agentID = schema.agentId
        agent = schema.agent ?? ""
        configID = schema.configId ?? ""
        forkedFrom = schema.forkedFrom ?? ""
        isIncognito = schema.incognito ?? false
        isText = schema.text ?? false
        state = State(rawValue: schema.state.rawValue)
        modality = Modality(rawValue: schema.modality.rawValue)
        conversationID = schema.conversationId ?? ""
        userID = schema.userId
        projectID = schema.projectId ?? ""
        team = schema.team ?? ""
        title = schema.title ?? ""
        description = schema.description ?? ""
        custom = schema.custom ?? [:]
        instructions = schema.instructions ?? ""
        llm = schema.llm ?? ""
        createdAt = schema.createdAt
        lastResponseAt = schema.lastResponseAt
        closedAt = schema.closedAt
        pinnedAt = schema.pinnedAt
    }
}

/// Somebody talking to an agent before they have signed up.
public struct Guest: Sendable, Hashable {
    public let id: String
    /// A Stream user token with role guest, which chat and video connect with as well.
    public let token: String
    public let name: String
    public let custom: [String: RawJSON]
    /// When the token stops working, or nil when the router did not say.
    public let expiresAt: Date?

    public init(
        id: String, token: String, name: String = "", custom: [String: RawJSON] = [:],
        expiresAt: Date? = nil
    ) {
        self.id = id
        self.token = token
        self.name = name
        self.custom = custom
        self.expiresAt = expiresAt
    }

    init(_ schema: GuestUser) {
        id = schema.id
        token = schema.token
        name = schema.name ?? ""
        custom = schema.custom ?? [:]
        expiresAt = schema.expiresAt
    }
}

/// One page of a list, and where the next one starts.
public struct Page<Item: Sendable>: Sendable {
    public let items: [Item]
    /// Whether there is another page after this one.
    public let hasMore: Bool
    /// Pass as `cursor` for the next page. Nil on the last one.
    public let nextCursor: String?
}

extension Page: Equatable where Item: Equatable {}
extension Page: Hashable where Item: Hashable {}

/// Which of this caller's conversations to list, written as the router reads it.
///
/// Each case is one condition, and `and` and `or` put conditions together: each takes 1 to 10
/// filters, and they nest at most 3 deep.
///
/// ```swift
/// .or([.projectID("a"), .projectID("b")])
/// .and([.projectIDIn(["a", "b"]), .agent("support")])
/// ```
///
/// A device is always narrowed to its own user's sessions, so there is no filter by user, and
/// none by review score, which only a server-side caller may read. Words are searched for with
/// `Sessions.search`, which is why there is no text case either.
public indirect enum SessionFilter: Sendable, Hashable, Encodable {
    /// Only this project's: `{"project_id": {"$eq": id}}`.
    case projectID(String)
    /// Any of these projects', up to 50: `{"project_id": {"$in": ids}}`.
    case projectIDIn([String])
    /// Only the ones opened against the agent of this name: `{"agent": name}`. From
    /// `Agent.sessions` the agent is already named, and naming another at the top of the
    /// filter is overridden.
    case agent(String)
    /// Full-text search over the title, description, project and agent name:
    /// `{"text": {"$q": query}}`. Must be at the top level of the filter, not inside `.and`/`.or`.
    case text(String)
    /// Every one of these holds: `{"$and": [...]}`.
    case and([SessionFilter])
    /// At least one of these holds: `{"$or": [...]}`.
    case or([SessionFilter])

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: WireKey.self)
        try encode(into: &container)
    }

    /// Writes this condition's one key, so the top of a query can set its own keys beside it.
    func encode(into container: inout KeyedEncodingContainer<WireKey>) throws {
        switch self {
        case .projectID(let id):
            var match = container.nestedContainer(keyedBy: WireKey.self, forKey: "project_id")
            try match.encode(id, forKey: "$eq")
        case .projectIDIn(let ids):
            var match = container.nestedContainer(keyedBy: WireKey.self, forKey: "project_id")
            try match.encode(ids, forKey: "$in")
        case .agent(let name):
            try container.encode(name, forKey: "agent")
        case .text(let query):
            var match = container.nestedContainer(keyedBy: WireKey.self, forKey: "text")
            try match.encode(query, forKey: "$q")
        case .and(let filters):
            try container.encode(filters, forKey: "$and")
        case .or(let filters):
            try container.encode(filters, forKey: "$or")
        }
    }
}

/// One step of the order a query lists conversations in.
///
/// Leaving the sort out is `[.lastMessageAt()]`. `[.pinned]` or `[.pinned, .lastMessageAt()]`
/// lists the pinned ones first. `[.relevance]` orders a `.text` search by best match first.
public struct SessionSort: Sendable, Hashable, Encodable {
    let field: String
    let direction: Int

    /// By when the agent last answered, or when the session began if it has not: most recent
    /// first, or oldest first when `ascending`.
    public static func lastMessageAt(ascending: Bool = false) -> SessionSort {
        SessionSort(field: "last_message_at", direction: ascending ? 1 : -1)
    }

    /// The pinned conversations first. It comes first in a sort, and `lastMessageAt` may follow.
    public static let pinned = SessionSort(field: "pinned", direction: -1)

    /// Best text match first. Only valid alongside a `SessionFilter.text` filter.
    public static let relevance = SessionSort(field: "relevance", direction: -1)
}

/// The body of `POST /v1/agents/sessions/query`.
///
/// Hand-written because the generated `SessionFilterPayload` cannot hold it: the generator
/// drops a string-or-object field, which is every field condition there is. The caller's
/// filter is one key at the top; the agent and the search text are set beside it rather than
/// wrapped around it in an `$and`, since the router only reads `text` at the top.
struct SessionQueryBody: Encodable, Sendable {
    var filter: SessionFilter?
    /// The agent an `Agent.sessions` query is narrowed to, which wins over one in `filter`.
    var agent: String?
    var text: String?
    var sort: [SessionSort]?
    var limit: Int?
    var cursor: String?

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: WireKey.self)
        if filter != nil || agent != nil || text != nil {
            var top = container.nestedContainer(keyedBy: WireKey.self, forKey: "filter")
            if let filter, !(agent != nil && filter.isAgent), !(text != nil && filter.isText) {
                try filter.encode(into: &top)
            }
            try top.encodeIfPresent(agent, forKey: "agent")
            if let text {
                var match = top.nestedContainer(keyedBy: WireKey.self, forKey: "text")
                try match.encode(text, forKey: "$q")
            }
        }
        if let sort, !sort.isEmpty { try container.encode(sort, forKey: "sort") }
        try container.encodeIfPresent(limit, forKey: "limit")
        try container.encodeIfPresent(cursor, forKey: "cursor")
    }
}

extension SessionFilter {
    fileprivate var isAgent: Bool {
        if case .agent = self { return true }
        return false
    }

    fileprivate var isText: Bool {
        if case .text = self { return true }
        return false
    }
}

/// A key of the query's JSON, written as it goes on the wire.
struct WireKey: CodingKey, ExpressibleByStringLiteral {
    let stringValue: String
    var intValue: Int? { nil }

    init(stringValue: String) { self.stringValue = stringValue }
    init?(intValue: Int) { nil }
    init(stringLiteral value: String) { stringValue = value }
}

/// One turn of a session as the router wrote it down: what was asked, and how answering it
/// ended. This is what a rewind or a fork names.
public struct Response: Sendable, Hashable, Identifiable {
    public let id: String
    public let sessionID: String
    /// What the person asked. Empty for a turn the agent started on its own, like a greeting.
    public let said: String
    public let status: Status
    /// What went wrong, for a failed turn.
    public let error: String
    public let createdAt: Date
    public let finishedAt: Date?
    /// Where a regenerate or an edit stands among its alternatives.
    public let branch: Branch?
    /// Where a regenerate or an edit rewound the conversation's channel to.
    public let rewoundTo: RewoundTo?

    /// How answering a response went. A status the router added after this SDK shipped is kept
    /// as it came.
    public struct Status: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let running = Status(rawValue: "running")
        public static let completed = Status(rawValue: "completed")
        public static let failed = Status(rawValue: "failed")
        /// Interrupted by the caller, which is not a failure: what was said still counts.
        public static let cancelled = Status(rawValue: "cancelled")
        /// Refused by the prompt injection screen. A rewind or a fork carries what it asked
        /// forward as withheld.
        public static let refused = Status(rawValue: "refused")
    }

    /// Where a regenerate or an edit stands among its alternatives (`‹ index/count ›`).
    public struct Branch: Sendable, Hashable {
        /// Which axis of alternatives a branch counts.
        public struct Of: RawRepresentable, Sendable, Hashable {
            public let rawValue: String
            public init(rawValue: String) { self.rawValue = rawValue }

            /// Answers to the same question (regenerations).
            public static let reply = Of(rawValue: "reply")
            /// Questions asked at the same point (edits).
            public static let question = Of(rawValue: "question")
        }

        public let of: Of
        public let index: Int
        public let count: Int

        public init(of: Of, index: Int, count: Int) {
            self.of = of
            self.index = index
            self.count = count
        }

        init(_ schema: ResponseBranch) {
            of = Of(rawValue: schema.of.rawValue)
            index = schema.index
            count = schema.count
        }
    }

    /// Where a regenerate, edit, or branch activation rewound the conversation's channel to.
    public struct RewoundTo: Sendable, Hashable {
        /// The message the channel was rewound to. Every message after it is hidden.
        public let messageID: String
        /// Whether the message itself is hidden too.
        public let inclusive: Bool

        public init(messageID: String, inclusive: Bool) {
            self.messageID = messageID
            self.inclusive = inclusive
        }

        init(_ schema: StreamAgentsCore.RewoundTo) {
            messageID = schema.messageId
            inclusive = schema.inclusive
        }
    }

    init(_ schema: AgentResponse) {
        id = schema.id
        sessionID = schema.sessionId
        said = schema.said ?? ""
        status = Status(rawValue: schema.status.rawValue)
        error = schema.error ?? ""
        createdAt = schema.createdAt
        finishedAt = schema.finishedAt
        branch = schema.branch.map(Branch.init)
        rewoundTo = schema.rewoundTo.map(RewoundTo.init)
    }
}

/// One alternative to a response, as returned by `Responses.siblings`.
public struct ResponseSibling: Sendable, Hashable, Identifiable {
    /// The response id, which `Responses.branch` reads and `Responses.activate` brings back.
    public let id: String
    /// Its place among the siblings, from 1, oldest first.
    public let index: Int
    /// Whether the conversation goes through this sibling now.
    public let active: Bool
    /// The question the response answers.
    public let said: String
    public let createdAt: Date

    public init(id: String, index: Int, active: Bool, said: String = "", createdAt: Date) {
        self.id = id
        self.index = index
        self.active = active
        self.said = said
        self.createdAt = createdAt
    }
}

/// One message of a hidden branch, shaped like a Stream Chat message for rendering.
public struct BranchMessage: Sendable, Hashable, Identifiable {
    /// The id the message had in Stream Chat.
    public let id: String
    /// Who wrote it: the person, or the agent's Stream user.
    public let userID: String
    /// `"user"` or `"assistant"` for messages written by the router, or `nil` otherwise.
    public let role: String?
    public let text: String
    public let attachments: [[String: RawJSON]]
    public let custom: [String: RawJSON]
    public let createdAt: Date

    public init(
        id: String,
        userID: String,
        role: String? = nil,
        text: String,
        attachments: [[String: RawJSON]] = [],
        custom: [String: RawJSON] = [:],
        createdAt: Date
    ) {
        self.id = id
        self.userID = userID
        self.role = role
        self.text = text
        self.attachments = attachments
        self.custom = custom
        self.createdAt = createdAt
    }
}

/// One page of messages from a hidden branch, as returned by `Responses.branch`.
public struct BranchMessagePage: Sendable, Hashable {
    public let items: [BranchMessage]
    /// Whether the response is already on the active conversation (so `items` is empty).
    public let active: Bool
    public let hasMore: Bool
    public let nextCursor: String?

    public init(items: [BranchMessage], active: Bool, hasMore: Bool, nextCursor: String? = nil) {
        self.items = items
        self.active = active
        self.hasMore = hasMore
        self.nextCursor = nextCursor
    }
}

/// Result of bringing a hidden branch back onto the active conversation via `Responses.activate`.
public struct ActivatedBranch: Sendable, Hashable {
    /// The newest response of the branch, which the next question is answered after.
    public let leafResponseID: String
    /// How many messages were sent again.
    public let resent: Int
    /// Whether the branch was already active and nothing changed.
    public let alreadyActive: Bool
    /// Where the channel was rewound to before resending the branch, when applicable.
    public let rewoundTo: Response.RewoundTo?

    public init(
        leafResponseID: String,
        resent: Int,
        alreadyActive: Bool,
        rewoundTo: Response.RewoundTo? = nil
    ) {
        self.leafResponseID = leafResponseID
        self.resent = resent
        self.alreadyActive = alreadyActive
        self.rewoundTo = rewoundTo
    }
}

/// One thing the agent did while answering a response: what was said, thought, answered,
/// blocked or failed, in the order it happened.
public struct ResponseItem: Sendable, Hashable {
    public let responseID: String
    /// Where this falls within its response.
    public let ordinal: Int
    public let kind: Kind
    public let text: String
    /// The tool called, for an item that records a tool call or its result.
    public let toolName: String
    /// What the kind carries that `text` cannot, as the router wrote it: the `call_id` that ties a
    /// tool call to its result, a result's `arguments` and `error`, a guardrail's reason. A tool
    /// item a retention policy redacted has `redacted: true`, and no arguments. Empty for none.
    public let payload: [String: RawJSON]
    /// When it happened.
    public let at: Date

    /// What an item records. A kind the router added after this SDK shipped is kept as it came.
    public struct Kind: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let said = Kind(rawValue: "said")
        public static let thought = Kind(rawValue: "thought")
        /// A tool the agent called. `payload["call_id"]` names the call, as its result does.
        public static let toolCall = Kind(rawValue: "tool_call")
        /// What a tool the agent called gave back, as `text`, with what it was called with as
        /// `payload["arguments"]` and why it failed, if it did, as `payload["error"]`.
        public static let toolResult = Kind(rawValue: "tool_result")
        public static let answer = Kind(rawValue: "answer")
        public static let blocked = Kind(rawValue: "blocked")
        public static let error = Kind(rawValue: "error")
    }

    init(_ schema: AgentResponseItem) {
        responseID = schema.responseId
        ordinal = schema.ordinal
        kind = Kind(rawValue: schema.kind.rawValue)
        text = schema.text ?? ""
        toolName = schema.toolName ?? ""
        payload = schema.payload ?? [:]
        at = schema.at
    }
}

/// An image to show the agent with what is asked, by URL or as a data URI.
public struct ImageSource: Sendable, Hashable {
    public var url: String
    /// How closely the model looks. Nil lets the model decide.
    public var detail: Detail?

    public enum Detail: String, Sendable {
        case auto
        case low
        case high
    }

    public init(url: String, detail: Detail? = nil) {
        self.url = url
        self.detail = detail
    }

    var schema: ImageSourcePayload {
        .init(detail: detail.map { .init(rawValue: $0.rawValue) }, url: url)
    }
}

/// An audio clip to send with what is asked, by URL or as a base64 data URI.
public struct AudioInput: Sendable, Hashable {
    public var url: String

    public init(url: String) {
        self.url = url
    }

    var schema: AudioSource {
        .init(url: url)
    }
}

/// What to change about a conversation while continuing it as a new one.
///
/// `nil` means the fork keeps what the parent had.
public struct ForkOptions: Sendable {
    /// Carry the history only up to the end of this response, and branch from there.
    public var responseID: String?
    /// Another agent to continue as, by the name its config was synced under.
    public var agent: String?
    /// Another agent config to continue as, by id.
    public var configID: String?
    public var title: String?
    public var description: String?
    public var projectID: String?
    /// The fork's own labels, in place of the parent's.
    public var custom: [String: RawJSON]?
    /// Keeps the fork off the record. The parent is kept as it was.
    public var incognito: Bool?
    /// Start the fork with none of the parent's history. Cannot be combined with
    /// `responseID`, which is a point in that history.
    public var withoutHistory = false

    public init(responseID: String? = nil) {
        self.responseID = responseID
    }
}

