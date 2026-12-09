package io.getstream.agents.android.core

import java.util.UUID
import kotlin.time.Clock
import kotlin.time.Duration
import kotlin.time.Instant
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull

/** One line of a conversation. */
public data class Turn(
    /** The router's turn id for an agent turn, and one of our own for a participant's. */
    val id: String,
    val speaker: Speaker,
    val text: String,
    val at: Instant,
    /**
     * The interactive UI an agent turn wrote, as it streams in, or null for a turn without any.
     * OpenUI is null until one of its statements is finished.
     */
    val ui: TurnUI? = null,
    /**
     * What the agent did on its way to the turn's text, in order: each round of the model's
     * thinking on a written reply, and each tool it called. Empty on a participant's turn.
     */
    val steps: List<TurnStep> = emptyList(),
    /**
     * Whether the agent is done with the turn: it answered with no tools or work left to come,
     * the turn that carries it on after them began, every call of it was stopped, it was
     * interrupted, or the model failed writing it. A turn whose tools are still running is not.
     * Never set on a participant's turn.
     */
    val isDone: Boolean = false,
) {
    /** Who said the turn. */
    public sealed interface Speaker {
        /** A person, on the call or typing. Null when the router did not say who. */
        public data class Person(val participant: Participant?) : Speaker

        /** The agent. */
        public data object Agent : Speaker
    }

    /** Whether the agent said it. */
    public val isAgent: Boolean get() = speaker == Speaker.Agent

    /**
     * The tools the agent called in this turn, in the order it called them: the
     * [TurnStep.ToolCall] steps of [steps], each as the router last reported it. Empty on a
     * participant's turn.
     */
    public val toolCalls: List<AgentEvent.ToolCallState>
        get() = steps.mapNotNull { (it as? TurnStep.ToolCall)?.call }

    /**
     * This turn with [delta] added to the round of thinking under way, or to a new one when the
     * model did something else since: every round is numbered from `r1`, as a kept reply's steps
     * are.
     */
    internal fun think(delta: String, began: Instant): Turn {
        val last = steps.lastOrNull()
        if (last is TurnStep.Reasoning && last.isStreaming) {
            return copy(steps = steps.dropLast(1) + last.copy(text = last.text + delta))
        }
        val round = TurnStep.Reasoning(
            id = "r${steps.count { it is TurnStep.Reasoning } + 1}",
            isStreaming = true,
            text = delta,
            at = began,
        )
        return copy(steps = steps + round)
    }

    /** This turn with its round of thinking under way completed, or itself when none is. */
    internal fun settled(at: Instant): Turn {
        val last = steps.lastOrNull()
        if (last !is TurnStep.Reasoning || !last.isStreaming) return this
        return copy(steps = steps.dropLast(1) + last.copy(isStreaming = false, duration = at - last.at))
    }

    /**
     * This turn showing [call] as it now is: in place of the step it had, or as a new step [at],
     * after the round of thinking it ends. A round of thinking's id is ours, `r1` and on, so a
     * call the provider gave the same id is another step.
     */
    internal fun tracked(call: AgentEvent.ToolCallState, at: Instant): Turn {
        val index = steps.indexOfFirst { it is TurnStep.ToolCall && it.id == call.id }
        if (index < 0) return settled(at).let { it.copy(steps = it.steps + TurnStep.ToolCall(call, at)) }
        val updated = steps.toMutableList()
        updated[index] = (updated[index] as TurnStep.ToolCall).copy(call = call)
        return copy(steps = updated)
    }
}

/** One thing the agent did in a turn: a round of the model's thinking, or a call of a tool. */
public sealed interface TurnStep {
    /** `r1`, `r2` and on for a round of thinking; the call's id for a tool call. */
    public val id: String

    /** When it began. */
    public val at: Instant

    /** A round of the model's thinking on a written reply, which is read, never spoken. */
    public data class Reasoning(
        /** `r1`, `r2` and on, in the order the turn thought. */
        override val id: String,
        /** Whether the model is still thinking: until it writes, calls a tool or finishes. */
        val isStreaming: Boolean,
        /** The thinking so far. */
        val text: String,
        /**
         * When the model began on it: when it was asked, or took the reply up again after writing,
         * as a kept reply's step is timed. Not when its first words arrived, which a model that
         * sends its thinking in one burst sends only at the end.
         */
        override val at: Instant,
        /** How long the model thought, once it is done. */
        val duration: Duration? = null,
    ) : TurnStep

    /**
     * A call of a tool, as the router last reported it: what was called, whether it runs, waits
     * for a person or how it ended, not what it was given or gave.
     */
    public data class ToolCall(
        /** The call's state, which each `tool_call.*` frame replaces whole. */
        val call: AgentEvent.ToolCallState,
        /** When the turn first showed it. */
        override val at: Instant,
    ) : TurnStep {
        /** The call's id, which [AgentSession.decide] answers it by while it waits in `approvals`. */
        override val id: String get() = call.id
    }
}

