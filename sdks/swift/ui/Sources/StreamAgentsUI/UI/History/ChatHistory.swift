//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Combine
import Foundation
import StreamCore

/// The person's conversations with an agent, most recently active first, and the one open beside
/// them: what ``ChatHistoryDrawer`` shows.
///
/// It reads the conversations a page at a time with `Sessions.query`, and makes the
/// ``AgentSessionState`` of the one open. A new chat opens its session with its first question, so
/// one opened and left adds nothing to the list. One picked from the list is followed again by its
/// id and shows what was said at once; one that ended carries on when it is next asked something.
/// The conversation left is detached, not ended, so a reply still being written finishes. Keep it
/// for as long as the screen shows, such as in a `@StateObject`.
///
/// ```swift
/// @StateObject var history = ChatHistory(sessions: agents.agent("support").sessions)
/// ```
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public final class ChatHistory: ObservableObject {
    /// The conversations read so far, most recently active first. Only those kept in a channel
    /// are listed, since only those can be opened again.
    @Published public private(set) var conversations: [Session] = []
    /// Whether the router has conversations after the last one read: `loadMore()`.
    @Published public private(set) var hasMore = false
    /// Whether a page is being read.
    @Published public private(set) var isLoading = false
    /// Why the last page could not be read, or nil. `retry()` reads it again.
    @Published public private(set) var failure: AgentsError?
    /// The conversation open.
    @Published public private(set) var conversation: AgentSessionState
    /// The session of the conversation open, or nil for a new chat that has none yet.
    @Published public private(set) var selectedID: String?
    /// Whether ``ChatHistoryDrawer`` shows the list. ``ChatHistoryButton`` opens it.
    @Published public var isShown = false
    /// Whether a page has been read, so an empty list is known to be empty.
    @Published private(set) var hasRead = false
    /// The first question of each conversation the router has not titled, by session id. Empty
    /// for one that has none.
    @Published private var questions: [String: String] = [:]

    private let query: @MainActor (_ cursor: String?) async throws -> Page<Session>?
    private let firstQuestion: (@Sendable (_ sessionID: String) async throws -> String)?
    private let makeConversation: @MainActor (_ sessionID: String?) -> AgentSessionState
    /// Where the next page starts, or nil after the last.
    private var cursor: String?
    /// How many times the list was read from the start, so a page asked for before the latest
    /// reload is not shown.
    private var reads = 0
    /// Whether the read that failed was of a next page.
    private var failedReadingMore = false
    private var following: AnyCancellable?

    /// - Parameters:
    ///   - sessions: Where the conversations are listed and opened, such as
    ///     `agents.agent("support").sessions`.
    ///   - options: What a new chat's session opens with. Its `tools` also answer the calls of a
    ///     conversation opened again from the list.
    ///   - signIn: Opens a connector's sign-in page, as in ``AgentSessionState/create(closeOnDispose:startsImmediately:signIn:createSession:)``.
    public convenience init(
        sessions: Sessions,
        options: SessionOptions = SessionOptions(),
        signIn: (@MainActor (URL) async throws -> Bool)? = nil
    ) {
        self.init(
            query: { cursor in try await sessions.query(cursor: cursor) },
            firstQuestion: { id in
                // A turn the agent started, such as a greeting, asks nothing.
                try await sessions.responses(id).list(limit: 5).items.first { !$0.said.isEmpty }?.said ?? ""
            },
            makeConversation: { id in
                guard let id else {
                    return .create(closeOnDispose: false, startsImmediately: false, signIn: signIn) {
                        try await sessions.create(options)
                    }
                }
                return .create(closeOnDispose: false, signIn: signIn) {
                    // Comes back before the socket opens, which takes seconds for a conversation
                    // that ended, so its messages show meanwhile.
                    let session = try await sessions.attach(id, tools: options.tools, start: false)
                    Task { await session.start() }
                    return session
                }
            },
            selectedID: nil
        )
    }

    private init(
        query: @escaping @MainActor (String?) async throws -> Page<Session>?,
        firstQuestion: (@Sendable (String) async throws -> String)?,
        makeConversation: @escaping @MainActor (String?) -> AgentSessionState,
        selectedID: String?
    ) {
        self.query = query
        self.firstQuestion = firstQuestion
        self.makeConversation = makeConversation
        self.selectedID = selectedID
        conversation = makeConversation(selectedID)
        follow(conversation)
    }

    /// A history with no router behind it, for SwiftUI previews and UI tests: it lists
    /// `conversations`, and the one `selectedID` names is open, or a new chat when it is nil.
    public static func preview(
        conversations: [Session] = PreviewHistory.conversations,
        selectedID: String? = PreviewHistory.conversations.first?.id,
        isShown: Bool = false
    ) -> ChatHistory {
        let history = ChatHistory(
            query: { _ in nil },
            firstQuestion: nil,
            makeConversation: { id in id == nil ? .preview(messages: []) : .preview() },
            selectedID: selectedID
        )
        history.conversations = conversations
        history.questions = PreviewHistory.questions
        history.hasRead = true
        history.isShown = isShown
        return history
    }

    /// Reads the conversations again from the most recent.
    public func reload() async {
        reads += 1
        await read(after: nil, keeping: [], reading: reads)
        await readQuestions(of: conversations)
    }

    /// Reads the next page, unless there is none or a page is being read.
    public func loadMore() async {
        guard hasMore, !isLoading else { return }
        await read(after: cursor, keeping: conversations, reading: reads)
        await readQuestions(of: conversations)
    }

    /// Reads again what could not be read.
    public func retry() async {
        if failedReadingMore {
            await loadMore()
        } else {
            await reload()
        }
    }

    /// Opens `session`'s conversation in place of the one open.
    public func open(_ session: Session) {
        guard session.id != selectedID else { return }
        show(makeConversation(session.id), selecting: session.id)
    }

    /// Starts a new chat in place of the one open.
    public func startNewChat() {
        show(makeConversation(nil), selecting: nil)
    }

    /// What a conversation is called in the list: the router's title, or until it gives one, what
    /// the person first asked.
    public func title(of session: Session) -> String {
        if !session.title.isEmpty { return session.title }
        if let question = questions[session.id], !question.isEmpty { return question }
        return L10n.ChatHistory.untitled
    }

    /// Reads pages from `start` until one adds a conversation not listed, so a page of only
    /// conversations that can't be opened doesn't end the list early.
    private func read(after start: String?, keeping kept: [Session], reading: Int) async {
        isLoading = true
        failure = nil
        defer {
            if reading == reads { isLoading = false }
        }
        var cursor = start
        var listed = kept
        var seen = Set(kept.map(\.id))
        do {
            repeat {
                guard let page = try await query(cursor) else { return }
                guard reading == reads else { return }
                let added = page.items.filter { !$0.conversationID.isEmpty && seen.insert($0.id).inserted }
                listed += added
                cursor = page.hasMore ? page.nextCursor : nil
                if !added.isEmpty { break }
            } while cursor != nil
        } catch {
            guard reading == reads, let failure = AgentsError(reporting: error) else { return }
            self.failure = failure
            failedReadingMore = start != nil
            return
        }
        conversations = listed
        self.cursor = cursor
        hasMore = cursor != nil
        hasRead = true
    }

    /// Reads what each untitled conversation was first asked. One that can't be read keeps the
    /// name ``title(of:)`` gives it, and is read again with the next page.
    private func readQuestions(of sessions: [Session]) async {
        guard let firstQuestion else { return }
        let untitled = sessions.filter { $0.title.isEmpty && questions[$0.id] == nil }.map(\.id)
        guard !untitled.isEmpty else { return }
        let found = await withTaskGroup(of: (String, String?).self) { group in
            for id in untitled {
                group.addTask { (id, try? await firstQuestion(id)) }
            }
            var found: [String: String] = [:]
            for await (id, question) in group {
                found[id] = question
            }
            return found
        }
        questions.merge(found) { _, new in new }
    }

    private func show(_ state: AgentSessionState, selecting id: String?) {
        let left = conversation
        conversation = state
        selectedID = id
        follow(state)
        Task { await left.close() }
    }

    /// Marks a new chat's session once its first question opened it. The conversation stays the
    /// same, so the screen showing it is not made again.
    private func follow(_ state: AgentSessionState) {
        following = state.$session.sink { [weak self] session in
            MainActor.assumeIsolated {
                guard let id = session?.session.id else { return }
                self?.selectedID = id
            }
        }
    }
}

