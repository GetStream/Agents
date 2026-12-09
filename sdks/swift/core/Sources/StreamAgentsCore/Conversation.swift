import Foundation
import StreamCore

/// One line of a conversation.
public struct Turn: Sendable, Hashable, Identifiable {
    /// The router's turn id for an agent turn, and one of our own for a participant's.
    public let id: String
    public let speaker: Speaker
    public var text: String
    public let at: Date
    /// The interactive UI an agent turn wrote, as it streams in, or nil for a turn without any.
    public var ui: TurnUI?
    /// What the agent did on its way to the turn's text, in order: each round of the model's
    /// thinking on a written reply, and each tool it called. Empty on a participant's turn.
    public var steps: [TurnStep] = []
    /// Whether the agent is done with the turn: it answered with no tools or work left to come,
    /// the turn that carries it on after them began, every call of it was stopped, it was
    /// interrupted, or the model failed writing it. A turn whose tools are still running is not.
    /// Never set on a participant's turn.
    public var isDone = false

    /// The tools the agent called in this turn, in the order it called them: the `.toolCall`
    /// steps of `steps`, each as the router last reported it. Empty on a participant's turn.
    public var toolCalls: [ToolCallState] {
        steps.compactMap { step in
            guard case .toolCall(let call) = step else { return nil }
            return call
        }
    }

    public enum Speaker: Sendable, Hashable {
        /// A person, on the call or typing. Nil when the router did not say who.
        case participant(Participant?)
        /// The agent.
        case agent

        public var isAgent: Bool { self == .agent }
    }
}

/// One thing the agent did in a turn.
public enum TurnStep: Sendable, Hashable, Identifiable {
    /// A round of the model's thinking, which is read, never spoken.
    case reasoning(Reasoning)
    /// A call of a tool, as the router last reported it: what was called, whether it runs,
    /// waits for a person or how it ended, not what it was given or gave.
    case toolCall(ToolCallState)

    public var id: String {
        switch self {
        case .reasoning(let round): round.id
        case .toolCall(let call): call.id
        }
    }

    public struct Reasoning: Sendable, Hashable {
        /// `r1`, `r2` and on, in the order the turn thought.
        public let id: String
        /// Whether the model is still thinking: until it writes, calls a tool or finishes.
        public var isStreaming: Bool
        /// The thinking so far.
        public var text: String
        /// When the model began on it: when it was asked, or took the reply up again after
        /// writing, as a kept reply's step is timed.
        public let at: Date
        /// How long the model thought, once it is done.
        public var duration: TimeInterval?
    }
}

/// A conversation, as the events so far have left it.
///
/// This is a value type with no network in it, which is the whole design: what a stream of
/// frames means for the transcript is decided here, and `AgentSession` is only the actor
/// boundary and the socket around it.
public struct Conversation: Sendable, Hashable {
    /// The conversation so far, oldest first. The agent's turn in flight is the last entry and
    /// grows as deltas arrive.
    public var turns: [Turn] = []

    /// What the agent is doing.
    public var state: State = .idle

    /// Whether the agent is on the session's call, as the session and its socket last said it:
    /// a `joined` says so each time voice starts or stops, on this device or any other. False
    /// for a conversation in writing, and for one folded here with nothing to say so.
    public internal(set) var isOnCall = false

    /// How many `joined` frames said whether the agent is on the call. A request's answer
    /// brings back the session as it was before the ones read since the request was sent.
    private(set) var onCallReports = 0

    /// What the agent reported going wrong, as `AgentsError.reported`, or nil. Errors arrive as
    /// events rather than being thrown, because nobody is awaiting the socket. The next question,
    /// or the next reply, clears it.
    public var failure: AgentsError? {
        reported.map { AgentsError.reported(code: $0.code, context: $0.context, message: $0.message) }
    }

    /// `failure` as the router sent it, kept as values so the conversation stays `Hashable`.
    private var reported: Reported?

    private struct Reported: Sendable, Hashable {
        let code: String
        let context: String
        let message: String
    }

