import Foundation
import Combine
import Observation
import StreamAgentsCore
import StreamAgentsA2UI
import StreamAgentsOpenUI
import StreamAgentsUI

/// One of Juno's conversations: the SDK's `AgentSessionState`, which opens the session, shows
/// its channel and answers its tools' questions and sign-ins, and what is Juno's own beside it.
///
/// The router writes everything in the channel. Asking goes through the session, which records
/// the question in the channel and answers it there: the reply's text, and its steps (each
/// round of reasoning and each tool call) as attachments. The session's socket is what runs
/// this phone's tools and carries the person's answers to the ones that ask first, on a call
/// too.
///
/// A new conversation has no session until it is first written or talked to, which opens one.
/// The router keeps a conversation in Chat and cannot rewind it, so a reply is not written
/// again and a message is not edited: asking for either asks the question again.
///
/// An incognito conversation has no channel: its session keeps nothing. Its messages are the
/// session's turns, as its socket carries them, and they are gone once the conversation closes.
@MainActor
@Observable
final class AgentChat {
    /// The conversation: its messages, what the agent is doing, and its session once it has
    /// one. A sign-in a connector's tool waits for opens in a web authentication sheet, which
    /// the router hands back to this app once the provider has answered.
    let state: AgentSessionState

    /// The session once something was asked in it or said on its call. A new conversation
    /// joins the list then.
    private(set) var usedSessionID: String?

    /// The session's tool calls waiting for the person. The session is an `ObservableObject`,
    /// which Observation does not see into, so views follow them through here.
    private(set) var approvals: [ToolApprovalRequest] = []

    /// What the session last said went wrong, followed the same way.
    private(set) var sessionFailure: String?

    /// Why bringing a card's tool to the session, or taking it back, failed, or nil.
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

    /// The conversation to carry on, or nil for a new one.
    @ObservationIgnored private let sessionID: String?
    /// Whether a new conversation keeps nothing: no channel, no list, nothing remembered.
    @ObservationIgnored private let isIncognito: Bool
    @ObservationIgnored private var following: Set<AnyCancellable> = []
    @ObservationIgnored private var followingSession: Set<AnyCancellable> = []
    /// The tools the cards in the conversation brought to its session, by name, so a card shown
    /// again, such as after scrolling back to it, does not bring its tool twice.
    @ObservationIgnored private var brought: Set<String> = []

    /// Opens nothing yet: SwiftUI makes a screen's state each time the screen is made, and keeps
    /// the first, so the screen opens the session once it shows.
    init(sessionID: String?, isIncognito: Bool = false) {
        self.sessionID = sessionID
        self.isIncognito = isIncognito
        state = .connect(
            startsImmediately: false,
            signIn: AIWebAuthentication.signIn(callbackURLScheme: Assistant.callbackScheme)
        ) {
            try await Self.openSession(sessionID: sessionID, isIncognito: isIncognito)
        }
        ui = makeUI()
        follow()
    }

    /// A host for the agent's UI in the conversation's brand, whose actions ask the agent in
    /// this conversation: the person's message says what they did in words, and carries the
    /// action for the agent. Voice mode shows the UI of what is said on the call with one of its
    /// own.
    func makeUI() -> UI {
        AIUIHost(components: TripComponents.all) {
            A2UIRenderer(theme: brand.a2uiTheme)
            OpenUIRenderer(theme: brand.openUITheme)
        } send: { [weak self] action in
            self?.state.createResponse(action.label, uiAction: action.json)
        }
    }

    /// Has the conversation's UI wear `brand`.
    func wear(_ brand: Brand) {
        guard brand != self.brand else { return }
        self.brand = brand
        ui = makeUI()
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

    /// The conversation's session, opened the first time it is asked for, or again when it
    /// could not be: the one it carries on, or a new one for a new conversation. A carried-on
    /// conversation shows while its socket opens, and this waits for the socket too.
    @discardableResult
    func open() async throws -> AgentSession {
        if case .failed = state.connection {
            state.retry()
        } else {
            state.open()
        }
        var opened: AgentSession?
        for await connection in state.$connection.values {
            if case .failed(let message, let cause, _) = connection {
                throw cause ?? AgentsError.configuration(message)
            }
            if connection == .ready, let session = state.session {
                opened = session
                break
            }
        }
        guard let session = opened else { throw CancellationError() }
        for await (isConnected, failure) in session.$isConnected.combineLatest(session.$failure).values {
            if isConnected { return session }
            if let failure { throw failure }
        }
        throw CancellationError()
    }

    /// The session, open and talked to.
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
        // A session being opened is waited for, so a new conversation's is deleted too.
        for await connection in state.$connection.values where connection != .connecting {
            break
        }
        let session = state.session
        await state.close()
        if let session, sessionID == nil, usedSessionID == nil, !isIncognito {
            try? await Assistant.sessions.delete(session.id)
        }
    }

    /// Carries on the conversation's session, or starts one for a new conversation. A
    /// carried-on conversation shows from its channel while its socket opens, which takes
    /// seconds while the router carries an ended one on; if the socket cannot open, what it
    /// said stays shown and trying again attaches again.
    private static func openSession(sessionID: String?, isIncognito: Bool) async throws -> AgentSession {
        if let sessionID {
            let session = try await Assistant.agents.sessions.attach(sessionID, tools: Assistant.tools, start: false)
            Task { await session.start() }
            return session
        }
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
        return try await Assistant.agents.sessions.create(options)
    }

    private func follow() {
        // Published from the main actor, which is where the state changes. Each comes before
        // the state holds it, so the value is what is read.
        state.$session
            .sink { [weak self] session in MainActor.assumeIsolated { self?.follow(session) } }
            .store(in: &following)
        // Used once the person asked something in it, as soon as the question is on its way.
        state.$messages.combineLatest(state.$session)
            .sink { [weak self] messages, session in
                MainActor.assumeIsolated {
                    guard let self, self.usedSessionID == nil, let session,
                        messages.contains(where: { $0.role == .user })
                    else { return }
                    self.usedSessionID = session.id
                }
            }
            .store(in: &following)
    }

    private func follow(_ session: AgentSession?) {
        followingSession = []
        approvals = []
        sessionFailure = nil
        guard let session else { return }
        session.$failure
            .sink { [weak self] failure in
                MainActor.assumeIsolated { self?.sessionFailure = failure?.localizedDescription }
            }
            .store(in: &followingSession)
        session.$approvals
            .sink { [weak self] approvals in MainActor.assumeIsolated { self?.approvals = approvals } }
            .store(in: &followingSession)
    }
}
