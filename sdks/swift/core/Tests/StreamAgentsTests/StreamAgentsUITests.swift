import Foundation
import StreamAgentsCore
import StreamAgentsUI
import StreamAgentsVoice
import SwiftUI
import Testing

/// Unit tests for StreamAgentsUI formatting, view factory ergonomics, and StreamAgentsVoice presets.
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

    @Test func defaultAndCustomFactoriesSatisfyViewSignaturesWithoutExplicitGenerics() {
        // Verifies compile-time generic type inference for all public views with both default and custom factories.
        func checkViews(sessionState: AgentSessionState, voiceState: VoiceState) {
            let _: AgentSessionView<DefaultAgentSessionComponentFactory, NoAIUIRenderers> =
                AgentSessionView(state: sessionState)
            let _: AgentSessionView<CustomSessionFactory, NoAIUIRenderers> =
                AgentSessionView(state: sessionState, componentFactory: CustomSessionFactory())

            let _: MessageList<DefaultAgentSessionComponentFactory, NoAIUIRenderers> =
                MessageList(state: sessionState)
            let _: MessageList<CustomSessionFactory, NoAIUIRenderers> =
                MessageList(state: sessionState, componentFactory: CustomSessionFactory())

            let _: MessageComposer<DefaultMessageComposerFactory> =
                MessageComposer(state: sessionState)
            let _: MessageComposer<ConfigurableMessageComposerFactory> =
                MessageComposer(state: sessionState, placeholder: "Ask...", enableAttachments: false)
            let _: MessageComposer<CustomMessageComposerFactory> =
                MessageComposer(state: sessionState, viewFactory: CustomMessageComposerFactory())

            let _: SuggestionsView = SuggestionsView(suggestions: ["One", "Two"]) { _ in }

            let _: VoiceView<DefaultVoiceViewFactory> = VoiceView(state: voiceState)
            let _: VoiceView<CustomVoiceFactory> = VoiceView(state: voiceState, viewFactory: CustomVoiceFactory())
        }

        // Verify the function reference compiles and the factory singletons exist.
        _ = checkViews
        #expect(DefaultAgentSessionComponentFactory.shared === DefaultAgentSessionComponentFactory.shared)
        #expect(DefaultMessageComposerFactory.shared === DefaultMessageComposerFactory.shared)
        #expect(DefaultVoiceViewFactory.shared === DefaultVoiceViewFactory.shared)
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
