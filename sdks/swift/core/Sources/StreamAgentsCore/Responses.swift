import Foundation

/// A session's turns, as the router wrote them down.
///
/// Read rather than watched: this is the same whether the conversation is still going or ended
/// last week. Deltas are not here, so a caller who wants to watch words arrive starts the
/// `AgentSession` and reads its `turns`.
public struct Responses: Sendable {
    public let sessionID: String

    private let backend: Backend
    /// Shows what was asked in the transcript of the `AgentSession` asking it, since a
    /// conversation in writing is never heard back, naming the turn it is shown as.
    private let asked: (@MainActor @Sendable (String) -> String?)?
    /// Takes the turn `asked` showed back out, once it is certain it started nothing.
    private let takeBack: (@MainActor @Sendable (String) -> Void)?
    /// Tells the `AgentSession` asking which question it is waiting on, by the request it was
    /// sent as, and how to ask it again under a request of its own, should the router stop
    /// answering it on its way down.
    private let asking: (@MainActor @Sendable (String, @escaping @Sendable () -> CreateResponseRequest) -> Void)?

    init(
        backend: Backend, sessionID: String,
        asked: (@MainActor @Sendable (String) -> String?)? = nil,
        takeBack: (@MainActor @Sendable (String) -> Void)? = nil,
        asking: (@MainActor @Sendable (String, @escaping @Sendable () -> CreateResponseRequest) -> Void)? = nil
    ) {
        self.backend = backend
        self.sessionID = sessionID
        self.asked = asked
        self.takeBack = takeBack
        self.asking = asking
    }

    /// Asks the agent something and names the turn it answers as.
    ///
    /// It returns as soon as the agent has started answering rather than when it has finished,
    /// so the result is a handle on an answer in progress: `items(responseID:)` reads what has
    /// been written down so far. Its `id` is empty where the router names no turn, as for an
    /// incognito session, and then the answer is followed on the session's `events()` instead.
    /// The question carries a request id of its own, so the request sent again after a refused
    /// token starts no second turn; calling this again asks again. In a conversation kept in
    /// Stream Chat, `images` are data URIs, which the router shows on the person's message.
    ///
    /// The session's transcript shows the question at once. If this throws because the router
    /// refused it (a 4xx), or it never left the device, it is taken back out; a gateway's 5xx or
    /// a connection lost midway may come after the turn started, so then it stays.
    ///
    /// `maxOutputTokens` caps this answer, reasoning included, and `reasoningEffort` is how long
    /// the model may think first, one of the efforts the session's model accepts. Both cover the
    /// replies that finish it after its tools; left nil, the session's own apply.
    ///
    /// `uiAction` is what the person did in the UI an earlier reply showed, which `text` says in
    /// their words, such as StreamAgentsUI's `AIUIAction.json`. Their message carries it, and the
    /// model is told it after the text.
    @discardableResult
    public func create(
        _ text: String, images: [ImageSource] = [], audio: AudioInput? = nil, maxOutputTokens: Int? = nil,
        reasoningEffort: String? = nil, uiAction: [String: RawJSON]? = nil
    ) async throws -> Response {
        // Each body is a question under a request id of its own.
        let question: @Sendable () -> CreateResponseRequest = {
            Self.body(
                text, images: images, audio: audio, maxOutputTokens: maxOutputTokens, reasoningEffort: reasoningEffort,
                uiAction: uiAction)
        }
        let body = question()
        let shown = await asked?(text) ?? nil
        if let requestID = body.requestId {
            await asking?(requestID, question)
        }
        do {
            return Response(
                try await backend.call { try await $0.createResponse(id: sessionID, createResponseRequest: body) })
        } catch {
            if let shown, Self.startedNothing(error) {
                await takeBack?(shown)
            }
            throw error
        }
    }

    /// Whether a question that failed certainly started no turn: the router refused it, or it
    /// never left the device. A 5xx can come from a gateway after the router started the turn,
    /// and a connection lost midway may have carried the request there.
    static func startedNothing(_ error: any Error) -> Bool {
        switch error {
        case AgentsError.http(let failure):
            return (400..<500).contains(failure.status)
        case AgentsError.configuration:
            return true
        case AgentsError.transport(let error as URLError):
            return [.notConnectedToInternet, .cannotFindHost, .cannotConnectToHost, .dnsLookupFailed, .dataNotAllowed]
                .contains(error.code)
        default:
            return false
        }
    }

