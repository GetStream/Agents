import Foundation
import Combine
import Observation
import StreamChatA2UI
import StreamChatAI
import StreamChatOpenUI
import StreamAgents

/// How Stream's `AIConversation` reaches Juno: the session that answers the conversation, and
/// the channel the router keeps it in.
///
/// The router writes everything there. Asking goes through the session, which records the
/// question in the channel and answers it there: the reply's text, and its steps (each round
/// of reasoning and each tool call) as attachments. The session's socket is what runs this
/// phone's tools and carries the person's answers to the ones that ask first, on a call too.
/// What the conversation shows of it, and how it answers a tool's question, is the SDK's
/// `AgentTransport`, once the session is open; this adds what is Juno's own.
///
/// A new conversation has no session until it is first written or talked to, which opens one.
/// The router keeps a conversation in Chat and cannot rewind it, so a reply is not written
/// again and a message is not edited: asking for either asks the question again.
///
/// An incognito conversation has no channel: its session keeps nothing. Its messages are the
/// session's turns, as its socket carries them, and they are gone once the conversation closes.
@MainActor
@Observable
final class AgentChat: AIConversationTransport {
    /// The session, once the conversation has one.
    private(set) var session: AgentSession?

    /// The session once something was asked in it or said on its call. A new conversation
    /// joins the list then.
    private(set) var usedSessionID: String?

    /// The session's tool calls waiting for the person. The session is an `ObservableObject`,
    /// which Observation does not see into, so views follow them through here.
    private(set) var approvals: [ToolApprovalRequest] = []

    /// What the session last said went wrong, followed the same way.
    private(set) var sessionFailure: String?

    /// Whether a carried-on conversation's messages are still being read, so the screen waits
    /// for them rather than greeting a new conversation. It is false once they are published,
    /// in the same update.
    private(set) var isReading: Bool

    /// Why telling the agent what the person did in a reply's UI failed, or nil.
    private(set) var failure: String?

    /// The UI the agent writes for some replies, in A2UI or OpenUI, whichever it was told.
    typealias UI = AIUIHost<AIUIRendererPair<A2UIRenderer, OpenUIRenderer>>

    /// Shows the UI the agent writes for some replies, such as an interactive trip plan, with the
    /// phone's own components, and sends what the person does in it back. It is made again when
    /// the brand changes, so the conversation shows the new one at once.
    private(set) var ui: UI?

    /// The brand the conversation's UI wears.
    private(set) var brand = Brand.chosen

    /// The table the seat selector's tool reserved in this conversation, or nil.
    private(set) var reservation: Reservation?

    /// The composer option that asks with a higher reasoning effort.
    static let thinkHarder = "think_harder"

    /// The conversation to carry on, or nil for a new one.
    @ObservationIgnored private let sessionID: String?
    /// Whether a new conversation keeps nothing: no channel, no list, nothing remembered.
    @ObservationIgnored private let isIncognito: Bool
    /// What the conversation shows of the session, once it is open.
    @ObservationIgnored private var transport: AgentTransport?
    @ObservationIgnored private var feed: AIConversationFeed<AgentMessage>?
    @ObservationIgnored private var following: Set<AnyCancellable> = []
    /// The session being opened, so asking while it opens waits for it rather than opening a
    /// second one.
    @ObservationIgnored private var opening: Task<AgentSession, any Error>?
    /// The tools the cards in the conversation brought to its session, by name, so a card shown
    /// again, such as after scrolling back to it, does not bring its tool twice.
    @ObservationIgnored private var brought: Set<String> = []

    init(sessionID: String?, isIncognito: Bool = false) {
        self.sessionID = sessionID
        self.isIncognito = isIncognito
        isReading = sessionID != nil
        ui = makeUI()
    }

    /// A host for the agent's UI in the conversation's brand, whose actions ask the agent in
    /// this conversation. Voice mode shows the UI of what is said on the call with one of its own.
    func makeUI() -> UI {
        AIUIHost(components: TripComponents.all) {
            A2UIRenderer(theme: brand.a2uiTheme)
            OpenUIRenderer(theme: brand.openUITheme)
        } send: { [weak self] action in
            try await self?.answer(action)
        }
    }

    /// Has the conversation's UI wear `brand`.
    func wear(_ brand: Brand) {
        guard brand != self.brand else { return }
        self.brand = brand
        ui = makeUI()
    }

    /// Answers the questions of the tools that ask first, and the sign-ins the agent's
    /// connectors wait for, as the person signed in here. A sign-in opens in a web
    /// authentication sheet, which the router hands back to this app once the provider has
    /// answered; "Not now" ends the call without it. The conversation is made before its
    /// session, so a question opens it, and the transport's approver answers it.
    var approver: AIToolApprover {
        AIToolApprover(
            userID: Assistant.user.id, clientID: AIClientIdentity.installID,
            authorizer: AIToolAuthorizer(callbackScheme: Assistant.callbackScheme) { [weak self] call in
                try await self?.open().declineLogin(call.id)
            }
        ) { [weak self] call, allowed in
            guard let self else { return }
            try await open()
            try await transport?.approver.decide(call, allowed)
        }
    }

    func connect(_ feed: AIConversationFeed<AgentMessage>) {
        self.feed = feed
        transport?.connect(feed)
    }

