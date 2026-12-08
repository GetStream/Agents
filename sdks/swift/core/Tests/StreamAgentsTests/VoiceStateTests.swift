import Foundation
import Testing

@testable import StreamAgentsCore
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
        var captions = VoiceCaptionTracker()

        let early = captions.update(turn: reply, agentIsAudible: true, agentIsAnswering: false, now: 0.5, elapsed: 0.5)
        #expect(early == VoiceCaption(text: "Hello", isUser: false), "seven characters said, whole words only")

        let over = captions.update(turn: reply, agentIsAudible: false, agentIsAnswering: false, now: 2.1, elapsed: 1.6)
        #expect(over?.text == "Hello there my friend", "the rest shows once the agent stopped for good")
        #expect(over?.isVisible == true)

        let later = captions.update(turn: reply, agentIsAudible: false, agentIsAnswering: false, now: 4.7, elapsed: 2.6)
        #expect(later?.isVisible == false)
    }

    @Test func whatThePersonSaidIsCaptionedWhole() {
        var captions = VoiceCaptionTracker()
        let heard = Turn(id: "u-1", speaker: .participant(nil), text: "Where is my order?", at: Self.at)

        #expect(
            captions.update(turn: heard, agentIsAudible: false, agentIsAnswering: false, now: 1, elapsed: 0)
                == VoiceCaption(text: "Where is my order?", isUser: true))
    }

    @Test func aCaptionHoldsBackAWordUntilAllOfItIsSaid() {
        #expect(VoiceCaptionTracker.said("Hello world", 8) == "Hello")
        #expect(VoiceCaptionTracker.said("Hello world", 11) == "Hello world")
        #expect(VoiceCaptionTracker.said("Hello", 3) == "")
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

    /// Hanging up while the call is still being joined takes the agent off it once the voice
    /// session is made: the agent may be on the call by then.
    @Test func hangingUpWhileTheCallIsJoinedTakesTheAgentOffIt() async {
        let made = Turnstile()
        let left = Count()
        let state = VoiceState(
            createVoiceSession: {
                await made.pass()
                return Self.voice()
            },
            onLeave: { left.count += 1 })
        state.start()
        #expect(await until { made.arrived == 1 })

        state.hangUp()
        made.open()
        await state.close()

        #expect(left.count == 1)
        #expect(state.phase == .idle)
    }

    /// Joining again right after hanging up waits until the agent is off the call, so it is put
    /// back on after, not before.
    @Test func joiningAgainRightAfterHangingUpWaitsForTheHangUp() async {
        let leaving = Turnstile()
        let made = Count()
        let state = VoiceState(
            createVoiceSession: {
                made.count += 1
                return Self.voice()
            },
            onLeave: { await leaving.pass() })
        state.start()
        #expect(await until { made.count == 1 && state.phase == .failed })
        state.hangUp()
        #expect(await until { leaving.arrived == 1 })

        state.start()
        #expect(await !until(1) { made.count == 2 }, "not joined again while the agent is taken off the call")
        leaving.open()
        #expect(await until { made.count == 2 })
        await state.close()
    }

    /// Joining again after the call failed leaves the one that failed, rather than following both.
    @Test func joiningAgainAfterTheCallFailedLeavesTheFailedOne() async {
        let made = Made()
        let state = VoiceState(createVoiceSession: {
            let voice = Self.voice()
            made.voices.append(voice)
            return voice
        })
        state.start()
        #expect(await until { state.phase == .failed })

        state.start()
        #expect(await until { made.voices.count == 2 && made.voices[0].session.conversation.state == .ended })
        await state.close()
    }

    /// A voice session on a session nothing opened, whose join fails at once: there is no Stream
    /// key to build a video client with. Leaving it detaches its session.
    private static func voice() -> VoiceSession {
        let backend = Backend(url: URL(string: "http://127.0.0.1:9")!, customerID: "test")
        backend.setUser(User(id: "john"), token: "unread")
        let session = AgentSession(
            backend: backend,
            session: Session(
                .init(
                    agentId: "test", callId: "test", callType: "agent", createdAt: Date(), id: "test",
                    modality: .text, state: .live, text: true, userId: "john")),
            tools: [])
        return VoiceSession(session, holding: .watching)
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

    /// Releasing a `VoiceState` without calling `hangUp()` or `close()` still leaves its voice
    /// session and runs `onLeave` once.
    @Test func deinitLeavesActiveVoiceSessionWithoutCallingClose() async {
        let made = Made()
        let left = Count()
        var state: VoiceState? = VoiceState(
            createVoiceSession: {
                let voice = Self.voice()
                made.voices.append(voice)
                return voice
            },
            onLeave: { left.count += 1 })
        state?.start()
        #expect(await until { made.voices.count == 1 && state?.phase == .failed })

        state = nil
        #expect(await until { made.voices[0].session.conversation.state == .ended && left.count == 1 })
    }

    /// Releasing a `VoiceState` while `start()` is still in flight cancels the join and leaves the
    /// session once created.
    @Test func deinitWhileStartingLeavesOnceCreated() async {
        let gate = Turnstile()
        let made = Made()
        let left = Count()
        var state: VoiceState? = VoiceState(
            createVoiceSession: {
                await gate.pass()
                let voice = Self.voice()
                made.voices.append(voice)
                return voice
            },
            onLeave: { left.count += 1 })
        state?.start()
        #expect(await until { gate.arrived == 1 })

        state = nil
        gate.open()
        #expect(await until { made.voices.count == 1 && made.voices[0].session.conversation.state == .ended && left.count == 1 })
    }

    /// Releasing a `VoiceState` after `close()` does not invoke `onLeave` a second time, and
    /// releasing one whose `start()` threw never invokes `onLeave`.
    @Test func deinitAfterCloseOrFailedCreateDoesNotLeaveAgain() async {
        let left = Count()
        var closed: VoiceState? = VoiceState(
            createVoiceSession: { Self.voice() },
            onLeave: { left.count += 1 })
        closed?.start()
        #expect(await until { closed?.phase == .failed })
        await closed?.close()
        #expect(left.count == 1)

        closed = nil
        #expect(await !until(1) { left.count > 1 })

        let failedLeft = Count()
        var failed: VoiceState? = VoiceState(
            createVoiceSession: { throw AgentsError.configuration("no call") },
            onLeave: { failedLeft.count += 1 })
        failed?.start()
        #expect(await until { failed?.phase == .failed })
        failed = nil
        #expect(await !until(1) { failedLeft.count > 0 })
    }
}

/// Holds whoever passes until the test opens it, counting them.
@MainActor
private final class Turnstile {
    private(set) var arrived = 0
    private var isOpen = false
    private var waiting: [CheckedContinuation<Void, Never>] = []

    func pass() async {
        arrived += 1
        guard !isOpen else { return }
        await withCheckedContinuation { waiting.append($0) }
    }

    func open() {
        isOpen = true
        waiting.forEach { $0.resume() }
        waiting = []
    }
}

@MainActor
private final class Count {
    var count = 0
}

@MainActor
private final class Made {
    var voices: [VoiceSession] = []
}
