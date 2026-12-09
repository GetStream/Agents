import Foundation
import StreamChat
import StreamCore

/// A message of a conversation with an agent as the router keeps it: one of the Stream Chat
/// channel the session is kept in, or, for an incognito session, which keeps none, one of its
/// turns. `MessageFeed` reads them, and `AIMessage` is what the state shows of one.
struct AgentMessage: Sendable {
    let id: String
    /// The agent's replies, which the router marks `ai_generated`, and the person's messages.
    let role: MessageRole
    let text: String
    let isGenerating: Bool
    /// The reply's steps, in the order they happened: each round of reasoning and each tool call.
    let parts: [ReplyStep]
    let attachments: [MessageAttachment]
    /// The UI the agent wrote for the reply. While the reply is written, the UI the session's
    /// socket streamed for it, which comes before the channel catches up.
    let ui: MessagePart.UI?
    /// The message's custom data as Stream Chat keeps it. An incognito session's turns hold only
    /// their UI.
    let customData: [String: RawJSON]

    /// Who wrote it, the author's user id. Empty for an incognito session's turns.
    let writtenBy: String
    /// Whether it is an incognito session's turn, which its own socket carried rather than a
    /// channel anybody in it can post to.
    let isTurn: Bool
    /// The request and the turn the reply was written for (its `support_runtime`), which answering
    /// a tool call it shows carries. Empty when it has none.
    let requestID: String
    let turnID: String
    /// When Stream Chat says it was written. Nil for an incognito session's turns.
    let createdAt: Date?
    /// The response it belongs to (its `support_branch`), as the router marks the question and
    /// reply of a turn written in a conversation it records. Empty for one with no mark, such as
    /// a turn spoken on a call.
    let responseID: String
    /// Each reply's thinking in full, from the channel's live updates.
    private let reasoning: LiveReasoning
    /// The whole of each round of an incognito reply's thinking, by its step.
    private let thinking: [String: String]

    /// One of the channel's messages, with the UI the socket streamed for it while it is written
    /// in `customData`.
    init(_ message: ChatMessage, reasoning: LiveReasoning, customData: [String: RawJSON]?) {
        self.init(
            id: message.id, text: message.text, extraData: message.extraData, writtenBy: message.author.id,
            steps: message.allAttachments.map { (type: $0.type.rawValue, payload: $0.payload) },
            attachments: message.imageAttachments.map { .image($0.imageURL, name: $0.title) }
                + message.fileAttachments.map {
                    .file($0.assetURL, name: $0.title, size: $0.file.size, mimeType: $0.file.mimeType.nonBlank)
                },
            createdAt: message.createdAt, reasoning: reasoning, customData: customData)
    }

    /// A message of a branch the conversation's channel no longer shows, as the router kept it.
    init(_ message: BranchMessage) {
        self.init(
            id: message.id, text: message.text, extraData: message.custom, writtenBy: message.userId,
            steps: message.attachments.compactMap { attachment in
                guard let type = attachment["type"]?.stringValue,
                    let payload = try? JSONEncoder().encode(attachment)
                else { return nil }
                return (type: type, payload: payload)
            },
            createdAt: message.createdAt)
    }

    /// One of the channel's messages, by what it holds: its custom data, its author, and its
    /// attachments' types and payloads, of which the router's steps become `parts`.
    init(
        id: String, text: String, extraData: [String: RawJSON], writtenBy: String,
        steps: [(type: String, payload: Data)], attachments: [MessageAttachment] = [], createdAt: Date? = nil,
        reasoning: LiveReasoning = LiveReasoning(), customData: [String: RawJSON]? = nil
    ) {
        self.id = id
        role = LiveUI.isAgentReply(extraData) ? .assistant : .user
        self.text = text
        isGenerating = extraData["generating"]?.boolValue == true
        parts = ReplyStep.steps(from: steps)
        self.attachments = attachments
        ui = MessagePart.UI(customData: customData ?? extraData)
        self.customData = extraData
        self.writtenBy = writtenBy
        isTurn = false
        let runtime = extraData["support_runtime"]?.dictionaryValue
        requestID = runtime?["command_id"]?.stringValue ?? ""
        turnID = runtime?["turn_id"]?.stringValue ?? ""
        self.createdAt = createdAt
        responseID = extraData["support_branch"]?.dictionaryValue?["response_id"]?.stringValue ?? ""
        self.reasoning = reasoning
        thinking = [:]
    }

    /// One of an incognito session's, whose steps and thinking are its session's.
    init(_ message: TurnMessage) {
        id = message.id
        role = message.isAgentReply ? .assistant : .user
        text = message.text
        isGenerating = message.isGenerating
        parts = message.steps
        attachments = []
        ui = MessagePart.UI(customData: message.customData)
        customData = message.customData
        writtenBy = ""
        isTurn = true
        requestID = ""
        turnID = ""
        createdAt = nil
        responseID = ""
        reasoning = LiveReasoning()
        thinking = message.reasoning
    }

    /// Whether `call`'s question, or sign-in, is for the person `userID` to answer here: the
    /// agent wrote the message, or the session's socket carried it, and the call waits for them,
    /// or for nobody named. Anybody in the channel can post a step under a real call's id.
    func asks(_ userID: String, about call: ReplyStep.Tool, agentID: String) -> Bool {
        guard isTurn || (!agentID.isEmpty && writtenBy == agentID) else { return false }
        return call.targetUserID == nil || call.targetUserID == userID
    }

    /// A stored step keeps only the opening of its thinking; the whole of it came with the live
    /// updates, while the reply was being written.
    func reasoningText(for step: ReplyStep.Reasoning) -> String? {
        thinking[step.id] ?? reasoning[message: id, step: step.id]
    }
}
