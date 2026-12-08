import Foundation

/// What an `AgentSessionState` shows of its conversation, as the messages, the person's actions
/// and the session's events so far have left it: the question being sent before the
/// conversation shows it, whether the agent is on it, what failed, and the answers to tool
/// calls on their way.
///
/// A value type with no network in it, as `Conversation` is, so what each of them means for
/// `messages` and `status` is decided here and tested without a session.
struct SessionChat: Sendable {
    /// The conversation's messages, as its channel, or an incognito session's socket, last left
    /// them.
    private(set) var base: [AIMessage] = []
    /// What the person asked last, shown until the conversation shows it, and kept when it could
    /// not be sent.
    private(set) var pending: Attempt?
    /// What the agent is doing, as the session last said.
    private var state: Conversation.State = .idle
    /// The newest message when the question was sent: a newer one is the question showing.
    private var anchor: String?
    /// What `retry()` asks again.
    private var lastAttempt: Attempt?
    /// Whether a question was sent and its answer has not begun showing.
    private var inFlight = false
    /// Whether the agent was answering since the question was sent, so its going quiet ends it.
    private var sawActive = false
    private var sendError: AgentsError?
    /// Whether the model, or the speech-to-speech model on a call, failed writing the answer.
    private var agentFailed = false
    /// Whether the person stopped the answer, so the agent counts as idle until it answers again.
    private var stopped = false
    /// The reply the person stopped, which no longer counts as being written.
    private var stoppedMessageID: String?
    /// The answers to tool calls on their way, or that failed, by the call's id.
    private(set) var decisions: [String: Decision] = [:]

    /// A question as the person asked it.
    struct Attempt: Sendable, Equatable {
        let text: String
        let attachments: [URL]
        var reasoningEffort: String? = nil
        var uiAction: [String: RawJSON]? = nil
    }

    /// How an answer to a tool call is going.
    struct Decision: Sendable, Equatable {
        var isSending: Bool
        var failed: Bool
    }

    /// The id the question being sent shows under.
    static let pendingID = "__pending_user_message__"

    /// The question that could not be sent, shown with its error, which asking again sends.
    var unsent: Attempt? { sendError == nil ? nil : pending }

    /// The conversation as it shows: each call's answer on its way or failed on its card, and
    /// the question being sent last.
    var messages: [AIMessage] {
        var shown = decisions.isEmpty ? base : base.map(overlaid)
        // A reply the person stopped is as it was left, whatever the channel still says of it.
        if let stoppedMessageID, let index = shown.firstIndex(where: { $0.id == stoppedMessageID }) {
            shown[index].isGenerating = false
        }
        if let pending {
            shown.append(
                AIMessage(
                    id: Self.pendingID, role: .user, text: pending.text,
                    attachments: pending.attachments.map { url in
                        MessageFeed.isAudioFile(url)
                            ? MessageAttachment(kind: .audio, url: url, name: url.lastPathComponent, mimeType: "audio/*")
                            : .image(url, name: url.lastPathComponent)
                    }))
        }
        return shown
    }

    var status: ThinkingStatus {
        Self.status(
            of: base, inFlight: inFlight, state: stopped ? .idle : state, sendError: sendError, agentFailed: agentFailed,
            stoppedMessageID: stoppedMessageID)
    }

    /// Takes in the conversation's messages. The question shows once a message newer than the one
    /// before it does, and the answer has begun once that message is the agent's.
    mutating func received(_ messages: [AIMessage]) {
        base = messages
        let waiting = Set(
            messages.flatMap(\.parts).compactMap { part -> String? in
                guard case .tool(let call) = part, call.status.requiresUserAction else { return nil }
                return call.id
            })
        decisions = decisions.filter { waiting.contains($0.key) }
        if let stoppedMessageID {
            let stillWritten = messages.contains { $0.id == stoppedMessageID && $0.isGenerating }
            let newerWritten = messages.contains { $0.id != stoppedMessageID && $0.isGenerating }
            if !stillWritten || newerWritten {
                self.stoppedMessageID = nil
            }
        }
        guard let last = messages.last, last.id != anchor else { return }
        if pending != nil, sendError == nil {
            pending = nil
            if last.role == .assistant {
                inFlight = false
            }
        } else if inFlight, last.role == .assistant {
            inFlight = false
        }
    }