    /// Asks, with the photos the composer holds and, for Think harder, more time to reason.
    func send(_ request: AIConversationRequest<AgentMessage>) async throws {
        let session = try await use()
        let images = try await AgentTransport.images(request.attachments)
        _ = try await session.responses.create(
            request.text, images: images,
            reasoningEffort: request.chatOption?.id == Self.thinkHarder ? "high" : nil)
    }

    /// Gives the agent a tool a card in the conversation brings, the first time the card shows.
    /// A carried-on conversation shows its cards while its socket opens, so this waits for it.
    func bring(_ tool: AgentTool) async {
        guard brought.insert(tool.name).inserted else { return }
        do {
            try await open().add(tools: [tool])
        } catch {
            brought.remove(tool.name)
            failure = error.localizedDescription
        }
    }

    /// Takes back a tool a card brought, once the card has done what it was for.
    func withdraw(_ name: String) async {
        guard brought.remove(name) != nil else { return }
        do {
            try await open().remove(toolNamed: name)
        } catch {
            failure = error.localizedDescription
        }
    }

    /// Keeps the table the seat selector's tool reserved, and takes the tool back: the card has
    /// done what it was for. The tool's answer does not wait for that.
    func reserved(_ reservation: Reservation) {
        self.reservation = reservation
        Task { await withdraw(SeatSelector.reserveTableTool) }
    }

    /// Stops the reply in flight. What was written so far is kept.
    func stop() async throws {
        try await open().interrupt()
    }

    /// Loads the messages before the oldest one loaded.
    func loadOlderMessages() async throws {
        try await transport?.loadOlderMessages()
    }

    /// The conversation's session, opened the first time it is asked for: the one it carries on,
    /// or a new one for a new conversation.
    @discardableResult
    func open() async throws -> AgentSession {
        if let session { return session }
        if let opening { return try await opening.value }
        let task = Task { try await start() }
        opening = task
        defer { opening = nil }
        return try await task.value
    }

    /// The session, open and written or talked to.
    @discardableResult
    func use() async throws -> AgentSession {
        let session = try await open()
        usedSessionID = session.id
        return session
    }

    /// Closes the session. A new conversation's that was opened while its first message was
    /// written, and never used, is deleted, so it is not left in the list. An incognito one has
    /// nothing kept to delete.
    func close() async {
        if let opening {
            _ = try? await opening.value
        }
        guard let session else { return }
        await session.close()
        if sessionID == nil, usedSessionID == nil, !isIncognito {
            try? await Assistant.sessions.delete(session.id)
        }
    }

    /// Carries on the conversation's session, or starts one for a new conversation, and shows
    /// it: from its channel, or, for an incognito one, which has none, from its socket. A
    /// carried-on conversation shows from its channel while its socket opens, which takes
    /// seconds while the router carries an ended one on; if the socket cannot open, what it
    /// said stays shown and asking attaches again.
    private func start() async throws -> AgentSession {
        // Also when it could not be opened, so the screen says why rather than waiting.
        defer { isReading = false }
        let session: AgentSession
        var watching: Task<Void, Never>?
        if let sessionID {
            session = try await Assistant.agents.sessions.attach(sessionID, tools: Assistant.tools, start: false)
            watching = Task { await session.start() }
        } else {
            var options = SessionOptions(agent: Assistant.agentName)
            options.tools = Assistant.tools
            options.returnURL = Assistant.returnURL
            // Off leaves the UI instructions the backend chose out of this conversation.
            if UserDefaults.standard.object(forKey: SettingsScreen.cardsKey) as? Bool == false {
                options.ui = false
            }
            if isIncognito {
                options.incognito = true
            }
            session = try await Assistant.agents.sessions.create(options)
        }
        do {
            let transport = try await AgentTransport(session)
            self.transport = transport
            if let feed {
                transport.connect(feed)
            }
            isReading = false
        } catch {
            // A session opened just now has nobody else to stop it, and nothing in it to keep
            // in the list. One carried on is left running.
            if sessionID == nil {
                await session.close()
                try? await Assistant.sessions.delete(session.id)
            } else {
                await session.detach()
            }
            throw error
        }
        if let watching {
            await watching.value
            if let failure = session.failure {
                await session.detach()
                throw failure
            }
        }
        follow(session)
        self.session = session
        return session
    }

    private func follow(_ session: AgentSession) {
        // Published from the main actor, which is where the session changes. Each comes before
        // the session holds it, so the value is what is read.
        session.$conversation
            .sink { [weak self] conversation in
                MainActor.assumeIsolated { self?.sessionFailure = conversation.failure?.localizedDescription }
            }
            .store(in: &following)
        session.$approvals
            .sink { [weak self] approvals in MainActor.assumeIsolated { self?.approvals = approvals } }
            .store(in: &following)
    }

    /// Tells the agent what the person did in the UI of a reply, such as tapping a place on its
    /// map: their message says it in words, and carries the action for the agent. A request of
    /// the conversation carries no action, so this asks the session itself, and the conversation
    /// follows the question and its reply in the channel.
    private func answer(_ action: AIUIAction) async throws {
        failure = nil
        do {
            _ = try await use().responses.create(action.label, uiAction: action.json)
        } catch is CancellationError {
        } catch {
            failure = error.localizedDescription
            throw error
        }
    }
}
