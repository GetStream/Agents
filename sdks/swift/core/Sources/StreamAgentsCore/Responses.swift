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
            audio: audio?.schema, clientId: install, images: images.isEmpty ? nil : images.map(\.schema),
            maxOutputTokens: maxOutputTokens, reasoningEffort: reasoningEffort, requestId: UUID().uuidString,
            text: text, uiAction: uiAction)
    }

    /// This install, which each question names, so a device tool's call on the reply is
    /// addressed to the client that asks about it. Read once, so questions asked at once on first
    /// launch cannot each make one.
    private static let install = installID()

    /// This install, as Stream's AI components name it (`AIClientIdentity.installID`), read from
    /// where they keep it or made there.
    static func installID(in defaults: UserDefaults = .standard) -> String {
        let key = "io.getstream.ai.client-id"
        if let saved = defaults.string(forKey: key) { return saved }
        let created = "ios-" + UUID().uuidString
        defaults.set(created, forKey: key)
        return created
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