    /// The questions typed here that the router has not said it heard yet, by turn id. A
    /// `heard` with the same words is that question coming back, not somebody saying it again.
    /// One the router answers without hearing it back, as a text session does, is heard by then.
    private var unheard: Set<String> = []

    /// The words of the typed questions heard back whose `responding` has not come yet. On a call
    /// the router hears a typed question back before it answers it, so that `responding` is not
    /// another question of the same words being answered unheard.
    private var echoed: [String] = []

    /// The lines the agent said as written (`said`), by turn id, until one of their sounds is
    /// heard: an `interrupted` before then means the caller heard none of it.
    private var unspoken: Set<String> = []

    /// The skills the agent handed work to and has not heard back from, oldest first. Kept apart
    /// from `state`, which a reply or somebody talking changes while they run.
    private var delegated: [Delegation] = []

    /// The agent's replies that ended with tools or work still to come, by turn id: the agent is
    /// still on them, until the turn that carries them on begins, or until none of their calls
    /// is left, since no turn carries on a call the router stopped.
    private var owed: Set<String> = []

    /// What each agent turn's UI block wrote so far, by turn id: the deltas, or a patch before
    /// it is merged. Kept apart from `Turn.ui`, which is what shows and is left unchanged by a
    /// delta that shows nothing new.
    private var uiWritten: [String: String] = [:]

    /// The agent turns with UI that were interrupted. Their UI still shows, but the router never
    /// merges a patch onto it.
    private var cut: Set<String> = []

    /// When the model last took each turn in flight up again, which a round of thinking is
    /// timed from.
    private var resumedAt: [String: Date] = [:]

    public init() {}

    public enum State: Sendable, Hashable {
        /// Waiting to be spoken to.
        case idle
        /// Somebody is talking and being transcribed.
        case listening
        /// The model is answering, which a reply waiting on its tools or work is still doing
        /// until the turn that carries it on is done.
        case responding
        /// Skills are thinking, named here so a view can say what about.
        case working([String])
        /// The conversation is over, or no longer followed here: the agent left, the session
        /// was closed or detached, or its socket stopped.
        case ended
    }

    /// A skill the agent handed work to, by the task the router named.
    private struct Delegation: Sendable, Hashable {
        let task: String
        let skill: String
    }

    /// Whatever the caller typed, shown before the router has confirmed hearing it.
    public mutating func said(_ text: String, at now: Date = Date()) {
        _ = asked(text, at: now)
    }

    /// Shows what the caller asked, and names the turn it is shown as, so it can be taken back.
    mutating func asked(_ text: String, at now: Date = Date()) -> String {
        let id = UUID().uuidString
        turns.append(Turn(id: id, speaker: .participant(nil), text: text, at: now))
        unheard.insert(id)
        reported = nil
        return id
    }

    /// Takes back the question shown as turn `id`, which started no turn.
    mutating func takeBack(_ id: String) {
        turns.removeAll { $0.id == id }
        unheard.remove(id)
    }

