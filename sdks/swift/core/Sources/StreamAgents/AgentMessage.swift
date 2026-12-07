import Foundation
import StreamChat
import StreamChatAI
import StreamCore

/// A message of a conversation with an agent, as StreamChatAI's views show it: one of the Stream
/// Chat channel the session is kept in, or, for an incognito session, which keeps none, one of its
/// turns. `AgentTransport` makes them, for an `AIConversation`.
public struct AgentMessage: StreamChatAI.AIMessage {
    public let id: String
    /// `assistant` for the agent's replies, which the router marks `ai_generated`, and `user` for
    /// the person's messages.
    public let role: AIMessageRole
    public let text: String
    public let isGenerating: Bool
    /// The reply's steps, in the order they happened: each round of reasoning and each tool call.
    public let parts: [AIMessagePart]
    public let attachments: [AIMessageAttachment]
    /// The UI the agent wrote for the reply, which shows in place of its text where the
    /// conversation's `AIUIHost` can show it. While the reply is written, the UI the session's
    /// socket streamed for it, which comes before the channel catches up.
    public let uiDocument: AIUIDocument?
    /// The message's custom data as Stream Chat keeps it, such as `interrupted` on a reply the
    /// caller cut off, for a view of your own to show such a message differently. An incognito
    /// session's turns hold only their UI.
    public let customData: [String: RawJSON]

    /// Who wrote it, the author's user id. Empty for an incognito session's turns.
    let writtenBy: String
    /// The request and the turn the reply was written for (its `support_runtime`), which answering
    /// a tool call it shows carries. Empty when it has none.
    let requestID: String
    let turnID: String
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
                    .file($0.assetURL, name: $0.title, size: $0.file.size, mimeType: $0.file.mimeType)
                },
            reasoning: reasoning, customData: customData)
    }

    /// One of the channel's messages, by what it holds: its custom data, its author, and its
    /// attachments' types and payloads, of which the router's steps become `parts`.
    init(
        id: String, text: String, extraData: [String: RawJSON], writtenBy: String,
        steps: [(type: String, payload: Data)], attachments: [AIMessageAttachment] = [],
        reasoning: LiveReasoning = LiveReasoning(), customData: [String: RawJSON]? = nil
    ) {
        self.id = id
        role = LiveUI.isAgentReply(extraData) ? .assistant : .user
        self.text = text
        isGenerating = extraData["generating"]?.boolValue == true
        parts = AIMessagePart.parts(from: steps)
        self.attachments = attachments
        uiDocument = AIUIDocument(customData: customData ?? extraData)
        self.customData = extraData
        self.writtenBy = writtenBy
        let runtime = extraData["support_runtime"]?.dictionaryValue
        requestID = runtime?["command_id"]?.stringValue ?? ""
        turnID = runtime?["turn_id"]?.stringValue ?? ""
        self.reasoning = reasoning
        thinking = [:]
    }

    /// One of an incognito session's, whose steps and thinking are its session's.
    init(_ message: TurnMessage) {
        id = message.id
        role = message.isAgentReply ? .assistant : .user
        text = message.text
        isGenerating = message.isGenerating
        parts = AIMessagePart.parts(from: message.steps.map { (type: $0.type, payload: $0.payload) })
        attachments = []
        uiDocument = AIUIDocument(customData: message.customData)
        customData = message.customData
        writtenBy = ""
        requestID = ""
        turnID = ""
        reasoning = LiveReasoning()
        thinking = message.reasoning
    }

    /// A stored step keeps only the opening of its thinking; the whole of it came with the live
    /// updates, while the reply was being written.
    public func reasoningText(for step: AIReasoningPart) -> String? {
        thinking[step.id] ?? reasoning[message: id, step: step.id]
    }
}
