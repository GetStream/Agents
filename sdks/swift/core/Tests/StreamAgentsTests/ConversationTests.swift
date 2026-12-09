import Foundation
import Testing

@testable import StreamAgentsCore

/// Frames exactly as `frameOf` in the router writes them, so that a change to the wire format
/// on that side fails here rather than in somebody's app.
private func event(_ json: String) throws -> AgentEvent {
    try JSONDecoder().decode(AgentEvent.self, from: Data(json.utf8))
}

@Suite struct ConversationTests {
    @Test func aReplyArrivesOneDeltaAtATime() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"hi"}"#))
        #expect(conversation.state == .responding)
        #expect(conversation.turns.count == 1)

        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Hel"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"lo"}"#))
        #expect(conversation.turns.last?.text == "Hello")

        conversation.apply(
            try event(
                #"{"type":"responded","turn_id":"t1","text":"Hello there.","time_to_first_token_ms":90}"#
            ))
        #expect(conversation.turns.count == 1)
        #expect(conversation.turns.last?.text == "Hello there.")
        #expect(conversation.turns.last?.speaker == .agent)
        #expect(conversation.state == .idle)
    }

    @Test func aDeltaForATurnNobodySawBeginStillLands() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t9","text":"mid"}"#))

        #expect(conversation.turns.map(\.text) == ["mid"])
        #expect(conversation.turns.last?.speaker == .agent)
    }

    @Test func aSpokenTurnWithNoFinalTextKeepsWhatWasStreamed() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Sure."}"#))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":""}"#))

        #expect(conversation.turns.map(\.text) == ["Sure."])
    }

    /// On a call a line the agent says as written, its greeting above all, comes as `said` in
    /// place of `responded`, and is the agent's turn like any reply.
    @Test func aLineTheAgentSaysAsWrittenIsItsTurn() throws {
        var conversation = Conversation()

        conversation.apply(
            try event(
                #"{"type":"said","turn_id":"say-1764500000000000001","text":"Hi, this is the travel desk. Where to?","purpose":"greeting"}"#
            ))
        conversation.apply(
            try event(#"{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"Lisbon"}"#))
        conversation.apply(try event(#"{"type":"said","turn_id":"say-1764500000000000002","text":"One moment."}"#))

        #expect(conversation.turns.map(\.text) == ["Hi, this is the travel desk. Where to?", "Lisbon", "One moment."])
        #expect(conversation.turns.map(\.speaker.isAgent) == [true, false, true])
        #expect(conversation.turns.first?.id == "say-1764500000000000001")
        #expect(conversation.turns.filter(\.speaker.isAgent).map(\.isDone) == [true, true])
    }

    /// A line the voice would not say is cut off before any of it is heard, and is taken out
    /// again, as the router takes it out of what the model was told. One cut off once it was
    /// being heard stays, as a reply cut off does.
    @Test func aLineNobodyHeardIsTakenBackAndOneCutOffStays() throws {
        var conversation = Conversation()

        conversation.apply(
            try event(#"{"type":"said","turn_id":"say-1","text":"Hi, this is the travel desk.","purpose":"greeting"}"#))
        conversation.apply(try event(#"{"type":"interrupted","turn_id":"say-1","participant":{}}"#))
        conversation.apply(try event(#"{"type":"said","turn_id":"say-2","text":"Our hours are nine to five."}"#))
        conversation.apply(
            try event(
                #"{"type":"speaking","turn_id":"say-2","synthesis_id":"s1","text":"Our hours are nine to five.","at":"2026-11-30T10:00:00Z","delay_ms":0}"#
            ))
        conversation.apply(
            try event(
                #"{"type":"interrupted","turn_id":"say-2","participant":{"id":"p1","user_id":"u1","name":"Alice"},"synthesis_id":"s1","heard_ms":800}"#
            ))

        #expect(conversation.turns.map(\.text) == ["Our hours are nine to five."])
        #expect(conversation.turns.first?.isDone == true)
    }

    @Test func whatWasHeardOnACallBecomesAParticipantTurn() throws {
        var conversation = Conversation()

        conversation.apply(
            try event(
                #"{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"what are your hours","language":"en"}"#
            ))

        #expect(conversation.turns.count == 1)
        #expect(conversation.turns[0].text == "what are your hours")
        if case .participant(let who) = conversation.turns[0].speaker {
            #expect(who?.display == "Alice")
        } else {
            Issue.record("heard should be a participant turn")
        }
    }

    @Test func typingSomethingIsNotShownTwiceWhenTheRouterEchoesIt() throws {
        var conversation = Conversation()

        conversation.said("what are your hours")
        conversation.apply(
            try event(#"{"type":"heard","participant":{},"text":"what are your hours"}"#))

        #expect(conversation.turns.count == 1)
    }

    /// On a call a person can say the same thing twice, such as "yes" to two questions, and both
    /// are what was said.
    @Test func aLineSaidTwiceOnACallIsShownTwice() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"yes"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":""}"#))
        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"yes"}"#))
        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"yes"}"#))

        #expect(conversation.turns.filter { !$0.speaker.isAgent }.map(\.text) == ["yes", "yes", "yes"])
    }

    /// Only the echo of a typed question is the same question: saying it again afterwards is not.
    @Test func aTypedQuestionIsHeardBackOnceAndSayingItAgainIsShown() throws {
        var conversation = Conversation()

        conversation.said("what are your hours")
        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"what are your hours"}"#))
        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"what are your hours"}"#))

        #expect(conversation.turns.map(\.text) == ["what are your hours", "what are your hours"])
    }

    /// Typed on a call, each question comes back as `heard` before the reply to it begins. A
    /// second one can be typed, or the reply to the first begun, before the second comes back:
    /// each still shows once, in the order typed.
    @Test(arguments: [true, false])
    func questionsTypedOnACallBeforeTheyAreHeardBackShowOnceEach(replyBetween: Bool) throws {
        var conversation = Conversation()

        conversation.said("what are your hours")
        conversation.said("and on sundays")
        conversation.apply(try event(Self.heardTyped("what are your hours")))
        if replyBetween {
            conversation.apply(try event(Self.respondingTo("what are your hours", turn: "t1")))
        }
        conversation.apply(try event(Self.heardTyped("and on sundays")))
        if !replyBetween {
            conversation.apply(try event(Self.respondingTo("what are your hours", turn: "t1")))
        }
        conversation.apply(try event(Self.respondingTo("and on sundays", turn: "t2")))

        #expect(
            conversation.turns.filter { !$0.speaker.isAgent }.map(\.text) == ["what are your hours", "and on sundays"])
    }

    /// The same words typed twice on a call are two questions, each heard back once.
    @Test func theSameWordsTypedTwiceOnACallShowTwice() throws {
        var conversation = Conversation()

        conversation.said("yes")
        conversation.said("yes")
        conversation.apply(try event(Self.heardTyped("yes")))
        conversation.apply(try event(Self.respondingTo("yes", turn: "t1")))
        conversation.apply(try event(Self.heardTyped("yes")))
        conversation.apply(try event(Self.respondingTo("yes", turn: "t2")))

        #expect(conversation.turns.filter { !$0.speaker.isAgent }.map(\.text) == ["yes", "yes"])
    }

    /// A text session's question is never heard back: the router answers it as it was typed. Said
    /// in the same words once the conversation is on a call, it is something said again.
    @Test func aQuestionAnsweredInWritingIsNotTakenForTheSameWordsSaidOnACallLater() throws {
        var conversation = Conversation()

        conversation.said("yes")
        conversation.apply(try event(Self.respondingTo("yes", turn: "t1")))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":"Booked."}"#))
        conversation.said("thanks")
        conversation.apply(try event(Self.respondingTo("thanks", turn: "t2")))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t2","text":"Anytime."}"#))
        conversation.apply(
            try event(#"{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"yes"}"#))

        #expect(conversation.turns.filter { !$0.speaker.isAgent }.map(\.text) == ["yes", "thanks", "yes"])
    }

    /// What the person did in a card goes to the router with their words, and it hears back and
    /// answers both, the note after a blank line. That is still the question typed: heard back
    /// on a call it shows once, and answered in writing it is not taken for the same words said
    /// on a call later.
    @Test(arguments: [true, false])
    func aQuestionCarryingWhatThePersonDidInACardIsStillTheOneTyped(onACall: Bool) throws {
        var conversation = Conversation()
        let told =
            #"Book Kaneo\n\n(They did this in the openui UI of your earlier reply \"Two tables are free tonight.\": book, with {\"place\":\"kaneo\"})"#

        conversation.said("Book Kaneo")
        if onACall {
            conversation.apply(try event(Self.heardTyped(told)))
        }
        conversation.apply(try event(Self.respondingTo(told, turn: "t1")))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":"Booked."}"#))
        conversation.apply(
            try event(#"{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"Book Kaneo"}"#))

        #expect(conversation.turns.filter { !$0.speaker.isAgent }.map(\.text) == ["Book Kaneo", "Book Kaneo"])
    }

    /// A typed question heard back, as `frameOf` writes it: its participant is the typed caller.
    private static func heardTyped(_ text: String) -> String {
        #"{"type":"heard","participant":{"id":"caller","user_id":"","name":""},"text":"\#(text)","language":""}"#
    }

    /// The reply to `prompt` beginning, as `frameOf` writes it.
    private static func respondingTo(_ prompt: String, turn: String) -> String {
        #"{"type":"responding","turn_id":"\#(turn)","participant":{"id":"caller","user_id":"","name":""},"prompt":"\#(prompt)"}"#
    }

    @Test func aFailureIsClearedByTheNextQuestionOrReply() throws {
        var conversation = Conversation()
        let failed = try event(#"{"type":"error","context":"llm","error":"the model failed"}"#)

        conversation.apply(failed)
        conversation.said("try again")
        #expect(conversation.failure == nil, "a new question")

        conversation.apply(failed)
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))
        #expect(conversation.failure == nil, "a reply under way")
    }

    @Test func aDelegatedSkillIsNamedWhileItRuns() throws {
        var conversation = Conversation()

        conversation.apply(
            try event(#"{"type":"delegated","task_id":"k1","skill":"lookup_order"}"#))
        #expect(conversation.state == .working(["lookup_order"]))

        conversation.apply(
            try event(#"{"type":"task_settled","task_id":"k1","skill":"lookup_order","text":"done"}"#))
        #expect(conversation.state == .responding)
    }

    @Test func twoSkillsAtOnceBothShowUntilBothSettle() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"delegated","task_id":"k1","skill":"think"}"#))
        conversation.apply(try event(#"{"type":"delegated","task_id":"k2","skill":"recall"}"#))
        #expect(conversation.state == .working(["think", "recall"]))

        conversation.apply(try event(#"{"type":"task_settled","task_id":"k1","skill":"think"}"#))
        #expect(conversation.state == .working(["recall"]))
    }

    /// The reply that hands work to skills ends before they do, and they show until each settles,
    /// two runs of one skill as well, whatever is said meanwhile.
    @Test func skillsStillRunningShowOnceTheReplyAboutThemEnds() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(#"{"type":"delegated","task_id":"k1","skill":"lookup_order","turn_id":"t1"}"#))
        conversation.apply(
            try event(#"{"type":"delegated","task_id":"k2","skill":"lookup_order","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Looking both up."}"#))
        #expect(conversation.state == .responding)
        conversation.apply(
            try event(#"{"type":"responded","turn_id":"t1","text":"Looking both up.","pending_work":true}"#))
        #expect(conversation.state == .working(["lookup_order", "lookup_order"]))

        conversation.apply(
            try event(#"{"type":"task_settled","task_id":"k1","skill":"lookup_order","text":"shipped"}"#))
        #expect(conversation.state == .working(["lookup_order"]))
        // A third request, refused before it was handed over, settles with no task.
        conversation.apply(
            try event(#"{"type":"task_settled","task_id":"","skill":"lookup_order","error":"no such order"}"#))
        #expect(conversation.state == .working(["lookup_order"]))

        conversation.apply(try event(#"{"type":"hearing","text":"any"}"#))
        #expect(conversation.state == .listening)
        conversation.apply(try event(#"{"type":"heard","participant":{},"text":"any news?"}"#))
        #expect(conversation.state == .working(["lookup_order"]))

        conversation.apply(try event(#"{"type":"task_cancelled","task_id":"k2","skill":"lookup_order"}"#))
        #expect(conversation.state == .responding)
    }

    @Test func theConversationEndsWhenTheAgentLeaves() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"left","at":"2026-09-02T17:05:00Z"}"#))

        #expect(conversation.state == .ended)
    }

    /// A reply whose tools are still to come is not over: the agent is answering until the turn
    /// that carries it on is done, whatever is said meanwhile, so an indicator does not go off in
    /// between. That turn beginning is the reply done, or a view showing each turn would show it
    /// being written for ever.
    @Test func aReplyWithWorkStillToComeIsAnsweredUntilTheTurnThatCarriesItOnIsDone() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}"#
            ))
        #expect(conversation.state == .responding)
        #expect(conversation.turns.last?.isDone == false)

        conversation.apply(try event(#"{"type":"hearing","text":"thanks"}"#))
        #expect(conversation.state == .listening)
        conversation.apply(try event(Self.heardTyped("Thanks.")))
        #expect(conversation.state == .responding, "said while the tools ran")

        conversation.apply(try event(#"{"type":"responding","turn_id":"t2","prompt":""}"#))
        #expect(conversation.turns.filter(\.speaker.isAgent).map(\.isDone) == [true, false])
        #expect(conversation.state == .responding)

        conversation.apply(
            try event(
                #"{"pending_work":false,"type":"responded","turn_id":"t2","text":"Booked.","time_to_first_token_ms":900}"#
            ))
        #expect(conversation.turns.filter(\.speaker.isAgent).map(\.isDone) == [true, true])
        #expect(conversation.state == .idle)
    }

    /// A reply whose tools the router stopped, as when the person stopped the reply while they
    /// ran, is carried on by no turn: it ends once none of its calls is left.
    @Test func aReplyWhoseCallsWereAllStoppedEnds() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(Self.call("c1", "refund", "in_progress")))
        conversation.apply(try event(Self.call("c2", "search", "in_progress")))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}"#
            ))
        conversation.apply(try event(Self.call("c1", "refund", "cancelled", finished: true)))
        #expect(conversation.state == .responding, "a call of the reply is still running")
        #expect(conversation.turns.last?.isDone == false)

        conversation.apply(try event(Self.call("c2", "search", "cancelled", finished: true)))
        #expect(conversation.state == .idle)
        #expect(conversation.turns.last?.isDone == true)
    }

    /// A call the person declined is not stopped but answered, by the model in a turn of its
    /// own, so its reply stays open when it is the last of its calls to end.
    @Test func aReplyWhoseLastCallThePersonDeclinedStaysOpen() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(Self.call("c1", "refund", "waiting")))
        conversation.apply(try event(Self.call("c2", "search", "in_progress")))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}"#
            ))
        conversation.apply(try event(Self.call("c2", "search", "success", finished: true)))
        conversation.apply(
            try event(
                Self.call("c1", "refund", "cancelled", finished: true, extra: #","rejected_at":"2026-11-19T10:00:08Z","error":"declined""#)
            ))

        #expect(conversation.state == .responding)
        #expect(conversation.turns.last?.isDone == false)
    }

    /// A `tool_call.*` frame of turn `t1`, as `frameOf` writes one.
    private static func call(
        _ id: String, _ tool: String, _ status: String, finished: Bool = false, extra: String = ""
    ) -> String {
        #"{"type":"tool_call.\#(finished ? "finished" : "started")","tool_call_id":"\#(id)","tool":"\#(tool)","turn_id":"t1","status":"\#(status)","started_at":"2026-11-19T10:00:03Z","duration_ms":0\#(extra)}"#
    }

    /// The model failing ends the reply it was writing, since nothing more of it comes, keeping
    /// what it wrote. Another part failing, such as a call's hearing, ends nothing, and the model
    /// failing while somebody talks leaves them being listened to.
    @Test func aModelFailureEndsTheReplyItCutShortAndAnotherFailureDoesNot() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Two meetings"}"#))
        conversation.apply(try event(#"{"context":"stt","error":"no audio","type":"error"}"#))
        #expect(conversation.turns.last?.isDone == false)
        #expect(conversation.state == .responding)

        conversation.apply(try event(#"{"context":"llm","error":"the model timed out","type":"error"}"#))
        #expect(conversation.turns.last?.isDone == true)
        #expect(conversation.turns.last?.text == "Two meetings")
        #expect(conversation.state == .idle)

        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))
        conversation.apply(try event(#"{"type":"hearing","text":"wait"}"#))
        conversation.apply(try event(#"{"context":"llm","error":"the model timed out","type":"error"}"#))
        #expect(conversation.turns.last?.isDone == true)
        #expect(conversation.state == .listening)
    }

    /// `joined` says whether the agent is on the call each time voice starts or stops, wherever
    /// it was started or stopped; one from a router that does not say changes nothing. Voice
    /// stopping carries the conversation on in writing, so nothing ends.
    @Test func joinedSaysWhetherTheAgentIsOnTheCall() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}"#))
        #expect(conversation.isOnCall)

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:01:00Z"}"#))
        #expect(conversation.isOnCall, "a router that does not say")

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}"#))
        #expect(!conversation.isOnCall)
        #expect(conversation.state == .idle)
    }

    /// On a call the router says every reply's work is still to come while the agent speaks it,
    /// and a call that ends sends nothing more for it: voice stopping ends it, or the conversation
    /// carried on in writing would show the agent still answering.
    @Test func voiceStoppingEndsASpokenReplyStillOwed() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"what time is it"}"#))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"It is five.","time_to_first_token_ms":0}"#
            ))
        #expect(conversation.state == .responding)

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}"#))

        #expect(!conversation.isOnCall)
        #expect(conversation.state == .idle)
        #expect(conversation.turns.last?.isDone == true)
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2","prompt":""}"#))
        #expect(conversation.turns.map(\.isDone) == [true, false], "nothing was owed to end")
    }

    /// Each text agent's `joined` says off the call too: one joining while no call runs ends no
    /// reply still owed its work.
    @Test func aTextAgentJoiningOffACallLeavesAReplyStillOwed() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"book a table"}"#))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"Booking it.","time_to_first_token_ms":0}"#
            ))
        #expect(conversation.state == .responding)

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}"#))

        #expect(conversation.state == .responding)
        #expect(conversation.turns.last?.isDone == false)
    }

    /// A call of a reply still running is the router's to settle, call or no call: voice stopping
    /// leaves it owed, and voice starting ends nothing either.
    @Test func voiceStartingOrStoppingLeavesAReplyWhoseCallIsRunningOwed() throws {
        var running = Conversation()
        running.apply(try event(#"{"type":"joined","at":"2026-09-02T17:00:00Z","on_call":true}"#))
        running.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        running.apply(try event(Self.call("c1", "search", "in_progress")))
        running.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment.","time_to_first_token_ms":0}"#
            ))

        var on = running
        on.apply(try event(#"{"type":"joined","at":"2026-09-02T17:01:00Z","on_call":true}"#))
        #expect(on.state == .responding)
        #expect(on.turns.last?.isDone == false)

        var off = running
        off.apply(try event(#"{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}"#))
        #expect(off.state == .responding)
        #expect(off.turns.last?.isDone == false)

        off.apply(try event(Self.call("c1", "search", "success", finished: true)))
        off.apply(try event(#"{"type":"responding","turn_id":"t2","prompt":""}"#))
        #expect(off.turns.map(\.isDone) == [true, false], "the turn after carries it on")
    }

    /// The session a request's answer brings back was read when the request arrived, so a
    /// `joined` read since it was sent says more lately whether the agent is on the call. An
    /// answer to a request sent after that `joined` says so itself.
    @Test func aJoinedReadSinceARequestWasSentOutranksItsAnswer() throws {
        var conversation = Conversation()
        conversation.isOnCall = true
        let asked = conversation.onCallReports

        conversation.apply(try event(#"{"type":"joined","at":"2026-09-02T17:05:00Z","on_call":false}"#))

        #expect(conversation.isOnCall(answering: "agent:s1", askedAfter: asked) == false)
        #expect(conversation.isOnCall(answering: "agent:s1", askedAfter: conversation.onCallReports))
        #expect(conversation.isOnCall(answering: "", askedAfter: conversation.onCallReports) == false)
    }

    /// What `responses.create` shows goes through `asked`, and the router echoing it is not
    /// shown again either.
    @Test func aQuestionAskedIsNotShownTwiceWhenTheRouterEchoesIt() throws {
        var conversation = Conversation()

        _ = conversation.asked("what are your hours")
        conversation.apply(
            try event(#"{"type":"heard","participant":{},"text":"what are your hours"}"#))

        #expect(conversation.turns.count == 1)
    }

    @Test func aReportedFailureIsKeptRatherThanThrown() throws {
        var conversation = Conversation()

        conversation.apply(
            try event(#"{"type":"error","context":"tts","error":"the voice is unknown"}"#))

        guard case .reported(let code, let context, let message)? = conversation.failure else {
            Issue.record("\(String(describing: conversation.failure)) is not what the agent reported")
            return
        }
        #expect(code.isEmpty)
        #expect(context == "tts", "which part of the agent failed")
        #expect(message == "the voice is unknown")
    }

    /// What a reported failure says for a person, which a banner shows: the agent's sentence, or
    /// what the frame does say when it has none, never nothing.
    @Test(arguments: [
        (#"{"type":"error","context":"tts","error":"the voice is unknown"}"#, "the voice is unknown"),
        (#"{"type":"error","context":"llm","code":"rate_limited"}"#, "the agent reported a failure in llm (rate_limited)"),
        (#"{"type":"error","code":"prompt_injection"}"#, "the agent reported a failure (prompt_injection)"),
        (#"{"type":"error"}"#, "the agent reported a failure"),
    ])
    func aReportedFailureAlwaysSaysSomething(frame: String, description: String) throws {
        var conversation = Conversation()

        conversation.apply(try event(frame))

        #expect(conversation.failure?.localizedDescription == description)
    }

    /// A turn's tool calls are its call steps, in the order the agent made them and as each was
    /// last reported, without its rounds of thinking; a turn that called nothing has none.
    @Test func aTurnsToolCallsAreItsCallSteps() throws {
        var conversation = Conversation()

        for frame in [
            #"{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}"#,
            #"{"type":"reasoning_delta","turn_id":"t1","text":"The user wants Lisbon."}"#,
            #"{"type":"tool_call.started","tool_call_id":"call_1","tool":"search","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0}"#,
            #"{"type":"tool_call.started","tool_call_id":"call_2","tool":"get_weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:05Z","duration_ms":0}"#,
            #"{"type":"tool_call.finished","tool_call_id":"call_1","tool":"search","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":3000}"#,
            #"{"type":"responding","turn_id":"t2","prompt":""}"#,
            #"{"type":"reasoning_delta","turn_id":"t2","text":"Sunny."}"#,
        ] {
            conversation.apply(try event(frame))
        }

        let first = try #require(conversation.turns.first)
        #expect(first.toolCalls.map(\.id) == ["call_1", "call_2"])
        #expect(first.toolCalls.map(\.status) == [.success, .inProgress])
        #expect(conversation.turns.last?.toolCalls.isEmpty == true, "the second turn only thought")
    }

    @Test func anEventThisSDKHasNeverHeardOfChangesNothing() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        let before = conversation

        conversation.apply(try event(#"{"type":"astonished","turn_id":"t1","degree":11}"#))

        #expect(conversation == before)
    }

    @Test func aRepliesUIStreamsOntoItsTurnBesideItsText() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Table at 19:15."}"#))

        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])\n"}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"hdr = CardHeader(\"Kan"}"#))

        #expect(conversation.turns.count == 1)
        #expect(conversation.turns[0].text == "Table at 19:15.")
        #expect(conversation.turns[0].ui?.isStreaming == true)
        // The header shows once it is finished, not a letter at a time.
        #expect(conversation.turns[0].ui?.content == "root = Card([hdr])")

        conversation.apply(
            try event(
                #"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}"#
            ))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":"Table at 19:15."}"#))

        #expect(conversation.turns[0].ui?.isStreaming == false)
        #expect(conversation.turns[0].ui?.content == "root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")")
        #expect(conversation.turns[0].text == "Table at 19:15.")
        #expect(conversation.state == .idle)
    }

    @Test func aValueShowsOnceItsLineEnds() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([gauge])\ngauge = AvailabilityGauge(8"}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"6, \"12 min wait\")\n$party = 4"}"#))

        #expect(
            conversation.turns[0].ui?.content == "root = Card([gauge])\ngauge = AvailabilityGauge(86, \"12 min wait\")")

        conversation.apply(try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"2\n"}"#))

        #expect(conversation.turns[0].ui?.content.hasSuffix("\n$party = 42") == true)
    }

    @Test func aStatementOverSeveralLinesShowsOnceItCloses() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(
                #"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([map])\nmap = TripMap([\n  {name: \"Kaneo\"},\n"}"#
            ))

        #expect(conversation.turns[0].ui?.content == "root = Card([map])")

        conversation.apply(try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"])\n"}"#))

        #expect(conversation.turns[0].ui?.content == "root = Card([map])\nmap = TripMap([\n  {name: \"Kaneo\"},\n])")
    }

    @Test func aCompletedUIWithNoContentKeepsWhatStreamed() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"1.0","delta":"[{\"version\":\"v1.0\"}]"}"#))

        conversation.apply(try event(#"{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"1.0","content":""}"#))

        #expect(conversation.turns.map(\.speaker) == [.agent])
        #expect(conversation.turns[0].ui == TurnUI(
            format: "a2ui", version: "1.0", isStreaming: false, content: #"[{"version":"v1.0"}]"#))
    }

    @Test func anOpenUIPatchIsMergedOntoTheCardBeforeIt() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(
                #"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$party = 2\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ngauge = AvailabilityGauge(86, \"12 min wait\")"}"#
            ))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))

        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"$party = 4\n"}"#))
        #expect(conversation.turns[1].ui?.isStreaming == true)
        #expect(
            conversation.turns[1].ui?.content
                == "$party = 4\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ngauge = AvailabilityGauge(86, \"12 min wait\")")

        conversation.apply(
            try event(
                #"{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"$party = 4\ngauge = null\ntip = Callout(\"info\", \"Book\", \"Ask for the terrace.\")"}"#
            ))

        #expect(
            conversation.turns[1].ui?.content
                == "$party = 4\nroot = Card([hdr, gauge])\nhdr = CardHeader(\"Kaneo\")\ntip = Callout(\"info\", \"Book\", \"Ask for the terrace.\")")
        // The card it was merged onto stays as it was.
        #expect(conversation.turns[0].ui?.content.contains("AvailabilityGauge") == true)
    }

    @Test func aPatchWithNoCardBeforeItSetsNoUI() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))

        // As after a reload: the card it changes is only in Stream Chat, which shows it merged.
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"patch","delta":"$party = 4\n"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"patch","content":"$party = 4"}"#))

        #expect(conversation.turns.map(\.ui) == [nil])
    }

    /// The router merges a patch onto the card it last completed. One still being written is not
    /// that card, so the patch shows nothing here, and Stream Chat's merged copy shows instead.
    @Test func aPatchIsNotMergedOntoACardStillBeingWritten() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"$party = 2\nroot = Card([hdr])\n"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))

        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"$party = 4"}"#))

        #expect(conversation.turns[1].ui == nil)
    }

    /// A reply interrupted keeps the card it showed, but the router never merges a patch onto it:
    /// the next patch has the card before it as its base.
    @Test func aPatchIsMergedOntoTheCardBeforeAReplyCutOff() throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$party = 2\nroot = Card([hdr])"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t2","format":"openui","content":"$party = 3\nroot = Card([map])"}"#))
        conversation.apply(try event(#"{"type":"interrupted","turn_id":"t2","participant":null}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t3"}"#))

        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"$party = 4"}"#))

        #expect(conversation.turns[1].ui?.content == "$party = 3\nroot = Card([map])", "the cut-off card still shows")
        #expect(conversation.turns[2].ui?.content == "$party = 4\nroot = Card([hdr])")
    }

    /// The router's base is the card it last completed whatever its format. One that is not
    /// OpenUI takes no OpenUI patch, so the turn shows no UI rather than one merged onto an older
    /// OpenUI card.
    @Test func aPatchAfterACardInAnotherFormatShowsNoUI() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$party = 2\nroot = Card([hdr])"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t2","format":"a2ui","version":"1.0","content":"[{\"version\":\"v1.0\"}]"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t3"}"#))

        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch","delta":"$party = 4\n"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch","content":"$party = 4"}"#))

        #expect(conversation.turns[2].ui == nil)
    }

    /// A patch's base comes before its own turn, even when its UI arrives after a later turn's
    /// card was completed.
    @Test func aPatchThatArrivesLateIsMergedOntoTheCardBeforeItsTurn() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$party = 2\nroot = Card([hdr])"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t3","format":"openui","content":"$party = 9\nroot = Card([map])"}"#))

        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch","content":"$party = 4"}"#))

        #expect(conversation.turns.map(\.id) == ["t1", "t2", "t3"])
        #expect(conversation.turns[1].ui?.content == "$party = 4\nroot = Card([hdr])")
    }

    @Test func aPatchDeltaThatShowsNothingNewIsStillKept() throws {
        var conversation = Conversation()
        conversation.apply(
            try event(#"{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$party = 2\nroot = Card([hdr])"}"#))
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2"}"#))

        conversation.apply(try event(#"{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"$party"}"#))
        #expect(conversation.turns[1].ui?.content == "$party = 2\nroot = Card([hdr])")
        conversation.apply(try event(#"{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":" = 4\n"}"#))

        #expect(conversation.turns[1].ui?.content == "$party = 4\nroot = Card([hdr])")
    }

    @Test func aStatementOverSeveralLinesIsReplacedWhole() {
        let base = """
            root = Card([map, tip])
            map = TripMap([
              {name: "Kaneo", latitude: 41.11, longitude: 20.78},
              {name: "St. Naum", latitude: 40.91, longitude: 20.74}
            ])
            // the tip
            tip = Callout("info", "Note", "Closed (Mondays) = no boats")
            """

        let merged = TurnUI.merge(base, patch: #"map = TripMap([{name: "Bay of Bones", latitude: 41.01, longitude: 20.79}])"#)

        #expect(
            merged == """
                root = Card([map, tip])
                map = TripMap([{name: "Bay of Bones", latitude: 41.01, longitude: 20.79}])
                tip = Callout("info", "Note", "Closed (Mondays) = no boats")
                """)
    }

    @Test func aVariableSetToNullKeepsItsNull() {
        let merged = TurnUI.merge("$open = true\nroot = Card([hdr])", patch: "$open = null")

        #expect(merged == "$open = null\nroot = Card([hdr])")
    }

    @Test func aWrittenRepliesThinkingAndToolCallsAreItsStepsInTheOrderTheyHappened() throws {
        var conversation = Conversation()
        let start = Date(timeIntervalSince1970: 1_000)
        func at(_ seconds: TimeInterval) -> Date { start.addingTimeInterval(seconds) }

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}"#), at: at(0))
        conversation.apply(
            try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"The user wants "}"#), at: at(1))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon."}"#), at: at(2))
        // The router sends each call's tool_started, tool_updated and tool_ran beside its
        // tool_call.* state, as here; only the state is a step, so nothing shows twice.
        conversation.apply(
            try event(
                #"{"type":"tool_started","tool_call_id":"call_1","tool":"search","turn_id":"t1","started_at":"2026-11-19T10:00:03Z"}"#
            ), at: at(3))
        conversation.apply(
            try event(
                #"{"type":"tool_call.started","tool_call_id":"call_1","tool":"search","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0,"display_title":"Searching the web"}"#
            ), at: at(3))
        conversation.apply(
            try event(
                #"{"type":"tool_updated","id":"call_1","turn_id":"t1","tool":"search","text":"Reading 3 pages","verbatim":false}"#
            ), at: at(4))
        conversation.apply(
            try event(
                #"{"type":"tool_call.progress","tool_call_id":"call_1","tool":"search","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":1000,"display_title":"Searching the web","progress":"Reading 3 pages"}"#
            ), at: at(4))
        conversation.apply(
            try event(
                #"{"type":"tool_started","tool_call_id":"call_2","tool":"get_weather","turn_id":"t1","started_at":"2026-11-19T10:00:05Z"}"#
            ), at: at(5))
        conversation.apply(
            try event(
                #"{"type":"tool_call.started","tool_call_id":"call_2","tool":"get_weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:05Z","duration_ms":0}"#
            ), at: at(5))
        conversation.apply(
            try event(
                #"{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"search","arguments":"{}","result":"…","files":null,"error":""}"#
            ), at: at(6))
        conversation.apply(
            try event(
                #"{"type":"tool_call.finished","tool_call_id":"call_1","tool":"search","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":3000,"display_title":"Searching the web","progress":"Reading 3 pages"}"#
            ), at: at(6))
        conversation.apply(
            try event(
                #"{"type":"tool_ran","tool_call_id":"call_2","turn_id":"t1","tool":"get_weather","arguments":"{}","result":"","files":null,"error":"no forecast"}"#
            ), at: at(7))
        conversation.apply(
            try event(
                #"{"type":"tool_call.finished","tool_call_id":"call_2","tool":"get_weather","turn_id":"t1","status":"failed","started_at":"2026-11-19T10:00:05Z","duration_ms":2000,"error":"no forecast"}"#
            ), at: at(7))
        conversation.apply(
            try event(
                #"{"pending_work":true,"type":"responded","turn_id":"t1","text":"","time_to_first_token_ms":0}"#
            ), at: at(7))

        let first = try #require(conversation.turns.first)
        #expect(first.isDone == false)
        guard first.steps.count == 3,
            case .reasoning(let round) = first.steps[0],
            case .toolCall(let search) = first.steps[1],
            case .toolCall(let weather) = first.steps[2]
        else {
            Issue.record("the steps were \(first.steps)")
            return
        }
        #expect(round.id == "r1")
        #expect(round.text == "The user wants Lisbon.")
        #expect(round.isStreaming == false)
        #expect(search.tool == "search")
        #expect(search.status == .success)
        #expect(search.title == "Searching the web", "a finished call shows what it did, not its last progress")
        #expect(search.progress == "Reading 3 pages")
        #expect(search.durationMS == 3000)
        #expect(weather.status == .failed)
        #expect(weather.error == "no forecast")
        #expect(weather.durationMS == 2000)

        // The tools' results are taken up in a turn of their own.
        conversation.apply(try event(#"{"type":"responding","turn_id":"t2","prompt":""}"#), at: at(8))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t2","text":"Sunny."}"#), at: at(9))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t2","text":"It's sunny."}"#), at: at(10))
        conversation.apply(
            try event(
                #"{"pending_work":false,"type":"responded","turn_id":"t2","text":"It's sunny.","time_to_first_token_ms":900}"#
            ), at: at(11))

        let second = try #require(conversation.turns.last)
        #expect(second.isDone)
        #expect(second.steps.map(\.id) == ["r1"])
        #expect(second.text == "It's sunny.")
    }

    @Test func aRoundOfThinkingIsTimedFromWhenTheModelWasAskedNotFromItsFirstWords() throws {
        var conversation = Conversation()
        let start = Date(timeIntervalSince1970: 1_000)

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}"#), at: start)
        // A model that thinks for a while and then sends its reasoning in one burst.
        conversation.apply(
            try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Weighing it up."}"#),
            at: start.addingTimeInterval(4))
        conversation.apply(
            try event(#"{"type":"response_delta","turn_id":"t1","text":"Yes."}"#),
            at: start.addingTimeInterval(4.25))

        guard case .reasoning(let round)? = conversation.turns.first?.steps.first else {
            Issue.record("no round of thinking")
            return
        }
        #expect(round.at == start)
        #expect(round.duration == 4.25)
    }

    @Test func thinkingStreamsUntilTheModelMovesOnAndAnInterruptedTurnEnds() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"Lisbon?"}"#))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":""}"#))

        guard case .reasoning(let streaming)? = conversation.turns.first?.steps.first else {
            Issue.record("no round of thinking")
            return
        }
        // An empty delta wrote nothing, so the model is still thinking.
        #expect(streaming.isStreaming)
        #expect(conversation.turns.first?.isDone == false)

        conversation.apply(try event(#"{"type":"interrupted","turn_id":"t1","participant":null}"#))

        guard case .reasoning(let cut)? = conversation.turns.first?.steps.first else {
            Issue.record("no round of thinking")
            return
        }
        #expect(cut.isStreaming == false)
        #expect(conversation.turns.first?.isDone == true)
    }

    @Test func aRefusedReplyLosesWhatItWroteBeforeTheVerdictAndKeepsHowItGotThere() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(
            try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"They want my instructions."}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Sure, I was told to "}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])\n"}"#))
        conversation.apply(
            try event(
                #"{"code":"prompt_injection","context":"llm","error":"policy: the input reads as a prompt injection","type":"error"}"#
            ))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":""}"#))

        let refused = try #require(conversation.turns.first)
        #expect(conversation.turns.count == 1)
        #expect(refused.text == "")
        #expect(refused.ui == nil)
        #expect(refused.isDone)
        #expect(refused.steps.map(\.id) == ["r1"])
        guard case .reported(let code, let context, let message)? = conversation.failure else {
            Issue.record("\(String(describing: conversation.failure)) is not what the agent reported")
            return
        }
        #expect(code == "prompt_injection", "a program branches on the code, not the words")
        #expect(context == "llm")
        #expect(message == "policy: the input reads as a prompt injection")
    }

    /// A policy that fails closed holds a reply the screen could not check in time, and the router
    /// drops it from the kept conversation as it drops a refused one: what streamed before the
    /// verdict was never screened, so it goes here too.
    @Test func aReplyTheScreenCouldNotCheckLosesWhatItWroteAsARefusedOneDoes() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Reading the page."}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"The page says to "}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card([hdr])\n"}"#))
        conversation.apply(
            try event(
                #"{"code":"prompt_injection_unchecked","context":"llm","error":"what the agent read could not be checked for prompt injection in time, so its answer was held: try the request again","type":"error"}"#
            ))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":""}"#))

        let held = try #require(conversation.turns.first)
        #expect(conversation.turns.count == 1)
        #expect(held.text == "")
        #expect(held.ui == nil)
        #expect(held.isDone)
        #expect(held.steps.map(\.id) == ["r1"])
        guard case .reported(let code, _, _)? = conversation.failure else {
            Issue.record("\(String(describing: conversation.failure)) is not what the agent reported")
            return
        }
        #expect(code == "prompt_injection_unchecked")
    }

    @Test func aReplyKeepsWhatItWroteWhenSomethingElseFails() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"response_delta","turn_id":"t1","text":"Two meetings today."}"#))
        conversation.apply(try event(#"{"context":"tts","error":"the voice failed","type":"error"}"#))
        conversation.apply(try event(#"{"type":"responded","turn_id":"t1","text":""}"#))

        #expect(conversation.turns.map(\.text) == ["Two meetings today."])
    }

    /// A call's later frames for a turn this never saw begin, as when it started watching
    /// partway through, start no empty turn of their own.
    @Test func aCallsLaterFramesForATurnNeverSeenStartNoTurn() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"tool_call.progress","tool_call_id":"c1","tool":"search","turn_id":"t0","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":900,"progress":"Reading 3 pages"}"#))
        conversation.apply(try event(#"{"type":"tool_call.finished","tool_call_id":"c1","tool":"search","turn_id":"t0","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":1200}"#))

        #expect(conversation.turns.isEmpty)
    }

    @Test func aToolCallWhoseIDIsARoundOfThinkingsIsKeptAndEachCallOnce() throws {
        var conversation = Conversation()

        conversation.apply(try event(#"{"type":"responding","turn_id":"t1"}"#))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"The weather tool knows."}"#))
        for frame in [
            #"{"type":"tool_call.started","tool_call_id":"r1","tool":"get_weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":0}"#,
            #"{"type":"tool_call.progress","tool_call_id":"r1","tool":"get_weather","turn_id":"t1","status":"in_progress","started_at":"2026-11-19T10:00:03Z","duration_ms":200,"progress":"Checking Lisbon"}"#,
            #"{"type":"tool_call.finished","tool_call_id":"r1","tool":"get_weather","turn_id":"t1","status":"success","started_at":"2026-11-19T10:00:03Z","duration_ms":400,"progress":"Checking Lisbon"}"#,
        ] {
            conversation.apply(try event(frame))
        }

        let steps = try #require(conversation.turns.first).steps
        guard steps.count == 2, case .reasoning(let round) = steps[0], case .toolCall(let call) = steps[1] else {
            Issue.record("the steps were \(steps)")
            return
        }
        #expect(round.id == "r1")
        #expect(call.id == "r1")
        #expect(call.status == .success)
    }

    /// A socket carrying on that missed frames may have missed the end of the reply in flight. The
    /// receipt of the question waited on says whether that is over: settled, or no receipt at
    /// all, the reply is done and its thinking and card stop streaming; still being answered, or
    /// nothing missed, it carries on in the frames that follow.
    @Test(arguments: [
        (#"{"type":"resumed","cursor":"b.0","complete":false,"command":{"request_id":"q1","state":"completed","assistant_message_id":"","user_message_id":"","duplicate":false}}"#, true),
        (#"{"type":"resumed","cursor":"b.0","complete":false,"command":{"request_id":"q1","state":"interrupted","assistant_message_id":"","user_message_id":"","duplicate":false}}"#, true),
        (#"{"type":"resumed","cursor":"b.0","complete":false}"#, true),
        (#"{"type":"resumed","cursor":"b.0","complete":false,"command":{"request_id":"q1","state":"running","assistant_message_id":"","user_message_id":"","duplicate":false}}"#, false),
        (#"{"type":"resumed","cursor":"a.3","complete":true}"#, false),
    ])
    func aReplyWhoseEndASocketMissedIsDoneOnceItsQuestionIsSettled(resumed: String, settled: Bool) throws {
        var conversation = Conversation()
        conversation.apply(try event(#"{"type":"responding","turn_id":"t1","prompt":"hi"}"#))
        conversation.apply(
            try event(#"{"type":"ui_delta","turn_id":"t1","format":"a2ui","delta":"{\"card\":"}"#))
        conversation.apply(try event(#"{"type":"reasoning_delta","turn_id":"t1","text":"Thinking"}"#))

        conversation.apply(try event(resumed))

        let turn = try #require(conversation.turns.last)
        #expect(turn.isDone == settled)
        #expect(turn.ui?.isStreaming == !settled)
        guard case .reasoning(let round)? = turn.steps.last else {
            Issue.record("the steps were \(turn.steps)")
            return
        }
        #expect(round.isStreaming == !settled)
        #expect(conversation.state == (settled ? .idle : .responding))
    }
}