    /// Folds one event into the conversation.
    ///
    /// An event with no bearing on the transcript, and one this SDK has never heard of, both
    /// leave it alone.
    public mutating func apply(_ event: AgentEvent, at now: Date = Date()) {
        switch event.kind {
        case .heard:
            // A text session echoes nothing back, so what the caller typed is already here.
            // A call transcribes what was spoken, which is the first anyone hears of it, even
            // when it is what they said last.
            if let typed = typedAndUnheard(event.text) {
                unheard.remove(typed)
                echoed.append(event.text)
            } else {
                turns.append(
                    Turn(
                        id: UUID().uuidString, speaker: .participant(event.participant),
                        text: event.text, at: now))
            }
            state = resting

        case .hearing:
            state = .listening

        case .responding:
            state = .responding
            // A reply under way says the last thing that went wrong is past.
            reported = nil
            // The question it answers: one heard back already, or else one typed here that the
            // router never hears back, which a line said later in the same words is not. A reply
            // that carries on after its tools names no question.
            let prompt = event.string("prompt")
            if let index = echoed.firstIndex(of: prompt) {
                echoed.remove(at: index)
            } else if !prompt.isEmpty, let typed = typedAndUnheard(prompt) {
                unheard.remove(typed)
            }
            // The turn that carries on the replies still owed their work: they are done with.
            for turnID in owed where turnID != event.turnID {
                close(turnID, at: now)
            }
            turns.append(Turn(id: event.turnID, speaker: .agent, text: "", at: now))
            resumedAt[event.turnID] = now

        case .responseDelta:
            state = .responding
            if !event.text.isEmpty {
                amend(event.turnID) { $0.settle(at: now) }
                resumedAt[event.turnID] = now
            }
            write(event.text, to: event.turnID, at: now) { $0 += event.text }

        case .reasoningDelta:
            guard !event.text.isEmpty else { return }
            let began = resumedAt[event.turnID] ?? now
            amend(event.turnID, startingAt: now) { $0.think(event.text, began: began) }

        case .toolCallStarted, .toolCallProgress, .toolCallFinished:
            // Each carries the call's whole state, so the latest is the step. The router still
            // sends `tool_started`, `tool_updated` and `tool_ran` beside them, which are left
            // alone so that no call is shown twice.
            guard let call = event.toolCallState else { return }
            // Only a call's first frame starts a turn this never saw begin, as any other event
            // that begins something does; a later one for such a turn is left alone.
            amend(call.turnID, startingAt: event.kind == .toolCallStarted ? now : nil) { $0.track(call, at: now) }
            // Stopped rather than declined, which the model answers: the router asks for no reply
            // to a call it stopped, so once none of the reply's calls is out, no turn carries it on.
            if call.status == .cancelled, call.rejectedAt == nil, owed.contains(call.turnID), !isCalling(call.turnID) {
                close(call.turnID, at: now)
                if state != .listening, state != .ended { state = resting }
            }

        case .uiDelta:
            let delta = event.string("delta")
            let format = event.string("format")
            if !delta.isEmpty {
                amend(event.turnID) { $0.settle(at: now) }
                resumedAt[event.turnID] = now
            }
            guard !delta.isEmpty, !format.isEmpty else { return }
            let written = uiWritten[event.turnID, default: ""] + delta
            uiWritten[event.turnID] = written
            writeUI(event, format: format, written: written, isStreaming: true, at: now)
            if case .working = state {} else { state = .responding }

        case .uiCompleted:
            let format = event.string("format")
            guard !format.isEmpty else { return }
            let content = event.string("content")
            let written = content.isEmpty ? uiWritten[event.turnID, default: ""] : content
            uiWritten[event.turnID] = nil
            writeUI(event, format: format, written: written, isStreaming: false, at: now)

        case .responded:
            // The final text is authoritative: the deltas are what was being written, this is
            // what was said. An empty one adds nothing, which is what a spoken-only turn is.
            if !event.text.isEmpty {
                write(event.text, to: event.turnID, at: now) { $0 = event.text }
            }
            // A reply whose tools or work are still to come is carried on by a turn of its own,
            // and stays open until that turn begins: the agent is still on it.
            let isDone = event["pending_work"].boolValue != true
            resumedAt[event.turnID] = nil
            amend(event.turnID) {
                $0.settle(at: now)
                if isDone { $0.isDone = true }
            }
            if isDone {
                owed.remove(event.turnID)
            } else if turns.contains(where: { $0.id == event.turnID && $0.speaker.isAgent }) {
                owed.insert(event.turnID)
            }
            state = resting

        case .said:
            // A line the agent says as written, such as a call's greeting, which a voice reports
            // in place of `responded`, before any of it is heard. It is the whole turn, and done:
            // nothing more is written.
            write(event.text, to: event.turnID, at: now) { $0 = event.text }
            amend(event.turnID) { $0.isDone = true }
            unspoken.insert(event.turnID)

        case .speaking:
            unspoken.remove(event.turnID)

        case .delegated:
            delegated.append(Delegation(task: event.string("task_id"), skill: event.string("skill")))
            state = .working(delegated.map(\.skill))

        case .taskSettled, .taskCancelled:
            // By its task, so one of two runs of a skill settles alone. One with no task is a
            // request refused before it was handed over, which settles nothing handed over with
            // a task.
            let task = event.string("task_id")
            let skill = event.string("skill")
            if let index = delegated.firstIndex(where: { $0.task == task && (!task.isEmpty || $0.skill == skill) }) {
                delegated.remove(at: index)
            }
            // The last one settled: the agent answers with what they found.
            state = delegated.isEmpty ? .responding : .working(delegated.map(\.skill))

        case .interrupted:
            // A line said as written that was cut off before any of it was heard, as when the
            // voice refused it, was never said: the router takes it back out of what the model
            // was told, and the transcript does the same.
            if unspoken.remove(event.turnID) != nil, event.string("synthesis_id").isEmpty {
                turns.removeAll { $0.id == event.turnID && $0.speaker.isAgent }
                return
            }
            close(event.turnID, at: now)
            if turns.contains(where: { $0.id == event.turnID && $0.speaker.isAgent && $0.ui != nil }) {
                cut.insert(event.turnID)
            }
            state = resting

        case .resumed:
            // A socket carrying on after it dropped, which missed some of what was said
            // meanwhile: the end of the reply in flight may have been in it. The receipt of the
            // question waited on says whether that is over, and without one there is nothing to
            // wait for. One the router is still answering carries on in the frames that follow.
            let asked = event["command"].dictionaryValue?["state"]?.stringValue
            guard event["complete"].boolValue == false,
                asked.map({ ["completed", "failed", "cancelled", "interrupted"].contains($0) }) ?? true
            else { return }
            endOpenReplies(at: now)
            state = resting

        case .error:
            // Refused by the screen, or held because the screen could not check it in time, as a
            // policy that fails closed holds it: either way it is not the answer.
            if ["prompt_injection", "prompt_injection_unchecked"].contains(event.string("code")) {
                refuseReplyInFlight()
            }
            // The model failed writing the reply, so nothing more of it comes. Another part
            // failing, such as a call's hearing or voice, ends no reply, and neither does an
            // error with no part named, which is the router refusing a frame it could not read
            // before it closes the socket: the reply carries on in the frames a resumed one reads.
            if event.string("context") == "llm" {
                endOpenReplies(at: now)
                if state != .listening, state != .ended { state = resting }
            }
            reported = Reported(code: event.string("code"), context: event.string("context"), message: event.errorText)

        case .joined:
            // Sent each time voice starts or stops, `on_call` saying which: the one frame that
            // says so of a change made on another device. A router from before it sends none.
            // A call that ended carries on none of its replies still owed their work, but those
            // with a call still running or waiting, which settles as usual: on a call every reply
            // is owed while the agent speaks it, and nothing would carry it on after. Only the
            // change from on a call to off one ends a call: each text agent's `joined` says off.
            if let onCall = event["on_call"].boolValue {
                let wasOnCall = isOnCall
                isOnCall = onCall
                onCallReports += 1
                let spoken = onCall || !wasOnCall ? [] : owed.filter { !isCalling($0) }
                guard !spoken.isEmpty else { return }
                for turnID in spoken {
                    close(turnID, at: now)
                }
                if state == .responding { state = resting }
            }

        case .left:
            // The router sends only the `left` of the agent the session is on, never that of
            // one a switch of voice moved off, so this is the agent leaving the conversation.
            delegated = []
            owed = []
            state = .ended

        default:
            break
        }
    }

