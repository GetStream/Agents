import Foundation
import StreamAgentsCore
import StreamAgentsUI
import StreamAgentsVoice
import StreamCoreUI
import SwiftUI
import Testing

/// Unit tests for StreamAgentsUI formatting, view factory ergonomics, footer deduplication, and
/// StreamAgentsVoice presets.
@MainActor
@Suite struct StreamAgentsUITests {
    @Test func toolCallDurationFormatsMillisecondsSecondsAndMinutes() {
        #expect(formatToolCallDuration(0.042, isRunning: false) == "42ms")
        #expect(formatToolCallDuration(0.042, isRunning: true) == "0.0s")
        #expect(formatToolCallDuration(0.4, isRunning: true) == "0.4s")
        #expect(formatToolCallDuration(2.7, isRunning: false) == "2.7s")
        #expect(formatToolCallDuration(64, isRunning: false) == "1m 04s")
        #expect(formatToolCallDuration(125.8, isRunning: true) == "2m 05s")
    }

    /// A reply's calls show until it has words, then only those running, waiting on the person, or
    /// a sign-in they can retry, and on a reply's own rows those that failed.
    @Test func aReplysToolCallsGoOnceItHasWordsButThoseStillUnderWay() {
        let done = ToolCall(id: "tc-1", name: "web_search", status: .completed)
        let running = ToolCall(id: "tc-2", name: "calendar_lookup", status: .running)
        let asking = ToolCall(id: "tc-3", name: "send_email", status: .awaitingApproval)
        let retry = ToolCall(
            id: "tc-4",
            name: "github_auth",
            status: .failed,
            authorization: ToolAuthorization(id: "tc-4", title: "Connect GitHub", canRetry: true)
        )
        let failed = ToolCall(id: "tc-5", name: "web_search", status: .failed)
        let calls = [done, running, asking, retry, failed]

        #expect(ToolCall.shown(calls, saying: "").map(\.id) == ["tc-1", "tc-2", "tc-3", "tc-4", "tc-5"])
        #expect(ToolCall.shown(calls, saying: " \n").count == 5, "no words yet")
        #expect(ToolCall.shown(calls, saying: "Sunny").map(\.id) == ["tc-2", "tc-3", "tc-4"])
        #expect(
            ToolCall.shown(calls, saying: "Sunny", keepingFailures: true).map(\.id) == ["tc-2", "tc-3", "tc-4", "tc-5"],
            "a reply keeps what failed in its history")
    }

    @Test func voiceVisualHasExtensibleClassPresets() {
        #expect(VoiceVisual.allCases == [.glow, .wave])
        #expect(VoiceVisual.glow != VoiceVisual.wave)
        #expect(VoiceVisual(rawValue: "glow") == .glow)
        #expect(VoiceVisual(rawValue: "custom") != .glow)
    }

    @Test func footerSkipsToolCallsAlreadyRenderedOnLatestReply() {
        let renderedCall = ToolCall(id: "tc-1", name: "web_search", status: .running)
        let pendingCall = ToolCall(id: "tc-2", name: "calendar_lookup", status: .running)
        let retryCall = ToolCall(
            id: "tc-3",
            name: "github_auth",
            status: .failed,
            authorization: ToolAuthorization(id: "tc-3", title: "Connect GitHub", canRetry: true)
        )
        let latestReply = AIMessage(
            id: "m-2",
            role: .assistant,
            text: "",
            isGenerating: true,
            parts: [.tool(renderedCall)]
        )

        let shownAll = DefaultSessionFooter.unrenderedActiveToolCalls(
            activeToolCalls: [renderedCall, pendingCall, retryCall],
            messages: [latestReply],
            showToolCalls: true
        )
        #expect(shownAll.map(\.id) == ["tc-2", "tc-3"])

        let shownRetryOnly = DefaultSessionFooter.unrenderedActiveToolCalls(
            activeToolCalls: [renderedCall, pendingCall, retryCall],
            messages: [latestReply],
            showToolCalls: false
        )
        #expect(shownRetryOnly.map(\.id) == ["tc-3"])
    }

    @Test func defaultAndCustomFactoriesSatisfyViewSignaturesWithoutExplicitGenerics() {
        // Verifies compile-time generic type inference for all public views with both default and custom factories.
        func checkViews(
            sessionState: AgentSessionState,
            voiceState: VoiceState,
            message: AIMessage
        ) {
            let _: AgentSessionView<DefaultAgentSessionComponentFactory<NoAIUIRenderers>> =
                AgentSessionView(state: sessionState)
            let _: AgentSessionView<CustomSessionFactory> =
                AgentSessionView(state: sessionState, componentFactory: CustomSessionFactory())
            let _: AgentSessionView<LegacyComposerSessionFactory> =
                AgentSessionView(state: sessionState, componentFactory: LegacyComposerSessionFactory())

            let _: MessageList<DefaultAgentSessionComponentFactory<NoAIUIRenderers>, NoAIUIRenderers> =
                MessageList(state: sessionState)
            let _: MessageList<CustomSessionFactory, NoAIUIRenderers> =
                MessageList(state: sessionState, componentFactory: CustomSessionFactory())

            let _: UserMessageItem<DefaultAgentSessionComponentFactory<NoAIUIRenderers>> =
                UserMessageItem(text: "Hello")
            let _: AssistantMessageItem<DefaultAgentSessionComponentFactory<NoAIUIRenderers>> =
                AssistantMessageItem(params: AssistantMessageParams(message: message))

            let _: MessageComposer<DefaultMessageComposerFactory> =
                MessageComposer(state: sessionState)
            let _: MessageComposer<DefaultMessageComposerFactory> =
                MessageComposer(state: sessionState, placeholder: "Ask...", enableAttachments: false)
            let _: MessageComposer<CustomMessageComposerFactory> =
                MessageComposer(state: sessionState, viewFactory: CustomMessageComposerFactory())

            let _: SuggestionsView = SuggestionsView(suggestions: ["One", "Two"]) { _ in }

            let _: VoiceView<DefaultVoiceViewFactory> = VoiceView(state: voiceState)
            let _: VoiceView<CustomVoiceFactory> = VoiceView(state: voiceState, viewFactory: CustomVoiceFactory())
        }

        _ = checkViews
        #expect(DefaultAgentSessionComponentFactory.shared === DefaultAgentSessionComponentFactory.shared)
        #expect(DefaultMessageComposerFactory.shared === DefaultMessageComposerFactory.shared)
        #expect(DefaultVoiceViewFactory.shared === DefaultVoiceViewFactory.shared)
    }

    @Test func appearanceColorsDeriveLazilyFromDesignSystemTokens() {
        let tokens = DesignSystemTokens()
        tokens.colors.accentWarning = .systemPurple
        tokens.colors.accentError = .systemPink
        tokens.colors.accentPrimary = .systemTeal

        let appearance = AIAppearance(tokens: tokens)
        #expect(appearance.tokens.colors.accentWarning == .systemPurple)
        #expect(appearance.tokens.colors.buttonPrimaryBackground == .systemTeal)
        #expect(appearance.tokens.colors.buttonDestructiveBackground == .systemPink)
        #expect(appearance.colors.toolCallFailure == .systemPink)
        #expect(appearance.colors.toolCallAccent == .systemTeal)
        #expect(appearance.colors.voiceVisualization == [.systemTeal])
        #expect(appearance.colors.voiceListeningVisualization == [.systemPink, .systemPurple])
        #expect(!VoiceIndicator.defaultListeningColors.isEmpty)
    }

    @Test func suggestionTapForwardsSelectedComposerReasoningEffort() async throws {
        let server = try RouterServer()
        defer { server.listener.cancel() }
        let address = try await server.url()
        let agents = StreamAgents(url: address, customerID: "acme")
        let state = AgentSessionState.create { try await agents.agent("concierge").sessions.create() }

        #expect(await until { state.connection == .ready })
        var requests = server.requests.makeAsyncIterator()
        #expect(try await requests.next()?.path == "/v1/agents/sessions")
        #expect(try await requests.next()?.path == "/v1/agents/sessions/s1/events")

        let thinkHard = ChatOption(
            id: "think",
            title: "Think",
            description: "Think longer",
            icon: "brain",
            shortTitle: "Think",
            reasoningEffort: "high"
        )
        let composerState = MessageComposerState(
            selectedChatOption: thinkHard,
            chatOptions: [thinkHard]
        )
        let factory = SuggestionCaptureSessionFactory()
        let view = AgentSessionView(
            state: state,
            suggestions: ["Plan a trip"],
            composerState: composerState,
            componentFactory: factory
        )

        #if canImport(UIKit)
        let host = UIHostingController(rootView: view)
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 390, height: 844))
        window.rootViewController = host
        window.makeKeyAndVisible()
        host.view.layoutIfNeeded()
        #else
        _ = view.body
        #endif

        #expect(await until { factory.onSuggestionTap != nil })
        #expect(factory.receivedComposerState === composerState)
        let onTap = try #require(factory.onSuggestionTap)
        onTap("Plan a trip")

        let first = try #require(try await requests.next())
        #expect(first.path == "/v1/agents/sessions/s1/responses")
        #expect(first.body["text"] == .string("Plan a trip"))
        #expect(first.body["reasoning_effort"] == .string("high"))

        composerState.selectedChatOption = nil
        onTap("Quick check")

        let second = try #require(try await requests.next())
        #expect(second.path == "/v1/agents/sessions/s1/responses")
        #expect(second.body["text"] == .string("Quick check"))
        #expect(second.body["reasoning_effort"] == nil)

        await state.close()
    }
}

