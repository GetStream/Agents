import Combine
import Foundation
import StreamCore

/// How `AgentSession` keeps a text session's socket: StreamCore's waits between attempts to open
/// it again, the ones Stream Chat and Video wait, and the network and app state that drop it or
/// cut a wait short. Tests shorten the waits and stand in for the network and the app.
struct Reconnection: Sendable {
    /// The waits between attempts, one strategy for the session: its failures are counted across
    /// reconnects, and started over once a socket stayed open `steadyAfter`.
    var retries: @Sendable () -> any RetryStrategy = { DefaultRetryStrategy() }
    /// How long a socket stays open to count as having worked, so the next reconnect after it
    /// starts at once: one healthcheck interval. A socket the router closed sooner is one more
    /// failure, and the wait before the next attempt grows.
    var steadyAfter: TimeInterval = 10
    var network: @Sendable () -> any InternetConnectionMonitor = { InternetConnection.Monitor() }
    var app: @Sendable () -> any BackgroundTaskScheduler = { IOSBackgroundTaskScheduler() }
    /// How long after it was asked a question the router interrupted is still asked again: one
    /// asked longer ago, such as before the phone was put away, is no longer waited on.
    var askAgainWithin: TimeInterval = 5 * 60
}

/// Watches what decides whether a text session's socket can carry anything, for as long as the
/// session is followed, as StreamCore's `DefaultConnectionRecoveryHandler` does for Stream Chat:
///
/// - The network going: the socket is lost, said through `lost`, rather than left to read on a
///   connection nothing will come over.
/// - The app going to the background: the socket is kept for one background task, so a reply in
///   flight or a tool running can finish, and lost when its time runs out, or at once when iOS
///   gives none, so the router hears it go rather than timing it out. StreamCore ends the task
///   before it says the time ran out, so iOS may suspend the app first; the socket is then lost
///   when the app comes back.
/// - Either coming back: a wait between attempts to reconnect is cut short.
@MainActor
final class Recovery {
    /// Whether the network is gone: the monitor's reading changed to none, and has not changed
    /// back. A first reading of none is not believed, as when a router on this device can still
    /// be reached, and neither is not knowing yet.
    private(set) var isOffline = false
    /// Whether the app is in the background: from when it went until it is active again.
    private(set) var isAway = false
    /// Whether iOS gave the app time in the background that has not run out.
    private(set) var hasTime = false
    /// Its own notification center, so what it says is heard by nothing else: Stream Chat's
    /// recovery reconnects its socket on what its own monitor posts on the default one. Let go
    /// on `stop()`, which is what stops the monitor.
    private var internet: InternetConnection?
    private let app: any BackgroundTaskScheduler
    private let lost: @MainActor (_ reason: String, _ inBackground: Bool) -> Void
    private var watching: AnyCancellable?
    private var status = InternetConnectionStatus.unknown
    private var nap: Task<Void, Never>?

    /// `lost` is told why the socket can carry nothing more, and whether it is for the app being
    /// in the background, which a session on a call outlasts.
    init(
        network: any InternetConnectionMonitor, app: any BackgroundTaskScheduler,
        lost: @escaping @MainActor (_ reason: String, _ inBackground: Bool) -> Void
    ) {
        let internet = InternetConnection(notificationCenter: NotificationCenter(), monitor: network)
        self.internet = internet
        self.app = app
        self.lost = lost
        watching = Self.watch(internet, for: self)
        let (away, back) = Self.appState(for: self)
        app.startListeningForAppStateUpdates(onEnteringBackground: away, onEnteringForeground: back)
    }

    deinit {
        app.endTask()
        app.stopListeningForAppStateUpdates()
    }

    /// Waits `delay`, or until woken by the network or the app coming back, or cancelled. Nil
    /// waits until woken.
    func pause(_ delay: TimeInterval?) async {
        if let delay, delay <= 0 { return }
        let nanoseconds = UInt64((delay ?? 24 * 60 * 60) * 1_000_000_000)
        let nap = Task<Void, Never> { _ = try? await Task.sleep(nanoseconds: nanoseconds) }
        self.nap = nap
        await withTaskCancellationHandler { await nap.value } onCancel: { nap.cancel() }
        if self.nap == nap {
            self.nap = nil
        }
    }

    /// Stops watching, lets the monitor go, and ends a background task still running: one left
    /// running past its time gets the app killed.
    func stop() {
        watching?.cancel()
        watching = nil
        internet = nil
        hasTime = false
        app.endTask()
        app.stopListeningForAppStateUpdates()
    }

    private func network(_ now: InternetConnectionStatus) {
        let was = status
        status = now
        if now == .unavailable, was.isAvailable {
            isOffline = true
            lost("the network went away", false)
        } else if now.isAvailable {
            isOffline = false
            if was == .unavailable {
                nap?.cancel()
            }
        }
    }

    private func wentAway() {
        isAway = true
        let began = app.beginTask { [weak self] in
            guard let self, self.isAway else { return }
            self.hasTime = false
            self.lost("the app's time in the background ran out", true)
        }
        hasTime = began
        if !began {
            lost("the app went to the background", true)
        }
    }

    private func cameBack() {
        isAway = false
        hasTime = false
        app.endTask()
        nap?.cancel()
    }

    /// Hands the monitor's readings to `recovery` on the main queue, in the order it took them.
    /// Nonisolated, so none of its closures is isolated to the main actor: the monitor reports on
    /// a queue of its own, and a closure isolated to the main actor traps there.
    private nonisolated static func watch(_ internet: InternetConnection, for recovery: Recovery) -> AnyCancellable {
        internet.$status
            .receive(on: DispatchQueue.main)
            .sink { [weak recovery] status in
                MainActor.assumeIsolated { recovery?.network(status) }
            }
    }

    /// The app's going to the background and coming back, handed to `recovery` on the main queue.
    /// Nonisolated for the same reason as `watch`.
    private nonisolated static func appState(
        for recovery: Recovery
    ) -> (away: @Sendable () -> Void, back: @Sendable () -> Void) {
        (
            away: { [weak recovery] in
                DispatchQueue.main.async { MainActor.assumeIsolated { recovery?.wentAway() } }
            },
            back: { [weak recovery] in
                DispatchQueue.main.async { MainActor.assumeIsolated { recovery?.cameBack() } }
            }
        )
    }
}
