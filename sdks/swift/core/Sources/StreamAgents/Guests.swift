import Foundation
import StreamCore

/// Somewhere to keep a guest between launches.
///
/// Narrow on purpose, so an app can put it wherever it keeps things: the keychain,
/// `UserDefaults`, or `FileGuestStore`.
public protocol GuestStore: Sendable {
    func read() -> String?
    func write(_ value: String) throws
    func clear() throws
}

/// A guest kept in one file, such as `vision-agents-guest.json` in Application Support.
///
/// What it holds is a token scoped to one guest, so the app's own container is enough.
public struct FileGuestStore: GuestStore {
    public let url: URL

    public init(url: URL) {
        self.url = url
    }

    public func read() -> String? {
        try? String(contentsOf: url, encoding: .utf8)
    }

    public func write(_ value: String) throws {
        try FileManager.default.createDirectory(
            at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(value.utf8).write(to: url, options: .atomic)
    }

    public func clear() throws {
        do {
            try FileManager.default.removeItem(at: url)
        } catch CocoaError.fileNoSuchFile {
            // Nothing remembered is already forgotten.
        }
    }
}

/// What a device asking for a guest with no token is told when the router, or Stream's proxy in
/// front of it, admits no anonymous callers.
let anonymousGuestRefused =
    "this router admits no anonymous callers, so a device cannot mint its own guest: mint it "
    + "on your backend with the server SDK's guestUser and pass it to setUser"

/// Who a new guest is, for a transcript a person reads later.
public struct GuestOptions: Sendable {
    public var name: String?
    public var custom: [String: RawJSON]?
    /// Mint a new guest even if one is remembered. For a "not me" button: the person holding
    /// the phone is somebody else, and the remembered guest would hand them the last one's
    /// conversations.
    public var fresh: Bool

    public init(name: String? = nil, custom: [String: RawJSON]? = nil, fresh: Bool = false) {
        self.name = name
        self.custom = custom
        self.fresh = fresh
    }
}

extension Backend {
    /// Gets the remembered guest, or creates one.
    ///
    /// A remembered guest whose token has expired comes back with their id and the refresh
    /// secret they were last handed, which the router answers with the same guest and a fresh
    /// token. Without the secret, or with one already spent, the router mints somebody new,
    /// since a guest id is no proof of anything. Name and custom go along either way: a
    /// returning guest keeps their own, and a new one is given these. Whatever comes back
    /// replaces what was remembered, its next secret included.
    ///
    /// `refused` is a token the router refused: a remembered guest holding it is renewed whatever
    /// its expiry says, and one holding another was renewed since, so it is handed back. `since`
    /// is the count the guests were at when the guest was set, so a sign-out after that is seen
    /// even when the renewal starts after it.
    func guest(
        _ options: GuestOptions, store: (any GuestStore)?, refused: String? = nil, since: Int? = nil
    ) async throws -> Guest {
        // Taken before the store is read, so a sign-out at any point after it is seen.
        let generation = since ?? guests.generation
        let held = options.fresh ? nil : store?.read().flatMap(remembered)
        if let held, held.guest.token != refused, held.guest.expiresAt.map({ $0 > Date() }) ?? true {
            if let store { guests.remember(store, for: held.guest.id) }
            return held.guest
        }

        // An id with no secret proves nothing and is ignored, so it is only sent with one.
        let secret = held?.refreshSecret
        let body = GuestUserRequest(
            custom: options.custom, id: secret == nil ? nil : held?.guest.id, name: options.name,
            refreshSecret: secret)
        let minted: GuestUser
        if let secret {
            // A secret works once, and spending it again would be answered with somebody new, so
            // the renewal it already went to is waited for, or handed back, instead.
            minted = try await guests.renewing(with: secret) {
                try await call { try await $0.createGuestUser(guestUserRequest: body) }
            }
        } else {
            minted = try await call { try await $0.createGuestUser(guestUserRequest: body) }
        }
        if let store {
            // A renewal for a refused token is for whoever the store held when it began, so it
            // writes nothing once they were signed out, even when it found the store already empty.
            try guests.write(
                remembering(minted), to: store, renewing: secret != nil || refused != nil ? generation : nil,
                somebodyNew: secret == nil)
            guests.remember(store, for: minted.id)
        }
        return Guest(minted)
    }

    /// Clears `store` and forgets every guest handed out, which is what signing a guest out is. A
    /// renewal of their token, still running or starting after this, writes nothing back, and
    /// what it was for fails. A store that fails to clear leaves a renewal as it was.
    func forgetGuest(_ store: any GuestStore) throws {
        // Counted before the store is cleared, so a renewal answered meanwhile is not written.
        let (before, counted) = guests.replaced()
        do {
            try store.clear()
        } catch {
            guests.restore(counted: counted, before: before)
            throw error
        }
        // Counted again, so a renewal that began while the store was being cleared is not written.
        guests.replaced()
        guests.forget()
        clearUser()
    }

