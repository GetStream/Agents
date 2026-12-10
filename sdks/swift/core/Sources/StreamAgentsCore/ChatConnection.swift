import Foundation
import StreamCore

/// The user's one connection to Stream Chat, which every session's channel is watched over and
/// read through: what this SDK needs of Stream Chat, and nothing more. No local store and no
/// offline queue: a channel reads its newest messages again whenever its socket opens again.
///
/// `Backend.shared` builds one per key and user, connected as the user `setUser` named with
/// their token, and disconnects it when they sign out or another user is set.
///
/// Its socket (`ChatSocket`) is opened again whenever it drops, as `AgentSession` opens its own:
/// StreamCore's `DefaultRetryStrategy` between attempts, started over once a socket stayed open
/// `Reconnection.steadyAfter`, and `Recovery` letting it go when the network goes or the app's
/// time in the background runs out, holding attempts until either comes back. A token Stream
/// says has expired is renewed once and tried again; any other refusal stops it, until a channel
/// next asks for it.
@MainActor
final class ChatConnection {
    /// What a channel following the connection hears, in order.
    enum Signal: Sendable {
        /// A socket opened, under this id: every channel is watched again with it, since a watch
        /// is the connection's, and what it missed meanwhile read.
        case connected(String)
        case event(ChatEvent)
    }

    let user: User
    private let backend: Backend
    private let socket: ChatSocket
    private let reconnection: Reconnection
    /// The token the socket and every request go with, renewed when Stream says it expired.
    private var token: String
    private var lifecycle = Lifecycle.idle
    private var subscribers: [UUID: AsyncStream<Signal>.Continuation] = [:]
    /// Waiting for the socket to open, as a channel does before it is watched, each until it is
    /// cancelled.
    private var waiting: [UUID: CheckedContinuation<String, any Error>] = [:]
    private var recovery: Recovery?
    /// The waits between attempts to open the socket again, kept from one drop to the next.
    private var retries: (any RetryStrategy)?
    /// When the socket followed opened, as uptime.
    private var openedAt: TimeInterval = 0

    private enum Lifecycle {
        case idle
        case connecting(attempt: UUID)
        case connected(attempt: UUID, connectionID: String, opening: Int, pump: Task<Void, Never>)
        /// The socket dropped, and is being opened again.
        case reconnecting(attempt: UUID, retrying: Task<Void, Never>)
        /// Stream refused it for good. The next channel to ask for it opens it again.
        case failed(AgentsError)
        /// `disconnect()` ran: it is never opened again.
        case disconnected
    }

    private init(
        backend: Backend, credentials: StreamCredentials, reconnection: Reconnection, health: ChatSocket.Health
    ) {
        self.backend = backend
        user = credentials.user
        token = credentials.token
        self.reconnection = reconnection
        var components = URLComponents(url: backend.chatURL, resolvingAgainstBaseURL: false)!
        components.scheme = components.scheme == "http" ? "ws" : "wss"
        components.path += "/api/v2/connect"
        components.queryItems = [
            URLQueryItem(name: "api_key", value: credentials.apiKey),
            URLQueryItem(name: "stream-auth-type", value: "jwt"),
        ]
        socket = ChatSocket(
            url: components.url!, headers: ["X-Stream-Client": Backend.client], urlSession: backend.urlSession,
            health: health)
    }

    /// A connection as `credentials` name, once its socket is open. Throws what Stream refused it
    /// with.
    static func open(
        _ backend: Backend, _ credentials: StreamCredentials, reconnection: Reconnection = Reconnection(),
        health: ChatSocket.Health = ChatSocket.Health()
    ) async throws -> ChatConnection {
        let connection = ChatConnection(
            backend: backend, credentials: credentials, reconnection: reconnection, health: health)
        try await connection.start()
        return connection
    }

    /// Nothing holds it any more, so nothing else would close its socket.
    deinit {
        switch lifecycle {
        case .connected(_, _, _, let pump): pump.cancel()
        case .reconnecting(_, let retrying): retrying.cancel()
        default: break
        }
        subscribers.values.forEach { $0.finish() }
        Task { [socket] in await socket.close() }
    }