    static func body(
        _ text: String, images: [ImageSource], audio: AudioInput? = nil, maxOutputTokens: Int? = nil,
        reasoningEffort: String? = nil, uiAction: [String: RawJSON]? = nil
    ) -> CreateResponseRequest {
        .init(
            audio: audio?.schema, images: images.isEmpty ? nil : images.map(\.schema), maxOutputTokens: maxOutputTokens,
            reasoningEffort: reasoningEffort, requestId: UUID().uuidString, text: text, uiAction: uiAction)
    }

    /// One page of the turns so far, oldest first.
    ///
    /// A session that records nothing has none, and one rewound has none after the response
    /// it went back to. Pass the page's `nextCursor` as `cursor` for the next one.
    public func list(limit: Int? = nil, cursor: String? = nil) async throws -> Page<Response> {
        let page = try await backend.call {
            try await $0.listResponses(id: sessionID, cursor: cursor, limit: limit)
        }
        return Page(
            items: page.items.map(Response.init), hasMore: page.hasMore, nextCursor: page.nextCursor)
    }

    /// One page of what the agent did, turn by turn, in the order it happened.
    ///
    /// Every turn in the session, or only `responseID`'s. Nothing comes back for an incognito
    /// session, which has none to return.
    ///
    /// An empty `responseID`, the id of a turn the router named none for, throws
    /// `AgentsError.configuration` rather than reading every turn as that one's.
    public func items(
        responseID: String? = nil, limit: Int? = nil, cursor: String? = nil
    ) async throws -> Page<ResponseItem> {
        // The router reads an empty id as none, which is every turn in the session.
        guard responseID != "" else { throw AgentsError.configuration(unnamedTurn) }
        let page = try await backend.call {
            try await $0.listResponseItems(
                id: sessionID, cursor: cursor, limit: limit, responseId: responseID)
        }
        return Page(
            items: page.items.map(ResponseItem.init), hasMore: page.hasMore, nextCursor: page.nextCursor)
    }

    /// Every item, oldest first, read a page at a time as the loop asks for more.
    ///
    /// Paging is inside rather than outside because a conversation's length is not something the
    /// caller chose: `for try await item in responses.unwind()` reads a turn or a thousand the
    /// same way.
    public func unwind(responseID: String? = nil) -> ResponseItems {
        ResponseItems(responses: self, responseID: responseID)
    }

    /// Goes back to a response and carries on from there, as though nothing after it was said.
    ///
    /// The model forgets the later turns and they drop out of `list` and `items`. A transcript
    /// an `AgentSession` is showing still has them, so read it back after this. A conversation
    /// kept in Stream Chat is rewound there too: the later turns are hidden in the channel and
    /// kept as a branch that can be brought back.
    public func rewind(to responseID: String) async throws {
        try await backend.call {
            try await $0.rewindSession(id: sessionID, rewindSessionRequest: .init(responseId: responseID))
        }
    }

    /// Answers the question of `responseID` again as a new response beside it, in a conversation
    /// kept in Stream Chat. The previous reply and everything after it are hidden and kept as a
    /// branch that `siblings`, `branch`, and `activate` read and bring back.
    @discardableResult
    public func regenerate(
        _ responseID: String,
        maxOutputTokens: Int? = nil,
        reasoningEffort: String? = nil
    ) async throws -> Response {
        try await replace(
            responseID,
            text: "",
            maxOutputTokens: maxOutputTokens,
            reasoningEffort: reasoningEffort,
            action: "regenerated"
        )
    }

    /// Asks `text` in place of the question of `responseID` as a new branch beside it. The
    /// original question, its reply, and everything after them are hidden and kept as a branch.
    @discardableResult
    public func edit(
        _ responseID: String,
        text: String,
        maxOutputTokens: Int? = nil,
        reasoningEffort: String? = nil
    ) async throws -> Response {
        guard !text.isEmpty else {
            throw AgentsError.configuration(
                "an edit asks text in place of the question: regenerate answers it again as it was")
        }
        return try await replace(
            responseID,
            text: text,
            maxOutputTokens: maxOutputTokens,
            reasoningEffort: reasoningEffort,
            action: "edited"
        )
    }