    /// What `setUser` acts as a guest with: the token they came with, and once the router refused
    /// it, the one the store they came from is renewed to. A guest from no store keeps theirs.
    func token(for guest: Guest) -> FetchToken {
        let store = guests.store(of: guest.id)
        // A renewal is for the guest the store held when they were set, however late it starts.
        let since = guests.generation
        // The token handed out last, nil until the first is: asked again, it is the one refused.
        let handed = AllocatedUnfairLock<String?>(nil)
        return { [self] in
            guard let store, let refused = handed.withLock({ $0 }) else {
                handed.withLock { $0 = guest.token }
                return guest.token
            }
            let renewed = try await self.guest(GuestOptions(), store: store, refused: refused, since: since)
            guard renewed.id == guest.id else {
                throw AgentsError.configuration(
                    "guest \(guest.id) could not be renewed, so the router made another, \(renewed.id), "
                        + "which the store now holds: pass it to setUser")
            }
            handed.withLock { $0 = renewed.token }
            return renewed.token
        }
    }
}

/// Which store each guest this backend handed out came from, so their token can be renewed
/// through it, what each refresh secret was spent on, and the count the guests are at.
final class Guests: Sendable {
    private struct State {
        var stores: [String: any GuestStore] = [:]
        /// By the secret spent. Kept once it succeeded: a caller that read the secret before the
        /// store was written gets what it was spent on rather than spending it again.
        var renewals: [String: Task<GuestUser, any Error>] = [:]
        /// A new count each time a store is cleared or handed somebody new here. One for every
        /// store of this backend, since a store need not be an object with an identity to count.
        var generation = 0
        /// The last count handed out, so none is handed out twice.
        var counted = 0
    }

    private let state = AllocatedUnfairLock(State())

    /// The count the guests are at. A renewal that began at another writes nothing back, since
    /// the guest it renews is no longer the one held.
    var generation: Int { state.withLock { $0.generation } }

    /// Counts a store as cleared or handed somebody new, before either happens, and answers the
    /// count it replaced and the new one.
    @discardableResult
    func replaced() -> (before: Int, counted: Int) {
        state.withLock {
            let before = $0.generation
            $0.counted += 1
            $0.generation = $0.counted
            return (before, $0.counted)
        }
    }

    /// Takes back `counted`, which `replaced` answered for a clear that failed, putting `before`
    /// back, unless the guests were counted again since. `counted` is never handed out again,
    /// so a later clear is not mistaken for this one. A renewal that began at `counted`, while
    /// the clear was failing, still throws.
    func restore(counted: Int, before: Int) {
        state.withLock { if $0.generation == counted { $0.generation = before } }
    }

    /// Writes `value` to `store`. A renewal that began at `renewing` throws instead once the
    /// guests were counted since; somebody new is counted first, so a renewal still running
    /// writes nothing back over them. The count is checked and the store written in one step,
    /// so a clear counted after it lands after the write.
    func write(_ value: String, to store: any GuestStore, renewing: Int?, somebodyNew: Bool) throws {
        try state.withLock {
            if let renewing, renewing != $0.generation {
                throw AgentsError.configuration("the guest was signed out while their token was renewed")
            }
            if somebodyNew {
                $0.counted += 1
                $0.generation = $0.counted
            }
            try store.write(value)
        }
    }

    func remember(_ store: any GuestStore, for id: String) {
        state.withLock { $0.stores[id] = store }
    }

    /// Forgets every guest handed out, so none is renewed through a store any more: one set
    /// again keeps the token they came with.
    func forget() {
        state.withLock { $0.stores = [:] }
    }

    func store(of id: String) -> (any GuestStore)? {
        state.withLock { $0.stores[id] }
    }

    /// Spends `secret` with `renew`, unless it already went to a renewal, which is answered
    /// instead. One that failed is forgotten, so the secret can be tried again.
    func renewing(with secret: String, _ renew: @escaping @Sendable () async throws -> GuestUser) async throws -> GuestUser {
        let renewal = state.withLock {
            if let renewal = $0.renewals[secret] { return renewal }
            let renewal = Task { try await renew() }
            $0.renewals[secret] = renewal
            return renewal
        }
        do {
            return try await renewal.value
        } catch {
            state.withLock { if $0.renewals[secret] == renewal { $0.renewals[secret] = nil } }
            throw error
        }
    }
}

/// A guest as a store keeps it, in the shape the router sent it.
///
/// The refresh secret is kept here and nowhere else: it is a credential for coming back as
/// this guest, and nothing an app does with a `Guest` needs it.
private struct Remembered: Codable {
    let id: String
    let token: String
    let name: String?
    let custom: [String: RawJSON]?
    let expiresAt: String?
    let refreshSecret: String?

    enum CodingKeys: String, CodingKey {
        case id, token, name, custom
        case expiresAt = "expires_at"
        case refreshSecret = "refresh_secret"
    }
}

private func remembering(_ guest: GuestUser) -> String {
    let value = Remembered(
        id: guest.id, token: guest.token, name: guest.name.flatMap { $0.isEmpty ? nil : $0 },
        custom: guest.custom.flatMap { $0.isEmpty ? nil : $0 },
        expiresAt: guest.expiresAt.map { RouterDates().encode($0) },
        refreshSecret: guest.refreshSecret)
    return String(decoding: (try? JSONEncoder().encode(value)) ?? Data(), as: UTF8.self)
}

/// What the store held, or nil when it held nothing usable. Something else under the key, or a
/// truncated write, is answered by minting a new guest rather than by being unable to ask anything.
private func remembered(_ value: String) -> (guest: Guest, refreshSecret: String?)? {
    guard let held = try? JSONDecoder().decode(Remembered.self, from: Data(value.utf8)),
        !held.id.isEmpty, !held.token.isEmpty
    else { return nil }
    let guest = Guest(
        id: held.id, token: held.token, name: held.name ?? "", custom: held.custom ?? [:],
        expiresAt: held.expiresAt.flatMap { try? RouterDates().decode($0) })
    return (guest, held.refreshSecret.flatMap { $0.isEmpty ? nil : $0 })
}
