import Foundation
import Testing
import os

@testable import StreamAgentsUI

/// The person's past conversations as the history drawer lists them: read a page at a time by
/// cursor, named by their title or first question, and which one is open.
@MainActor
@Suite struct ChatHistoryTests {
    nonisolated private static let query = "/v1/agents/sessions/query"

    /// A conversation as the router lists it, kept in a channel unless `channel` is false.
    nonisolated private static func session(_ id: String, title: String = "", channel: Bool = true) -> String {
        let conversation = channel ? #","conversation_id":"messaging:\#(id)""# : ""
        return #"{"id":"\#(id)","agent_id":"a1","call_id":"","call_type":"agent","created_at":"2026-10-02T17:00:00Z","modality":"text","state":"ended","user_id":"jlahey","title":"\#(title)"\#(conversation)}"#
    }

    nonisolated private static func page(_ sessions: [String], next: String? = nil) -> SessionServer.Answer {
        let cursor = next.map { #","next_cursor":"\#($0)""# } ?? ""
        return .init(
            status: 200, headers: ["Content-Type": "application/json"],
            body: #"{"items":[\#(sessions.joined(separator: ","))],"has_more":\#(next != nil)\#(cursor)}"#)
    }

    /// A router listing `pages` by the cursor each is asked for with, the first with none, and
    /// what each query was asked with.
    nonisolated private static func router(
        _ pages: [String?: SessionServer.Answer]
    ) throws -> (SessionServer, OSAllocatedUnfairLock<[String?]>) {
        let asked = OSAllocatedUnfairLock<[String?]>(initialState: [])
        let server = try SessionServer { _, path, body in
            guard path == query else { return nil }
            let cursor = body["cursor"]?.stringValue
            asked.withLock { $0.append(cursor) }
            return pages[cursor]
        }
        return (server, asked)
    }

    private func history(_ server: SessionServer) async throws -> ChatHistory {
        ChatHistory(sessions: StreamAgents(url: try await server.url(), customerID: "acme").agent("support").sessions)
    }

    @Test func morePagesAreReadByTheirCursorUntilTheLast() async throws {
        let (server, asked) = try Self.router([
            nil: Self.page([Self.session("s1", title: "One"), Self.session("s2", title: "Two")], next: "p2"),
            "p2": Self.page([Self.session("s3", title: "Three")]),
        ])
        defer { server.listener.cancel() }
        let history = try await history(server)

        await history.reload()
        #expect(history.conversations.map(\.id) == ["s1", "s2"])
        #expect(history.hasMore)

        await history.loadMore()
        #expect(history.conversations.map(\.id) == ["s1", "s2", "s3"])
        #expect(!history.hasMore)

        await history.loadMore()
        #expect(asked.withLock { $0 } == [nil, "p2"], "nothing is asked after the last page")
        #expect(history.conversations.map(\.id) == ["s1", "s2", "s3"])
    }

    /// Only a conversation kept in a channel can be opened again, so one that is not, such as an
    /// incognito one, is left out; a page of only those doesn't end the list.
    @Test func aPageOfConversationsThatCantBeOpenedReadsOnToTheNext() async throws {
        let (server, _) = try Self.router([
            nil: Self.page([Self.session("s1", channel: false)], next: "p2"),
            "p2": Self.page([Self.session("s2", title: "Kept")]),
        ])
        defer { server.listener.cancel() }
        let history = try await history(server)

        await history.reload()

        #expect(history.conversations.map(\.id) == ["s2"])
        #expect(!history.hasMore)
    }

    /// A conversation answered while the list is read moves up, and can come again on a later page.
    @Test func aConversationOnTwoPagesIsListedOnce() async throws {
        let (server, _) = try Self.router([
            nil: Self.page([Self.session("s1", title: "One"), Self.session("s2", title: "Two")], next: "p2"),
            "p2": Self.page([Self.session("s2", title: "Two"), Self.session("s3", title: "Three")]),
        ])
        defer { server.listener.cancel() }
        let history = try await history(server)

        await history.reload()
        await history.loadMore()

        #expect(history.conversations.map(\.id) == ["s1", "s2", "s3"])
    }

    /// The end of the list can ask for more again before the page it asked for arrives.
    @Test func twoAsksForMoreReadTheNextPageOnce() async throws {
        let (server, asked) = try Self.router([
            nil: Self.page([Self.session("s1", title: "One")], next: "p2"),
            "p2": Self.page([Self.session("s2", title: "Two")]),
        ])
        defer { server.listener.cancel() }
        let history = try await history(server)
        await history.reload()

        async let first: Void = history.loadMore()
        async let second: Void = history.loadMore()
        _ = await (first, second)

        #expect(asked.withLock { $0 } == [nil, "p2"])
        #expect(history.conversations.map(\.id) == ["s1", "s2"])
    }

    /// A next page that could not be read says so, keeps what was listed, and is read again by
    /// retrying, rather than the list starting over.
    @Test func aPageThatFailedIsReadAgainByRetrying() async throws {
        let failures = OSAllocatedUnfairLock(initialState: 1)
        let server = try SessionServer { _, path, body in
            guard path == Self.query else { return nil }
            guard body["cursor"]?.stringValue == "p2" else {
                return Self.page([Self.session("s1", title: "One")], next: "p2")
            }
            if failures.withLock({ left in defer { left -= 1 }; return left > 0 }) {
                return .init(
                    status: 500, headers: ["Content-Type": "application/json"],
                    body: #"{"error":{"message":"something went wrong","type":"internal","code":"internal"}}"#)
            }
            return Self.page([Self.session("s2", title: "Two")])
        }
        defer { server.listener.cancel() }
        let history = try await history(server)
        await history.reload()

        await history.loadMore()
        #expect(history.failure != nil)
        #expect(history.conversations.map(\.id) == ["s1"])
        #expect(!history.isLoading)

        await history.retry()
        #expect(history.failure == nil)
        #expect(history.conversations.map(\.id) == ["s1", "s2"])
    }

    /// The drawer stops its read when it closes, such as when a row is tapped at once. That is
    /// not a failure, so the list says nothing went wrong.
    @Test func aReadStoppedOnTheWayIsNoFailure() async throws {
        let (server, _) = try Self.router([nil: Self.page([Self.session("s1", title: "One")])])
        defer { server.listener.cancel() }
        let history = try await history(server)

        let reading = Task { await history.reload() }
        reading.cancel()
        await reading.value

        #expect(history.failure == nil)
        #expect(!history.isLoading)
    }

    /// The router titles a conversation once it was answered. Until then it is called by what the
    /// person first asked, after a greeting the agent started with.
    @Test func anUntitledConversationIsCalledByItsFirstQuestion() async throws {
        let server = try SessionServer { _, path, _ in
            switch path {
            case Self.query:
                return Self.page([
                    Self.session("s1"), Self.session("s2", title: "Order 1042 never arrived"), Self.session("s3"),
                ])
            case "/v1/agents/sessions/s1/responses":
                return .init(
                    status: 200, headers: ["Content-Type": "application/json"],
                    body: #"""
                        {"items":[
                          {"id":"r1","session_id":"s1","status":"completed","created_at":"2026-10-02T17:00:00Z","said":""},
                          {"id":"r2","session_id":"s1","status":"running","created_at":"2026-10-02T17:00:05Z","said":"Where is order 1042?"}
                        ],"has_more":false}
                        """#)
            default:
                return .init(
                    status: 200, headers: ["Content-Type": "application/json"], body: #"{"items":[],"has_more":false}"#)
            }
        }
        defer { server.listener.cancel() }
        let history = try await history(server)

        await history.reload()

        let titles = history.conversations.map { history.title(of: $0) }
        #expect(titles == ["Where is order 1042?", "Order 1042 never arrived", "New conversation"])
    }

    /// The conversation open is the one marked. Picking another shows it in place of the open one;
    /// picking the open one again keeps it, with whatever it is in the middle of.
    @Test func theConversationPickedIsOpenAndMarked() {
        let history = ChatHistory.preview(selectedID: "preview-1")
        let first = history.conversation
        let second = history.conversations[1]

        history.open(history.conversations[0])
        #expect(history.conversation === first)

        history.open(second)
        #expect(history.selectedID == second.id)
        #expect(history.conversation !== first)

        let opened = history.conversation
        history.startNewChat()
        #expect(history.selectedID == nil)
        #expect(history.conversation !== opened)
        #expect(!history.conversation.hasMessages)
    }

    /// A conversation picked from the list is followed again by its id, not opened anew.
    @Test func aConversationPickedIsFollowedByItsID() async throws {
        let server = try SessionServer { _, path, _ in
            path == Self.query
                ? Self.page([Self.session("s1", title: "One"), Self.session("s2", title: "Two")]) : nil
        }
        defer { server.listener.cancel() }
        let history = try await history(server)
        await history.reload()
        _ = try await server.request()

        history.open(history.conversations[1])

        let followed = try await server.request()
        #expect(followed.method == "GET")
        #expect(followed.path == "/v1/agents/sessions/s2")
        await history.conversation.close()
    }

    /// A new chat has no session until its first question opens one. That marks it in the list,
    /// and the conversation on screen stays the same one, so nothing it shows is made again.
    @Test func aNewChatsFirstQuestionMarksItsSessionAndKeepsItsConversation() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let history = ChatHistory(
            sessions: StreamAgents(url: try await server.url(), customerID: "acme").agent("support").sessions)
        let chat = history.conversation
        #expect(history.selectedID == nil)
        #expect(chat.connection == .idle, "nothing is opened before it is asked something")

        chat.createResponse("Where is order 1042?")

        #expect(await until { history.selectedID == "s1" })
        #expect(history.conversation === chat)
        await chat.close()
    }

    /// A row says when its conversation was last active: the time today, then yesterday, the
    /// weekday within the week, and the date before that, with the year once it is another.
    @Test func aRowSaysWhenItsConversationWasLastActive() throws {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = try #require(TimeZone(identifier: "UTC"))
        let locale = Locale(identifier: "en_US")
        let now = try #require(calendar.date(from: DateComponents(year: 2026, month: 12, day: 9, hour: 15)))
        func lastActive(_ components: DateComponents) throws -> String {
            chatHistoryLastActive(
                try #require(calendar.date(from: components)), now: now, calendar: calendar, locale: locale)
        }

        #expect(try lastActive(DateComponents(year: 2026, month: 12, day: 9, hour: 9, minute: 5)).hasPrefix("9:05"))
        #expect(try lastActive(DateComponents(year: 2026, month: 12, day: 8, hour: 23)) == "Yesterday")
        #expect(try lastActive(DateComponents(year: 2026, month: 12, day: 6, hour: 8)) == "Sunday")
        #expect(try lastActive(DateComponents(year: 2026, month: 12, day: 2, hour: 8)) == "Dec 2")
        #expect(try lastActive(DateComponents(year: 2025, month: 12, day: 20, hour: 8)) == "Dec 20, 2025")
    }
}
