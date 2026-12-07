import Combine
import Foundation
import StreamChat
import StreamChatAI
import StreamCore
import SwiftUI
import UIKit

extension AIConversation where Message == AgentMessage {
    /// The conversation of `session`, for StreamChatAI's `AIConversationView` and
    /// `AIComposerView`: its messages as the router keeps them, and what the person asks sent to
    /// the session. It opens the session's channel first, and throws if it can't.
    ///
    /// ```swift
    /// let conversation = try await AIConversation(session: session)
    ///
    /// AIConversationView(conversation: conversation)
    ///     .safeAreaInset(edge: .bottom) { AIComposerView(conversation: conversation) }
    /// ```
    ///
    /// - Parameters:
    ///   - session: The session the conversation is with. Closing it stays yours.
    ///   - actions: What the conversation's views offer. Rating replies by default: the router
    ///     can't write a reply again, or answer an edited message in place of the replies after it.
    ///   - callbackScheme: The scheme of the session's `SessionOptions.returnURL`, which offers
    ///     the person to sign in when one of the agent's connectors waits for their account.
    public convenience init(
        session: AgentSession, actions: AIConversationActions = .rate, callbackScheme: String? = nil
    ) async throws {
        let transport = try await AgentTransport(session, callbackScheme: callbackScheme)
        self.init(transport: transport, approver: transport.approver, actions: actions)
    }
}

/// How StreamChatAI's `AIConversation` reaches an agent: the session that answers, and the Stream
/// Chat channel the router keeps the conversation in. `AIConversation(session:)` makes one, and
/// you make one yourself to set the conversation up further:
///
/// ```swift
/// let transport = try await AgentTransport(session)
/// let conversation = AIConversation(transport: transport, approver: transport.approver, actions: .rate)
/// ```
///
/// The router writes the conversation into the channel: the person's question, then the reply,
/// with its steps (each round of reasoning and each tool call). The transport shows the channel's
/// messages, each reply with the whole of its thinking and, while it is written, the UI the
/// session's socket streamed for it. It asks through the session, since the agent doesn't answer
/// a message sent to the channel, and says what the agent is doing before its reply shows
/// anything. An incognito session keeps no channel: its messages are its turns, as its socket
/// carries them, gone once it closes.
///
/// The photos the person picked go with the question, each shrunk to 1280 pixels on its longest
/// side; any other file is refused. The router can't write a reply in the channel again, so a
/// regenerate or an edit asks the question again, after what is there.
@MainActor
public final class AgentTransport: AIConversationTransport {
    /// The session the conversation is with. Closing it stays yours.
    public let session: AgentSession

    private let callbackScheme: String?
    /// The session's channel, or nil for an incognito session.
    private let channel: ChatChannelController?
    private let listener: Listener?
    private var feed: AIConversationFeed<AgentMessage>?
    /// What the feed was last told, which a tool call's answer reads the call from.
    private(set) var messages: [AgentMessage] = []
    /// Each reply's thinking in full, from its live updates. A stored step keeps only its opening.
    private var reasoning = LiveReasoning()
    /// Each reply's UI as the session's socket streams it, which shows before the channel catches
    /// up.
    private var liveUI = LiveUI()
    /// What the conversation was last told the agent is doing.
    private var activity: AIAgentActivity?
    /// Hears the messages, and whether there are older ones, each time the feed is told them:
    /// `AgentSessionState` shows the same conversation in types of its own.
    private var observer: (([AgentMessage], _ hasOlderMessages: Bool) -> Void)?
    /// An incognito session as its socket last left it.
    private var unkept = (conversation: Conversation(), approvals: [ToolApprovalRequest](), isConnected: false)
    private var following: Set<AnyCancellable> = []

