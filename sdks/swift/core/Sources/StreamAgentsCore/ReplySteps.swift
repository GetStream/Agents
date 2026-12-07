import Foundation
import StreamCore

/// A step of an agent's reply as the router keeps it in Stream Chat: an attachment whose type
/// starts with `ai_`, with a JSON payload (conversation/parts.go). A round of thinking is an
/// `ai_reasoning`, a tool call an `ai_tool_call`. A step of another kind, or of a version newer
/// than this SDK reads, is left out.
enum ReplyStep: Equatable, Sendable {
    case reasoning(Reasoning)
    case toolCall(Tool)

    /// The newest version of a step (`v`) this SDK reads.
    static let supportedVersion = 1

    /// A round of the model's thinking. The stored step keeps only a capped excerpt; the whole
    /// of it comes on the reply's live updates (`LiveReasoning`).
    struct Reasoning: Equatable, Sendable {
        let id: String
        let isStreaming: Bool
        /// A one-line summary, once the round is over.
        let summary: String?
        /// The latest thoughts while streaming, the opening once done.
        let preview: String?
        let durationMS: Int?
    }

    /// A tool the agent called.
    struct Tool: Equatable, Sendable {
        let id: String
        let name: String
        /// What the call is doing, in words for people.
        let displayTitle: String?
        /// `running` when the step names none.
        let status: String
        /// Whom the call waits for.
        let targetUserID: String?
        /// The call's arguments as JSON, sorted, when the step carries them as an object.
        let arguments: String?
        let summary: String?
        let durationMS: Int?
        let approval: Approval?
        let authorization: Authorization?
    }

    /// What a call that asks first asks the person it waits for.
    struct Approval: Equatable, Sendable {
        let title: String
        let message: String?
        let reason: String?
        let allowTitle: String?
        let declineTitle: String?
    }

    /// The sign-in a connector's call waits for the person to finish.
    struct Authorization: Equatable, Sendable {
        let title: String
        let providerName: String?
        let message: String?
        /// The sign-in page, when one is available to open.
        let url: URL?
        /// What binds the sign-in to the first browser that opens it, gone once it is over.
        let handoffToken: String?
        /// The sign-in outcome once the router settled it (`connected`, `declined`, `expired`, `failed`), or nil while pending.
        let status: String?
        let connectTitle: String?
        let declineTitle: String?

        /// The page to open in a web authentication session: `url` with the handoff token in
        /// its fragment, which no server sees.
        var launchURL: URL? {
            guard let url else { return nil }
            guard let handoffToken, var components = URLComponents(url: url, resolvingAgainstBaseURL: false),
                let token = handoffToken.addingPercentEncoding(withAllowedCharacters: Self.fragmentValue)
            else { return url }
            components.percentEncodedFragment = "handoff_token=" + token
            return components.url ?? url
        }

        // The page reads its fragment as form parameters, where `+` is a space and `&` and `=`
        // separate them, so a token carrying one of them is percent-encoded.
        private static let fragmentValue = CharacterSet.urlFragmentAllowed.subtracting(CharacterSet(charactersIn: "+&="))
    }

    /// The steps among a message's attachments, in order. Attachments that are not steps
    /// (photos, files) are skipped.
    static func steps(from attachments: [(type: String, payload: Data)]) -> [ReplyStep] {
        attachments.enumerated().compactMap { index, attachment in
            ReplyStep(type: attachment.type, payload: attachment.payload, position: index)
        }
    }

    /// One attachment as a step, or nil for one this SDK does not read.
    ///
    /// - Parameter position: The attachment's index, the identity of a step with no id.
    init?(type: String, payload: Data, position: Int) {
        guard type.hasPrefix("ai_") else { return nil }
        let fields = Fields(payload)
        guard (fields.int("v") ?? 1) <= Self.supportedVersion else { return nil }
        let id = fields.string("id") ?? "\(type)-\(position)"
        switch type {
        case "ai_reasoning":
            self = .reasoning(
                Reasoning(
                    id: id, isStreaming: fields.string("status") == "streaming", summary: fields.string("summary"),
                    preview: fields.string("preview"), durationMS: fields.int("duration_ms")))
        case "ai_tool_call":
            self = .toolCall(
                Tool(
                    id: id, name: fields.string("name") ?? "", displayTitle: fields.string("display_title"),
                    status: fields.string("status") ?? "running", targetUserID: fields.string("target_user_id"),
                    arguments: fields.json("arguments"), summary: fields.string("summary"),
                    durationMS: fields.int("duration_ms"), approval: fields.fields("approval").flatMap(Approval.init),
                    authorization: fields.fields("authorization").flatMap(Authorization.init)))
        default:
            return nil
        }
    }

    var reasoning: Reasoning? {
        guard case .reasoning(let round) = self else { return nil }
        return round
    }

    var toolCall: Tool? {
        guard case .toolCall(let call) = self else { return nil }
        return call
    }
}

extension ReplyStep.Approval {
    /// The step's `approval`. A question with no title asks nothing.
    init?(_ fields: Fields) {
        guard let title = fields.string("title") else { return nil }
        self.init(
            title: title, message: fields.string("message"), reason: fields.string("reason"),
            allowTitle: fields.string("allow_title"), declineTitle: fields.string("decline_title"))
    }
}

extension ReplyStep.Authorization {
    /// The step's `authorization`. A pending sign-in requires a title and an http(s) URL; a
    /// settled outcome (`expired`, `failed`, `declined`, `connected`) may omit the URL once the
    /// router has cleared it.
    init?(_ fields: Fields) {
        let providerName = fields.string("provider_name")
        let title =
            fields.string("title")
            ?? providerName.map { "Connect \($0)" }
        guard let title else { return nil }
        let rawURL = (fields.string("url") ?? fields.string("launch_url")).flatMap(URL.init(string:))
        let validURL =
            rawURL.flatMap { url in
                ["http", "https"].contains(url.scheme?.lowercased()) && url.host != nil ? url : nil
            }
        let status = fields.string("status")?.lowercased()
        guard validURL != nil || status != nil else { return nil }
        self.init(
            title: title, providerName: providerName, message: fields.string("message"), url: validURL,
            handoffToken: fields.string("handoff_token"), status: status, connectTitle: fields.string("connect_title"),
            declineTitle: fields.string("decline_title"))
    }
}

/// A step's JSON payload, read by key. A value of another type than asked for, or empty text,
/// reads as missing.
struct Fields {
    let object: [String: RawJSON]

    init(_ payload: Data) {
        object = (try? JSONDecoder().decode([String: RawJSON].self, from: payload)) ?? [:]
    }

    init(_ object: [String: RawJSON]) {
        self.object = object
    }

    func string(_ key: String) -> String? {
        guard let value = object[key]?.stringValue, !value.isEmpty else { return nil }
        return value
    }

    func int(_ key: String) -> Int? {
        object[key]?.numberValue.map { Int($0) }
    }

    func fields(_ key: String) -> Fields? {
        object[key]?.dictionaryValue.map(Fields.init)
    }

    /// An object or an array as JSON text, sorted, so the same value is the same text.
    func json(_ key: String) -> String? {
        guard let value = object[key] else { return nil }
        switch value {
        case .dictionary, .array:
            let encoder = JSONEncoder()
            encoder.outputFormatting = .sortedKeys
            return (try? encoder.encode(value)).map { String(decoding: $0, as: UTF8.self) }
        default:
            return nil
        }
    }
}