    /// Whether the agent is on the call as the session's record says it, in the answer to a
    /// request sent when `onCallReports` was `reports`: what `isOnCall` is to be once it comes.
    /// A `joined` read since says so more lately, so it stands.
    func isOnCall(answering callID: String, askedAfter reports: Int) -> Bool {
        onCallReports == reports ? !callID.isEmpty : isOnCall
    }

    /// What the agent is doing between replies: working on what it handed to skills, still on a
    /// reply whose tools or work are to come, or waiting to be spoken to.
    private var resting: State {
        if !delegated.isEmpty { return .working(delegated.map(\.skill)) }
        return owed.isEmpty ? .idle : .responding
    }

    /// Ends the agent turn `turnID`: nothing more of it is waited for.
    private mutating func close(_ turnID: String, at now: Date) {
        owed.remove(turnID)
        resumedAt[turnID] = nil
        amend(turnID) {
            $0.settle(at: now)
            $0.isDone = true
        }
    }

    /// Ends every agent turn still open, with what its UI had written so far: none of them is
    /// carried on.
    private mutating func endOpenReplies(at now: Date) {
        for index in turns.indices where turns[index].speaker.isAgent && !turns[index].isDone {
            turns[index].settle(at: now)
            turns[index].ui?.isStreaming = false
            turns[index].isDone = true
            uiWritten[turns[index].id] = nil
            resumedAt[turns[index].id] = nil
        }
        owed = []
    }

