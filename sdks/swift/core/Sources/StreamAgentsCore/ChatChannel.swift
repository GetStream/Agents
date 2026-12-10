import Foundation
import StreamCore

/// The messages of a Stream Chat channel as far as they are loaded, and what its live updates
/// carry: a value, so what a channel's answers and events mean is tested without a network.
struct ChannelState: Sendable {
    /// Oldest first, as the channel shows them: a thread's replies are not among them, and a
    /// message marked deleted is, as Stream lists it, for the feed to leave out.
    private(set) var messages: [ChannelMessage] = []
    /// Whether the oldest message loaded is the channel's first.
    private(set) var hasLoadedAllPrevious = false
    /// Each reply's thinking in full, from its live updates. A stored step keeps only its opening.
    private(set) var reasoning = LiveReasoning()

    /// Takes in the channel's newest messages, `page`, asked for `limit` at a time, as a channel
    /// reads them each time it is watched. What was loaded before them is kept when the page
    /// starts at a message already held, so a socket that opened again misses nothing: from that
    /// message on, the page is what the channel holds now, which leaves out what was deleted for
    /// good meanwhile. A page with no message held, after more than a page came meanwhile, starts
    /// over from it. A page shorter than `limit` is the whole channel.
    mutating func load(latest page: [ChannelMessage], limit: Int) {
        let shown = page.filter { !$0.isThreadReply }
        if page.count < limit {
            messages = shown
            hasLoadedAllPrevious = true
        } else if let first = shown.first, let held = messages.firstIndex(where: { $0.id == first.id }) {
            messages = Array(messages[..<held]) + shown
        } else {
            messages = shown
            hasLoadedAllPrevious = false
        }
    }

    /// Takes in the page before `oldest`, asked for `limit` at a time, saying whether it was
    /// taken. A page that no longer comes before the oldest message, as when the channel was read
    /// again meanwhile, is not.
    mutating func load(older page: [ChannelMessage], before oldest: String, limit: Int) -> Bool {
        guard messages.first?.id == oldest else { return false }
        let held = Set(messages.map(\.id))
        messages = page.filter { !$0.isThreadReply && !held.contains($0.id) } + messages
        hasLoadedAllPrevious = page.count < limit
        return true
    }

    /// Starts over, as after the channel was truncated.
    mutating func clear() {
        messages = []
        hasLoadedAllPrevious = false
    }

    /// Takes in one of the channel's events, saying whether what it shows changed. A new
    /// message joins the end; an update replaces the message, and carries the next window of a
    /// reply's thinking; a message deleted for good goes, and one marked deleted is replaced.
    mutating func apply(_ event: ChatEvent) -> Bool {
        guard let message = event.message else { return false }
        let held = messages.firstIndex { $0.id == message.id }
        switch event.type {
        case "message.new":
            guard !message.isThreadReply else { return false }
            if let held {
                messages[held] = message
            } else {
                messages.append(message)
            }
            return true
        case "message.updated":
            // Every update is read, as the channel's list could fold several into one, and each
            // carries its own window of the reply's thinking.
            let before = reasoning
            reasoning.read(message.custom, of: message.id)
            guard let held else { return reasoning != before }
            messages[held] = message
            return true
        case "message.deleted":
            guard let held else { return false }
            if event.isHardDelete {
                messages.remove(at: held)
            } else {
                messages[held] = message
            }
            return true
        default:
            return false
        }
    }
}

/// A Stream Chat channel watched over the user's `ChatConnection`: its newest messages, older ones
/// as they are asked for, and every change after.
///
/// One sequential read: what the connection says while the channel waits on Stream queues behind
/// it, so an update that arrives while a query is answered is applied after what the query says.
/// Each time the connection's socket opens again, the channel is watched with it and its newest
/// messages read again.
@MainActor
final class ChatChannel {
    let cid: ChannelID
    private let connection: ChatConnection
    private(set) var state = ChannelState()
    /// Told each time `state` changes.
    var changed: () -> Void = {}
    /// The socket the channel is watched over.
    private var watched = ""
    private var subscription: UUID?
    private var pump: Task<Void, Never>?

    /// How many messages a page holds, as Stream Chat's own channel loads them.
    static let pageSize = 25

    init(_ cid: ChannelID, on connection: ChatConnection) {
        self.cid = cid
        self.connection = connection
    }

    deinit {
        pump?.cancel()
        if let subscription {
            Task { @MainActor [connection] in connection.unsubscribe(subscription) }
        }
    }

    /// Watches the channel and reads its newest messages, then follows it. Throws what Stream
    /// refused it with.
    func start() async throws {
        let (subscription, signals) = connection.subscribe()
        self.subscription = subscription
        do {
            try await watch(try await connection.connected())
        } catch {
            connection.unsubscribe(subscription)
            self.subscription = nil
            throw error
        }
        pump = Task { [weak self] in
            for await signal in signals {
                // Weakly, and only while a signal is handled, so a channel nobody holds stops, even
                // while it waits to ask Stream again.
                guard let socket = self?.handle(signal) else { continue }
                var retries = DefaultRetryStrategy()
                while let wait = await self?.watch(again: socket, &retries) {
                    try? await Task.sleep(nanoseconds: UInt64(wait * 1_000_000_000))
                }
            }
        }
    }

    /// Loads the page of messages before the oldest one loaded.
    func loadOlderMessages() async throws {
        guard !state.hasLoadedAllPrevious, let oldest = state.messages.first?.id else { return }
        let page = try await connection.query(
            cid,
            [
                "state": true, "watch": false, "presence": false,
                "messages": ["limit": .number(Double(Self.pageSize)), "id_lt": .string(oldest)],
            ])
        if state.load(older: page, before: oldest, limit: Self.pageSize) {
            changed()
        }
    }

    /// Takes in what the connection says, answering the socket the channel is to be watched with
    /// again, if it is: one that opened since, or the same one after the channel was truncated.
    private func handle(_ signal: ChatConnection.Signal) -> String? {
        switch signal {
        case .connected(let id):
            return id == watched ? nil : id
        case .event(let event):
            guard event.cid == cid.rawValue else { return nil }
            if event.type == "channel.truncated" {
                state.clear()
                changed()
                return watched
            }
            if state.apply(event) {
                changed()
            }
            return nil
        }
    }

    /// Watches the channel with the socket `id` and reads its newest messages, as `watch`,
    /// answering how long to wait before asking again when Stream failed it, or nil once it is
    /// watched, the socket is gone, or Stream refused it for good.
    private func watch(again id: String, _ retries: inout DefaultRetryStrategy) async -> TimeInterval? {
        guard connection.connectionID == id else { return nil }
        do {
            try await watch(id)
            return nil
        } catch AgentsError.http(let failure) where failure.isRefusal {
            return nil
        } catch {
            return connection.connectionID == id ? retries.getDelayAfterTheFailure() : nil
        }
    }

    /// Watches the channel with the socket `id`, reading its newest messages.
    private func watch(_ id: String) async throws {
        let page = try await connection.query(
            cid,
            ["watch": true, "state": true, "presence": false, "messages": ["limit": .number(Double(Self.pageSize))]],
            connectionID: id)
        watched = id
        state.load(latest: page, limit: Self.pageSize)
        changed()
    }
}