    /// A page of the alternatives to `responseID`, oldest first, itself among them.
    ///
    /// With `of` set to `.reply` (the router default), lists regenerations of the reply; with
    /// `.question`, lists edits of the question.
    public func siblings(
        of responseID: String,
        kind: Response.Branch.Of? = nil,
        limit: Int? = nil,
        cursor: String? = nil
    ) async throws -> Page<ResponseSibling> {
        try Self.requireRecorded(responseID, action: "listed the siblings of")
        let page = try await backend.call {
            try await $0.listResponseSiblings(
                id: sessionID,
                responseID: responseID,
                of: kind?.rawValue,
                limit: limit,
                cursor: cursor
            )
        }
        return Page(
            items: page.items.map {
                ResponseSibling(
                    id: $0.id,
                    index: $0.index,
                    active: $0.active,
                    said: $0.said ?? "",
                    createdAt: $0.createdAt
                )
            },
            hasMore: page.hasMore,
            nextCursor: page.nextCursor?.isEmpty == true ? nil : page.nextCursor
        )
    }

    /// A page of the messages a hidden branch shows, oldest first, from where it leaves the
    /// conversation down to the newest response under `responseID`.
    public func branch(
        of responseID: String,
        limit: Int? = nil,
        cursor: String? = nil
    ) async throws -> BranchMessagePage {
        try Self.requireRecorded(responseID, action: "read the branch of")
        let page = try await backend.call {
            try await $0.getResponseBranch(
                id: sessionID,
                responseID: responseID,
                limit: limit,
                cursor: cursor
            )
        }
        return BranchMessagePage(
            items: page.items.map {
                BranchMessage(
                    id: $0.id,
                    userID: $0.userId,
                    role: $0.role,
                    text: $0.text,
                    attachments: $0.attachments,
                    custom: $0.custom,
                    createdAt: $0.createdAt
                )
            },
            active: page.active,
            hasMore: page.hasMore,
            nextCursor: page.nextCursor?.isEmpty == true ? nil : page.nextCursor
        )
    }

    /// Makes the hidden branch of `responseID` the active conversation again. Call before asking
    /// anything while viewing a hidden branch.
    @discardableResult
    public func activate(_ responseID: String) async throws -> ActivatedBranch {
        try Self.requireRecorded(responseID, action: "activated")
        let activated = try await backend.call {
            try await $0.activateResponse(id: sessionID, responseID: responseID)
        }
        return ActivatedBranch(
            leafResponseID: activated.leafResponseId,
            resent: activated.resent,
            alreadyActive: activated.alreadyActive,
            rewoundTo: activated.rewoundTo.map(Response.RewoundTo.init)
        )
    }

    private func replace(
        _ responseID: String,
        text: String,
        maxOutputTokens: Int?,
        reasoningEffort: String?,
        action: String
    ) async throws -> Response {
        try Self.requireRecorded(responseID, action: action)
        let body = CreateResponseRequest(
            maxOutputTokens: maxOutputTokens,
            reasoningEffort: reasoningEffort,
            replaces: responseID,
            requestId: UUID().uuidString,
            text: text
        )
        return Response(
            try await backend.call { try await $0.createResponse(id: sessionID, createResponseRequest: body) })
    }

    private static func requireRecorded(_ responseID: String, action: String) throws {
        guard !responseID.isEmpty else {
            throw AgentsError.configuration(
                "a response that was never recorded cannot be \(action): a session that records nothing hands back no id")
        }
    }
}

private struct ResponseSiblingPayload: Codable {
    let id: String
    let index: Int
    let active: Bool
    let said: String?
    let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, index, active, said
        case createdAt = "created_at"
    }
}

private struct ResponseSiblingPagePayload: Codable {
    let items: [ResponseSiblingPayload]
    let hasMore: Bool
    let nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case items
        case hasMore = "has_more"
        case nextCursor = "next_cursor"
    }
}

private struct BranchMessagePayload: Codable {
    let id: String
    let userId: String
    let role: String?
    let text: String
    let attachments: [[String: RawJSON]]
    let custom: [String: RawJSON]
    let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, role, text, attachments, custom
        case userId = "user_id"
        case createdAt = "created_at"
    }
}

