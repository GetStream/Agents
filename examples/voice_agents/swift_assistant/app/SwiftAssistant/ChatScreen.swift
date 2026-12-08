import StreamAgentsUI
import SwiftUI
import StreamAgentsCore

/// One conversation: the messages, the composer, and the way into voice mode.
///
/// A new conversation has no session until its first message, so opening the app or tapping
/// New chat leaves nothing in the list. A conversation from the list is followed again by its
/// id, and one that ended carries on when it is next asked something.
struct ChatScreen: View {
    /// The conversation to carry on, or nil for a new one.
    let sessionID: String?
    /// Whether a new conversation keeps nothing, so it never joins the list.
    let isIncognito: Bool
    /// Says which session a new conversation became, once it is first written or talked to.
    let onStarted: (String) -> Void

    /// The conversation's session and channel, opened when the conversation first needs them.
    @State private var chat: AgentChat
    /// What the conversation shows and what the person does in it, the chat's, which this
    /// follows. Replies are rated on this phone only, since the router takes no ratings yet.
    @StateObject private var state: AgentSessionState
    /// The composer's draft and its options.
    @StateObject private var composer: MessageComposerState
    /// Why the conversation could not be opened, or nil.
    @State private var failure: String?
    @State private var isVoiceShown = false
    /// The brand Settings chose, applied to the agent's UI.
    @AppStorage(Brand.storageKey) private var brand = Brand.stream

    /// The composer option that asks with a higher reasoning effort.
    private static let thinkHarder = "think_harder"

    private static let starters = [
        "What's on my calendar today?",
        "Remind me to call mum at 6pm",
        "Plan a weekend in Ohrid",
        "What should I cook tonight?",
    ]

    init(sessionID: String?, isIncognito: Bool, onStarted: @escaping (String) -> Void) {
        self.sessionID = sessionID
        self.isIncognito = isIncognito
        self.onStarted = onStarted
        // SwiftUI keeps the first of each for as long as the screen shows, so the conversation
        // kept goes through the chat kept.
        let chat = AgentChat(sessionID: sessionID, isIncognito: isIncognito)
        _chat = State(initialValue: chat)
        _state = StateObject(wrappedValue: chat.state)
        _composer = StateObject(wrappedValue: Self.composer())
    }

    var body: some View {
        // The person's messages in bubbles, the agent's as their steps and then their answer,
        // or the UI it wrote. What the person asks shows at once, with its photos, and Stream's
        // copy takes its place. Each question goes to the top as it is asked, and its reply
        // writes itself out below it without moving what is on screen. While the agent thinks,
        // the list shows its thinking, which the reply's first step takes over once it arrives.
        // A conversation from the list shows once its messages are read, so the list opens at
        // its end rather than scrolling there from the top.
        ZStack {
            if isReading {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                MessageList(
                    state: state,
                    ui: chat.ui,
                    componentFactory: DefaultAgentSessionComponentFactory(isIncognito: isIncognito))
            }
        }
        .environment(\.brand, brand)
        .environment(chat)
        .onAppear { chat.apply(brand) }
        .onChange(of: brand) { _, brand in chat.apply(brand) }
        .scrollDismissesKeyboard(.interactively)
        .modifier(ComposerBar(bar: composerBar))
        .fullScreenCover(isPresented: $isVoiceShown) {
            if let session = state.session {
                VoiceMode(chat: chat, session: session)
            }
        }
        .task {
            guard sessionID != nil else { return }
            state.open()
        }
        .onReceive(composer.$text) { text in
            // Opening a session takes seconds, so a new conversation's opens as its first
            // message is written rather than once it is sent.
            guard sessionID == nil, state.session == nil, !text.isEmpty else { return }
            state.open()
        }
        .onChange(of: chat.usedSessionID) { _, used in
            // A new conversation joins the list once it is written or talked to, unless it is
            // incognito.
            guard sessionID == nil, !isIncognito, let used else { return }
            onStarted(used)
        }
        .onDisappear {
            Task { await chat.close() }
        }
    }

    /// The starters, why asking failed, and the composer, over the bottom of the conversation.
    private var composerBar: some View {
        VStack(spacing: 0) {
            if isWelcoming {
                SuggestionsView(suggestions: Self.starters) { state.createResponse($0.text) }
            }
            if let failure = failure ?? chat.failure ?? stateFailure ?? chat.sessionFailure {
                HStack(spacing: 8) {
                    Text(failure)
                        .foregroundStyle(.red)
                    if stateFailure != nil || chat.sessionFailure != nil {
                        if canRetry {
                            Button("Try again") { state.retry() }
                                .fontWeight(.semibold)
                        } else {
                            Button("Dismiss") { state.clearError() }
                                .fontWeight(.semibold)
                        }
                    }
                }
                .font(.caption)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .modifier(Floating(shape: .capsule))
                .padding(.horizontal)
            }
            MessageComposer(state: state, composerState: composer, viewFactory: DefaultMessageComposerFactory(onTalk: talk))
        }
    }

    private var isWelcoming: Bool {
        !state.hasMessages && !isReading
    }

    /// Whether a carried-on conversation's messages are still being read, so the screen waits
    /// for them rather than greeting a new conversation.
    private var isReading: Bool {
        guard sessionID != nil, !state.hasMessages else { return false }
        return state.connection == .idle || state.connection == .connecting
    }

