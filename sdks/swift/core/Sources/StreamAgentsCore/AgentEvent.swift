import Foundation
import StreamCore

/// Who said something.
public struct Participant: Sendable, Hashable {
    public let id: String
    public let userID: String
    public let name: String

    /// What to show for this participant: their name, or their user id when they have none.
    public var display: String { name.isEmpty ? userID : name }

    init(_ fields: [String: RawJSON]) {
        id = fields["id"]?.stringValue ?? ""
        userID = fields["user_id"]?.stringValue ?? ""
        name = fields["name"]?.stringValue ?? ""
    }
}

/// One event on a session's socket.
///
/// The fields are kept as they arrived so that an event added to the router after this SDK
/// shipped still reaches the caller, its `kind` carrying the router's name for it. Switching on
/// `kind` covers what is known; reading `self["whatever"]` covers the rest.
public struct AgentEvent: Sendable, Hashable {
    /// The router's own name for this event, always present.
    public let type: String

    /// The event's fields, flattened as the router sends them.
    public let fields: [String: RawJSON]

    /// What kind of event this is, which is one of the constants on `Kind` unless the router
    /// added it after this SDK shipped.
    public var kind: Kind { Kind(rawValue: type) }

    public init(type: String, fields: [String: RawJSON] = [:]) {
        self.type = type
        self.fields = fields
    }

    /// The router's name for an event. The events it documents are named here, and one it added
    /// after this SDK shipped is kept as it came, so a `switch` with a `default` covers both and
    /// an event named here later breaks no app.
    public struct Kind: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let joined = Kind(rawValue: "joined")
        public static let participantJoined = Kind(rawValue: "participant_joined")
        public static let participantLeft = Kind(rawValue: "participant_left")
        public static let speechStarted = Kind(rawValue: "speech_started")
        public static let speechStopped = Kind(rawValue: "speech_stopped")
        public static let hearing = Kind(rawValue: "hearing")
        public static let heard = Kind(rawValue: "heard")
        public static let decision = Kind(rawValue: "decision")
        public static let responding = Kind(rawValue: "responding")
        public static let responseDelta = Kind(rawValue: "response_delta")
        public static let reasoningDelta = Kind(rawValue: "reasoning_delta")
        public static let uiDelta = Kind(rawValue: "ui_delta")
        public static let uiCompleted = Kind(rawValue: "ui_completed")
        public static let responded = Kind(rawValue: "responded")
        public static let spoke = Kind(rawValue: "spoke")
        public static let turn = Kind(rawValue: "turn")
        public static let delegated = Kind(rawValue: "delegated")
        public static let taskSettled = Kind(rawValue: "task_settled")
        public static let taskCancelled = Kind(rawValue: "task_cancelled")
        public static let toolCall = Kind(rawValue: "tool_call")
        public static let toolCancel = Kind(rawValue: "tool_cancel")
        public static let toolHeld = Kind(rawValue: "tool_held")
        public static let toolStarted = Kind(rawValue: "tool_started")
        public static let toolUpdated = Kind(rawValue: "tool_updated")
        public static let toolRan = Kind(rawValue: "tool_ran")
        public static let toolCallStarted = Kind(rawValue: "tool_call.started")
        public static let toolCallProgress = Kind(rawValue: "tool_call.progress")
        public static let toolCallFinished = Kind(rawValue: "tool_call.finished")
        public static let transferred = Kind(rawValue: "transferred")
        public static let pressed = Kind(rawValue: "pressed")
        public static let lookedUp = Kind(rawValue: "looked_up")
        public static let backchannel = Kind(rawValue: "backchannel")
        public static let interrupted = Kind(rawValue: "interrupted")
        public static let overlapDecided = Kind(rawValue: "overlap_decided")
        public static let conversationCompacted = Kind(rawValue: "conversation_compacted")
        public static let connectorScopeRequired = Kind(rawValue: "connector_scope_required")
        public static let error = Kind(rawValue: "error")
        public static let left = Kind(rawValue: "left")
        /// A line the agent says as written rather than asking the model, such as its
        /// greeting. On a call it comes in place of `responded`, the model's answer to somebody.
        public static let said = Kind(rawValue: "said")
        /// One of the agent's utterances started being heard on the call. It comes before its
        /// `spoke`.
        public static let speaking = Kind(rawValue: "speaking")
        /// A guardrail refused the turn, saying why in `reason`.
        public static let blocked = Kind(rawValue: "blocked")
        /// One attempt at a provider: what for, which model, and how long it took.
        public static let modelCall = Kind(rawValue: "model_call")
        /// The session moved onto other models partway through a call.
        public static let modelsChanged = Kind(rawValue: "models_changed")
        /// A `tool_approval` no waiting call took, with the ids it named and `reason`.
        public static let toolApprovalIgnored = Kind(rawValue: "tool_approval_ignored")
        /// A `tool_result` no call took, with the ids it named and `reason`.
        public static let toolResultIgnored = Kind(rawValue: "tool_result_ignored")
        /// An optional connector the session opened without: `name`, `connector_id` and
        /// `reason`.
        public static let connectorUnavailable = Kind(rawValue: "connector_unavailable")
        /// A persistent text session's message as it now is: `conversation_id` and `message`.
        public static let conversationUpdated = Kind(rawValue: "conversation_updated")
        /// A command the router took, with its receipt.
        public static let commandAccepted = Kind(rawValue: "command_accepted")
        /// A command an `interrupt` naming its request stopped, with its last receipt.
        public static let commandStopped = Kind(rawValue: "command_stopped")
        /// The first frame of a socket opened with `resumable=true`: the `cursor` it carries on
        /// from, and `complete`, false when some frames after it were no longer kept.
        public static let resumed = Kind(rawValue: "resumed")
        /// Sent every `interval_ms` to a socket opened with `healthcheck=true`, so a client that
        /// cannot see the WebSocket pings can tell the socket is dead. It carries no `cursor`.
        public static let healthcheck = Kind(rawValue: "healthcheck")
    }

    public subscript(key: String) -> RawJSON {
        fields[key] ?? .nil
    }

    /// The string under `key`, or the empty string for anything else.
    ///
    /// Absent and empty are one case on purpose: the router writes `""` for a field that does
    /// not apply, so a caller that told them apart would be distinguishing nothing.
    package func string(_ key: String) -> String {
        self[key].stringValue ?? ""
    }
}