    /// Opens the session's channel, unless it is incognito, and follows it and the session.
    ///
    /// - Parameter callbackScheme: The scheme of the session's `SessionOptions.returnURL`, for
    ///   `approver` to offer the person to sign in when a connector waits for their account.
    public init(_ session: AgentSession, callbackScheme: String? = nil) async throws {
        self.session = session
        self.callbackScheme = callbackScheme
        if session.session.conversationID.isEmpty {
            channel = nil
            listener = nil
        } else {
            let channel = try await session.chat()
            try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, any Error>) in
                channel.synchronize { error in
                    if let error { done.resume(throwing: error) } else { done.resume() }
                }
            }
            self.channel = channel
            // The client's events rather than the channel's list: the list can fold several live
            // updates into one, and each update carries its own window of the reply's thinking.
            listener = Listener(channel: channel)
        }
        listener?.messagesChanged = { [weak self] in self?.publish() }
        listener?.messageUpdated = { [weak self] message in self?.read(message) }
        follow()
    }

    /// Answers, as the session's user, the questions of the tools that ask first, and, with a
    /// `callbackScheme`, the sign-ins the agent's connectors wait for: a sign-in opens in a web
    /// authentication sheet, and "Not now" declines it.
    public var approver: AIToolApprover {
        let session = session
        return AIToolApprover(
            userID: session.session.userID, clientID: AIClientIdentity.installID,
            authorizer: callbackScheme.map { scheme in
                AIToolAuthorizer(callbackScheme: scheme) { call in try await session.declineLogin(call.id) }
            }
        ) { call, allowed in
            try await self.decide(call.id, allowed: allowed)
        }
    }

    public func connect(_ feed: AIConversationFeed<AgentMessage>) {
        self.feed = feed
        publish()
        feed.update(activity: activity)
    }

    /// Hands `observer` what the conversation holds, now and each time it changes, as a feed is.
    func observe(_ observer: @escaping ([AgentMessage], _ hasOlderMessages: Bool) -> Void) {
        self.observer = observer
        publish()
    }

    /// Asks, with the photos the person picked.
    public func send(_ request: AIConversationRequest<AgentMessage>) async throws {
        let images = try await Self.images(request.attachments)
        try await session.responses.create(request.text, images: images)
    }

    /// Stops the reply in flight. What was written so far stays.
    public func stop() async throws {
        try await session.interrupt()
    }

    /// Loads the channel's messages before the oldest one loaded.
    public func loadOlderMessages() async throws {
        guard let channel else { return }
        try await withCheckedThrowingContinuation { (done: CheckedContinuation<Void, any Error>) in
            channel.loadPreviousMessages { error in
                if let error { done.resume(throwing: error) } else { done.resume() }
            }
        }
        publish()
    }

    /// Answers a tool call's question from the card that shows it. A call the router holds
    /// itself, such as a connector's that asks first, and a card the channel kept from before
    /// this session's socket opened, name a call the socket was never asked, so the answer
    /// carries what the agent's reply shows of it. Only the agent's own reply is read: anybody
    /// else in the channel can post a step under a real call's id, with arguments they chose.
    /// Throws when no reply of the agent's shows the call waiting and the session holds none by
    /// its id, so the card can be answered again.
    func decide(_ id: String, allowed: Bool) async throws {
        if let shown = Self.shown(id, in: messages, agentID: session.session.agentID) {
            return try await session.decide(shown, allowed: allowed)
        }
        guard session.approvals.contains(where: { $0.id == id }) else {
            throw AgentsError.configuration("no reply of the agent's shows tool call \(id) waiting for an answer")
        }
        try await session.decide(id, allowed: allowed)
    }

    /// Tool call `id` as the newest of the agent's replies in `messages` that shows it waiting
    /// for the person shows it, or nil.
    static func shown(_ id: String, in messages: [AgentMessage], agentID: String) -> ShownToolCall? {
        guard !agentID.isEmpty else { return nil }
        for message in messages.reversed() where message.writtenBy == agentID {
            guard let step = message.parts.lazy.compactMap(\.toolCall)
                .first(where: { $0.id == id && $0.status == .awaitingApproval })
            else { continue }
            return ShownToolCall(
                id: step.id, name: step.name, arguments: step.arguments.map { String(decoding: $0, as: UTF8.self) },
                writtenBy: message.writtenBy, targetUserID: step.targetUserID ?? "", requestID: message.requestID,
                turnID: message.turnID)
        }
        return nil
    }

    /// What the agent is doing while its reply shows nothing yet: thinking, or running skills.
    static func activity(_ state: Conversation.State) -> AIAgentActivity? {
        switch state {
        case .responding:
            AIAgentActivity(state: .thinking)
        case .working(let skills):
            AIAgentActivity(state: .checkingExternalSources, text: skills.isEmpty ? nil : workingLabel(skills))
        default:
            nil
        }
    }

    /// Whether the agent couldn't write its reply: the model, or the speech-to-speech model on a
    /// call, failed. That leaves nothing in the channel; only the session says so.
    static func couldNotAnswer(_ event: AgentEvent) -> Bool {
        ["llm", "sts"].contains(event.string("context"))
    }

    /// Each file as an image for the model, a JPEG data URI at most 1280 pixels on its longest
    /// side: a phone has nowhere public to put a photo, and one straight off the camera is
    /// several megabytes, more than a model needs to read it. `send(_:)` asks with them; an app
    /// that asks itself, such as with options of its own, passes them to `responses.create`.
    /// Throws for a file that is not an image.
    @concurrent public nonisolated static func images(_ files: [URL]) async throws -> [ImageSource] {
        try files.map { file in
            guard let image = UIImage(contentsOfFile: file.path),
                let jpeg = resized(image, longestSide: 1280).jpegData(compressionQuality: 0.7)
            else {
                throw AgentsError.configuration("\(file.lastPathComponent) is not a photo: the agent takes only photos")
            }
            return ImageSource(url: "data:image/jpeg;base64," + jpeg.base64EncodedString())
        }
    }

    private nonisolated static func resized(_ image: UIImage, longestSide: CGFloat) -> UIImage {
        let scale = min(1, longestSide / max(image.size.width, image.size.height))
        let size = CGSize(width: (image.size.width * scale).rounded(), height: (image.size.height * scale).rounded())
        let format = UIGraphicsImageRendererFormat.default()
        format.scale = 1
        return UIGraphicsImageRenderer(size: size, format: format).image { _ in
            image.draw(in: CGRect(origin: .zero, size: size))
        }
    }

    private func follow() {
        // Published from the main actor, which is where the session changes. Each comes before
        // the session holds it, so the value handed over is what is read.
        session.$conversation
            .sink { [weak self] conversation in MainActor.assumeIsolated { self?.changed(conversation) } }
            .store(in: &following)
        session.on(.error) { [weak self] event in self?.failed(event) }
            .store(in: &following)
        guard channel == nil else { return }
        Publishers.CombineLatest3(session.$conversation, session.$approvals, session.$isConnected)
            .sink { [weak self] conversation, approvals, isConnected in
                MainActor.assumeIsolated {
                    self?.unkept = (conversation, approvals, isConnected)
                    self?.publish()
                }
            }
            .store(in: &following)
    }

    /// Tells the conversation what it holds: the channel's messages, each reply with the whole of
    /// its thinking and, while it is written, the UI the socket streamed for it, and whether there
    /// are older ones. An incognito session's messages are its turns.
    private func publish() {
        guard feed != nil || observer != nil else { return }
        guard let channel else {
            messages = TurnMessage.messages(
                of: unkept.conversation, approvals: unkept.approvals, userID: session.session.userID,
                isConnected: unkept.isConnected
            ).map(AgentMessage.init)
            feed?.update(messages: messages)
            feed?.update(hasOlderMessages: false)
            observer?(messages, false)
            return
        }
        let shown = channel.messages.reversed().filter { $0.deletedAt == nil }
        let live = liveUI.overlay(shown)
        messages = shown.map { AgentMessage($0, reasoning: reasoning, customData: live[$0.id]) }
        let hasOlderMessages = channel.state == .remoteDataFetched && !channel.hasLoadedAllPreviousMessages
        feed?.update(messages: messages)
        feed?.update(hasOlderMessages: hasOlderMessages)
        observer?(messages, hasOlderMessages)
    }

    /// Takes in the UI the socket streamed, and tells the conversation what the agent is doing.
    private func changed(_ conversation: Conversation) {
        if channel != nil, liveUI.observe(conversation) {
            // A reply's UI grows a statement at a time: the reply makes room for each, and its
            // text gives way to the UI, rather than jumping.
            withAnimation(UIAccessibility.isReduceMotionEnabled ? nil : .easeInOut(duration: 0.35)) {
                publish()
            }
        }
        let activity = Self.activity(conversation.state)
        guard activity != self.activity else { return }
        self.activity = activity
        feed?.update(activity: activity)
    }

    private func failed(_ event: AgentEvent) {
        guard Self.couldNotAnswer(event) else { return }
        // No text: the router's is the provider's own error, which isn't for people to read, and
        // the conversation says it in words of its own.
        activity = AIAgentActivity(state: .error)
        feed?.update(activity: activity)
    }

    private func read(_ message: ChatMessage) {
        let before = reasoning
        reasoning.read(message)
        if reasoning != before {
            publish()
        }
    }
}

/// Hands the transport the channel's changes and the live updates of its messages, as Stream Chat
/// tells a controller's delegate, which stays out of the transport's API.
@MainActor
private final class Listener: ChatChannelControllerDelegate, EventsControllerDelegate {
    var messagesChanged: () -> Void = {}
    var messageUpdated: (ChatMessage) -> Void = { _ in }
    private let channel: ChatChannelController
    private let events: EventsController

    init(channel: ChatChannelController) {
        self.channel = channel
        events = channel.client.eventsController()
        channel.delegate = self
        events.delegate = self
    }

    func channelController(
        _ channelController: ChatChannelController, didUpdateMessages changes: [ListChange<ChatMessage>]
    ) {
        messagesChanged()
    }

    func eventsController(_ controller: EventsController, didReceiveEvent event: Event) {
        guard let event = event as? MessageUpdatedEvent, event.cid == channel.cid else { return }
        messageUpdated(event.message)
    }
}