@MainActor
private final class CustomSessionFactory: AgentSessionComponentFactory {
    func makeTopBar(hasMessages: Bool) -> some View {
        Text(hasMessages ? "Active" : "New")
    }

    func makeEmptyView() -> some View {
        Text("Empty")
    }
}

@MainActor
private final class LegacyComposerSessionFactory: AgentSessionComponentFactory {
    func makeMessageComposer(state: AgentSessionState) -> some View {
        Text("Custom composer")
    }
}

@MainActor
private final class SuggestionCaptureSessionFactory: AgentSessionComponentFactory {
    var onSuggestionTap: (@MainActor (String) -> Void)?
    var receivedComposerState: MessageComposerState?

    func makeSuggestionsView(
        suggestions: [String],
        onSuggestionTap: @escaping @MainActor (String) -> Void
    ) -> some View {
        self.onSuggestionTap = onSuggestionTap
        return EmptyView()
    }

    func makeMessageComposer(
        state: AgentSessionState,
        composerState: MessageComposerState
    ) -> some View {
        self.receivedComposerState = composerState
        return EmptyView()
    }
}

@MainActor
private final class CustomMessageComposerFactory: MessageComposerFactory {
    func makeTrailingComposerView(options: MessageComposerTrailingViewOptions) -> some View {
        Image(systemName: "waveform")
    }
}

@MainActor
private final class CustomVoiceFactory: VoiceViewFactory {
    func makeTopBar() -> some View {
        Text("Voice Header")
    }
}