extension AgentEvent {
    /// What was said, transcribed or generated, depending on the event.
    public var text: String { string("text") }

    /// The turn this belongs to, or the empty string for events outside a turn.
    public var turnID: String { string("turn_id") }

    /// Who this is about, or nil for the events that are about nobody.
    public var participant: Participant? {
        guard case .dictionary(let fields) = self["participant"] else { return nil }
        return Participant(fields)
    }

    /// What went wrong, for `error` and for the events that carry a failure of their own.
    public var errorText: String { string("error") }
}

extension AgentEvent {
    /// A tool the model wants run, or nil when this event is not a tool call.
    public var toolCall: ToolCall? {
        guard kind == .toolCall else { return nil }
        return ToolCall(
            id: string("id"),
            name: string("name"),
            arguments: string("arguments"),
            requestID: string("request_id"),
            turnID: string("turn_id"),
            run: self["run"].boolValue ?? true,
            approved: self["approved"].boolValue ?? false)
    }

    /// A request from the model to run one of the caller's functions.
    public struct ToolCall: Sendable, Hashable {
        public let id: String
        public let name: String
        /// The arguments as the model wrote them, which is a JSON object encoded as a string.
        public let arguments: String
        /// The request and turn that asked, which its result must name again.
        public var requestID = ""
        public var turnID = ""
        /// Whether this device is the one to run it. Every watcher is sent every call, and
        /// only the one the router names answers it.
        public var run = true
        /// Whether the person already said yes to it, on a voice call, so nobody asks again.
        public var approved = false

        /// The arguments decoded, or an empty dictionary if the model wrote something else.
        public var argumentValues: [String: RawJSON] {
            guard let data = arguments.data(using: .utf8),
                let decoded = try? JSONDecoder().decode([String: RawJSON].self, from: data)
            else { return [:] }
            return decoded
        }
    }
}

extension AgentEvent {
    /// The call's whole state on a `tool_call.started`, `tool_call.progress` or
    /// `tool_call.finished`, or nil for any other event.
    public var toolCallState: ToolCallState? {
        guard kind == .toolCallStarted || kind == .toolCallProgress || kind == .toolCallFinished,
            !string("tool_call_id").isEmpty
        else { return nil }
        let dates = RouterDates()
        let date = { (key: String) in try? dates.decode(self.string(key)) }
        return ToolCallState(
            id: string("tool_call_id"),
            tool: string("tool"),
            turnID: string("turn_id"),
            status: ToolCallState.Status(rawValue: string("status")),
            progress: string("progress"),
            startedAt: date("started_at"),
            durationMS: self["duration_ms"].numberValue.flatMap { Int(exactly: $0.rounded(.towardZero)) } ?? 0,
            approvedAt: date("approved_at"),
            rejectedAt: date("rejected_at"),
            error: string("error"),
            displayTitle: string("display_title"),
            custom: self["custom"].dictionaryValue ?? [:])
    }
}

