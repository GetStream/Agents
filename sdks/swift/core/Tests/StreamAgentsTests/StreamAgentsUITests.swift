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
        #expect(DefaultVoiceViewFactory() !== DefaultVoiceViewFactory.shared)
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
