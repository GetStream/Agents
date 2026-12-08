import Foundation
import StreamCore

/// A message of a conversation kept in no channel, an incognito session's, in the shape a kept
/// one has in Stream Chat, so `MessageFeed` reads both alike.
///
/// Each of the person's turns is a message, and the agent's turns between two of them are one
/// reply, as the router writes a reply whose tools it waited on: their text, the latest UI, and
/// each round of thinking and each tool call as a step, generating until the agent is done
/// with it. A call waiting in the session's `approvals` asks its user on its step, as a kept
/// reply's does.
struct TurnMessage: Sendable, Equatable, Identifiable {
    /// Its first turn's id.
    let id: String
    /// Whether the agent wrote it, rather than the person.
    let isAgentReply: Bool
    let text: String
    /// When its first turn began.
    let at: Date
    /// Whether the agent is still writing it.
    let isGenerating: Bool
    /// The reply's steps, in order, as a kept reply's attachments are read into them: a round of
    /// thinking, numbered from `r1` across the reply, and each call.
    let steps: [ReplyStep]
    /// The whole of each round of thinking, by its step's id.
    let reasoning: [String: String]
    /// The reply's custom data as a kept one holds it: its UI under `ai_ui`, which
    /// `MessagePart.UI(customData:)` reads, or nothing.
    let customData: [String: RawJSON]

    /// The messages of `conversation`, oldest first.
    ///
    /// - Parameters:
    ///   - approvals: The calls waiting for the person, each of which asks on its step.
    ///   - userID: The person the session is with, whom a waiting call asks.
    ///   - isConnected: Whether the session's socket still carries the conversation. The latest
    ///     reply is written only while it does.
    static func messages(
        of conversation: Conversation,
        approvals: [ToolApprovalRequest] = [],
        userID: String,
        isConnected: Bool
    ) -> [TurnMessage] {
        var groups: [[Turn]] = []
        for turn in conversation.turns {
            if turn.speaker.isAgent, groups.last?.first?.speaker.isAgent == true {
                groups[groups.count - 1].append(turn)
            } else {
                groups.append([turn])
            }
        }
        return groups.enumerated().map { index, turns in
            // Only the latest reply can still be written: one the person asked over is as it
            // was left.
            let isLatest = index == groups.count - 1
            return TurnMessage(
                turns, isGenerating: isLatest && isConnected && turns.last?.isDone != true,
                approvals: approvals, userID: userID)
        }
    }

    private init(_ turns: [Turn], isGenerating: Bool, approvals: [ToolApprovalRequest], userID: String) {
        let first = turns[0]
        id = first.id
        at = first.at
        isAgentReply = first.speaker.isAgent
        guard isAgentReply else {
            text = first.text
            self.isGenerating = false
            steps = []
            reasoning = [:]
            customData = [:]
            return
        }
        self.isGenerating = isGenerating
        text = turns.map(\.text).filter { !$0.isEmpty }.joined(separator: "\n\n")
        var steps: [ReplyStep] = []
        var reasoning: [String: String] = [:]
        for step in turns.flatMap(\.steps) {
            switch step {
            case .reasoning(let round):
                // Numbered across the reply, which a tool's result carries on in a turn of its own.
                let id = "r\(reasoning.count + 1)"
                reasoning[id] = round.text
                steps.append(
                    .reasoning(
                        ReplyStep.Reasoning(
                            id: id, isStreaming: round.isStreaming, summary: nil, preview: nil,
                            durationMS: round.duration.map { Int(($0 * 1000).rounded()) })))
            case .toolCall(let call):
                steps.append(.toolCall(Self.step(of: call, waiting: approvals.first { $0.id == call.id }, userID: userID)))
            }
        }
        self.steps = steps
        self.reasoning = reasoning
        customData = turns.last(where: { $0.ui != nil })?.ui.map { ["ai_ui": $0.customData] } ?? [:]
    }

    /// A call's step as the router keeps it in Chat (conversation/parts.go): the title its tool
    /// was declared with, where it is, how it is going while it runs, how long it took once it
    /// ended, and what a declined one shows. One still waiting for the person asks `userID`.
    private static func step(of call: ToolCallState, waiting: ToolApprovalRequest?, userID: String) -> ReplyStep.Tool {
        var summary: String?
        if !call.status.isFinished, !call.progress.isEmpty {
            summary = call.progress
        } else if call.status == .cancelled, call.rejectedAt != nil, !call.error.isEmpty {
            summary = call.error
        }
        let asking = call.status.isFinished ? nil : waiting
        return ReplyStep.Tool(
            id: call.id, name: call.tool, displayTitle: call.displayTitle.isEmpty ? nil : call.displayTitle,
            status: asking == nil ? status(of: call) : "awaiting_approval", targetUserID: asking == nil ? nil : userID,
            arguments: nil, summary: summary, durationMS: call.status.isFinished ? call.durationMS : nil,
            approval: asking.flatMap(approval), authorization: nil)
    }

    /// A call's status as a kept step's: `running` until it ends, then how it ended. A status the
    /// router added later is passed on, which reads as still in progress.
    private static func status(of call: ToolCallState) -> String {
        switch call.status {
        case .inProgress, .waiting: "running"
        case .success: "completed"
        case .failed: "failed"
        case .cancelled: "cancelled"
        default: call.status.rawValue
        }
    }

    /// The question a waiting call asks, as its step in Stream Chat holds it. One with no title
    /// asks nothing of its own.
    private static func approval(_ waiting: ToolApprovalRequest) -> ReplyStep.Approval? {
        guard !waiting.approval.title.isEmpty else { return nil }
        return ReplyStep.Approval(
            title: waiting.approval.title, message: waiting.approval.message.nonEmpty,
            reason: Optional(waiting.reason).nonEmpty, allowTitle: waiting.approval.allowTitle.nonEmpty,
            declineTitle: waiting.approval.declineTitle.nonEmpty)
    }
}
