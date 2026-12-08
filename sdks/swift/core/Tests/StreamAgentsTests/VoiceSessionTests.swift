import Foundation
import Testing

@testable import StreamAgentsCore
@testable import StreamAgentsVoice

/// Joins and leaves that overlap, caught at the first thing `join()` waits for: the token Stream
/// Video connects with, which the gate holds until the test lets it go. It lets go by failing,
/// since a token let through builds a `StreamVideo`, and that connects to Stream at once.
@MainActor
@Suite struct VoiceSessionTests {
    @Test func aJoinWhileOneIsUnderWayReturnsAtOnce() async throws {
        let gate = TokenGate()
        let voice = Self.voice(gate)
        let first = Task { await voice.join() }
        try #require(try await eventually { await gate.asked == 1 })

        let second = Returned()
        let joining = Task {
            await voice.join()
            second.yes = true
        }
        let returned = try await eventually { second.yes }
        await gate.fail()
        await first.value
        await joining.value

        #expect(returned)
        #expect(await gate.asked == 1)
        #expect(voice.call == nil)
        #expect(Self.refusedToken(voice.failure), "\(String(describing: voice.failure))")
    }

    @Test func leavingWhileAJoinIsUnderWayLeavesItWithNothingJoinedOrFailed() async throws {
        let gate = TokenGate()
        let voice = Self.voice(gate)
        let joining = Task { await voice.join() }
        try #require(try await eventually { await gate.asked == 1 })

        await voice.leave()
        await gate.fail()
        await joining.value

        #expect(voice.call == nil)
        #expect(voice.failure == nil)
        #expect(!voice.isCameraEnabled)
    }

    /// A join the SDK cannot make, here with no Stream key to build a video client with, says
    /// how to set it up, rather than reading as a failure to get through.
    @Test func aJoinTheSDKCannotMakeSaysHowToSetItUp() async throws {
        let backend = Backend(url: URL(string: "http://127.0.0.1:9")!, customerID: "test")
        backend.setUser(User(id: "john"), token: "unread")
        let session = AgentSession(
            backend: backend,
            session: Session(
                .init(
                    agentId: "test", callId: "test", callType: "agent", createdAt: Date(), id: "test",
                    modality: .text, state: .live, text: true, userId: "john")),
            tools: [])
        let voice = VoiceSession(session, holding: .watching)

        await voice.join()

        guard case .configuration? = voice.failure else {
            Issue.record("\(String(describing: voice.failure)) does not say how to set it up")
            return
        }
    }

    @Test func aJoinAfterLeavingAsksForNothing() async throws {
        let gate = TokenGate()
        let voice = Self.voice(gate)
        await voice.leave()

        let joined = Returned()
        let joining = Task {
            await voice.join()
            joined.yes = true
        }
        let returned = try await eventually { joined.yes }
        await gate.fail()
        await joining.value

        #expect(returned)
        #expect(await gate.asked == 0)
        #expect(voice.call == nil)
        guard case .configuration? = voice.failure else {
            Issue.record("a join after leaving said nothing: \(String(describing: voice.failure))")
            return
        }
    }

    @Test func aJoinThatFailedCanBeTriedAgain() async throws {
        let gate = TokenGate()
        let voice = Self.voice(gate)
        let first = Task { await voice.join() }
        try #require(try await eventually { await gate.asked == 1 })
        await gate.fail()
        await first.value
        #expect(Self.refusedToken(voice.failure), "\(String(describing: voice.failure))")

        let again = Task { await voice.join() }
        let askedAgain = try await eventually { await gate.asked == 2 }
        await gate.fail()
        await again.value

        #expect(askedAgain)
        #expect(voice.call == nil)
    }

    /// A device that attached to a voice session and leaves stops following its conversation,
    /// so its socket closes, and leaves the session running for whoever started it.
    @Test func leavingASessionThisDeviceAttachedToClosesItsSocketAndLeavesItRunning() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let backend = Backend(url: try await server.url(), customerID: "acme")
        let session = AgentSession(
            backend: backend,
            session: Session(
                .init(
                    agentId: "a1", callId: "s1", callType: "agent", createdAt: Date(), id: "s1",
                    modality: .text, state: .live, text: true, userId: "jlahey")),
            tools: [])
        await session.start()
        try #require(session.isConnected)
        let voice = VoiceSession(session, holding: .watching)

        await voice.leave()
        _ = try await StreamAgents(backend: backend).sessions.get("s1")