/**
 * A conversation, as the events so far have left it.
 *
 * Immutable and with no network in it, which is the whole design: what a stream of frames
 * means for the transcript is decided in [reduce], and [AgentSession] is only the socket and
 * the `StateFlow` around it. Most new event handling belongs here, and is tested here.
 *
 * A value, compared by what it holds, though not a data class: it also keeps what each turn's UI
 * wrote, and which turns were cut off, which nobody outside sets or reads.
 */
public class Conversation private constructor(
    /**
     * The conversation so far, oldest first. The agent's turn in flight is the last entry and
     * grows as deltas arrive.
     */
    public val turns: List<Turn>,
    /** What the agent is doing. */
    public val state: State,
    /**
     * What the agent reported going wrong, as an [AgentsException.Reported], or null. Errors
     * arrive as events rather than being thrown, because nobody is awaiting the socket. It lasts
     * until the person asks something again, or the agent starts answering again.
     */
    public val failure: AgentsException?,
    /**
     * What each agent turn's UI block wrote so far, by turn id: the deltas, or a patch before it
     * is merged, until the turn's UI is settled. Kept apart from [Turn.ui], which is what shows
     * and is left unchanged by a delta that shows nothing new, and counted in equality so that
     * such a delta is still kept.
     */
    private val uiWritten: Map<String, UiWritten>,
    /**
     * When the model last took each agent turn in flight up again, by turn id: when it was asked,
     * or went on after writing. A round of thinking is timed from it. Counted in equality, as
     * [uiWritten] is, so that a frame that moves only this is still kept.
     */
    private val resumedAt: Map<String, Instant>,
    /**
     * The agent turns with UI that were interrupted. Their UI still shows, but the router never
     * merges a patch onto it.
     */
    private val cut: Set<String>,
    /**
     * The questions typed here not yet heard back, by turn id: the router echoing one of them is
     * not shown twice, and anything else heard is a line of its own. One the router answers
     * without hearing it back, as a text session does, is heard by then.
     */
    private val unheard: Set<String>,
    /**
     * The tasks the agent handed to skills and has not heard back from, oldest first. Kept apart
     * from [state], which a reply or somebody talking changes while they run.
     */
    private val delegated: List<Delegation>,
    /**
     * The lines the agent said as written (`said`), by turn id, until any of them is heard: one
     * interrupted before then was heard by nobody.
     */
    private val unspoken: Set<String>,
    /**
     * The words of the typed questions heard back whose `responding` has not come yet. On a call
     * the router hears a typed question back before it answers it, so that `responding` is not
     * another question of the same words being answered unheard.
     */
    private val echoed: List<String>,
    /**
     * The agent's replies that ended with tools or work still to come, by turn id: the agent is
     * still on them until the turn that carries them on begins, or until one of their calls was
     * stopped and none is still running or waiting, since no turn carries on a call the router
     * stopped.
     */
    private val owed: Set<String>,
    /**
     * Whether the agent is on the session's call, as the session and its socket last said it: a
     * `joined` says so each time voice starts or stops, on this device or any other. False for a
     * conversation in writing, and for one folded here with nothing to say so.
     */
    public val isOnCall: Boolean,
    /**
     * How many `joined` frames said whether the agent is on the call. A request's answer brings
     * back the session as it was before the ones read since the request was sent.
     */
    internal val onCallReports: Int,
) {
    /** A conversation holding these, empty and idle by default. */
    public constructor(
        turns: List<Turn> = emptyList(),
        state: State = State.Idle,
        failure: AgentsException? = null,
    ) : this(turns, state, failure, emptyMap(), emptyMap(), emptySet(), emptySet(), emptyList(), emptySet(), emptyList(), emptySet(), false, 0)

    /** This conversation with the given parts changed, and the UI being written kept. */
    public fun copy(
        turns: List<Turn> = this.turns,
        state: State = this.state,
        failure: AgentsException? = this.failure,
    ): Conversation = Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    public operator fun component1(): List<Turn> = turns

    public operator fun component2(): State = state

    public operator fun component3(): AgentsException? = failure

    override fun equals(other: Any?): Boolean =
        this === other ||
            other is Conversation &&
            turns == other.turns &&
            state == other.state &&
            failure == other.failure &&
            uiWritten == other.uiWritten &&
            resumedAt == other.resumedAt &&
            cut == other.cut &&
            unheard == other.unheard &&
            delegated == other.delegated &&
            unspoken == other.unspoken &&
            echoed == other.echoed &&
            owed == other.owed &&
            isOnCall == other.isOnCall &&
            onCallReports == other.onCallReports

    override fun hashCode(): Int = listOf(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports).hashCode()

    override fun toString(): String = "Conversation(turns=$turns, state=$state, failure=$failure)"

    private fun writing(uiWritten: Map<String, UiWritten>): Conversation =
        Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** This conversation with [unspoken] as the lines said as written that nobody has heard yet. */
    private fun unspoken(unspoken: Set<String>): Conversation =
        Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** This conversation with agent turn [turnId] taken up again [at], or done with for null. */
    private fun resumed(turnId: String, at: Instant?): Conversation =
        Conversation(turns, state, failure, uiWritten, if (at == null) resumedAt - turnId else resumedAt + (turnId to at), cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** This conversation with [delegated] as the tasks handed to skills still running. */
    private fun delegating(delegated: List<Delegation>): Conversation =
        Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** This conversation with [owed] as the replies whose tools or work are still to come. */
    private fun owing(owed: Set<String>): Conversation =
        Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** This conversation with the agent on the session's call, or off it, as [isOnCall] says. */
    internal fun onCall(isOnCall: Boolean): Conversation =
        Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /**
     * Whether the agent is on the call, once the answer to a request sent when [onCallReports] was
     * [askedAfter] comes back with [answering] as its session's `call_id`: as that record says,
     * unless a `joined` read since says so more lately, which then stands.
     */
    internal fun isOnCall(answering: String, askedAfter: Int): Boolean =
        if (onCallReports == askedAfter) answering.isNotEmpty() else isOnCall

    /** A task the agent handed to a skill, by the id the router gave it. */
    private data class Delegation(val task: String, val skill: String)

    /** What a turn's UI block wrote, and how. */
    private data class UiWritten(val format: String, val version: String?, val mode: String, val text: String) {
        /** [text], written as the `ui_delta` or `ui_completed` [event] says. */
        constructor(event: AgentEvent, format: String, text: String) :
            this(format, event.string("version").ifEmpty { null }, event.string("mode"), text)
    }

    /** What the agent is doing. */
    public sealed interface State {
        /** Waiting to be spoken to. */
        public data object Idle : State

        /** Somebody is talking and being transcribed. */
        public data object Listening : State

        /**
         * The model is answering, which a reply waiting on its tools or work is still doing until
         * the turn that carries it on is done.
         */
        public data object Responding : State

        /** Skills are thinking, named here so a view can say what about. */
        public data class Working(val skills: List<String>) : State

        /** The conversation is over. */
        public data object Ended : State
    }

    /**
     * Whatever the caller typed, shown before the router has confirmed hearing it. A new question
     * puts the last [failure] behind it.
     */
    public fun said(text: String, at: Instant = Clock.System.now()): Conversation =
        asked(UUID.randomUUID().toString(), text, at).copy(failure = null)

    /** Shows what the caller asked as turn [id], so it can be taken back if the router never took it. */
    internal fun asked(id: String, text: String, at: Instant = Clock.System.now()): Conversation =
        Conversation(turns + Turn(id, Turn.Speaker.Person(null), text, at), state, failure, uiWritten, resumedAt, cut, unheard + id, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /** Takes back the question shown as turn [id], which started no turn. */
    internal fun takenBack(id: String): Conversation =
        Conversation(turns.filterNot { !it.isAgent && it.id == id }, state, failure, uiWritten, resumedAt, cut, unheard - id, delegated, unspoken, echoed, owed, isOnCall, onCallReports)

    /**
     * Folds one event into the conversation.
     *
     * An event with no bearing on the transcript, and one this SDK has never heard of, both
     * leave it as it was.
     */
    public fun reduce(event: AgentEvent, at: Instant = Clock.System.now()): Conversation =
        (if (failure != null && event.kind in recovered) copy(failure = null) else this).fold(event, at)

    private fun fold(event: AgentEvent, at: Instant): Conversation =
        when (event.kind) {
            // What the caller typed is already here, so its echo is only marked heard. A call
            // transcribes what was spoken, which is the first anyone hears of it, and the same
            // words said twice are two lines.
            AgentEvent.Kind.Heard -> {
                val typed = typedAndUnheard(event.text)
                if (typed != null) {
                    Conversation(turns, resting, failure, uiWritten, resumedAt, cut, unheard - typed, delegated, unspoken, echoed + event.text, owed, isOnCall, onCallReports)
                } else {
                    val heard = Turn(UUID.randomUUID().toString(), Turn.Speaker.Person(event.participant), event.text, at)
                    copy(turns = turns + heard, state = resting)
                }
            }

            AgentEvent.Kind.Hearing -> copy(state = State.Listening)

            // The question it answers: one heard back already, or else one typed here that the
            // router never hears back, which a line said later in the same words is not. It is the
            // turn that carries on the replies still owed their work, which are done with. A turn an
            // early frame already started is the one there, and still carries them on: a second
            // copy would split the reply. A `responding` delivered again for a turn already done
            // carries nothing on.
            AgentEvent.Kind.Responding -> {
                val answered = answering(event.string("prompt"))
                val begun = turns.lastOrNull { it.id == event.turnId && it.isAgent }
                if (begun != null && begun.isDone) {
                    answered
                } else {
                    owed.filter { it != event.turnId }
                        .fold(answered) { conversation, turnId -> conversation.ended(turnId, at) }
                        .let { if (begun == null) it.copy(turns = it.turns + Turn(event.turnId, Turn.Speaker.Agent, "", at)) else it }
                        .copy(state = State.Responding)
                        .resumed(event.turnId, at)
                }
            }

            // Writing ends the round of thinking under way, and the next one is timed from here.
            AgentEvent.Kind.ResponseDelta ->
                (if (event.text.isEmpty()) this else amend(event.turnId) { it.settled(at) }.resumed(event.turnId, at))
                    .write(event.turnId, event.text, at) { it + event.text }
                    .copy(state = State.Responding)

            // A round is timed from when the model was asked or went on, not from its first words.
            AgentEvent.Kind.ReasoningDelta ->
                if (event.text.isEmpty()) {
                    this
                } else {
                    val began = resumedAt[event.turnId] ?: at
                    amend(event.turnId, startingAt = at) { it.think(event.text, began) }
                }

            // Each carries the call's whole state, so the latest is the step. The router still
            // sends `tool_started`, `tool_updated` and `tool_ran` beside them, which are left
            // alone so that no call is shown twice. Only a call's first frame starts a turn this
            // never saw begin, as any other event that begins something does.
            AgentEvent.Kind.ToolCallStarted, AgentEvent.Kind.ToolCallProgress, AgentEvent.Kind.ToolCallFinished -> {
                val call = event.toolCallState
                if (call == null) {
                    this
                } else {
                    val tracked = amend(call.turnId, startingAt = if (event.kind == AgentEvent.Kind.ToolCallStarted) at else null) {
                        it.tracked(call, at)
                    }
                    // Stopped rather than declined, which the model answers: the router asks for
                    // no reply to a call it stopped, so once none of the reply's calls is out, no
                    // turn carries it on.
                    val stopped = call.status == AgentEvent.ToolCallState.Status.Cancelled && call.rejectedAt == null
                    if (stopped && call.turnId in owed && !tracked.isCalling(call.turnId)) {
                        tracked.ended(call.turnId, at).let {
                            if (it.state == State.Listening || it.state == State.Ended) it else it.copy(state = it.resting)
                        }
                    } else {
                        tracked
                    }
                }
            }

            AgentEvent.Kind.UiDelta -> {
                val delta = event.string("delta")
                val format = event.string("format")
                // Writing UI ends the round of thinking under way, as writing text does.
                val went = if (delta.isEmpty()) this else amend(event.turnId) { it.settled(at) }.resumed(event.turnId, at)
                if (delta.isEmpty() || format.isEmpty()) {
                    went
                } else {
                    val text = uiWritten[event.turnId]?.text.orEmpty() + delta
                    val written = UiWritten(event, format, text)
                    val kept = went.writing(uiWritten + (event.turnId to written))
                    // Only the line still being written grew, so no statement finished: what shows
                    // is unchanged.
                    val shown = if (format == TurnUI.OPEN_UI && '\n' !in delta) {
                        kept
                    } else {
                        kept.writeUi(event.turnId, written, TurnUI.Keep.Finished, at)
                    }
                    shown.let { if (it.state is State.Working) it else it.copy(state = State.Responding) }
                }
            }

            // The whole of it is authoritative, as a reply's final text is. One with no content
            // keeps what streamed.
            AgentEvent.Kind.UiCompleted -> {
                val format = event.string("format")
                if (format.isEmpty()) {
                    this
                } else {
                    val text = event.string("content").ifEmpty { uiWritten[event.turnId]?.text.orEmpty() }
                    val written = UiWritten(event, format, text)
                    writing(uiWritten - event.turnId).writeUi(event.turnId, written, TurnUI.Keep.All, at)
                }
            }

            // The final text is authoritative: the deltas are what was being written, this is
            // what was said. An empty one adds nothing, which is what a spoken-only turn is.
            // A reply whose tools or work are still to come is carried on by a turn of its own, and
            // stays open until that turn begins: the agent is still on it.
            AgentEvent.Kind.Responded -> {
                val done = !event["pending_work"].isTrue
                settleUi(event.turnId, at)
                    .let { if (event.text.isEmpty()) it else it.write(event.turnId, event.text, at) { event.text } }
                    .resumed(event.turnId, null)
                    .amend(event.turnId) { turn -> turn.settled(at).let { if (done) it.copy(isDone = true) else it } }
                    .let {
                        when {
                            done -> it.owing(it.owed - event.turnId)
                            // A call of it was stopped before this came, and none is still running or
                            // waiting, as after a stopped call that comes later: no turn carries it on.
                            it.hasStopped(event.turnId) && !it.isCalling(event.turnId) -> it.ended(event.turnId, at)
                            it.turns.any { turn -> turn.id == event.turnId && turn.isAgent } -> it.owing(it.owed + event.turnId)
                            else -> it
                        }
                    }
                    .let { it.copy(state = it.resting) }
            }

            // A line the agent says as written, such as a call's greeting, which a voice reports
            // in place of `responded`, before any of it is heard. It is the whole turn, and done:
            // nothing more is written.
            AgentEvent.Kind.Said ->
                write(event.turnId, event.text, at) { event.text }
                    .amend(event.turnId) { it.copy(isDone = true) }
                    .unspoken(unspoken + event.turnId)

            AgentEvent.Kind.Speaking -> if (event.turnId in unspoken) unspoken(unspoken - event.turnId) else this

            AgentEvent.Kind.Delegated -> {
                val handed = delegated + Delegation(event.string("task_id"), event.string("skill"))
                delegating(handed).copy(state = State.Working(handed.map { it.skill }))
            }

            // By its task, so one of two runs of a skill settles alone. One with no task is a
            // request refused before it was handed over, which settles nothing handed over with a
            // task. The last one settled, the agent answers with what they found.
            AgentEvent.Kind.TaskSettled, AgentEvent.Kind.TaskCancelled -> {
                val task = event.string("task_id")
                val skill = event.string("skill")
                val index = delegated.indexOfFirst { it.task == task && (task.isNotEmpty() || it.skill == skill) }
                val left = if (index < 0) delegated else delegated.filterIndexed { i, _ -> i != index }
                delegating(left).copy(state = if (left.isEmpty()) State.Responding else State.Working(left.map { it.skill }))
            }

            // A line said as written that was cut off before any of it was heard, as when the
            // voice refused it, was never said: the router takes it back out of what the model
            // was told, and the transcript does the same.
            AgentEvent.Kind.Interrupted ->
                if (event.turnId in unspoken && event.string("synthesis_id").isEmpty()) {
                    Conversation(
                        turns.filterNot { it.id == event.turnId && it.isAgent },
                        state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken - event.turnId, echoed, owed - event.turnId, isOnCall, onCallReports,
                    )
                } else {
                    unspoken(unspoken - event.turnId).ended(event.turnId, at).cutOff(event.turnId).let { it.copy(state = it.resting) }
                }

            // The model failing while it writes is the end of every reply still open, which may
            // never be reported as responded, so each is done as an interrupted one is, and the
            // router no more takes its UI as the base of a patch than an interrupted one's.
            // Work handed to skills goes on, and settles as usual, and somebody talking is still
            // listened to. An error naming no part ends them too: nothing says the reply goes on.
            // Anything else that fails, a tool, the voice, the transcriber or a model speaking,
            // leaves the reply going.
            AgentEvent.Kind.Error -> {
                // Refused by the screen, or held because the screen could not check it in time, as
                // a policy that fails closed holds it: either way it is not the answer.
                val error = checkNotNull(event.error)
                (if (error.code in unscreened) refused() else this)
                    .let { if (error.context in replyFailures) it.endedOpenReplies(at) else it }
                    .copy(failure = AgentsException.Reported(error.code, error.context.wire, error.message))
            }

            // Sent each time voice starts or stops, `on_call` saying which: the one frame that says
            // so of a change made on another device. A router from before it sends none.
            // A call that ended carries on none of its replies still owed their work, but those
            // with a call still running or waiting, which settles as usual: on a call every reply
            // is owed while the agent speaks it, and nothing would carry it on after. Only the
            // change from on a call to off one ends a call: each text agent's `joined` says off.
            AgentEvent.Kind.Joined -> {
                val onCall = (event["on_call"] as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull
                if (onCall == null) {
                    this
                } else {
                    val reported = Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed, owed, onCall, onCallReports + 1)
                    val spoken = if (onCall || !isOnCall) emptyList() else owed.filterNot { isCalling(it) }
                    if (spoken.isEmpty()) {
                        reported
                    } else {
                        spoken.fold(reported) { conversation, turnId -> conversation.ended(turnId, at) }
                            .let { if (it.state == State.Responding) it.copy(state = it.resting) else it }
                    }
                }
            }

            // The work handed to skills goes with the agent: none of it settles after this, and
            // kept, it would show the agent working after every reply from then on. A reply still
            // owed its work is carried on by no turn either.
            AgentEvent.Kind.Left -> delegating(emptyList()).owing(emptySet()).copy(state = State.Ended)

            // A socket carrying on after it dropped, which missed some of what was said meanwhile:
            // the end of the reply in flight may have been in it. The receipt of the question
            // waited on says whether that is over, and without one there is nothing to wait for.
            // One the router is still answering carries on in the frames that follow.
            AgentEvent.Kind.Resumed -> {
                val asked = ((event["command"] as? JsonObject)?.get("state") as? JsonPrimitive)?.contentOrNull
                if (!event.missedSome || asked != null && asked !in settledCommands) {
                    this
                } else {
                    // A router that restarted settles none of the work it had handed off either.
                    turns.filter { it.isAgent && !it.isDone }
                        .fold(delegating(emptyList()).owing(emptySet())) { conversation, turn -> conversation.ended(turn.id, at) }
                        .copy(state = State.Idle)
                }
            }

            else -> this
        }

    /**
     * Agent turn [turnId] with nothing more of it to come: its round of thinking and its UI
     * settled, the turn done, and no longer owed its work.
     */
    private fun ended(turnId: String, at: Instant): Conversation =
        (if (turnId in owed) owing(owed - turnId) else this)
            .settleUi(turnId, at)
            .resumed(turnId, null)
            .amend(turnId) { it.settled(at).copy(isDone = true) }

    /**
     * What the agent is doing between replies: working on what it handed to skills, still on a
     * reply whose tools or work are to come, or waiting to be spoken to.
     */
    private val resting: State
        get() = when {
            delegated.isNotEmpty() -> State.Working(delegated.map { it.skill })
            owed.isNotEmpty() -> State.Responding
            else -> State.Idle
        }

    /** Whether a call of agent turn [turnId] is still running or waiting for a person. */
    private fun isCalling(turnId: String): Boolean =
        turns.lastOrNull { it.id == turnId && it.isAgent }?.toolCalls.orEmpty().any {
            it.status == AgentEvent.ToolCallState.Status.InProgress || it.status == AgentEvent.ToolCallState.Status.Waiting
        }

    /**
     * Whether a call of agent turn [turnId] was stopped: cancelled by the router rather than
     * declined, which the model answers.
     */
    private fun hasStopped(turnId: String): Boolean =
        turns.lastOrNull { it.id == turnId && it.isAgent }?.toolCalls.orEmpty().any {
            it.status == AgentEvent.ToolCallState.Status.Cancelled && it.rejectedAt == null
        }

    /**
     * Every agent turn still open ended, with what it wrote so far, as a turn cut off: none of
     * them is carried on. The agent rests, unless somebody is talking or the conversation is over.
     */
    private fun endedOpenReplies(at: Instant): Conversation =
        turns.filter { it.isAgent && !it.isDone }
            .fold(owing(emptySet())) { conversation, turn -> conversation.ended(turn.id, at).cutOff(turn.id) }
            .let { if (it.state == State.Listening || it.state == State.Ended) it else it.copy(state = it.resting) }

    private companion object {
        /**
         * The `context`s of an error that ends the reply being written: the model writing it
         * failed, or the error names no part.
         */
        val replyFailures = setOf(AgentEvent.ErrorContext.Llm, AgentEvent.ErrorContext.Unnamed)

        /**
         * The `code`s of an error for a reply the prompt injection screen refused, or could not
         * check in time under a policy that fails closed.
         */
        val unscreened = setOf("prompt_injection", "prompt_injection_unchecked")

        /** The states of a command's receipt that say its question will be answered no further. */
        val settledCommands = setOf("completed", "failed", "cancelled", "interrupted")

        /**
         * The events that put what the agent last reported behind it: a reply under way. Hearing
         * somebody, or speaking the rest of a reply, says nothing of the part that failed.
         */
        val recovered = setOf(AgentEvent.Kind.Responding)
    }

    /**
     * Changes the agent turn this event belongs to, starting one if the router sent text for a
     * turn we never saw begin.
     */
    private fun write(turnId: String, text: String, at: Instant, change: (String) -> String): Conversation {
        val index = turns.indexOfLast { it.id == turnId && it.isAgent }
        if (index < 0) return copy(turns = turns + Turn(turnId, Turn.Speaker.Agent, text, at))
        val updated = turns.toMutableList()
        updated[index] = updated[index].copy(text = change(updated[index].text))
        return copy(turns = updated)
    }

    /**
     * The oldest question typed here, not heard back yet, that [text] is. Not only the last
     * turn: a second question can be typed, or a reply begun, before the first is heard back.
     * The router hears back and answers a question as typed, but for a note it adds after a
     * blank line, such as what the person did in a card.
     */
    private fun typedAndUnheard(text: String): String? =
        turns.firstOrNull {
            it.speaker is Turn.Speaker.Person && it.id in unheard && (text == it.text || text.startsWith(it.text + "\n\n"))
        }?.id

    /**
     * This conversation with the question [prompt] being answered: an echo of it heard back is
     * used up, or else the oldest typed question of those words is answered without one.
     */
    private fun answering(prompt: String): Conversation {
        // A reply carrying on after its tools names no question.
        if (prompt.isEmpty()) return this
        val index = echoed.indexOf(prompt)
        if (index >= 0) {
            return Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard, delegated, unspoken, echoed.filterIndexed { i, _ -> i != index }, owed, isOnCall, onCallReports)
        }
        val typed = typedAndUnheard(prompt) ?: return this
        return Conversation(turns, state, failure, uiWritten, resumedAt, cut, unheard - typed, delegated, unspoken, echoed, owed, isOnCall, onCallReports)
    }

    /**
     * The prompt injection screen refused the reply being written, or could not check it under a
     * policy that fails closed. What it streamed before the verdict is not the answer, so its
     * text and UI go, as they do from the kept conversation; its thinking and tool calls stay.
     */
    private fun refused(): Conversation {
        val index = turns.indexOfLast { it.isAgent }
        val turn = turns.getOrNull(index)?.takeUnless { it.isDone } ?: return this
        val cleared = writing(uiWritten - turn.id)
        if (turn.text.isEmpty() && turn.ui == null) return cleared
        val updated = turns.toMutableList()
        updated[index] = turn.copy(text = "", ui = null)
        return cleared.copy(turns = updated)
    }

    /**
     * Applies [change] to agent turn [turnId]. A turn this never saw begin is started [startingAt]
     * when the event begins something, and left alone when it is null.
     */
    private fun amend(turnId: String, startingAt: Instant? = null, change: (Turn) -> Turn): Conversation {
        val index = turns.indexOfLast { it.id == turnId && it.isAgent }
        if (index < 0) {
            if (startingAt == null) return this
            return copy(turns = turns + change(Turn(turnId, Turn.Speaker.Agent, "", startingAt)))
        }
        val turn = turns[index]
        val changed = change(turn)
        if (changed == turn) return this
        val updated = turns.toMutableList()
        updated[index] = changed
        return copy(turns = updated)
    }

    /**
     * Settles the UI of a turn that ended with no `ui_completed`, as an interrupted reply does:
     * the router dropped its UI block with the turn. What was written shows, but for a statement
     * it ended in the middle of, and the UI is complete, since nothing more of it will come.
     */
    private fun settleUi(turnId: String, at: Instant): Conversation {
        val written = uiWritten[turnId] ?: return this
        return writing(uiWritten - turnId).writeUi(turnId, written, TurnUI.Keep.Closed, at)
    }

    /** Marks agent turn [turnId] as cut off, when it has UI that a later patch could be merged onto. */
    private fun cutOff(turnId: String): Conversation =
        if (turns.none { it.id == turnId && it.isAgent && it.ui != null }) {
            this
        } else {
            Conversation(turns, state, failure, uiWritten, resumedAt, cut + turnId, unheard, delegated, unspoken, echoed, owed, isOnCall, onCallReports)
        }

    /**
     * Shows [written], what the turn's UI block wrote, as the UI of agent turn [turnId], starting
     * the turn if the router sent UI for one we never saw begin. Of OpenUI, only the statements
     * [keep] says count; it is streaming while only the finished ones do, and sets no UI until
     * one counts. A patch is merged onto the router's base: the UI of the latest earlier turn,
     * earlier than this one even when its UI comes late, that is complete and was not cut off,
     * when that UI is OpenUI. When it is not, or with none in this transcript, such as after a
     * reload, the turn shows no UI, even one merged onto an earlier base, and Stream Chat's copy,
     * which the router merged, is the one to show.
     */
    private fun writeUi(turnId: String, written: UiWritten, keep: TurnUI.Keep, at: Instant): Conversation {
        val openUi = written.format == TurnUI.OPEN_UI
        var content = if (openUi) TurnUI.kept(written.text, keep) else written.text
        if (openUi && keep != TurnUI.Keep.All && content.isEmpty()) return this
        val index = turns.indexOfLast { it.id == turnId && it.isAgent }
        if (written.mode == "patch" && openUi) {
            // A turn we never saw begin starts after every one there is.
            val earlier = if (index < 0) turns else turns.subList(0, index)
            // The router's base is the card it last completed whatever its format, never one it
            // cut off or one still streaming; only OpenUI takes a patch.
            val base = earlier.lastOrNull { it.isAgent && it.id != turnId && it.id !in cut && it.ui?.isBase == true }?.ui
            if (base?.format != TurnUI.OPEN_UI) return if (index < 0) this else showing(index, null)
            content = TurnUI.merge(base.content, content)
        }
        val ui = TurnUI(written.format, written.version, keep == TurnUI.Keep.Finished, content)
        if (index < 0) return copy(turns = turns + Turn(turnId, Turn.Speaker.Agent, "", at, ui))
        return showing(index, ui)
    }

    private val TurnUI.isBase: Boolean get() = !isStreaming && content.isNotEmpty()

    /** This conversation with [ui] as the UI of the turn at [index]. */
    private fun showing(index: Int, ui: TurnUI?): Conversation {
        val updated = turns.toMutableList()
        updated[index] = updated[index].copy(ui = ui)
        return copy(turns = updated)
    }
}

/**
 * The interactive UI an agent turn writes, such as a card in OpenUI Lang, as the session's socket
 * streams it: `ui_delta` as the model writes it, before stage directions are taken out or
 * anything is spoken, then `ui_completed`.
 *
 * The router writes the same UI on the reply's message in Stream Chat as `ai_ui`, later and less
 * often; [LiveUI] shows this one on the message until that one is complete. A call screen, which
 * shows no channel and speaks none of it, shows this one itself.
 */
public data class TurnUI(
    /** The format it is written in, such as `openui` or `a2ui`. */
    val format: String,
    /** The format's version, when the model named one. */
    val version: String? = null,
    /** Whether the model is still writing it. */
    val isStreaming: Boolean,
    /**
     * The UI to show. While OpenUI is written, that is its finished statements: one still being
     * written shows once a newline ends it, so the UI grows a part at a time rather than changing
     * with every delta, such as a gauge reading 8 before 86. A patch, which changes only some
     * statements of the turn before's OpenUI, is already merged onto it here.
     */
    val content: String,
) {
    /**
     * The UI as a message's `ai_ui` custom field holds it, in plain Kotlin values, the shape
     * Stream Chat's `AIUIDocument.from` reads under that key.
     */
    public val customData: Map<String, Any?>
        get() = buildMap {
            put("v", 1)
            put("format", format)
            put("status", if (isStreaming) "streaming" else "complete")
            put("content", content)
            version?.let { put("version", it) }
        }

    /**
     * Which statements of an OpenUI program count: all of them; those closed, leaving out one a
     * bracket or a string left open; or those finished, also leaving out the line no newline has
     * ended, which is still being written.
     */
    internal enum class Keep { All, Closed, Finished }

    public companion object {
        /** The format OpenUI Lang is written in, the one whose patches are merged. */
        public const val OPEN_UI: String = "openui"

        /**
         * An OpenUI program with [patch] applied, as the router merges one: a statement the patch
         * assigns again is replaced where it was, a new one goes at the end, and a component
         * assigned `null` is removed. A `$variable` assigned `null` keeps the `null`.
         */
        internal fun merge(base: String, patch: String): String {
            if (base.isBlank()) return patch
            if (patch.isBlank()) return base
            // Insertion-ordered, and replacing a name's statement keeps its place.
            val statements = LinkedHashMap<String, String>()
            for (statement in statements(base)) {
                val (name, _) = assignment(statement) ?: continue
                statements[name] = statement
            }
            for (statement in statements(patch)) {
                val (name, value) = assignment(statement) ?: continue
                if (value == "null" && !name.startsWith("$")) {
                    statements.remove(name)
                } else {
                    statements[name] = "$name = $value"
                }
            }
            return statements.values.joinToString("\n")
        }

        /** The statements of [program] that [keep] says count, or all of it as written. */
        internal fun kept(program: String, keep: Keep): String =
            if (keep == Keep.All) program else statements(program, keep).joinToString("\n")

        /**
         * A program's statements: each line, or the lines a bracket or a string left open joined
         * to the one that closes it. Blank and comment lines are left out, and so is what [keep]
         * leaves out.
         */
        private fun statements(program: String, keep: Keep = Keep.All): List<String> {
            val statements = mutableListOf<String>()
            val current = StringBuilder()
            var quote: Char? = null
            var escaped = false
            var depth = 0
            // What follows the last newline is still being written.
            val lines = program.split("\n").let { if (keep == Keep.Finished) it.dropLast(1) else it }
            for (line in lines) {
                if (quote == null && depth == 0) {
                    val trimmed = line.trim(' ', '\t')
                    if (trimmed.isEmpty() || trimmed.startsWith("//") || trimmed.startsWith("#")) continue
                }
                if (current.isNotEmpty()) current.append('\n')
                current.append(line)
                var previous: Char? = null
                for (character in line) {
                    val before = previous
                    previous = character
                    if (escaped) {
                        escaped = false
                        continue
                    }
                    val open = quote
                    if (open != null) {
                        if (character == '\\') escaped = true else if (character == open) quote = null
                        continue
                    }
                    if (character == '/' && before == '/') break
                    when (character) {
                        '"', '\'' -> quote = character
                        '(', '[', '{' -> depth += 1
                        ')', ']', '}' -> depth = maxOf(0, depth - 1)
                    }
                }
                if (quote == null && depth == 0) {
                    val finished = current.trim()
                    if (finished.isNotEmpty()) statements += finished.toString()
                    current.clear()
                }
            }
            val tail = current.trim()
            if (tail.isNotEmpty() && keep == Keep.All) statements += tail.toString()
            return statements
        }

        /** Whether [name] can be assigned: an identifier, or a `$variable`. */
        private fun isName(name: String): Boolean {
            val identifier = name.removePrefix("$")
            val first = identifier.firstOrNull() ?: return false
            return (first == '_' || first.isAsciiLetter()) &&
                identifier.all { it == '_' || it.isAsciiLetter() || it in '0'..'9' }
        }

        private fun Char.isAsciiLetter(): Boolean = this in 'a'..'z' || this in 'A'..'Z'

        /**
         * The name a statement assigns and the value it assigns, or null when it assigns nothing a
         * name can be read from.
         */
        private fun assignment(statement: String): Pair<String, String>? {
            var index = 0
            while (index < statement.length) {
                if (statement[index] != '=') {
                    index += 1
                    continue
                }
                if (index > 0 && statement[index - 1] in "!<>=") {
                    index += 1
                    continue
                }
                if (statement.getOrNull(index + 1) == '=') {
                    index += 2
                    continue
                }
                val name = statement.substring(0, index).trim(' ', '\t')
                if (!isName(name)) return null
                return name to statement.substring(index + 1).trim()
            }
            return null
        }
    }
}

/** Whether a field is JSON `true`, which is all a flag the router may leave out can be. */
private val JsonElement.isTrue: Boolean
    get() = (this as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull == true

/**
 * Whether a `resumed` says the socket missed frames it can no longer be sent (`complete` false):
 * the router restarted, the conversation was reopened, or too many went by.
 */
internal val AgentEvent.missedSome: Boolean
    get() = (this["complete"] as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull == false