    /// Whether a call of the agent turn `turnID` is still running or waiting for the person.
    private func isCalling(_ turnID: String) -> Bool {
        turns.last { $0.id == turnID && $0.speaker.isAgent }?.toolCalls.contains {
            $0.status == .inProgress || $0.status == .waiting
        } == true
    }

    /// The oldest question typed here, not heard back yet, that `text` is. Not only the last
    /// turn: a second question can be typed, or a reply begun, before the first is heard back.
    /// The router hears back and answers a question as typed, but for a note it adds after a
    /// blank line, such as what the person did in a card (`uiAction`).
    private func typedAndUnheard(_ text: String) -> String? {
        turns.first { turn in
            guard case .participant = turn.speaker, unheard.contains(turn.id) else { return false }
            return text == turn.text || text.hasPrefix(turn.text + "\n\n")
        }?.id
    }

    /// The prompt injection screen refused the reply being written, or could not check it under a
    /// policy that fails closed. What it streamed before the verdict is not the answer, so its
    /// text and UI go, as they do from the kept conversation; its thinking and tool calls stay.
    private mutating func refuseReplyInFlight() {
        guard let index = turns.lastIndex(where: { $0.speaker.isAgent }), !turns[index].isDone else { return }
        uiWritten[turns[index].id] = nil
        turns[index].text = ""
        turns[index].ui = nil
    }

    /// Applies a change to the agent turn this event belongs to, starting one if the router
    /// sent a delta for a turn we never saw begin.
    private mutating func write(
        _ text: String,
        to turnID: String,
        at now: Date,
        _ change: (inout String) -> Void
    ) {
        if let index = turns.lastIndex(where: { $0.id == turnID && $0.speaker.isAgent }) {
            change(&turns[index].text)
        } else {
            turns.append(Turn(id: turnID, speaker: .agent, text: text, at: now))
        }
    }

    /// Changes the agent turn `turnID`. A turn this never saw begin is started at `start` when
    /// the event begins something, and left alone otherwise.
    private mutating func amend(_ turnID: String, startingAt start: Date? = nil, _ change: (inout Turn) -> Void) {
        if let index = turns.lastIndex(where: { $0.id == turnID && $0.speaker.isAgent }) {
            change(&turns[index])
        } else if let start {
            var turn = Turn(id: turnID, speaker: .agent, text: "", at: start)
            change(&turn)
            turns.append(turn)
        }
    }

    /// Shows `written`, what the turn's UI block wrote so far, as the UI of the agent turn a
    /// `ui_delta` or `ui_completed` belongs to, starting the turn if the router sent UI for one we
    /// never saw begin. While OpenUI streams, only its finished statements show. A patch is merged
    /// onto the router's base: the UI of the latest turn before this one, even when this one's UI
    /// comes late, that is complete and was not cut off, whatever its format. When that UI is not
    /// OpenUI, or there is none in this transcript, such as after a reload, the turn shows no UI,
    /// and Stream Chat's copy, which the router merged, is the one to show.
    private mutating func writeUI(
        _ event: AgentEvent,
        format: String,
        written: String,
        isStreaming: Bool,
        at now: Date
    ) {
        let turnID = event.turnID
        var content = isStreaming && format == TurnUI.openUI ? TurnUI.finished(written) : written
        let index = turns.lastIndex(where: { $0.id == turnID && $0.speaker.isAgent })
        if event.string("mode") == "patch", format == TurnUI.openUI {
            // A turn this never saw begin comes after every one there is.
            let earlier = turns[..<(index ?? turns.endIndex)]
            let base = earlier.last {
                $0.speaker.isAgent && $0.id != turnID && !cut.contains($0.id)
                    && $0.ui.map { !$0.isStreaming && !$0.content.isEmpty } == true
            }?.ui
            guard let base, base.format == TurnUI.openUI else {
                if let index { turns[index].ui = nil }
                return
            }
            content = TurnUI.merge(base.content, patch: content)
        }
        let version = event.string("version")
        let ui = TurnUI(
            format: format, version: version.isEmpty ? nil : version, isStreaming: isStreaming,
            content: content)
        if let index {
            turns[index].ui = ui
        } else {
            turns.append(Turn(id: turnID, speaker: .agent, text: "", at: now, ui: ui))
        }
    }
}