    /// Takes in what the agent is doing. Once it was answering and went quiet, the question is
    /// answered.
    mutating func changed(_ state: Conversation.State) {
        self.state = state
        if state.isAnswering {
            sawActive = true
        } else if sawActive, inFlight {
            sawActive = false
            inFlight = false
        }
    }

    /// Shows `attempt` as being sent.
    mutating func send(_ attempt: Attempt) {
        lastAttempt = attempt
        anchor = base.last?.id
        sendError = nil
        agentFailed = false
        stopped = false
        stoppedMessageID = nil
        sawActive = false
        pending = attempt
        inFlight = true
    }

    /// Shows why `attempt` could not be sent, and keeps it shown. With no attempt, what failed is
    /// something else the person did, such as loading older messages.
    mutating func failed(_ attempt: Attempt?, _ error: AgentsError) {
        inFlight = false
        sendError = error
        if let attempt {
            pending = attempt
        }
    }

    /// The person stopped the answer: the reply being written no longer counts as written, and
    /// the agent as idle until it answers again.
    mutating func stop() {
        let wasBusy = status.isBusy
        inFlight = false
        stopped = true
        sawActive = false
        if let written = base.last(where: \.isGenerating) {
            stoppedMessageID = written.id
            pending = nil
        } else if wasBusy || (anchor != nil && base.last.map { $0.id != anchor } == true) {
            pending = nil
        }
    }

    /// Dismisses the error. A question that could not be sent is taken back with it.
    mutating func clearError() {
        if sendError != nil {
            pending = nil
        }
        sendError = nil
        agentFailed = false
    }

    /// What to ask again: the last question, unless the error is one asking again cannot help,
    /// which is dismissed instead, as is any error when there is nothing to ask.
    mutating func retry() -> Attempt? {
        if case .error(_, _, false) = status {
            agentFailed = false
            return nil
        }
        if let attempt = lastAttempt ?? pending {
            return attempt
        }
        clearError()
        return nil
    }

    /// The model failed writing the answer, so nothing more of it comes.
    mutating func couldNotAnswer() {
        agentFailed = true
        inFlight = false
        stopped = false
    }

    /// The agent began answering.
    mutating func responding() {
        agentFailed = false
        stopped = false
    }

    /// Starts sending an answer to call `id`, unless one is already on its way.
    mutating func deciding(_ id: String) -> Bool {
        guard decisions[id]?.isSending != true else { return false }
        decisions[id] = Decision(isSending: true, failed: false)
        return true
    }

    /// The answer to call `id` could not be sent, so the person can answer again.
    mutating func decisionFailed(_ id: String) {
        decisions[id] = Decision(isSending: false, failed: true)
    }

    /// Forgets the answer to call `id`: the router ignored it, or the person backed out.
    mutating func forget(_ id: String) {
        decisions[id] = nil
    }

    /// What the agent is doing about the latest question: writing while a reply is generating,
    /// thinking while the question is on its way or the agent works on it, and otherwise what
    /// went wrong, or nothing.
    static func status(
        of messages: [AIMessage], inFlight: Bool, state: Conversation.State, sendError: AgentsError?, agentFailed: Bool,
        stoppedMessageID: String?
    ) -> ThinkingStatus {
        if messages.contains(where: { $0.isGenerating && $0.id != stoppedMessageID }) {
            return .streaming
        }
        if inFlight || state.isAnswering {
            guard case .working(let skills) = state else { return .thinking() }
            return .thinking(label: skills.isEmpty ? "Checking sources…" : workingLabel(skills))
        }
        if let sendError {
            return .error(message: sendError.localizedDescription, cause: sendError, canRetry: true)
        }
        if agentFailed {
            return .error(message: "The agent couldn't answer.", canRetry: false)
        }
        return .idle
    }

    private func overlaid(_ message: AIMessage) -> AIMessage {
        var message = message
        message.parts = message.parts.map { part in
            guard case .tool(var call) = part, let decision = decisions[call.id] else { return part }
            call.approval?.isSending = decision.isSending
            call.approval?.failed = decision.failed
            call.authorization?.isSending = decision.isSending
            call.authorization?.failed = decision.failed
            return .tool(call)
        }
        return message
    }
}

extension Conversation.State {
    /// Whether the agent is answering: the model writing, or skills working on it.
    package var isAnswering: Bool {
        switch self {
        case .responding, .working: true
        case .idle, .listening, .ended: false
        }
    }
}
