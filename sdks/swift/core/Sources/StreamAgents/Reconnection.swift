import Combine
import Foundation
import StreamCore

/// How `AgentSession` opens a text session's socket again after it dropped: StreamCore's waits
/// between attempts, the ones Stream Chat and Video wait, and the network monitor that cuts a
/// wait short. Tests shorten the waits and stand in for the network.
struct Reconnection: Sendable {
    var retries: any RetryStrategy = DefaultRetryStrategy()
    var network: @Sendable () -> any InternetConnectionMonitor = { InternetConnection.Monitor() }
}

/// Cuts a wait between two attempts to reconnect short when another is likely to get through:
/// the network came back, or the app came back to the foreground, where iOS lets a socket open
/// again. Watched only while a socket is being reconnected, and `stop()` stops watching.
@MainActor
final class Wake {
    private let sleeping = AllocatedUnfairLock<Task<Void, Never>?>(nil)
    /// Its own notification center, so what it says is heard by nothing else: Stream Chat's
    /// recovery reconnects its socket on what its own monitor posts on the default one.
    private let internet: InternetConnection
    private let app = IOSBackgroundTaskScheduler()
    private var watching: AnyCancellable?

    init(network: any InternetConnectionMonitor) {
        internet = InternetConnection(notificationCenter: NotificationCenter(), monitor: network)
        let wake: @Sendable () -> Void = { [sleeping] in sleeping.withLock { $0 }?.cancel() }
        watching = Self.watch(internet, waking: wake)
        app.startListeningForAppStateUpdates(onEnteringBackground: { @Sendable in }, onEnteringForeground: wake)
    }

    /// Calls `wake` each time the network comes back. Nonisolated, so none of its closures is
    /// isolated to the main actor: the monitor reports on a queue of its own.
    private nonisolated static func watch(
        _ internet: InternetConnection, waking wake: @escaping @Sendable () -> Void
    ) -> AnyCancellable {
        internet.$status.map(\.isAvailable).removeDuplicates().dropFirst().filter { $0 }.sink { _ in wake() }
    }

    /// Waits `delay`, or until woken, or cancelled.
    func pause(_ delay: TimeInterval) async {
        guard delay > 0 else { return }
        let nap = Task<Void, Never> { _ = try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000)) }
        sleeping.withLock { $0 = nap }
        await withTaskCancellationHandler { await nap.value } onCancel: { nap.cancel() }
        sleeping.withLock { $0 = nil }
    }

    func stop() {
        watching?.cancel()
        app.stopListeningForAppStateUpdates()
    }
}