extension Turn {
    /// Adds `delta` to the round of thinking under way, or to a new one when the model did
    /// something else since: every round is numbered from `r1`, as a kept reply's steps are.
    fileprivate mutating func think(_ delta: String, began: Date) {
        if case .reasoning(var round)? = steps.last, round.isStreaming {
            round.text += delta
            steps[steps.count - 1] = .reasoning(round)
            return
        }
        let rounds = steps.filter { if case .reasoning = $0 { true } else { false } }.count
        steps.append(.reasoning(TurnStep.Reasoning(id: "r\(rounds + 1)", isStreaming: true, text: delta, at: began)))
    }

    /// Completes the round of thinking under way, if there is one.
    fileprivate mutating func settle(at now: Date) {
        guard case .reasoning(var round)? = steps.last, round.isStreaming else { return }
        round.isStreaming = false
        round.duration = now.timeIntervalSince(round.at)
        steps[steps.count - 1] = .reasoning(round)
    }

    /// Shows `call` as it now is: in place of the step it had, or as a new step after the
    /// thinking it ends. A round of thinking's id is ours, so a call may share it.
    fileprivate mutating func track(_ call: ToolCallState, at now: Date) {
        let shown = steps.firstIndex { if case .toolCall(let earlier) = $0 { earlier.id == call.id } else { false } }
        if let shown {
            steps[shown] = .toolCall(call)
        } else {
            settle(at: now)
            steps.append(.toolCall(call))
        }
    }
}

/// The interactive UI an agent turn writes, such as a card in OpenUI Lang, as the session's
/// socket streams it: `ui_delta` as the model writes it, before stage directions are taken out
/// or anything is spoken, then `ui_completed`.
///
/// The router writes the same UI on the reply's message in Stream Chat as `ai_ui`, later and
/// less often; ``LiveUI`` shows this one on the message until that one is complete. On a call,
/// where nothing is spoken of it, this is the only place it shows.
public struct TurnUI: Sendable, Hashable {
    /// The format OpenUI Lang is written in, the one whose patches are merged.
    public static let openUI = "openui"

    /// The format it is written in, such as `openui` or `a2ui`.
    public var format: String
    /// The format's version, when the model named one.
    public var version: String?
    /// Whether the model is still writing it.
    public var isStreaming: Bool
    /// The UI to show. While OpenUI is written, that is its finished statements: one still being
    /// written shows once a newline ends it, so the UI grows a part at a time rather than
    /// changing with every delta, such as a gauge reading 8 before 86. A patch, which changes
    /// only some statements of the turn before's OpenUI, is already merged onto it here.
    public var content: String

    /// The UI as a message's `ai_ui` custom field holds it, the shape
    /// `MessagePart.UI(customData:)` reads under that key.
    public var customData: RawJSON {
        var fields: [String: RawJSON] = [
            "v": .number(1),
            "format": .string(format),
            "status": .string(isStreaming ? "streaming" : "complete"),
            "content": .string(content),
        ]
        if let version {
            fields["version"] = .string(version)
        }
        return .dictionary(fields)
    }

