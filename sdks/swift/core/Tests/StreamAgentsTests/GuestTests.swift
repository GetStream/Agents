import Foundation
import os
import Testing

@testable import StreamAgents

@Suite struct GuestTests {
    let store = FileGuestStore(
        url: FileManager.default.temporaryDirectory
            .appendingPathComponent(UUID().uuidString).appendingPathComponent("guest.json"))

    static func minted(_ body: String) -> SessionServer.Answer {
        SessionServer.Answer(status: 201, headers: ["Content-Type": "application/json"], body: body)
    }

    @Test func aRememberedGuestIsTheSameGuestOnTheNextLaunch() async throws {
        let server = try SessionServer(
            answer: Self.minted(#"{"id":"guest-1","token":"tok","name":"Guest","expires_at":"2999-01-01T00:00:00Z"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let first = try await agents.guestUser(GuestOptions(name: "Guest"), store: store)
        let again = try await agents.guestUser(GuestOptions(name: "Guest"), store: store)

        #expect(first == again)
        #expect(first.id == "guest-1")
        let request = try await server.request()
        #expect(request.path == "/v1/agents/guests")
        #expect(request.body == ["name": .string("Guest")])
    }

    @Test func aMintedGuestsRefreshSecretIsRemembered() async throws {
        let server = try SessionServer(
            answer: Self.minted(#"{"id":"guest-1","token":"tok","refresh_secret":"s1"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        _ = try await agents.guestUser(store: store)

        let stored = try JSONDecoder().decode([String: String].self, from: Data(try #require(store.read()).utf8))
        #expect(stored["refresh_secret"] == "s1")
    }

    @Test func aGuestWhoseTokenExpiredComesBackWithTheirRefreshSecret() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let server = try SessionServer(
            answer: Self.minted(
                #"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let guest = try await agents.guestUser(store: store)

        #expect(
            try await server.request().body
                == ["id": .string("guest-1"), "refresh_secret": .string("s1")])
        #expect(guest.token == "new")
        let stored = try JSONDecoder().decode([String: String].self, from: Data(try #require(store.read()).utf8))
        #expect(stored["refresh_secret"] == "s2")
    }

    @Test func aSpentSecretIsAnsweredWithSomebodyNewWhoIsRememberedInstead() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"spent"}"#)
        let server = try SessionServer(
            answer: Self.minted(
                #"{"id":"guest-2","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s9"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let guest = try await agents.guestUser(store: store)
        let again = try await agents.guestUser(store: store)

        #expect(guest.id == "guest-2")
        #expect(again == guest)
        let stored = try JSONDecoder().decode([String: String].self, from: Data(try #require(store.read()).utf8))
        #expect(stored["id"] == "guest-2")
        #expect(stored["refresh_secret"] == "s9")
    }

    @Test func anExpiredGuestWithNoSecretDoesNotNameAnIdItCannotProve() async throws {
        try store.write(#"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z"}"#)
        let server = try SessionServer(answer: Self.minted(#"{"id":"guest-2","token":"new"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let guest = try await agents.guestUser(GuestOptions(name: "Guest"), store: store)

        #expect(try await server.request().body == ["name": .string("Guest")])
        #expect(guest.id == "guest-2")
    }

    @Test func notMeMintsSomebodyNewAndForgettingLeavesNothing() async throws {
        try store.write(#"{"id":"guest-1","token":"tok"}"#)
        let server = try SessionServer(answer: Self.minted(#"{"id":"guest-2","token":"t"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let guest = try await agents.guestUser(GuestOptions(fresh: true), store: store)
        agents.setUser(guest)

        #expect(try await server.request().body == [:])
        #expect(agents.backend.user?.id == "guest-2")
        try agents.forgetGuest(store: store)
        #expect(store.read() == nil)
        #expect(agents.backend.user == nil)
    }

    @Test func aDeviceWithOnlyTheAppKeyAsksForAGuestAnonymously() async throws {
        let server = try SessionServer(answer: Self.minted(#"{"id":"guest-1","token":"t"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())

        let guest = try await agents.guestUser()

        #expect(guest.id == "guest-1")
        let request = try await server.request()
        #expect(request.headers["stream-auth-type"] == "anonymous")
        #expect(request.headers["x-stream-client"] == "stream-agents-swift-v\(Backend.version)")
        #expect(request.headers["authorization"] == nil)
        #expect(request.query == "api_key=key")
    }

    @Test func aRouterAdmittingNoAnonymousCallersSaysToMintTheGuestOnTheBackend() async throws {
        let server = try SessionServer(
            answer: SessionServer.Answer(
                status: 401, headers: ["Content-Type": "application/json"],
                body: #"{"code":2,"message":"anonymous access is not available on the acceleration api","StatusCode":401}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())

        let error = try await #require(throws: AgentsError.self) { try await agents.guestUser() }

        guard case .configuration(let message) = error else {
            Issue.record("\(error) is not a configuration error")
            return
        }
        #expect(message.contains("setUser"))
    }

    /// A guest's token expires a day after it was minted, while the app may still be running:
    /// the request the router refused it on renews it through the store and goes through.
    @Test func aGuestWhoseTokenIsRefusedIsRenewedThroughTheirStore() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let refusals = OSAllocatedUnfairLock(initialState: 1)
        let server = try SessionServer { method, _, _ in
            if method == "POST" {
                return Self.minted(
                    #"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}"#)
            }
            // The first read is refused, as the router refuses a token that has expired.
            let refuse = refusals.withLock { left in
                defer { left = max(0, left - 1) }
                return left > 0
            }
            return refuse ? Self.unauthenticated : nil
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())
        agents.setUser(try await agents.guestUser(store: store))

        let session = try await agents.sessions.get("s1")

        #expect(session.id == "s1")
        let refused = try await server.request()
        #expect(refused.headers["authorization"] == "Bearer old")
        let renewal = try await server.request()
        #expect(renewal.path == "/v1/agents/guests")
        #expect(renewal.headers["stream-auth-type"] == "anonymous", "the expired token proves nothing")
        #expect(renewal.headers["authorization"] == nil)
        #expect(renewal.body == ["id": .string("guest-1"), "refresh_secret": .string("s1")])
        let retried = try await server.request()
        #expect(retried.headers["authorization"] == "Bearer new")
        let stored = try JSONDecoder().decode([String: String].self, from: Data(try #require(store.read()).utf8))
        #expect(stored["refresh_secret"] == "s2")
    }

    /// A secret works once: two renewals at once, such as the app's own on launch and a refused
    /// request's, spend it once, rather than the second being answered with somebody new.
    @Test func twoRenewalsAtOnceSpendTheSecretOnce() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let server = try SessionServer { method, _, _ in
            guard method == "POST" else { return nil }
            // Long enough for the second renewal to start before the first is answered.
            Thread.sleep(forTimeInterval: 0.2)
            return Self.minted(
                #"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}"#)
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        async let first = agents.guestUser(store: store)
        async let second = agents.guestUser(store: store)
        let renewed = try await [first, second]
        _ = try await agents.sessions.get("s1")

        #expect(renewed.map(\.token) == ["new", "new"])
        #expect(try await server.request().path == "/v1/agents/guests")
        #expect(try await server.request().path == "/v1/agents/sessions/s1", "the secret was spent once")
    }

    /// A renewal the router answered with somebody new, because the secret was spent elsewhere, is
    /// not acted on as the guest the app set.
    @Test func aRenewalAnsweredWithSomebodyNewIsNotActedOn() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"spent"}"#)
        let server = try SessionServer { method, _, _ in
            method == "POST"
                ? Self.minted(#"{"id":"guest-2","token":"other","refresh_secret":"s9"}"#)
                : Self.unauthenticated
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())
        agents.setUser(try await agents.guestUser(store: store))

        let error = try await #require(throws: AgentsError.self) { try await agents.sessions.get("s1") }

        guard case .configuration(let message) = error else {
            Issue.record("\(error) is not a configuration error")
            return
        }
        #expect(message.contains("guest-2") && message.contains("setUser"))
        #expect(agents.backend.user?.id == "guest-1")
    }

    /// A guest signing out while their renewal is answered stays signed out: the renewal writes
    /// nothing back, or the next launch would sign them in again, and says why it failed.
    @Test func aRenewalAnsweredAfterTheGuestSignedOutIsNotWrittenBack() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let signOut = OSAllocatedUnfairLock<(@Sendable () -> Void)?>(initialState: nil)
        let server = try SessionServer { method, _, _ in
            guard method == "POST" else { return nil }
            signOut.withLock { $0 }?()
            return Self.minted(
                #"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}"#)
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")
        let store = store
        signOut.withLock { $0 = { try? agents.forgetGuest(store: store) } }

        let error = try await #require(throws: AgentsError.self) { try await agents.guestUser(store: store) }

        guard case .configuration(let message) = error, message.contains("signed out") else {
            Issue.record("\(error) does not say the guest signed out")
            return
        }
        #expect(store.read() == nil, "the signed-out guest is not written back")
    }

    /// A renewal behind a refused request can start after the guest signed out, as the token
    /// provider runs on a later turn. It is for the guest set before, so it writes nothing.
    @Test func aRenewalStartingAfterTheGuestSignedOutWritesNothing() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let server = try SessionServer(
            answer: Self.minted(#"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())
        let token = agents.backend.token(for: try await agents.guestUser(store: store))
        #expect(try await token() == "old")

        try agents.forgetGuest(store: store)

        await #expect(throws: AgentsError.self) { try await token() }
        #expect(store.read() == nil, "the signed-out guest is not written back")
    }

    /// A guest from the store set again after signing out keeps the token they came with: their
    /// store was cleared, and renewing through it would mint somebody else.
    @Test func aGuestSetAgainAfterSigningOutKeepsTheirToken() async throws {
        try store.write(
            #"{"id":"guest-1","token":"old","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let server = try SessionServer(answer: Self.minted(#"{"id":"guest-2","token":"other"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(apiKey: "key", url: try await server.url())
        let guest = try await agents.guestUser(store: store)

        try agents.forgetGuest(store: store)
        let token = agents.backend.token(for: guest)

        #expect(try await token() == "old")
        #expect(try await token() == "old", "asked again, as after a refusal, with no store to renew through")
    }

    /// Somebody new minted for a "not me" while the last guest is renewed is the one kept: the
    /// renewal, which read the store before, does not write the last guest back over them.
    @Test func aRenewalDoesNotWriteOverAGuestMintedWhileItRan() async throws {
        let held = HeldStore(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let server = try SessionServer { method, _, body in
            guard method == "POST" else { return nil }
            return body["refresh_secret"] == nil
                ? Self.minted(#"{"id":"guest-2","token":"fresh"}"#)
                : Self.minted(#"{"id":"guest-1","token":"new","refresh_secret":"s2"}"#)
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let renewing = Task { try await agents.guestUser(store: held) }
        _ = await held.reading.first { @Sendable _ in true }
        let fresh = try await agents.guestUser(GuestOptions(fresh: true), store: held)
        held.release.signal()

        #expect(fresh.id == "guest-2")
        await #expect(throws: AgentsError.self) { try await renewing.value }
        let kept = try #require(held.value.withLock { $0 })
        let stored = try JSONDecoder().decode([String: String].self, from: Data(kept.utf8))
        #expect(stored["id"] == "guest-2", "the fresh guest is kept")
    }

    /// A store that fails to clear leaves the guest signed in, so a renewal still running for them
    /// is written as usual.
    @Test func aStoreThatFailsToClearLeavesARenewalToWrite() async throws {
        let failing = FailingToClear(store)
        try failing.write(
            #"{"id":"guest-1","token":"old","expires_at":"2020-01-01T00:00:00Z","refresh_secret":"s1"}"#)
        let signOut = OSAllocatedUnfairLock<(@Sendable () -> Void)?>(initialState: nil)
        let server = try SessionServer { method, _, _ in
            guard method == "POST" else { return nil }
            signOut.withLock { $0 }?()
            return Self.minted(
                #"{"id":"guest-1","token":"new","expires_at":"2999-01-01T00:00:00Z","refresh_secret":"s2"}"#)
        }
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")
        let refused = OSAllocatedUnfairLock(initialState: false)
        signOut.withLock { $0 = { refused.withLock { $0 = (try? agents.forgetGuest(store: failing)) == nil } } }

        let renewed = try await agents.guestUser(store: failing)

        #expect(refused.withLock { $0 }, "signing out threw")
        #expect(renewed.token == "new")
        let stored = try JSONDecoder().decode([String: String].self, from: Data(try #require(failing.read()).utf8))
        #expect(stored["refresh_secret"] == "s2")
    }

    static let unauthenticated = SessionServer.Answer(
        status: 401, headers: ["Content-Type": "application/json"],
        body: #"{"error":{"type":"authentication","code":"unauthenticated","message":"the token has expired"}}"#)

    @Test func aStoreHoldingRubbishIsNotFatal() async throws {
        try store.write("{truncated")
        let server = try SessionServer(answer: Self.minted(#"{"id":"guest-1","token":"t"}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let guest = try await agents.guestUser(store: store)

        #expect(guest.id == "guest-1")
        #expect(try await server.request().body == [:])
    }
}

/// A store whose reads wait for `release`, handing back what it held when they began: a
/// renewal that read the guest before somebody new was written.
private struct HeldStore: GuestStore {
    let value: OSAllocatedUnfairLock<String?>
    let reading: AsyncStream<Void>
    private let began: AsyncStream<Void>.Continuation
    let release = DispatchSemaphore(value: 0)

    init(_ value: String) {
        self.value = OSAllocatedUnfairLock(initialState: value)
        (reading, began) = AsyncStream<Void>.makeStream()
    }

    func read() -> String? {
        let held = value.withLock { $0 }
        began.yield()
        _ = release.wait(timeout: .now() + 10)
        return held
    }

    func write(_ value: String) throws { self.value.withLock { $0 = value } }

    func clear() throws { value.withLock { $0 = nil } }
}

/// A store whose clear fails, as a keychain that is locked can.
private struct FailingToClear: GuestStore {
    struct Refused: Error {}

    let store: any GuestStore

    init(_ store: any GuestStore) {
        self.store = store
    }

    func read() -> String? { store.read() }

    func write(_ value: String) throws { try store.write(value) }

    func clear() throws { throw Refused() }
}