/// When a conversation was last active, as its row in ``ChatHistoryList`` says it: the time
/// today, then yesterday, the weekday within a week, and the date before that.
@available(iOS 15.0, macOS 12.0, *)
func chatHistoryLastActive(
    _ date: Date, now: Date = Date(), calendar: Calendar = .current, locale: Locale = .current
) -> String {
    let formatter = DateFormatter()
    formatter.calendar = calendar
    formatter.locale = locale
    formatter.timeZone = calendar.timeZone
    if calendar.isDate(date, inSameDayAs: now) {
        formatter.timeStyle = .short
        return formatter.string(from: date)
    }
    let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: date), to: calendar.startOfDay(for: now)).day ?? 0
    if days == 1 {
        formatter.dateStyle = .medium
        formatter.doesRelativeDateFormatting = true
        return formatter.string(from: date)
    }
    if days > 1, days < 7 {
        formatter.setLocalizedDateFormatFromTemplate("EEEE")
    } else if calendar.isDate(date, equalTo: now, toGranularity: .year) {
        formatter.setLocalizedDateFormatFromTemplate("MMMd")
    } else {
        formatter.setLocalizedDateFormatFromTemplate("yMMMd")
    }
    return formatter.string(from: date)
}

/// The conversations a preview lists unless told others.
@available(iOS 15.0, macOS 12.0, *)
@usableFromInline
package enum PreviewHistory {
    @usableFromInline
    package static let conversations: [Session] = {
        let now = Date()
        func ago(_ minutes: Double) -> Date { now.addingTimeInterval(-minutes * 60) }
        return [
            Session(id: "preview-1", title: "Show a conversation in SwiftUI", conversationID: "c1", createdAt: ago(40), lastResponseAt: ago(4)),
            Session(id: "preview-2", title: "Weekend in Ohrid", conversationID: "c2", createdAt: ago(300), lastResponseAt: ago(180)),
            Session(id: "preview-3", conversationID: "c3", createdAt: ago(1_500)),
            Session(id: "preview-4", title: "Contrast ratios for body text", conversationID: "c4", createdAt: ago(4_400), lastResponseAt: ago(4_300)),
            Session(id: "preview-5", title: "Order 1042 never arrived", conversationID: "c5", createdAt: ago(14_000), lastResponseAt: ago(13_900)),
            Session(id: "preview-6", title: "Empty states that help", conversationID: "c6", createdAt: ago(60_000), lastResponseAt: ago(59_000)),
        ]
    }()

    /// What the untitled one was first asked.
    static let questions = ["preview-3": "What should I cook tonight with leeks and feta?"]
}