    /// Why the session could not be opened, or the question could not be asked or answered.
    private var stateFailure: String? {
        if case .failed(let message, _, _) = state.connection { return message }
        if case .error(let message, _, _) = state.status { return message }
        return nil
    }

    /// Whether trying again can help, rather than only dismissing what failed: a model that
    /// failed answering is only dismissed.
    private var canRetry: Bool {
        if case .error(_, _, false) = state.status { return false }
        return true
    }

    /// The composer, whose options sheet has Think harder, which asks with a higher
    /// `reasoning_effort`. An option's own action is what selects it: the list only runs it.
    private static func composer() -> MessageComposerState {
        let state = MessageComposerState()
        state.chatOptions = [
            ChatOption(
                id: thinkHarder, title: "Think harder",
                description: "More time to reason before answering", icon: "brain",
                shortTitle: "Think", reasoningEffort: "high"
            ) { [weak state] in
                state?.selectedChatOption = state?.chatOptions.first { $0.id == thinkHarder }
                state?.sheetShown = false
            }
        ]
        return state
    }

    /// Switches to voice mode on this conversation, starting a session for a new one.
    private func talk() {
        Task {
            if await use() != nil {
                isVoiceShown = true
            }
        }
    }

    /// The conversation's session, opened if it is not yet, and marked used. Says why when it
    /// cannot be opened.
    private func use() async -> AgentSession? {
        failure = nil
        do {
            return try await chat.use()
        } catch is CancellationError {
            return nil
        } catch {
            failure = error.localizedDescription
            return nil
        }
    }
}

/// Custom empty state and thinking footer for `ChatScreen`'s `MessageList`.
private final class DefaultAgentSessionComponentFactory: AgentSessionComponentFactory {
    let isIncognito: Bool

    init(isIncognito: Bool) {
        self.isIncognito = isIncognito
    }

    func makeEmptyView(options: EmptyViewOptions) -> some View {
        Welcome(isIncognito: isIncognito)
    }

    @ViewBuilder
    func makeFooter(options: FooterOptions) -> some View {
        if case .thinking(let label?) = options.state.status {
            AITypingIndicatorView(text: label)
        }
    }
}

/// The composer with the way into voice mode beside the message box. Its button and its
/// field float over the conversation, so they are glass rather than filled.
private final class DefaultMessageComposerFactory: MessageComposerFactory {
    let onTalk: () -> Void

    init(onTalk: @escaping () -> Void) {
        self.onTalk = onTalk
    }

    func makeLeadingComposerView(options: MessageComposerLeadingViewOptions) -> some View {
        AddAttachmentsButton(onTap: options.onTap)
            .modifier(Floating(shape: .circle, isInteractive: true))
    }

    func makeComposerInputView(options: MessageComposerInputViewOptions) -> some View {
        MessageComposerInputView(
            composerState: options.composerState, speechHandler: options.speechHandler,
            onMessageSend: options.onMessageSend, onStopGenerating: options.onStopGenerating
        )
        .modifier(Floating(shape: .rect(cornerRadius: AIAppearance.shared.tokens.layout.radius3xl), isInteractive: true))
    }

    // In the send button's colors rather than the system tint, so the two blues match.
    func makeTrailingComposerView(options: MessageComposerTrailingViewOptions) -> some View {
        let colors = AIAppearance.shared.colors
        return Button(action: onTalk) {
            Image(systemName: "waveform")
                .fontWeight(.semibold)
                .foregroundStyle(Color(colors.composerSendButtonIcon))
        }
        .buttonStyle(.borderedProminent)
        .buttonBorderShape(.circle)
        .tint(Color(colors.composerSendButtonBackground))
        .accessibilityLabel("Talk to Juno")
    }
}

/// Floats the composer over the conversation, which scrolls on beneath it, while the list keeps
/// the latest message clear of it. Where the system has it, the conversation blurs away under
/// the composer as it does under the navigation bar, softly rather than at a hairline, so the
/// composer does not read as a bar of its own.
private struct ComposerBar<Bar: View>: ViewModifier {
    let bar: Bar

    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            content
                .safeAreaBar(edge: .bottom, spacing: 0) { bar }
                .scrollEdgeEffectStyle(.soft, for: .bottom)
        } else {
            content.safeAreaInset(edge: .bottom, spacing: 0) { bar }
        }
    }
}

/// What floats over the conversation lets it show through: glass where the system has it,
/// and a material before.
private struct Floating<S: Shape>: ViewModifier {
    let shape: S
    var isInteractive = false

    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            content.glassEffect(.regular.interactive(isInteractive), in: shape)
        } else {
            content.background(.regularMaterial, in: shape)
        }
    }
}

/// What a new conversation shows before anything is said.
private struct Welcome: View {
    let isIncognito: Bool

    var body: some View {
        VStack(spacing: 8) {
            Image(systemName: isIncognito ? "circle.dashed" : "sparkles")
                .font(.system(size: 44))
                .foregroundStyle(.tint)
            Text(isIncognito ? "Incognito chat" : greeting)
                .font(.title2.weight(.semibold))
            Text(
                isIncognito
                    ? "This chat won't be saved or listed, and Juno won't remember anything from it."
                    : "Ask me anything, show me a photo, or tap the waveform to talk.")
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .padding(32)
    }

    private var greeting: String {
        let hour = Calendar.current.component(.hour, from: .now)
        let part = hour < 12 ? "morning" : hour < 18 ? "afternoon" : "evening"
        return "Good \(part), \(Assistant.user.name)"
    }
}