        #expect(!session.isConnected)
        let carried = try #require(try await server.closes.first { @Sendable _ in true }, "the socket is closed")
        #expect(carried.isEmpty, "nothing, such as a close command, is sent to end the session")
        var requests = server.requests.makeAsyncIterator()
        #expect(try await requests.next()?.path == "/v1/agents/sessions/s1/events")
        let next = try #require(try await requests.next())
        #expect(next.method == "GET", "the session is not stopped")
        #expect(next.path == "/v1/agents/sessions/s1")
    }

    /// A chat's session is put on a call only once voice is on: before, it has no call, and a
    /// voice session on it would join one with no id.
    @Test func aSessionHeldInWritingHasNoCallToJoinUntilVoiceStarts() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let session = AgentSession(backend: Backend(url: try await server.url(), customerID: "acme"), session: Self.s1, tools: [])

        let refused = #expect(throws: AgentsError.self) { try VoiceSession(session) }
        guard case .configuration(let message)? = refused else {
            Issue.record("\(String(describing: refused)) does not say to start voice")
            return
        }
        #expect(message.contains("session.startVoice()"))

        try await session.startVoice()
        let voice = try VoiceSession(session)
        #expect(voice.session === session, "the chat's own session, not a second one")
    }

    /// A chat moved onto its call goes on after the call: leaving the call leaves the chat's
    /// session followed on its socket, with nothing sent to stop it, and only `end()` stops it.
    @Test func leavingTheCallOfAChatsSessionKeepsItFollowedAndEndingStopsIt() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let backend = Backend(url: try await server.url(), customerID: "acme")
        let session = AgentSession(backend: backend, session: Self.s1, tools: [])
        await session.start()
        try #require(session.isConnected)
        try await session.startVoice()
        let voice = try VoiceSession(session)

        await voice.leave()
        _ = try await StreamAgents(backend: backend).sessions.get("s1")

        #expect(session.isConnected, "the chat's socket is still open")
        #expect(session.state != .ended)
        var requests = server.requests.makeAsyncIterator()
        #expect(try await requests.next()?.path == "/v1/agents/sessions/s1/events")
        #expect(try await requests.next()?.path == "/v1/agents/sessions/s1/voice")
        let next = try #require(try await requests.next())
        #expect(next.method == "GET", "the session is not stopped, and no other socket is opened")
        #expect(next.path == "/v1/agents/sessions/s1")

        await voice.end()

        #expect(!session.isConnected)
        let carried = try #require(try await server.closes.first { @Sendable _ in true }, "the socket is closed")
        #expect(Self.types(carried) == ["close"], "the session is stopped over the socket it was followed on")
    }

    /// Leaving a call this device started ends its session, as hanging up does.
    @Test func leavingACallThisDeviceStartedStopsItsSession() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let session = AgentSession(backend: Backend(url: try await server.url(), customerID: "acme"), session: Self.s1, tools: [])
        await session.start()
        try #require(session.isConnected)
        let voice = VoiceSession(session, holding: .owned)

        await voice.leave()

        #expect(!session.isConnected)
        let carried = try #require(try await server.closes.first { @Sendable _ in true }, "the socket is closed")
        #expect(Self.types(carried) == ["close"], "the session is stopped")
    }

    /// A text session, as `RouterServer` answers for it: `s1`, with no call until voice starts.
    private static let s1 = Session(
        .init(
            agentId: "a1", callId: "", callType: "agent", createdAt: Date(), id: "s1",
            modality: .text, state: .live, text: true, userId: "jlahey"))

    /// The `type` of each command sent.
    private static func types(_ commands: [Data]) -> [String?] {
        commands.map { (try? JSONDecoder().decode([String: RawJSON].self, from: $0))?["type"]?.stringValue }
    }

    /// A voice session on a session this device attached to, so leaving closes nothing, whose
    /// Stream Video token comes from `gate`.
    private static func voice(_ gate: TokenGate) -> VoiceSession {
        let backend = Backend(url: URL(string: "http://127.0.0.1:9")!, customerID: "test", apiKey: "key")
        backend.identity.set(User(id: "john")) { try await gate.token() }
        let session = AgentSession(
            backend: backend,
            session: Session(
                .init(
                    agentId: "test", callId: "test", callType: "agent", createdAt: Date(), id: "test",
                    modality: .text, state: .live, text: true, userId: "john")),
            tools: [])
        return VoiceSession(session, holding: .watching)
    }

    /// Whether `failure` is the token gate's refusal, which the join met asking for the token
    /// Stream Video would connect with: a failure to get through, with the refusal inside.
    static func refusedToken(_ failure: AgentsError?) -> Bool {
        guard case .transport(let underlying)? = failure else { return false }
        return underlying is Refused
    }

    /// Waits until `done` holds, for five seconds at most, and says whether it did.
    private func eventually(_ done: () async -> Bool) async throws -> Bool {
        let deadline = ContinuousClock.now + .seconds(5)
        while ContinuousClock.now < deadline {
            if await done() { return true }
            try await Task.sleep(for: .milliseconds(10))
        }
        return false
    }
}

/// Holds every Stream Video token asked for until the test fails them, counting the asks.
private actor TokenGate {
    private(set) var asked = 0
    private var waiting: [CheckedContinuation<String, any Error>] = []

    func token() async throws -> String {
        asked += 1
        return try await withCheckedThrowingContinuation { waiting.append($0) }
    }

    func fail() {
        for token in waiting {
            token.resume(throwing: Refused())
        }
        waiting = []
    }
}

private struct Refused: Error {}

/// Whether a join has returned, read while it may still be held.
@MainActor
private final class Returned {
    var yes = false
}
