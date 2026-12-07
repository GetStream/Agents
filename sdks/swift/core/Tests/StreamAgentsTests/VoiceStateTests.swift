import Foundation
import Testing

@testable import StreamAgents
@testable import StreamAgentsVoice

/// A call as `VoiceState` shows it: its phase from the audio and the conversation, settled so it
/// does not flicker, and a caption revealed at the pace of the agent's voice.
@MainActor
@Suite struct VoiceStateTests {
    private static let at = Date(timeIntervalSince1970: 1)

    @Test func thePhaseIsWhoIsHeardAndThenWhatTheAgentIsDoing() {
        func target(
            agent: Bool = false, person: Bool = false, state: Conversation.State = .idle, userLast: Bool = false,
            awaiting: Bool = false
        ) -> CallConnectionState {
            VoicePhases.target(
                agentIsAudible: agent, personSpeaking: person, state: state, latestTurnIsUser: userLast,
                awaitingVoiceForReply: awaiting)
        }

        #expect(target(agent: true, state: .responding) == .speaking, "a reply is written before it is spoken")
        #expect(target(person: true) == .listening)
        #expect(target(state: .listening) == .listening)
        #expect(target(state: .working(["web_search", "calendar"])) == .working(["web_search", "calendar"]))
        #expect(target(state: .responding) == .thinking)
        #expect(target(userLast: true) == .thinking)
        #expect(target(awaiting: true) == .thinking, "a reply written and not heard yet")
        #expect(target() == .ready)
    }

    @Test func aPhaseIsSaidInWords() {
        #expect(CallConnectionState.speaking.statusLabel == "Speaking")
        #expect(CallConnectionState.listening.statusLabel == "Listening")
        #expect(CallConnectionState.working(["web_search", "calendar"]).statusLabel == "Working on web search and calendar")
        #expect(CallConnectionState.working([]).statusLabel == "Working")
        #expect(CallConnectionState.idle.statusLabel.isEmpty)
        #expect(!CallConnectionState.failed.isActive)
        #expect(CallConnectionState.connecting.isActive)
    }

    @Test func aPhaseShowsOnceItHeldAndNothingHappeningHoldsLonger() {
        let reply = Turn(id: "a-1", speaker: .agent, text: "It ships today.", at: Self.at)
        var phases = VoicePhases(now: 0)
        func update(agent: Bool, at now: TimeInterval) -> CallConnectionState {
            phases.update(agentIsAudible: agent, personSpeaking: false, state: .idle, turn: reply, now: now)
        }

        #expect(update(agent: true, at: 0.1) == .ready, "too soon after the last change")
        #expect(update(agent: true, at: 0.45) == .speaking)
        #expect(update(agent: false, at: 0.5) == .speaking, "a pause between words")
        #expect(update(agent: false, at: 1.0) == .speaking)
        #expect(update(agent: false, at: 1.31) == .ready)
    }

    @Test func aReplyIsCaptionedAtThePaceOfItsVoiceAndFadesAfter() {
        let reply = Turn(id: "a-1", speaker: .agent, text: "Hello there my friend", at: Self.at)
        var captions = VoiceCaptions()

        let early = captions.update(turn: reply, agentIsAudible: true, agentIsAnswering: false, now: 0.5, elapsed: 0.5)
        #expect(early == VoiceCaption(text: "Hello", isUser: false), "seven characters said, whole words only")

        let over = captions.update(turn: reply, agentIsAudible: false, agentIsAnswering: false, now: 2.1, elapsed: 1.6)
        #expect(over?.text == "Hello there my friend", "the rest shows once the agent stopped for good")
        #expect(over?.isVisible == true)

        let later = captions.update(turn: reply, agentIsAudible: false, agentIsAnswering: false, now: 4.7, elapsed: 2.6)
        #expect(later?.isVisible == false)
    }

    @Test func whatThePersonSaidIsCaptionedWhole() {
        var captions = VoiceCaptions()
        let heard = Turn(id: "u-1", speaker: .participant(nil), text: "Where is my order?", at: Self.at)

        #expect(
            captions.update(turn: heard, agentIsAudible: false, agentIsAnswering: false, now: 1, elapsed: 0)
                == VoiceCaption(text: "Where is my order?", isUser: true))
    }

    @Test func aCaptionHoldsBackAWordUntilAllOfItIsSaid() {
        #expect(VoiceCaptions.said("Hello world", 8) == "Hello")
        #expect(VoiceCaptions.said("Hello world", 11) == "Hello world")
        #expect(VoiceCaptions.said("Hello", 3) == "")
    }

    @Test func whatWasWrittenBeforeTheCallIsNotItsLiveTurn() {
        let written = Turn(id: "chat-1", speaker: .agent, text: "Previous text reply", at: Self.at)
        let spoken = Turn(id: "voice-1", speaker: .participant(nil), text: "Hello", at: Self.at)

        #expect(VoicePhases.liveTurn(in: [written], excluding: ["chat-1"]) == nil)
        #expect(VoicePhases.liveTurn(in: [written, spoken], excluding: ["chat-1"]) == spoken)
    }

    @Test func whatFailedOnTheAgentsSideIsSaidByThePartThatFailed() {
        #expect(VoiceState.trouble("stt").contains("speech recognition"))
        #expect(VoiceState.trouble("llm").contains("AI model"))
        #expect(VoiceState.trouble("sts").contains("AI model"))
        #expect(VoiceState.trouble("tts").contains("voice synthesis"))
        #expect(VoiceState.trouble("edge") == "Something went wrong on the agent's side.")
    }

    @Test func aPreviewStartsMutesAndHangsUp() {
        let state = VoiceState.preview(phase: .idle)
        #expect(!state.isActive)

        state.start()
        #expect(state.isActive)
        #expect(state.phase == .listening)

        state.toggleMute()
        #expect(state.isMuted)

        state.hangUp()
        #expect(!state.isActive)
        #expect(state.phase == .idle)
    }
}
