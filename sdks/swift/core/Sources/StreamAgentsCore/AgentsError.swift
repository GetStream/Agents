import Foundation
import StreamCore

/// What went wrong talking to the router, or, for a voice session, to Stream Video or the
/// device's microphone and camera.
///
/// Cancellation is never one of these. A cancelled task throws `CancellationError`, which is
/// left alone so that a view that goes away mid-request is not reported as a failure.
public enum AgentsError: Error, Sendable {
    /// The router, or something in front of it, answered with a failure.
    case http(HTTPFailure)
    /// The request never got an answer. On a voice session it is also whatever Stream Video or
    /// the microphone and camera failed with, such as a microphone the person did not allow,
    /// which the error inside says.
    case transport(any Error)
    /// The socket ended before the session did.
    case socketClosed(code: Int, reason: String)
    /// The router answered with something this SDK cannot read.
    case unreadable(String)
    /// The SDK was set up in a way no request can go out under, like an API key with no user.
    case configuration(String)
    /// The agent reported something going wrong in the conversation, over its socket rather
    /// than in answer to a request: `Conversation.failure`. `code` is what a program branches on,
    /// such as `prompt_injection` for a question the screen refused, and empty when the router
    /// named none; `context` is the part of the agent that failed, such as `stt`, `llm`, `tts`
    /// or `edge`, and empty when the router named none; `message` is for a person.
    case reported(code: String, context: String, message: String)
    /// A reader of `AgentSession.events()` fell this many events behind. It read the ones it
    /// held, in order, and its stream ended here rather than go on with a hole in it. The
    /// session goes on, its tool calls answered: `events()` again reads what comes next.
    case fellBehind(events: Int)
}

/// A failure the router answered, as its body and headers tell it.
///
/// Every failure the router answers says all of this. A body that is not the router's — a
/// proxy's 502 page, an empty one, an older router's `{"error": "..."}` — keeps its text as
/// `message` and leaves `type`, `code` and `docURL` empty; the request id is read either way.
public struct HTTPFailure: Sendable, Hashable {
    public let status: Int
    /// The kind of failure, which decides the status: `invalid_request`, `authentication`,
    /// `permission`, `not_found`, `conflict`, `rate_limited`, `internal`, `unavailable` and a few
    /// more. A string, so a kind added to the router later still reads.
    public let type: String
    /// What went wrong. A program branches on it: `not_configured`, `validation_failed`,
    /// `server_side_only`, `not_found` and others. The router adds more codes, so expect a
    /// code that you do not know.
    public let code: String
    /// What went wrong, for a person to read. Its wording may change; branch on `code`.
    public let message: String
    /// Where `code` is explained.
    public let docURL: String
    /// The response's `X-Request-Id`, which is what to quote to support: a 500 says only
    /// "something went wrong", and this is how the rest of it is found.
    public let requestID: String
    /// How long to wait before asking again, in seconds, from the response's `Retry-After`: a
    /// 429 says it, such as `rate_limited` for a device minting too many guests, and so does a
    /// 503 the router expects to clear. Nil when the response did not say.
    public let retryAfter: TimeInterval?

    public init(
        status: Int, message: String, type: String = "", code: String = "", docURL: String = "",
        requestID: String = "", retryAfter: TimeInterval? = nil
    ) {
        self.status = status
        self.type = type
        self.code = code
        self.message = message
        self.docURL = docURL
        self.requestID = requestID
        self.retryAfter = retryAfter
    }
}

/// How much of a failure's body is read as the failure. The router's envelope is a few hundred
/// bytes; a proxy's error page can be anything.
let maximumFailureBody = 64 << 10

/// How much of a body that is not the envelope becomes the message.
private let maximumFailureText = 1 << 10

extension HTTPFailure {
    /// What a failure says: its status, request id and wait, and its body, the router's envelope
    /// or else its text.
    init(_ response: HTTPURLResponse, body: Data) {
        // Seconds, as the router writes it; the HTTP date a header may also hold is not.
        let wait = response.value(forHTTPHeaderField: "Retry-After")
            .flatMap { Int($0.trimmingCharacters(in: .whitespaces)) }
        self.init(
            status: response.statusCode, requestID: response.value(forHTTPHeaderField: "X-Request-Id") ?? "",
            body: body, retryAfter: wait.map(TimeInterval.init))
    }

    /// What a failure's body says: the router's envelope, or else its text.
    init(status: Int, requestID: String, body: Data, retryAfter: TimeInterval? = nil) {
        let detail =
            (try? JSONDecoder().decode([String: RawJSON].self, from: body))?["error"]?
            .dictionaryValue ?? [:]
        let message = detail["message"]?.stringValue ?? ""
        guard !message.isEmpty else {
            let text = String(decoding: body, as: UTF8.self)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            self.init(
                status: status,
                message: text.isEmpty
                    ? HTTPURLResponse.localizedString(forStatusCode: status)
                    : String(text.prefix(maximumFailureText)),
                requestID: requestID, retryAfter: retryAfter)
            return
        }
        self.init(
            status: status, message: message, type: detail["type"]?.stringValue ?? "",
            code: detail["code"]?.stringValue ?? "", docURL: detail["doc_url"]?.stringValue ?? "",
            requestID: requestID, retryAfter: retryAfter)
    }
}

extension AgentsError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case .http(let failure):
            return failure.requestID.isEmpty
                ? "the router answered \(failure.status): \(failure.message)"
                : "the router answered \(failure.status): \(failure.message) (request \(failure.requestID))"
        case .transport(let underlying):
            return "could not get through: \(underlying.localizedDescription)"
        case .socketClosed(let code, let reason):
            return reason.isEmpty
                ? "the session socket closed (\(code))"
                : "the session socket closed (\(code)): \(reason)"
        case .unreadable(let what):
            return "could not read the router's answer: \(what)"
        case .configuration(let what):
            return what
        case .reported(let code, let context, let message):
            guard message.isEmpty else { return message }
            // A frame with no sentence for a person still says something, so a banner showing
            // this is never blank.
            return "the agent reported a failure" + (context.isEmpty ? "" : " in \(context)")
                + (code.isEmpty ? "" : " (\(code))")
        case .fellBehind(let events):
            return "a reader of the session's events fell \(events) behind, so its stream ended; the session goes on"
        }
    }
}

extension AgentsError {
    /// What to report `error` as: nothing for none or a cancellation, which is a close or a
    /// view going away rather than a failure; itself when it is one of these; and otherwise a
    /// failure to get through, which keeps it.
    package init?(reporting error: (any Error)?) {
        switch error {
        case nil, is CancellationError: return nil
        case let error as AgentsError: self = error
        case let error?: self = .transport(error)
        }
    }
}

extension AgentsError {
    /// What went wrong in a person's words, for a screen to show: that the device is offline,
    /// the router is busy, or the message is too large to send, read from the case and the
    /// status alone. The description, with the router's own text and the request id, is for a
    /// developer.
    var plainMessage: String {
        if isOffline { return L10n.Failure.offline }
        guard case .http(let failure) = self else { return L10n.Failure.generic }
        switch failure.status {
        case 413: return L10n.Failure.tooLarge
        case 429, 502, 503, 504: return L10n.Failure.busy
        default: return L10n.Failure.generic
        }
    }
}

extension AgentsError {
    /// The router's `server_side_only` refusal: a path, or a field, that only a backend may
    /// send. Not every 403: a suspended account and an app that admits no guests
    /// are 403s with codes of their own.
    public var isServerSideOnly: Bool {
        if case .http(let failure) = self { return failure.status == 403 && failure.code == "server_side_only" }
        return false
    }
}