/// One tool call as the session last reported it, whichever process runs it.
public struct ToolCallState: Sendable, Hashable, Identifiable {
    /// The call's `tool_call_id`.
    public let id: String
    public let tool: String
    public let turnID: String
    public let status: Status
    /// The last thing said about the call while it runs, such as "Searching for flights", or
    /// the question it waits on. Empty for none.
    public let progress: String
    public let startedAt: Date?
    /// From `startedAt` to this report; once finished, how long the call took.
    public let durationMS: Int
    /// When a person allowed the call.
    public let approvedAt: Date?
    /// When a person declined the call, or its wait for them passed.
    public let rejectedAt: Date?
    /// Why a failed call failed, or what a declined one shows. Empty for none.
    public let error: String
    /// What the call is doing, such as "Checking the weather", as its tool was declared with.
    /// Empty for none.
    public let displayTitle: String
    /// What the tool last sent for the app to show, such as a card under the message. Kept once
    /// the call finishes. Empty for none.
    public let custom: [String: RawJSON]

    /// What to call the call in the conversation: `progress` while it runs or waits, otherwise
    /// `displayTitle`, or `tool` for a tool declared without one.
    public var title: String {
        if !status.isFinished, !progress.isEmpty { return progress }
        return displayTitle.isEmpty ? tool : displayTitle
    }

    /// Where a call stands. A value the router added after this SDK shipped is kept as it came.
    public struct Status: RawRepresentable, Sendable, Hashable {
        public let rawValue: String
        public init(rawValue: String) { self.rawValue = rawValue }

        public static let inProgress = Status(rawValue: "in_progress")
        /// Held for a person's approval.
        public static let waiting = Status(rawValue: "waiting")
        public static let success = Status(rawValue: "success")
        public static let failed = Status(rawValue: "failed")
        public static let cancelled = Status(rawValue: "cancelled")

        /// Whether the call is over.
        public var isFinished: Bool { self == .success || self == .failed || self == .cancelled }
    }
}

extension AgentEvent {
    /// A connector tool call the provider refused because the person's own connection lacks
    /// access it asked for, and the step-up consent the router began for it, or nil when this
    /// event is not one. The old grant keeps working until the step-up succeeds, and the same
    /// call works afterwards in the same session.
    ///
    /// The person grants it as they sign in to a connector: in a session opened with a
    /// `SessionOptions.returnURL` in the app's own scheme, open `authorizationURL` in a web
    /// authentication sheet whose callback is that scheme, and the router carries the consent
    /// back to the app. In a session opened without one, the launch page waits for a page of
    /// the dashboard to hand it the token, so an app cannot finish it.
    public var connectorScopeRequired: ConnectorScopeRequired? {
        guard kind == .connectorScopeRequired else { return nil }
        return ConnectorScopeRequired(
            name: string("name"),
            connectorID: string("connector_id"),
            connectionID: string("connection_id"),
            scopes: self["scopes"].stringArrayValue ?? [],
            authorizationID: string("authorization_id"),
            launchURL: string("launch_url"),
            handoffToken: string("handoff_token"),
            expiresAt: try? RouterDates().decode(string("expires_at")))
    }

    /// The access a connector tool call needs, and where the person grants it.
    public struct ConnectorScopeRequired: Sendable, Hashable {
        /// The binding's alias.
        public let name: String
        public let connectorID: String
        public let connectionID: String
        /// What the provider asked for, empty for a claims challenge.
        public let scopes: [String]
        public let authorizationID: String
        public let launchURL: String
        public let handoffToken: String
        public let expiresAt: Date?

        /// What an app opens to grant it: `launchURL` with `handoffToken` in its fragment, which
        /// no server and no Referer sees.
        public var authorizationURL: URL? {
            URL(string: "\(launchURL)#handoff_token=\(handoffToken)")
        }
    }
}

extension AgentEvent: Decodable {
    public init(from decoder: Decoder) throws {
        let fields = try decoder.singleValueContainer().decode([String: RawJSON].self)
        guard case .string(let type)? = fields["type"] else {
            throw DecodingError.dataCorruptedError(
                in: try decoder.singleValueContainer(),
                debugDescription: "a session frame needs a type")
        }
        self.init(type: type, fields: fields.filter { $0.key != "type" })
    }
}
