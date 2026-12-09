import Foundation
import Testing

@testable import StreamAgentsCore

/// What a refusal says, read off a real HTTP peer: the router's envelope, or whatever else was in
/// front of it.
@Suite struct FailureTests {
    /// A status `getSession` documents, the 500 every operation declares, and one it does not
    /// name read the same way.
    @Test(arguments: [
        (404, "not_found", "not_found", "no session s1"),
        (500, "internal", "internal_error", "something went wrong"),
        (429, "rate_limited", "rate_limited", "slow down"),
    ])
    func aFailureCarriesTheEnvelopeAndTheRequestID(
        status: Int, type: String, code: String, message: String
    ) async throws {
        let docURL = "https://getstream.io/agents/docs/api/errors/#\(code)"
        let server = try SessionServer(
            answer: .init(
                status: status,
                headers: ["Content-Type": "application/json", "X-Request-Id": "req-1"],
                body: #"{"error":{"message":"\#(message)","type":"\#(type)","code":"\#(code)","doc_url":"\#(docURL)"}}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let failure = try await refusal { _ = try await agents.sessions.get("s1") }

        #expect(
            failure
                == HTTPFailure(
                    status: status, message: message, type: type, code: code, docURL: docURL,
                    requestID: "req-1"))
    }

    /// A proxy's page, an older router's string, and something that is not JSON at all.
    @Test(arguments: [
        (502, "text/html", "<html>bad gateway</html>\n"),
        (401, "application/json", #"{"error":"token expired"}"#),
        (400, "application/json", "  not json "),
    ])
    func aBodyThatIsNotTheEnvelopeIsTheMessage(
        status: Int, contentType: String, body: String
    ) async throws {
        let server = try SessionServer(
            answer: .init(
                status: status, headers: ["Content-Type": contentType, "X-Request-Id": "req-2"],
                body: body))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let failure = try await refusal { _ = try await agents.sessions.get("s1") }

        #expect(
            failure
                == HTTPFailure(
                    status: status, message: body.trimmingCharacters(in: .whitespacesAndNewlines),
                    requestID: "req-2"))
    }

    /// A 429 says how many seconds to wait, as when a device mints too many guests. A header that
    /// is not a number of seconds, such as an HTTP date, or none, says nothing.
    @Test(arguments: [("30", 30.0), (" 7 ", 7.0), ("Wed, 21 Oct 2026 07:28:00 GMT", nil), (nil, nil)] as [(String?, TimeInterval?)])
    func aRefusalSaysHowLongToWait(header: String?, wait: TimeInterval?) async throws {
        var headers = ["Content-Type": "application/json"]
        headers["Retry-After"] = header
        let server = try SessionServer(
            answer: .init(
                status: 429, headers: headers,
                body: #"{"error":{"message":"slow down","type":"rate_limited","code":"rate_limited"}}"#))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let failure = try await refusal { _ = try await agents.guestUser() }

        #expect(failure.status == 429)
        #expect(failure.retryAfter == wait)
    }

    @Test func anEmptyBodyIsNamedByItsStatus() async throws {
        let server = try SessionServer(answer: .init(status: 503, headers: [:], body: ""))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let failure = try await refusal { try await agents.sessions.delete("s1") }

        #expect(
            failure == HTTPFailure(status: 503, message: HTTPURLResponse.localizedString(forStatusCode: 503)))
    }

    @Test func aSuccessThatDoesNotReadIsUnreadableRatherThanUnreached() async throws {
        let server = try SessionServer(
            answer: .init(status: 200, headers: ["Content-Type": "application/json"], body: "{}"))
        defer { server.listener.cancel() }
        let agents = StreamAgents(url: try await server.url(), customerID: "acme")

        let error = try await #require(throws: AgentsError.self) { try await agents.sessions.get("s1") }

        guard case .unreadable = error else {
            Issue.record("\(error) is not unreadable")
            return
        }
    }

    /// URLSession hands over a refused upgrade's status and headers but never its body.
    @Test func aRefusedSocketSaysItsStatusAndRequestID() async throws {
        let server = try SessionServer(
            answer: .init(
                status: 401,
                headers: ["Content-Type": "application/json", "X-Request-Id": "req-3"],
                body: #"{"error":{"message":"token expired","type":"authentication","code":"unauthenticated","doc_url":"https://getstream.io/agents/docs/api/errors/#unauthenticated"}}"#))
        defer { server.listener.cancel() }
        let backend = Backend(url: try await server.url(), customerID: "acme")
        let socket = SessionSocket(url: backend.socketURL(path: "/v1/agents/sessions/s1/events"), headers: [:])
        let events = await socket.open()

        let failure = try await refusal { for try await _ in events {} }
        await socket.close()

        #expect(
            failure
                == HTTPFailure(
                    status: 401, message: HTTPURLResponse.localizedString(forStatusCode: 401),
                    requestID: "req-3"))
    }

    /// What a person is told of a failure: its kind and status decide, never the router's own
    /// text, and the status and request id are left to the description a developer reads.
    @Test(arguments: [
        (AgentsError.http(HTTPFailure(status: 503, message: "service unavailable", requestID: "4858d968")), busy),
        (
            .http(
                HTTPFailure(
                    status: 503, message: "the node running this session could not be reached", type: "unavailable",
                    code: "unavailable", requestID: "req-2")), busy
        ),
        (.http(HTTPFailure(status: 502, message: "<html>bad gateway</html>")), busy),
        (.http(HTTPFailure(status: 504, message: "gateway timeout")), busy),
        (.http(HTTPFailure(status: 429, message: "slow down", type: "rate_limited", code: "rate_limited")), busy),
        (
            .http(
                HTTPFailure(
                    status: 413, message: "request body is too large limit=1048576 bytes", type: "payload_too_large",
                    code: "payload_too_large", requestID: "3f79c63d")), tooLarge
        ),
        (.transport(URLError(.notConnectedToInternet)), offline),
        (.transport(URLError(.timedOut)), offline),
        (.socketClosed(code: 1006, reason: ""), offline),
        (.http(HTTPFailure(status: 500, message: "something went wrong", requestID: "req-4")), generic),
        (.http(HTTPFailure(status: 404, message: "no session s1", type: "not_found", code: "not_found")), generic),
        (.transport(URLError(.badServerResponse)), generic),
        (.socketClosed(code: 1011, reason: "internal error"), generic),
        (.unreadable("not JSON"), generic),
        (.configuration("pass an apiKey, or a customerID for a local router"), generic),
    ] as [(AgentsError, String)])
    func aFailureIsToldByItsKindAndStatus(failure: AgentsError, words: String) {
        #expect(failure.plainMessage == words)
    }
}

private let busy = "The assistant is busy. Try again in a moment."
private let tooLarge = "This message is too large to send. Try fewer or smaller photos."
private let offline = "You're offline. Check your internet connection and try again."
private let generic = "Something went wrong. Try again."

/// The HTTP failure `work` was refused with.
private func refusal(_ work: () async throws -> Void) async throws -> HTTPFailure {
    let error = try await #require(throws: AgentsError.self) { try await work() }
    guard case .http(let failure) = error else {
        Issue.record("\(error) is not an HTTP failure")
        throw error
    }
    return failure
}