    /// An OpenUI program with `patch` applied, as the router merges one: a statement the patch
    /// assigns again is replaced where it was, a new one goes at the end, and a component
    /// assigned `null` is removed. A `$variable` assigned `null` keeps the `null`.
    static func merge(_ base: String, patch: String) -> String {
        if base.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return patch }
        if patch.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return base }
        var order: [String] = []
        var statements: [String: String] = [:]
        for statement in openUIStatements(base) {
            guard let (name, _) = openUIAssignment(statement) else { continue }
            if statements[name] == nil { order.append(name) }
            statements[name] = statement
        }
        for statement in openUIStatements(patch) {
            guard let (name, value) = openUIAssignment(statement) else { continue }
            if value == "null", !name.hasPrefix("$") {
                statements[name] = nil
                order.removeAll { $0 == name }
                continue
            }
            if statements[name] == nil { order.append(name) }
            statements[name] = name + " = " + value
        }
        return order.compactMap { statements[$0] }.joined(separator: "\n")
    }

    /// The statements of a program being written that are finished, the one still being written
    /// left out.
    static func finished(_ program: String) -> String {
        openUIStatements(program, finishedOnly: true).joined(separator: "\n")
    }

    /// A program's statements: each line, or the lines a bracket or a string left open joined
    /// to the one that closes it. Blank and comment lines are left out. With `finishedOnly`, so
    /// is a statement no newline has ended yet.
    private static func openUIStatements(_ program: String, finishedOnly: Bool = false) -> [String] {
        var statements: [String] = []
        var current = ""
        var quote: Character?
        var escaped = false
        var depth = 0
        var lines = program.split(separator: "\n", omittingEmptySubsequences: false)
        if finishedOnly {
            // What follows the last newline is still being written.
            lines.removeLast()
        }
        for line in lines {
            if quote == nil, depth == 0 {
                let trimmed = line.trimmingCharacters(in: .whitespaces)
                if trimmed.isEmpty || trimmed.hasPrefix("//") || trimmed.hasPrefix("#") { continue }
            }
            if !current.isEmpty { current += "\n" }
            current += line
            var previous: Character?
            for character in line {
                defer { previous = character }
                if escaped {
                    escaped = false
                    continue
                }
                if let open = quote {
                    if character == "\\" {
                        escaped = true
                    } else if character == open {
                        quote = nil
                    }
                    continue
                }
                if character == "/", previous == "/" { break }
                switch character {
                case "\"", "'": quote = character
                case "(", "[", "{": depth += 1
                case ")", "]", "}": depth = max(0, depth - 1)
                default: break
                }
            }
            if quote == nil, depth == 0 {
                let finished = current.trimmingCharacters(in: .whitespacesAndNewlines)
                if !finished.isEmpty { statements.append(finished) }
                current = ""
            }
        }
        let tail = current.trimmingCharacters(in: .whitespacesAndNewlines)
        if !tail.isEmpty, !finishedOnly { statements.append(tail) }
        return statements
    }

    /// Whether `name` can be assigned: an identifier, or a `$variable`.
    private static func isOpenUIName(_ name: String) -> Bool {
        let identifier = name.hasPrefix("$") ? name.dropFirst() : Substring(name)
        guard let first = identifier.first, first == "_" || (first.isASCII && first.isLetter) else { return false }
        return identifier.allSatisfy { $0 == "_" || ($0.isASCII && ($0.isLetter || $0.isNumber)) }
    }

    /// The name a statement assigns and the value it assigns, or nil when it assigns nothing
    /// a name can be read from.
    private static func openUIAssignment(_ statement: String) -> (name: String, value: String)? {
        let characters = Array(statement)
        var index = 0
        while index < characters.count {
            defer { index += 1 }
            guard characters[index] == "=" else { continue }
            if index > 0, "!<>=".contains(characters[index - 1]) { continue }
            if index + 1 < characters.count, characters[index + 1] == "=" {
                index += 1
                continue
            }
            let name = String(characters[..<index]).trimmingCharacters(in: .whitespaces)
            guard isOpenUIName(name) else { return nil }
            let value = String(characters[(index + 1)...]).trimmingCharacters(in: .whitespacesAndNewlines)
            return (name, value)
        }
        return nil
    }
}