    /// The id of the socket open now, or nil while there is none.
    var connectionID: String? {
        guard case .connected(_, let id, _, _) = lifecycle else { return nil }
        return id
    }

    /// What Stream refused the connection with for good, until a channel next asks for it.
    var failure: AgentsError? {
        guard case .failed(let failure) = lifecycle else { return nil }
        return failure
    }

    /// The id of the open socket, once there is one, waiting while it opens, which may be until
    /// the network or the app comes back, or the caller is cancelled. A connection Stream refused
    /// for good is opened again; one disconnected throws.
    func connected() async throws -> String {
        switch lifecycle {
        case .connected(_, let id, _, _):
            return id
        case .disconnected:
            throw Self.disconnected
        case .idle, .failed:
            return try await start()
        case .connecting, .reconnecting:
            let waiter = UUID()
            return try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { waiting[waiter] = $0 }
            } onCancel: {
                Task { @MainActor [weak self] in
                    self?.waiting.removeValue(forKey: waiter)?.resume(throwing: CancellationError())
                }
            }
        }
    }

    /// What the connection hears from here on, until `unsubscribe` or `disconnect`. Every channel
    /// follows it in one sequential read, so what it hears while it waits on Stream queues behind.
    func subscribe() -> (id: UUID, signals: AsyncStream<Signal>) {
        // Unbounded, as the socket's own stream: a channel reads its signals one by one, and a
        // query it waits on holds them up only as long as Stream takes to answer it.
        let (signals, continuation) = AsyncStream.makeStream(of: Signal.self, bufferingPolicy: .unbounded)
        let id = UUID()
        if case .disconnected = lifecycle {
            continuation.finish()
        } else {
            subscribers[id] = continuation
        }
        return (id, signals)
    }

    func unsubscribe(_ id: UUID) {
        subscribers.removeValue(forKey: id)?.finish()
    }

    /// Asks for channel `cid` (`POST /api/v2/chat/channels/{type}/{id}/query`), with `body` and,
    /// to watch it, the connection it is watched over. A token Stream says has expired is
    /// renewed, and the query asked once more.
    func query(_ cid: ChannelID, _ body: [String: RawJSON], connectionID: String? = nil) async throws -> [ChannelMessage] {
        var components = URLComponents(url: backend.chatURL, resolvingAgainstBaseURL: false)!
        components.percentEncodedPath +=
            "/api/v2/chat/channels/\(Self.segment(cid.type))/\(Self.segment(cid.id))/query"
        components.queryItems =
            [URLQueryItem(name: "api_key", value: backend.apiKey)]
            + (connectionID.map { [URLQueryItem(name: "connection_id", value: $0)] } ?? [])
        var request = URLRequest(url: components.url!)
        request.httpMethod = "POST"
        request.httpBody = try JSONEncoder().encode(body)
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("jwt", forHTTPHeaderField: "Stream-Auth-Type")
        request.setValue(Backend.client, forHTTPHeaderField: "X-Stream-Client")
        var renewed = false
        while true {
            let sent = token
            request.setValue(sent, forHTTPHeaderField: "Authorization")
            let data: Data
            let response: URLResponse
            do {
                (data, response) = try await backend.urlSession.data(for: request)
            } catch where Task.isCancelled {
                throw CancellationError()
            } catch {
                throw AgentsError.transport(error)
            }
            guard let response = response as? HTTPURLResponse else {
                throw AgentsError.unreadable("Stream Chat did not answer over HTTP")
            }
            if (200..<300).contains(response.statusCode) {
                return try ChannelMessage.page(data)
            }
            let fields = (try? JSONDecoder().decode([String: RawJSON].self, from: data.prefix(maximumFailureBody))) ?? [:]
            let failure =
                fields["message"] != nil
                ? HTTPFailure(
                    streamChat: fields, status: response.statusCode,
                    requestID: response.value(forHTTPHeaderField: "X-Request-Id") ?? "")
                : HTTPFailure(response, body: data.prefix(maximumFailureBody))
            guard failure.code == HTTPFailure.expiredToken, !renewed else { throw AgentsError.http(failure) }
            renewed = true
            try await renew(after: sent)
        }
    }

    /// Closes the socket for good and ends every channel's signals. Nothing is opened again.
    func disconnect() async {
        switch lifecycle {
        case .connected(_, _, _, let pump): pump.cancel()
        case .reconnecting(_, let retrying): retrying.cancel()
        default: break
        }
        lifecycle = .disconnected
        recovery?.stop()
        recovery = nil
        settle(.failure(Self.disconnected))
        for subscriber in subscribers.values {
            subscriber.finish()
        }
        subscribers = [:]
        await socket.close()
    }

    private static let disconnected = AgentsError.socketClosed(code: 1000, reason: "the Stream Chat connection was closed")

    /// Opens the socket as the user, renewing a token Stream says has expired once, and starts
    /// following it. Throws what it was refused with.
    @discardableResult
    private func start() async throws -> String {
        // Watched from before the socket opens, so the app going to the background meanwhile is
        // not missed.
        if recovery == nil {
            recovery = Recovery(network: reconnection.network(), app: reconnection.app()) { [weak self] reason, _ in
                self?.lost(reason)
            }
        }
        let attempt = UUID()
        lifecycle = .connecting(attempt: attempt)
        var renewed = false
        while true {
            let sent = token
            do {
                let opened = try await socket.open(auth: authFrame())
                guard isCurrent(attempt) else { throw Self.disconnected }
                follow(opened, attempt)
                return opened.connectionID
            } catch AgentsError.http(let failure)
                where failure.code == HTTPFailure.expiredToken && !renewed && isCurrent(attempt)
            {
                renewed = true
                do {
                    try await renew(after: sent)
                } catch {
                    fail(attempt, error)
                    throw error
                }
            } catch {
                fail(attempt, error)
                throw error
            }
        }
    }

    /// The first frame of every socket: the token and who the user is. What Stream Chat's own
    /// client sends, `user_details` upserting the user as it connects.
    private func authFrame() throws -> Data {
        try JSONEncoder().encode(
            WSAuthMessageRequest(
                products: ["chat"], token: token,
                userDetails: ConnectUserDetailsRequest(
                    id: user.id, image: user.imageURL?.absoluteString, name: user.originalName)))
    }

    /// Takes a fresh token after `refused` expired: the one the backend holds when it was renewed
    /// since, as by a request to the router, or else a new one from the app's provider.
    private func renew(after refused: String) async throws {
        guard token == refused else { return }
        _ = backend.identity.expire(refused, sentFor: user.id)
        let credentials = try await backend.streamCredentials()
        guard credentials.user.id == user.id else {
            throw AgentsError.configuration("\(user.id) signed out, so their Stream Chat connection is over")
        }
        token = credentials.token
    }

    /// Hands every channel what the socket of `attempt` carries, and opens it again if it drops.
    private func follow(
        _ opened: (connectionID: String, opening: Int, events: AsyncThrowingStream<ChatEvent, any Error>),
        _ attempt: UUID
    ) {
        let pump = Task { [weak self] in
            do {
                for try await event in opened.events {
                    // Weakly, so a connection nobody holds stops rather than keeping itself alive.
                    guard let self, self.isCurrent(attempt) else { return }
                    self.broadcast(.event(event))
                }
            } catch {
                self?.reconnect(attempt)
            }
        }
        lifecycle = .connected(attempt: attempt, connectionID: opened.connectionID, opening: opened.opening, pump: pump)
        openedAt = ProcessInfo.processInfo.systemUptime
        settle(.success(opened.connectionID))
        broadcast(.connected(opened.connectionID))
        letGoIfAway()
    }

    /// The socket of `dropped` went: it is opened again until it opens, Stream refuses it for
    /// good, or the connection is disconnected. The waits between attempts grow, cut short when
    /// the network or the app comes back, and no attempt is made while either is gone.
    private func reconnect(_ dropped: UUID) {
        guard isCurrent(dropped) else { return }
        if retries == nil {
            retries = reconnection.retries()
        }
        // A socket that stayed open a while was working, so this reconnect starts over from no
        // failures, at once. One dropped soon after it opened is one more failure.
        if ProcessInfo.processInfo.systemUptime - openedAt >= reconnection.steadyAfter {
            retries?.resetConsecutiveFailures()
        }
        let attempt = UUID()
        let recovery = recovery
        // Isolated to the main actor as this is, so it runs only once `lifecycle` names it.
        let retrying = Task { [weak self] in
            var renewed = false
            while !Task.isCancelled {
                await recovery?.pause(self?.retries?.getDelayAfterTheFailure() ?? 0)
                while !Task.isCancelled, self?.mayTry == false {
                    await recovery?.pause(nil)
                }
                guard let self, self.isCurrent(attempt) else { return }
                if await self.reopen(attempt, renewed: &renewed) { return }
            }
        }
        lifecycle = .reconnecting(attempt: attempt, retrying: retrying)
    }

    /// One attempt at opening the socket of `attempt` again, saying whether reconnecting is over:
    /// it opened, Stream refused it for good, or the connection was disconnected. An expired token
    /// is renewed and tried once more; anything else is tried again after a wait.
    private func reopen(_ attempt: UUID, renewed: inout Bool) async -> Bool {
        let sent = token
        do {
            let opened = try await socket.open(auth: authFrame())
            guard isCurrent(attempt) else { return true }
            follow(opened, attempt)
            return true
        } catch AgentsError.http(let failure) where failure.isRefusal {
            guard isCurrent(attempt) else { return true }
            guard failure.code == HTTPFailure.expiredToken, !renewed else {
                fail(attempt, AgentsError.http(failure))
                return true
            }
            do {
                try await renew(after: sent)
                // Only once renewed: a token the app could not give is asked for again next time.
                renewed = true
            } catch AgentsError.configuration(let problem) {
                // Nobody to act for any more: no attempt would get through.
                fail(attempt, AgentsError.configuration(problem))
                return true
            } catch {
                // The app could not give a token, such as with no network: tried again.
            }
            return !isCurrent(attempt)
        } catch {
            return !isCurrent(attempt)
        }
    }

    /// Stream refused the socket of `attempt` for good.
    private func fail(_ attempt: UUID, _ error: any Error) {
        guard isCurrent(attempt) else { return }
        let failure = AgentsError(reporting: error) ?? Self.disconnected
        lifecycle = .failed(failure)
        settle(.failure(failure))
    }

    private func settle(_ result: Result<String, any Error>) {
        let waiting = waiting
        self.waiting = [:]
        for waiter in waiting.values {
            waiter.resume(with: result)
        }
    }

    private func broadcast(_ signal: Signal) {
        for subscriber in subscribers.values {
            subscriber.yield(signal)
        }
    }

    /// The socket can carry nothing more, as `Recovery` says, so it is let go, and opened again
    /// once it can be.
    private func lost(_ reason: String) {
        guard case .connected(_, _, let opening, _) = lifecycle else { return }
        Task { [socket] in await socket.drop(opening, because: reason) }
    }

    /// A socket that opened while the app was in the background with no time left is let go at
    /// once, and opened again when the app comes back.
    private func letGoIfAway() {
        guard let recovery, recovery.isAway, !recovery.hasTime else { return }
        lost("the app is in the background")
    }

    /// Whether an attempt to open the socket again could get through: not with the network gone,
    /// nor in the background, where iOS is about to suspend the app.
    private var mayTry: Bool {
        guard let recovery else { return true }
        return !recovery.isOffline && !recovery.isAway
    }

    private func isCurrent(_ attempt: UUID) -> Bool {
        switch lifecycle {
        case .connecting(let current), .connected(let current, _, _, _), .reconnecting(let current, _):
            current == attempt
        case .idle, .failed, .disconnected:
            false
        }
    }

    /// A path segment as Stream reads it: anything but letters, digits, `-` and `_` escaped.
    private static func segment(_ text: String) -> String {
        text.addingPercentEncoding(withAllowedCharacters: segmentCharacters) ?? text
    }

    private static let segmentCharacters = CharacterSet(
        charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_")
}