private struct BranchMessagePagePayload: Codable {
    let items: [BranchMessagePayload]
    let active: Bool
    let hasMore: Bool
    let nextCursor: String?

    enum CodingKeys: String, CodingKey {
        case items, active
        case hasMore = "has_more"
        case nextCursor = "next_cursor"
    }
}

private struct ActivatedBranchPayload: Codable {
    let leafResponseId: String
    let resent: Int
    let alreadyActive: Bool
    let rewoundTo: RewoundTo?

    enum CodingKeys: String, CodingKey {
        case resent
        case leafResponseId = "leaf_response_id"
        case alreadyActive = "already_active"
        case rewoundTo = "rewound_to"
    }
}

extension DefaultAPI {
    private static func escapeSegment(_ value: String) -> String {
        value.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? value
    }

    fileprivate func listResponseSiblings(
        id: String,
        responseID: String,
        of: String?,
        limit: Int?,
        cursor: String?
    ) async throws -> ResponseSiblingPagePayload {
        let path = "/v1/agents/sessions/\(Self.escapeSegment(id))/responses/\(Self.escapeSegment(responseID))/siblings"
        var query: [URLQueryItem] = []
        if let of { query.append(URLQueryItem(name: "of", value: of)) }
        if let limit { query.append(URLQueryItem(name: "limit", value: String(limit))) }
        if let cursor { query.append(URLQueryItem(name: "cursor", value: cursor)) }
        let request = try makeRequest(uriPath: path, queryParams: query, httpMethod: "GET")
        return try await send(request: request) {
            try self.jsonDecoder.decode(ResponseSiblingPagePayload.self, from: $0)
        }
    }

    fileprivate func getResponseBranch(
        id: String,
        responseID: String,
        limit: Int?,
        cursor: String?
    ) async throws -> BranchMessagePagePayload {
        let path = "/v1/agents/sessions/\(Self.escapeSegment(id))/responses/\(Self.escapeSegment(responseID))/branch"
        var query: [URLQueryItem] = []
        if let limit { query.append(URLQueryItem(name: "limit", value: String(limit))) }
        if let cursor { query.append(URLQueryItem(name: "cursor", value: cursor)) }
        let request = try makeRequest(uriPath: path, queryParams: query, httpMethod: "GET")
        return try await send(request: request) {
            try self.jsonDecoder.decode(BranchMessagePagePayload.self, from: $0)
        }
    }

    fileprivate func activateResponse(
        id: String,
        responseID: String
    ) async throws -> ActivatedBranchPayload {
        let path = "/v1/agents/sessions/\(Self.escapeSegment(id))/responses/\(Self.escapeSegment(responseID))/activate"
        let request = try makeRequest(uriPath: path, httpMethod: "POST")
        return try await send(request: request) {
            try self.jsonDecoder.decode(ActivatedBranchPayload.self, from: $0)
        }
    }
}

/// Why a turn with no id has no items to read, in the words every SDK uses.
let unnamedTurn =
    "the turn has no id, so it has no items of its own to read: the router names no turn for an incognito "
    + "session, a speech-to-speech session or the retry of a request_id already taken; follow the answer on "
    + "AgentSession.events(), or read responses.items() for a session that records its turns"

/// Every item of a session's turns, or of one of them, oldest first. Nothing is read until the
/// loop asks for the first one, and each page only once the one before it has been read.
public struct ResponseItems: AsyncSequence, Sendable {
    public typealias Element = ResponseItem

    let responses: Responses
    let responseID: String?

    public func makeAsyncIterator() -> Iterator {
        Iterator(responses: responses, responseID: responseID)
    }

    public struct Iterator: AsyncIteratorProtocol {
        let responses: Responses
        let responseID: String?
        private var page: [ResponseItem] = []
        private var index = 0
        private var cursor: String?
        private var done = false

        init(responses: Responses, responseID: String?) {
            self.responses = responses
            self.responseID = responseID
        }

        public mutating func next() async throws -> ResponseItem? {
            while index == page.count {
                if done { return nil }
                let read = try await responses.items(responseID: responseID, limit: 200, cursor: cursor)
                page = read.items
                index = 0
                cursor = read.nextCursor
                done = !read.hasMore || cursor == nil
            }
            defer { index += 1 }
            return page[index]
        }
    }
}
