import Foundation
import Testing
import os

@testable import StreamAgentsCore

/// What a fork shows of the conversation it was forked from: its parent's, up to where the
/// history it carried stops, also once the parent went on, regenerated or edited after it.
@MainActor
@Suite struct ForkHistoryTests {
    /// The parent's channel as the router writes it: each question and reply marked with its
    /// response, the refund (r2) answered in two replies, and a turn (r3) after it.
    private static let parent = [
        question("m1", "Can I return order A-1042?", response: "r1", at: 1),
        reply("m2", "Yes, within 30 days.", response: "r1", at: 2),
        question("m3", "Refund it to my card.", response: "r2", at: 3),
        reply("m4", "Looking it up.", response: "r2", at: 4),
        reply("m5", "Refunded $42.", response: "r2", at: 5),
        question("m6", "And order A-1043?", response: "r3", at: 6),
        reply("m7", "That one shipped yesterday.", response: "r3", at: 7),
    ]

    @Test func aForkAtAResponseShowsTheParentUpToThatResponsesLastReply() {
        #expect(ForkHistory.upTo("r2", in: Self.parent)?.map(\.id) == ["m1", "m2", "m3", "m4", "m5"])
    }

    /// The parent edited the refund question after the fork, which hid it and all after it: the
    /// fork still shows the question and replies it was handed, not the edit.
    @Test func aForkWhoseQuestionTheParentEditedShowsTheQuestionItWasHanded() {
        let channel = Array(Self.parent[..<2]) + [
            Self.question("m9", "Refund it to my Visa.", response: "r5", at: 10),
            Self.reply("m10", "Refunded $42 to your Visa.", response: "r5", at: 11),
        ]
        let branch = Array(Self.parent[2...])

        #expect(ForkHistory.upTo("r2", in: channel) == nil, "the channel no longer shows r2")
        #expect(
            ForkHistory.upTo("r2", in: channel, branch: branch).map(\.id) == ["m1", "m2", "m3", "m4", "m5"])
    }

    /// The parent had recorded no response, so the fork carried its conversation as it was when
    /// the fork was made, and nothing the parent wrote since.
    @Test func aForkOfAParentWithNoResponseShowsWhatWasWrittenByTheFork() {
        let channel = [
            AgentMessage(
                id: "g1", text: "Hi, I'm the returns desk.", extraData: ["ai_generated": .bool(true)],
                writtenBy: "agent-7", steps: [], createdAt: Self.at(1)),
            AgentMessage(
                id: "m11", text: "Hello?", extraData: [:], writtenBy: "jlahey", steps: [], createdAt: Self.at(20)),
        ]

        #expect(ForkHistory.written(by: Self.at(10), in: channel).map(\.id) == ["g1"])
    }

    /// The parent regenerated the refund after the fork, which hid it and the turn after it, and
    /// the router hands the hidden branch back in two pages: the fork shows the refund it was
    /// handed, read from the parent's channel and the branch, not the regenerated one.
    @Test func aForkWhoseResponseTheParentRegeneratedShowsTheReplyItWasHanded() async throws {
        let branchPages = OSAllocatedUnfairLock(initialState: 0)
        let server = try SessionServer { method, path, _ in
            switch (method, path) {
            case ("GET", "/v1/agents/sessions/s1"): return Self.parentSession
            case ("GET", "/v1/agents/sessions/s1/responses/r2/branch"):
                let page = branchPages.withLock { pages in
                    pages += 1
                    return pages
                }
                return page == 1
                    ? Self.json(#"{"active":false,"has_more":true,"next_cursor":"c1","items":[\#(Self.branch("m4", "Looking it up.", "r2", at: 4))]}"#)
                    : Self.json(
                        #"{"active":false,"has_more":false,"items":[\#(Self.branch("m5", "Refunded $42.", "r2", at: 5)),\#(Self.branch("m6", "And order A-1043?", "r3", at: 6, role: "user")),\#(Self.branch("m7", "That one shipped yesterday.", "r3", at: 7))]}"#)
            default: return nil
            }
        }
        defer { server.listener.cancel() }
        let channel = Array(Self.parent[..<3]) + [
            Self.reply("m8", "Refunded $42 to your Visa.", response: "r4", at: 9)
        ]

        let shown = try await ForkHistory.read(
            Self.fork(.init(messages: true, responseId: "r2")),
            backend: Backend(url: try await server.url(), customerID: "test")
        ) { $0 == "messaging:s1" ? channel : [] }

        #expect(shown.map(\.id) == ["m1", "m2", "m3", "m4", "m5"])
        #expect(shown.map(\.role) == [.user, .assistant, .user, .assistant, .assistant])
    }

    @Test func aForkAtAResponseTheParentStillShowsReadsItFromTheParentsChannel() async throws {
        let server = try SessionServer { method, path, _ in
            method == "GET" && path == "/v1/agents/sessions/s1" ? Self.parentSession : nil
        }
        defer { server.listener.cancel() }

        let shown = try await ForkHistory.read(
            Self.fork(.init(messages: true, responseId: "r1")),
            backend: Backend(url: try await server.url(), customerID: "test")
        ) { $0 == "messaging:s1" ? Self.parent : [] }

        #expect(shown.map(\.id) == ["m1", "m2"])
    }

    /// A fork made without history, or before the router kept where it stopped, shows nothing
    /// of its parent: it was handed none, or nothing says how much.
    @Test(arguments: [SessionForkPoint(messages: false), nil])
    func aForkThatCarriedNoKnownHistoryShowsNone(point: SessionForkPoint?) async throws {
        let server = try SessionServer { method, path, _ in
            method == "GET" && path == "/v1/agents/sessions/s1" ? Self.parentSession : nil
        }
        defer { server.listener.cancel() }

        let shown = try await ForkHistory.read(
            Self.fork(point), backend: Backend(url: try await server.url(), customerID: "test")
        ) { $0 == "messaging:s1" ? Self.parent : [] }

        #expect(shown.isEmpty)
    }

    /// The fork point is a turn spoken on a call, whose messages carry no response, so nothing
    /// in the channel says where it ends: the fork shows none of it rather than more than it had.
    @Test func aForkAtASpokenTurnShowsNone() async throws {
        let server = try SessionServer { method, path, _ in
            switch (method, path) {
            case ("GET", "/v1/agents/sessions/s1"): return Self.parentSession
            case ("GET", "/v1/agents/sessions/s1/responses/r2/branch"):
                return Self.json(#"{"active":true,"has_more":false,"items":[]}"#)
            default: return nil
            }
        }
        defer { server.listener.cancel() }
        let spoken = [
            AgentMessage(id: "v1", text: "Where is my order?", extraData: [:], writtenBy: "jlahey", steps: []),
            AgentMessage(
                id: "v2", text: "It arrives Friday.", extraData: ["ai_generated": .bool(true)], writtenBy: "agent-7",
                steps: []),
        ]

        let shown = try await ForkHistory.read(
            Self.fork(.init(messages: true, responseId: "r2")),
            backend: Backend(url: try await server.url(), customerID: "test")
        ) { $0 == "messaging:s1" ? spoken : [] }

        #expect(shown.isEmpty)
    }

    /// The parent's refund was stopped before it wrote a reply, and the person asked on: the fork
    /// carried the refund's question and nothing after it.
    @Test func aForkAtAResponseStoppedBeforeItsReplyShowsItsQuestion() async throws {
        let server = try SessionServer { method, path, _ in
            switch (method, path) {
            case ("GET", "/v1/agents/sessions/s1"): return Self.parentSession
            case ("GET", "/v1/agents/sessions/s1/responses/r2/branch"):
                return Self.json(#"{"active":true,"has_more":false,"items":[]}"#)
            default: return nil
            }
        }
        defer { server.listener.cancel() }
        let channel = Array(Self.parent[..<3]) + Array(Self.parent[5...])

        let shown = try await ForkHistory.read(
            Self.fork(.init(messages: true, responseId: "r2")),
            backend: Backend(url: try await server.url(), customerID: "test")
        ) { $0 == "messaging:s1" ? channel : [] }

        #expect(shown.map(\.id) == ["m1", "m2", "m3"])
    }

    @Test func aSessionSaysWhereItsForkedHistoryStops() async throws {
        let server = try SessionServer { _, path, _ in
            switch path {
            case "/v1/agents/sessions/s2":
                return Self.json(Self.session(id: "s2", extra: #","forked_from":"s1","fork_point":{"messages":true,"response_id":"r2"}"#))
            case "/v1/agents/sessions/s3":
                return Self.json(Self.session(id: "s3", extra: #","forked_from":"s1","fork_point":{"messages":false}"#))
            default: return nil
            }
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        #expect(try await agents.sessions.get("s2").forkPoint == ForkPoint(carriedHistory: true, responseID: "r2"))
        #expect(try await agents.sessions.get("s3").forkPoint == ForkPoint(carriedHistory: false))
        #expect(try await agents.sessions.get("s1").forkPoint == nil)
    }

    /// The parent, `s1`, whose conversation is the channel `messaging:s1`.
    nonisolated private static let parentSession = json(session(id: "s1", extra: #","conversation_id":"messaging:s1""#))

    /// The fork `s2` of `s1`, made at minute 8, which carried history as `point` says.
    private static func fork(_ point: SessionForkPoint?) -> Session {
        Session(
            .init(
                agentId: "a1", callId: "", callType: "agent", createdAt: at(8), forkPoint: point, forkedFrom: "s1",
                id: "s2", modality: .text, state: .live, text: true, userId: "jlahey"))
    }

    nonisolated private static func session(id: String, extra: String) -> String {
        #"{"id":"\#(id)","agent_id":"a1","call_id":"","call_type":"agent","created_at":"2026-10-02T17:00:00Z","modality":"text","state":"live","user_id":"jlahey"\#(extra)}"#
    }

    nonisolated private static func json(_ body: String) -> SessionServer.Answer {
        .init(status: 200, headers: ["Content-Type": "application/json"], body: body)
    }

    /// A message of a hidden branch, as getResponseBranch shapes it.
    nonisolated private static func branch(_ id: String, _ text: String, _ response: String, at minute: Int, role: String = "assistant")
        -> String
    {
        let author = role == "user" ? "jlahey" : "agent-7"
        let created = ISO8601DateFormatter().string(from: at(minute))
        return #"{"id":"\#(id)","text":"\#(text)","created_at":"\#(created)","user_id":"\#(author)","role":"\#(role)","attachments":[],"custom":{"support_runtime":{"role":"\#(role)"},"support_branch":{"response_id":"\#(response)"}}}"#
    }

    private static func question(_ id: String, _ text: String, response: String, at minute: Int) -> AgentMessage {
        AgentMessage(
            id: id, text: text, extraData: ["support_branch": .dictionary(["response_id": .string(response)])],
            writtenBy: "jlahey", steps: [], createdAt: at(minute))
    }

    private static func reply(_ id: String, _ text: String, response: String, at minute: Int) -> AgentMessage {
        AgentMessage(
            id: id, text: text,
            extraData: [
                "ai_generated": .bool(true),
                "support_runtime": .dictionary(["role": .string("assistant")]),
                "support_branch": .dictionary(["response_id": .string(response)]),
            ],
            writtenBy: "agent-7", steps: [], createdAt: at(minute))
    }

    /// `minute` minutes into the conversation.
    nonisolated private static func at(_ minute: Int) -> Date {
        Date(timeIntervalSince1970: 1_790_000_000 + Double(minute) * 60)
    }
}
