import Foundation
import Testing

@testable import StreamAgentsCore

/// The exact body `POST /v1/agents/sessions/query` is sent, and the pin a session update carries.
@Suite struct SessionQueryTests {
    private static let empty = SessionServer.Answer(
        status: 200, headers: ["Content-Type": "application/json"],
        body: #"{"items":[],"has_more":false}"#)

    /// Runs `ask` against a router that lists nothing and hands back the request it was sent.
    private func sent(
        _ ask: (StreamAgents) async throws -> Void
    ) async throws -> SessionServer.Request {
        let server = try SessionServer(answer: Self.empty)
        defer { server.listener.cancel() }
        try await ask(StreamAgents(url: try await server.url(), customerID: "acme"))
        let request = try await server.request()
        #expect(request.method == "POST")
        #expect(request.path == "/v1/agents/sessions/query")
        return request
    }

    private func project(_ id: String) -> RawJSON {
        .dictionary(["project_id": .dictionary(["$eq": .string(id)])])
    }

    @Test func aQueryWithNoFilterSendsOnlyTheAgent() async throws {
        let request = try await sent { _ = try await $0.agent("myagent").sessions.query() }

        #expect(request.body == ["filter": .dictionary(["agent": .string("myagent")])])
    }

    @Test func aQueryOfEveryAgentWithNoFilterSendsNothing() async throws {
        let request = try await sent { _ = try await $0.sessions.query() }

        #expect(request.body == [:])
    }

    @Test func aProjectFilterSitsBesideTheAgent() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(filter: .projectID("a"))
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"), "project_id": .dictionary(["$eq": .string("a")]),
                ])
            ])
    }

    @Test func anOrOfTwoProjectsIsNotWrappedToNameTheAgent() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(
                filter: .or([.projectID("a"), .projectID("b")]))
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"), "$or": .array([project("a"), project("b")]),
                ])
            ])
    }

    @Test func aNestedAndOfOrsIsSentAsWritten() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(
                filter: .and([
                    .or([.projectID("a"), .projectID("b")]),
                    .or([.projectIDIn(["c", "d"]), .and([.projectID("e"), .agent("other")])]),
                ]))
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"),
                    "$and": .array([
                        .dictionary(["$or": .array([project("a"), project("b")])]),
                        .dictionary([
                            "$or": .array([
                                .dictionary([
                                    "project_id": .dictionary(["$in": .array([.string("c"), .string("d")])])
                                ]),
                                .dictionary([
                                    "$and": .array([project("e"), .dictionary(["agent": .string("other")])])
                                ]),
                            ])
                        ]),
                    ]),
                ])
            ])
    }

    @Test func anyOfSeveralProjectsIsAnIn() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(filter: .projectIDIn(["a", "b"]))
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"),
                    "project_id": .dictionary(["$in": .array([.string("a"), .string("b")])]),
                ])
            ])
    }

    @Test func theAgentOfTheHandleWinsOverOneAtTheTopOfTheFilter() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(filter: .agent("other"))
        }

        #expect(request.body == ["filter": .dictionary(["agent": .string("myagent")])])
    }

    @Test func withNoHandleTheFilterNamesTheAgent() async throws {
        let request = try await sent { _ = try await $0.sessions.query(filter: .agent("other")) }

        #expect(request.body == ["filter": .dictionary(["agent": .string("other")])])
    }

    @Test func aSearchPutsItsTextAtTheTopBesideTheProjectAndSendsNoSort() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.search("refund", filter: .projectID("a"), limit: 10)
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"), "project_id": .dictionary(["$eq": .string("a")]),
                    "text": .dictionary(["$q": .string("refund")]),
                ]),
                "limit": .number(10),
            ])
    }

    @Test func aSearchAmongAnOrKeepsItsTextOutOfTheOr() async throws {
        let request = try await sent {
            _ = try await $0.sessions.search("refund", filter: .or([.projectID("a"), .projectID("b")]))
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "$or": .array([project("a"), project("b")]),
                    "text": .dictionary(["$q": .string("refund")]),
                ])
            ])
    }

    @Test(arguments: [
        ([SessionSort.lastMessageAt()], [("last_message_at", -1)]),
        ([.lastMessageAt(ascending: true)], [("last_message_at", 1)]),
        ([.pinned], [("pinned", -1)]),
        ([.pinned, .lastMessageAt()], [("pinned", -1), ("last_message_at", -1)]),
        ([.pinned, .lastMessageAt(ascending: true)], [("pinned", -1), ("last_message_at", 1)]),
    ] as [([SessionSort], [(String, Double)])])
    func eachSortIsSentAsFieldAndDirection(sort: [SessionSort], wire: [(String, Double)]) async throws {
        let request = try await sent { _ = try await $0.sessions.query(sort: sort) }

        let expected = wire.map { RawJSON.dictionary(["field": .string($0.0), "direction": .number($0.1)]) }
        #expect(request.body == ["sort": .array(expected)])
    }

    @Test func theNextPageSendsTheCursorWithTheSameFilterAndSort() async throws {
        let request = try await sent {
            _ = try await $0.agent("myagent").sessions.query(
                filter: .projectID("a"), sort: [.pinned, .lastMessageAt()], limit: 20, cursor: "c2")
        }

        #expect(
            request.body == [
                "filter": .dictionary([
                    "agent": .string("myagent"), "project_id": .dictionary(["$eq": .string("a")]),
                ]),
                "sort": .array([
                    .dictionary(["field": .string("pinned"), "direction": .number(-1)]),
                    .dictionary(["field": .string("last_message_at"), "direction": .number(-1)]),
                ]),
                "limit": .number(20), "cursor": .string("c2"),
            ])
    }

    @Test func aPageReadsWhenEachSessionWasPinnedAndWhereTheNextStarts() async throws {
        let server = try SessionServer(
            answer: .init(
                status: 200, headers: ["Content-Type": "application/json"],
                body: #"""
                    {"items":[
                      {"id":"s1","agent_id":"a1","call_id":"","call_type":"default","created_at":"2026-10-02T17:00:00Z",
                       "modality":"text","state":"ended","user_id":"jlahey","pinned_at":"2026-11-11T09:30:00Z"},
                      {"id":"s2","agent_id":"a1","call_id":"","call_type":"default","created_at":"2026-10-02T17:00:00Z",
                       "modality":"text","state":"live","user_id":"jlahey"}
                    ],"has_more":true,"next_cursor":"c2"}
                    """#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let page = try await agents.sessions.query(sort: [.pinned])

        #expect(page.items.map(\.id) == ["s1", "s2"])
        #expect(page.items[0].pinnedAt == Date(timeIntervalSince1970: 1_794_389_400))
        #expect(page.items[1].pinnedAt == nil)
        #expect(page.hasMore)
        #expect(page.nextCursor == "c2")
    }

    /// What a history list needs of each session: the agent it was opened against, when it was
    /// last answered, which the list is in order of, when it ended, what it was forked from, and
    /// whether it kept anything. One never answered, still held and opened fresh has none of them.
    @Test func aSessionReadsWhoItWasWithWhenItWasLastAnsweredAndWhereItCameFrom() async throws {
        let server = try SessionServer(
            answer: .init(
                status: 200, headers: ["Content-Type": "application/json"],
                body: #"""
                    {"items":[
                      {"id":"s2","agent_id":"a1","agent":"support","config_id":"cfg-7","call_id":"","call_type":"default",
                       "created_at":"2026-10-02T17:00:00Z","last_response_at":"2026-11-11T09:30:00Z",
                       "closed_at":"2026-11-11T09:45:00.5Z","forked_from":"s1","incognito":true,
                       "modality":"text","state":"ended","user_id":"jlahey"},
                      {"id":"s3","agent_id":"a1","call_id":"","call_type":"default","created_at":"2026-10-02T17:00:00Z",
                       "modality":"text","state":"live","user_id":"jlahey"}
                    ],"has_more":false}
                    """#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let page = try await agents.sessions.query()

        let answered = page.items[0]
        #expect(answered.agent == "support")
        #expect(answered.configID == "cfg-7")
        #expect(answered.lastResponseAt == Date(timeIntervalSince1970: 1_794_389_400))
        #expect(answered.closedAt == Date(timeIntervalSince1970: 1_794_390_300.5))
        #expect(answered.forkedFrom == "s1")
        #expect(answered.isIncognito)
        let fresh = page.items[1]
        #expect(fresh.agent == "")
        #expect(fresh.configID == "")
        #expect(fresh.lastResponseAt == nil)
        #expect(fresh.closedAt == nil)
        #expect(fresh.forkedFrom == "")
        #expect(!fresh.isIncognito)
    }

    @Test func aPinByIDSendsPinnedAndReadsWhenItWasPinned() async throws {
        let server = try SessionServer()
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let session = try await agents.agent("myagent").sessions.pin("s1")

        #expect(session.pinnedAt == Date(timeIntervalSince1970: 1_794_389_400))
        let request = try await server.request()
        #expect(request.method == "PATCH")
        #expect(request.path == "/v1/agents/sessions/s1")
        #expect(request.body == ["pinned": .bool(true)])
    }

    @Test func anUnpinByIDSendsPinnedFalse() async throws {
        let server = try SessionServer()
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let session = try await agents.sessions.unpin("s1")

        #expect(session.pinnedAt == nil)
        let request = try await server.request()
        #expect(request.method == "PATCH")
        #expect(request.path == "/v1/agents/sessions/s1")
        #expect(request.body == ["pinned": .bool(false)])
    }

    @Test func anUpdateCanPinWhileItRenames() async throws {
        let server = try SessionServer()
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        _ = try await agents.sessions.update("s1", title: "Keep", pinned: true)

        #expect(try await server.request().body == ["title": .string("Keep"), "pinned": .bool(true)])
    }

    @Test @MainActor func aHeldSessionPinsItselfAndKeepsWhatCameBack() async throws {
        let server = try SessionServer()
        defer { server.listener.cancel() }
        let held = try await held(at: server.url())

        try await held.pin()

        #expect(held.session.pinnedAt == Date(timeIntervalSince1970: 1_794_389_400))
        let request = try await server.request()
        #expect(request.method == "PATCH")
        #expect(request.path == "/v1/agents/sessions/s1")
        #expect(request.body == ["pinned": .bool(true)])
    }

    @Test @MainActor func aHeldSessionUnpinsItself() async throws {
        let server = try SessionServer()
        defer { server.listener.cancel() }
        let held = try await held(at: server.url())

        try await held.unpin()

        #expect(held.session.pinnedAt == nil)
        #expect(try await server.request().body == ["pinned": .bool(false)])
    }

    @Test func aTextFilterAndRelevanceSortEncodeAsTheRouterExpects() async throws {
        let request = try await sent {
            _ = try await $0.sessions.query(filter: .text("refund"), sort: [.relevance])
        }

        #expect(
            request.body == [
                "filter": .dictionary(["text": .dictionary(["$q": .string("refund")])]),
                "sort": .array([.dictionary(["field": .string("relevance"), "direction": .number(-1)])]),
            ])
    }

    @Test func branchingOperationsMatchTheRouterWireContract() async throws {
        let createdBody =
            #"{"id":"r2","session_id":"s1","status":"running","created_at":"2026-04-01T12:00:00Z","branch":{"of":"reply","index":2,"count":2},"rewound_to":{"message_id":"m-q1","inclusive":false}}"#
        let regenServer = try SessionServer(
            answer: .init(status: 201, headers: ["Content-Type": "application/json"], body: createdBody))
        defer { regenServer.listener.cancel() }
        let regenAgents = StreamAgents(url: try await regenServer.url(), customerID: "acme")

        let regenerated = try await regenAgents.sessions.responses("s1")
            .regenerate("r1", maxOutputTokens: 256, reasoningEffort: "high")
        #expect(regenerated.id == "r2")
        #expect(regenerated.branch == Response.Branch(of: .reply, index: 2, count: 2))
        #expect(regenerated.rewoundTo == Response.RewoundTo(messageID: "m-q1", inclusive: false))
        let regenReq = try await regenServer.request()
        #expect(regenReq.method == "POST")
        #expect(regenReq.path == "/v1/agents/sessions/s1/responses")
        #expect(regenReq.body["text"] == .string(""))
        #expect(regenReq.body["replaces"] == .string("r1"))
        #expect(regenReq.body["reasoning_effort"] == .string("high"))
        #expect(regenReq.body["request_id"] != nil)

        let editServer = try SessionServer(
            answer: .init(status: 201, headers: ["Content-Type": "application/json"], body: createdBody))
        defer { editServer.listener.cancel() }
        let editAgents = StreamAgents(url: try await editServer.url(), customerID: "acme")
        _ = try await editAgents.sessions.responses("s1")
            .edit("r1", text: "Better question", reasoningEffort: "medium")
        let editReq = try await editServer.request()
        #expect(editReq.body["text"] == .string("Better question"))
        #expect(editReq.body["replaces"] == .string("r1"))
        #expect(editReq.body["reasoning_effort"] == .string("medium"))

        let siblingsBody =
            #"{"items":[{"id":"r1","index":1,"active":false,"said":"Hi","created_at":"2026-04-01T11:59:00Z"},{"id":"r2","index":2,"active":true,"said":"Hi","created_at":"2026-04-01T12:00:00Z"}],"has_more":true,"next_cursor":"c2"}"#
        let siblingsServer = try SessionServer(
            answer: .init(status: 200, headers: ["Content-Type": "application/json"], body: siblingsBody))
        defer { siblingsServer.listener.cancel() }
        let siblingsAgents = StreamAgents(url: try await siblingsServer.url(), customerID: "acme")
        let siblings = try await siblingsAgents.sessions.responses("s1")
            .siblings(of: "r2", kind: .question, limit: 10, cursor: "c1")
        #expect(siblings.items.count == 2)
        #expect(siblings.items[0].id == "r1")
        #expect(siblings.items[1].active)
        #expect(siblings.nextCursor == "c2")
        let siblingsReq = try await siblingsServer.request()
        #expect(siblingsReq.method == "GET")
        #expect(siblingsReq.path == "/v1/agents/sessions/s1/responses/r2/siblings")
        #expect(siblingsReq.query == "of=question&limit=10&cursor=c1")

        let branchBody =
            #"{"active":false,"has_more":false,"items":[{"id":"m1","user_id":"agent-1","role":"assistant","text":"First answer","attachments":[],"custom":{"support_branch":{"index":1,"count":2}},"created_at":"2026-04-01T11:59:05Z"}]}"#
        let branchServer = try SessionServer(
            answer: .init(status: 200, headers: ["Content-Type": "application/json"], body: branchBody))
        defer { branchServer.listener.cancel() }
        let branchAgents = StreamAgents(url: try await branchServer.url(), customerID: "acme")
        let branch = try await branchAgents.sessions.responses("s1")
            .branch(of: "r1", limit: 20)
        #expect(!branch.active)
        #expect(branch.items.count == 1)
        #expect(branch.items[0].text == "First answer")
        #expect(branch.items[0].role == "assistant")
        let branchReq = try await branchServer.request()
        #expect(branchReq.method == "GET")
        #expect(branchReq.path == "/v1/agents/sessions/s1/responses/r1/branch")
        #expect(branchReq.query == "limit=20")

        let activateBody =
            #"{"leaf_response_id":"r1","resent":2,"already_active":false,"rewound_to":{"message_id":"m-q1","inclusive":true}}"#
        let activateServer = try SessionServer(
            answer: .init(status: 200, headers: ["Content-Type": "application/json"], body: activateBody))
        defer { activateServer.listener.cancel() }
        let activateAgents = StreamAgents(url: try await activateServer.url(), customerID: "acme")
        let activated = try await activateAgents.sessions.responses("s1").activate("r1")
        #expect(activated.leafResponseID == "r1")
        #expect(activated.resent == 2)
        #expect(!activated.alreadyActive)
        #expect(activated.rewoundTo == Response.RewoundTo(messageID: "m-q1", inclusive: true))
        let activateReq = try await activateServer.request()
        #expect(activateReq.method == "POST")
        #expect(activateReq.path == "/v1/agents/sessions/s1/responses/r1/activate")

        let responses = activateAgents.sessions.responses("s1")
        await #expect(throws: AgentsError.self) { _ = try await responses.regenerate("") }
        await #expect(throws: AgentsError.self) { _ = try await responses.edit("", text: "hi") }
        await #expect(throws: AgentsError.self) { _ = try await responses.edit("r1", text: "") }
        await #expect(throws: AgentsError.self) { _ = try await responses.siblings(of: "") }
        await #expect(throws: AgentsError.self) { _ = try await responses.branch(of: "") }
        await #expect(throws: AgentsError.self) { _ = try await responses.activate("") }
    }

    @MainActor private func held(at url: URL) throws -> AgentSession {
        let payload = try JSONDecoder.default.decode(
            SessionPayload.self,
            from: Data(
                #"{"id":"s1","agent_id":"a1","call_id":"","call_type":"default","created_at":"2026-10-02T17:00:00Z","modality":"text","state":"live","user_id":"jlahey"}"#
                    .utf8))
        return AgentSession(backend: Backend(url: url, customerID: "acme"), session: Session(payload), tools: [])
    }
}
