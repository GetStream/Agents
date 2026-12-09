import 'dart:math';

import 'package:meta/meta.dart';

import 'agent_event.dart';
import 'equality.dart';
import 'errors.dart';

/// Who said a turn.
@immutable
sealed class Speaker {
  const Speaker();

  /// The singleton [Speaker] representing the agent.
  static const agent = AgentSpeaker._();

  /// Whether this speaker is the agent.
  bool get isAgent => this is AgentSpeaker;
}

/// The agent.
final class AgentSpeaker extends Speaker {
  const AgentSpeaker._();
}

/// A person, on the call or typing.
final class ParticipantSpeaker extends Speaker {
  /// Creates a participant speaker, optionally identifying [participant].
  const ParticipantSpeaker([this.participant]);

  /// Null when the router did not say who, which is the case for what this device typed.
  final Participant? participant;

  @override
  bool operator ==(Object other) => other is ParticipantSpeaker && other.participant == participant;

  @override
  int get hashCode => participant.hashCode;
}

/// Interactive UI streamed alongside an agent turn.
@immutable
final class TurnUI {
  /// Creates an interactive UI payload for a turn.
  const TurnUI({
    required this.format,
    this.version,
    required this.isStreaming,
    required this.content,
  });

  /// The format OpenUI Lang is written in, the one whose patches are merged.
  static const openUI = 'openui';

  /// The format it is written in, such as `openui` or `a2ui`.
  final String format;

  /// The format's version, when the model named one.
  final String? version;

  /// Whether the model is still writing it.
  final bool isStreaming;

  /// The UI to show. While OpenUI streams, that is its finished statements only: the one no
  /// newline has ended yet is held back, so a card grows a statement at a time rather than
  /// reflowing with every delta (a gauge reading 8 before 86). A turn has no UI until one is
  /// finished. A patch, which changes only some statements of the turn before's OpenUI, is
  /// already merged onto it here.
  final String content;

  /// The UI as a message's `ai_ui` custom field holds it.
  ///
  /// The shape Stream's AI components read under that key, as `AIUIDocument.fromCustomData`
  /// does.
  Map<String, Object?> get customData => {
    'v': 1,
    'format': format,
    'status': isStreaming ? 'streaming' : 'complete',
    'content': content,
    'version': ?version,
  };

  @override
  bool operator ==(Object other) =>
      other is TurnUI &&
      other.format == format &&
      other.version == version &&
      other.isStreaming == isStreaming &&
      other.content == content;

  @override
  int get hashCode => Object.hash(format, version, isStreaming, content);

  @override
  String toString() =>
      'TurnUI($format, ${isStreaming ? 'streaming' : 'complete'}, ${content.length} chars)';
}

/// One line of a conversation.
@immutable
final class Turn {
  /// Creates a conversation turn.
  const Turn({
    required this.id,
    required this.speaker,
    required this.text,
    required this.at,
    this.ui,
    this.steps = const [],
    this.isDone = false,
  });

  /// The router's turn id for an agent turn, and one of our own for a participant's. Stable
  /// while the turn grows, so a list keyed by it keeps the row rather than rebuilding it.
  final String id;

  /// Who spoke or wrote this turn.
  final Speaker speaker;

  /// The text content of the turn so far.
  final String text;

  /// When this turn began.
  final DateTime at;

  /// Optional interactive UI streamed alongside an agent turn.
  final TurnUI? ui;

  /// The agent's rounds of thinking and tool calls, in order.
  ///
  /// Empty on a participant's turn.
  final List<TurnStep> steps;

  /// Whether the agent is done with the turn.
  ///
  /// It answered with no tools or work left to come, the turn that carries it on after them
  /// began, every call of it was stopped, it was interrupted, or the model failed writing it. A
  /// turn whose tools are still running is not.
  final bool isDone;

  /// The tools the agent called in this turn, in the order it called them.
  ///
  /// The [ToolCallStep]s of [steps], each as the router last reported it. Empty on a
  /// participant's turn.
  List<ToolCallState> get toolCalls => [
    for (final step in steps)
      if (step is ToolCallStep) step.call,
  ];

  Turn _withText(String text) => _copy(text: text);

  Turn _withUI(TurnUI? ui) =>
      Turn(id: id, speaker: speaker, text: text, at: at, ui: ui, steps: steps, isDone: isDone);

  Turn _copy({String? text, List<TurnStep>? steps, bool? isDone}) => Turn(
    id: id,
    speaker: speaker,
    text: text ?? this.text,
    at: at,
    ui: ui,
    steps: steps ?? this.steps,
    isDone: isDone ?? this.isDone,
  );

  /// Adds [delta] to the round under way, or starts the next one, numbered from `r1` as a kept
  /// reply's steps are.
  Turn _think(String delta, DateTime began) {
    if (steps.lastOrNull case final ReasoningStep round when round.isStreaming) {
      return _copy(
        steps: [
          ...steps.take(steps.length - 1),
          round._copy(text: round.text + delta),
        ],
      );
    }
    final rounds = steps.whereType<ReasoningStep>().length;
    return _copy(
      steps: [
        ...steps,
        ReasoningStep(id: 'r${rounds + 1}', isStreaming: true, text: delta, at: began),
      ],
    );
  }

  Turn _settled(DateTime now) {
    if (steps.lastOrNull case final ReasoningStep round when round.isStreaming) {
      return _copy(
        steps: [
          ...steps.take(steps.length - 1),
          round._copy(isStreaming: false, duration: now.difference(round.at)),
        ],
      );
    }
    return this;
  }

  Turn _finished(DateTime now) {
    final settled = _settled(now);
    return settled.isDone ? settled : settled._copy(isDone: true);
  }

  /// Shows [call] as it now is: in place of the step it had, or as a new step after the
  /// thinking it ends.
  ///
  /// A provider may give a call a round's id (`r1`), so only calls are compared.
  Turn _tracked(ToolCallState call, DateTime now) {
    final index = steps.indexWhere((step) => step is ToolCallStep && step.id == call.id);
    if (index == -1) {
      final settled = _settled(now);
      return settled._copy(
        steps: [
          ...settled.steps,
          ToolCallStep(call: call, at: now),
        ],
      );
    }
    final shown = steps[index] as ToolCallStep;
    if (shown.call == call) return this;
    final changed = [...steps];
    changed[index] = ToolCallStep(call: call, at: shown.at);
    return _copy(steps: changed);
  }

  List<Object?> get _props => [id, speaker, text, at, ui, isDone, steps];

  @override
  bool operator ==(Object other) =>
      identical(this, other) || (other is Turn && deepEquals(_props, other._props));

  @override
  int get hashCode => deepHash(_props);

  @override
  String toString() => 'Turn($id, ${speaker.isAgent ? 'agent' : 'participant'}: $text)';
}

/// One thing the agent did in a turn: a round of the model's thinking, or a call of a tool.
@immutable
sealed class TurnStep {
  const TurnStep();

  /// `r1`, `r2` and on for a round of thinking; the call's id for a tool call.
  String get id;

  /// When it began.
  DateTime get at;
}

/// A round of the model's thinking on a written reply, which is read, never spoken.
final class ReasoningStep extends TurnStep {
  /// Creates a reasoning step within an agent turn.
  const ReasoningStep({
    required this.id,
    required this.isStreaming,
    required this.text,
    required this.at,
    this.duration,
  });

  /// `r1`, `r2` and on, in the order the turn thought.
  @override
  final String id;

  /// Whether the model is still thinking: until it writes, calls a tool or finishes.
  final bool isStreaming;

  /// The thinking so far.
  final String text;

  /// When the model was asked or went on writing, not when its first words arrived.
  ///
  /// A kept reply's step is timed the same way.
  @override
  final DateTime at;

  /// How long the model thought, once it is done.
  final Duration? duration;

  ReasoningStep _copy({bool? isStreaming, String? text, Duration? duration}) => ReasoningStep(
    id: id,
    isStreaming: isStreaming ?? this.isStreaming,
    text: text ?? this.text,
    at: at,
    duration: duration ?? this.duration,
  );

  @override
  bool operator ==(Object other) =>
      other is ReasoningStep &&
      other.id == id &&
      other.isStreaming == isStreaming &&
      other.text == text &&
      other.at == at &&
      other.duration == duration;

  @override
  int get hashCode => Object.hash(id, isStreaming, text, at, duration);

  @override
  String toString() => 'ReasoningStep($id, ${isStreaming ? 'streaming' : 'completed'})';
}

/// A call of a tool, as the router last reported it: what was called, whether it runs, waits
/// for a person or how it ended, not what it was given or gave.
final class ToolCallStep extends TurnStep {
  /// Creates a tool-call step recording [call] as shown at [at].
  const ToolCallStep({required this.call, required this.at});

  /// The call's state, which each `tool_call.*` frame replaces whole.
  final ToolCallState call;

  /// The call's id, which [AgentSession.decide] answers it by while it waits in `approvals`.
  @override
  String get id => call.id;

  /// When the turn first showed it.
  @override
  final DateTime at;

  @override
  bool operator ==(Object other) => other is ToolCallStep && other.call == call && other.at == at;

  @override
  int get hashCode => Object.hash(call, at);

  @override
  String toString() => 'ToolCallStep($id, ${call.tool}, ${call.status})';
}

/// What the agent is doing.
@immutable
sealed class ConversationState {
  const ConversationState();

  /// The agent is waiting for input.
  static const idle = Idle._();

  /// Somebody is speaking and being transcribed.
  static const listening = Listening._();

  /// The model is actively generating a reply.
  static const responding = Responding._();

  /// The conversation has ended.
  static const ended = Ended._();
}

/// Waiting to be spoken to.
final class Idle extends ConversationState {
  const Idle._();
}

/// Somebody is talking and being transcribed.
final class Listening extends ConversationState {
  const Listening._();
}

/// The model is answering, which a reply waiting on its tools or work is still doing until the
/// turn that carries it on is done.
final class Responding extends ConversationState {
  const Responding._();
}

/// Skills are thinking, named so a view can say what about.
final class Working extends ConversationState {
  /// Creates a working state listing the active [skills].
  const Working(this.skills);

  /// The names of the skills currently running.
  final List<String> skills;

  @override
  bool operator ==(Object other) => other is Working && deepEquals(other.skills, skills);

  @override
  int get hashCode => Object.hashAll(skills);

  @override
  String toString() => 'Working($skills)';
}

/// The conversation is over.
final class Ended extends ConversationState {
  const Ended._();
}

/// A conversation, as the events so far have left it.
///
/// An immutable value with no network in it, which is the whole design: what a stream of
/// frames means for a transcript is decided here, testably, and `AgentSession` is only the
/// socket around it. Folding in an event returns a new conversation, or this one untouched
/// when the event changes nothing, so `identical` is a cheap test for "did anything happen".
@immutable
final class Conversation {
  /// A conversation built here has no UI being written.
  const Conversation({this.turns = const [], this.state = ConversationState.idle, this.failure})
    : _uiWritten = const {},
      _resumedAt = const {},
      _delegated = const [],
      _cut = const {},
      _unheard = const {},
      _unspoken = const {},
      _echoed = const [],
      isOnCall = false,
      _owed = const {},
      _onCallReports = 0;

  const Conversation._(
    this.turns,
    this.state,
    this.failure,
    this._uiWritten,
    this._resumedAt,
    this._delegated,
    this._cut,
    this._unheard,
    this._unspoken,
    this._echoed,
    this.isOnCall,
    this._owed,
    this._onCallReports,
  );

  /// Oldest first. The agent's turn in flight is the last entry and grows as deltas arrive.
  final List<Turn> turns;

  /// What the agent is currently doing.
  final ConversationState state;

  /// What the agent reported going wrong, as a [ReportedException], or null.
  ///
  /// Reported rather than thrown, because nobody is awaiting the socket. Branch on its
  /// [ReportedException.code] and [ReportedException.context] rather than its words. The next
  /// question, or the next reply, clears it.
  final AgentsException? failure;

  /// Whether the agent is on the session's call, as the session and its socket last said it.
  ///
  /// A `joined` says so each time voice starts or stops, on this device or any other. False for
  /// a conversation in writing, and for one with nothing to say so.
  final bool isOnCall;

  /// What each turn's UI block has written so far, unmerged, until the turn's UI is settled.
  final Map<String, _PendingUI> _uiWritten;

  /// When each agent turn in flight was asked or went on writing, which times its next round.
  final Map<String, DateTime> _resumedAt;

  /// The skills the agent handed work to and has not heard back from, oldest first. Kept apart
  /// from [state], which a reply or somebody talking changes while they run.
  final List<_Delegation> _delegated;

  /// Interrupted agent turns, never a patch's base.
  final Set<String> _cut;

  /// The questions typed here that the router has not said it heard yet, by turn id.
  ///
  /// A `heard` with the same words is that question coming back, not somebody saying it again.
  /// One the router answers without hearing it back, as a text session does, is heard by then.
  final Set<String> _unheard;

  /// The lines the agent said as written (`said`), by turn id, until one of their sounds is
  /// heard: an `interrupted` before then means the caller heard none of it.
  final Set<String> _unspoken;

  /// The words of the typed questions heard back whose `responding` has not come yet.
  ///
  /// On a call the router hears a typed question back before it answers it, so that
  /// `responding` is not another question of the same words being answered unheard.
  final List<String> _echoed;

  /// The agent's replies that ended with tools or work still to come, by turn id.
  ///
  /// The agent is still on them until the turn that carries them on begins, or until one of
  /// their calls was stopped and none is still running or waiting, since no turn carries on a
  /// call the router stopped.
  final Set<String> _owed;

  /// How many `joined` frames said whether the agent is on the call.
  ///
  /// The answer to a request brings back the session as it was before the ones read since the
  /// request was sent.
  final int _onCallReports;

  /// Whatever the caller typed, shown before the router has confirmed hearing it.
  ///
  /// The router's echo of it is not shown again, but the same words heard after the echo are a
  /// line of their own. A new question clears [failure].
  Conversation said(String text, {DateTime? at}) {
    final id = _localId();
    return _with(
      turns: [
        ...turns,
        Turn(id: id, speaker: const ParticipantSpeaker(), text: text, at: at ?? DateTime.now()),
      ],
      failure: null,
      unheard: {..._unheard, id},
    );
  }

  /// The conversation without the turn [id], such as a question that started no turn. A card
  /// the agent is still writing keeps what it has written so far.
  @internal
  Conversation withoutTurn(String id) => _with(
    turns: [
      for (final turn in turns)
        if (turn.id != id) turn,
    ],
    unheard: _unheard.contains(id) ? ({..._unheard}..remove(id)) : null,
  );

  /// The conversation with this state instead.
  @internal
  Conversation withState(ConversationState state) =>
      state == this.state ? this : _with(state: state);

  /// How many `joined` frames have said whether the agent is on the call, to hand to
  /// [onCallAnswering] once the answer to a request sent now comes back.
  @internal
  int get onCallReports => _onCallReports;

  /// The conversation with the agent on the session's call, or off it, as of [at].
  ///
  /// Going off it ends the replies the call owed, as a `joined` saying so does: the answer to
  /// stopping voice here can come before that `joined`, which then changes nothing.
  @internal
  Conversation onCall(bool isOnCall, {DateTime? at}) => isOnCall == this.isOnCall
      ? this
      : _with(isOnCall: isOnCall)._leftCall(wasOnCall: this.isOnCall, now: at ?? DateTime.now());

  /// Whether the agent is on the call, once the answer to a request sent when [onCallReports]
  /// was [askedAfter] comes back with [callId] as its session's call.
  ///
  /// As that answer says, unless a `joined` read since says so more lately, which then stands.
  @internal
  bool onCallAnswering(String callId, {required int askedAfter}) =>
      _onCallReports == askedAfter ? callId.isNotEmpty : isOnCall;

  /// Folds one event in.
  ///
  /// An event with no bearing on the transcript, and one this SDK has never heard of, both
  /// return this conversation unchanged.
  Conversation apply(AgentEvent event, {DateTime? at}) {
    final now = at ?? DateTime.now();
    switch (event.kind) {
      case AgentEventKind.heard:
        // What was typed is already here, so its echo is only marked heard. A call
        // transcribes what was spoken, which is the first anyone hears of it, and the same
        // words said twice are two lines.
        final typed = _typedAndUnheard(event.text);
        if (typed != null) {
          return _with(
            state: _resting,
            unheard: {..._unheard}..remove(typed),
            echoed: [..._echoed, event.text.trim()],
          );
        }
        return _with(
          turns: [
            ...turns,
            Turn(
              id: _localId(),
              speaker: ParticipantSpeaker(event.participant),
              text: event.text,
              at: now,
            ),
          ],
          state: _resting,
        );

      case AgentEventKind.hearing:
        return withState(ConversationState.listening);

      case AgentEventKind.responding:
        final answered = _answering(_text(event['prompt']));
        // A turn an early frame already began is the one there, and a second copy would split
        // the reply. One delivered again for a turn already done carries nothing on.
        final begun = turns.reversed
            .where((turn) => turn.id == event.turnId && turn.speaker.isAgent)
            .firstOrNull;
        if (begun != null && begun.isDone) {
          return answered._with(failure: null);
        }
        // It is the turn that carries on the replies still owed their work, which are done with.
        var carried = answered;
        for (final turnId in _owed) {
          if (turnId != event.turnId) carried = carried._ended(turnId, now);
        }
        return carried
            ._with(
              turns: begun == null
                  ? [
                      ...carried.turns,
                      Turn(id: event.turnId, speaker: Speaker.agent, text: '', at: now),
                    ]
                  : null,
              state: ConversationState.responding,
              failure: null,
            )
            ._resumed(event.turnId, now);

      case AgentEventKind.responseDelta:
        // Writing ends the round of thinking under way, and the next one is timed from here.
        final went = event.text.isEmpty
            ? this
            : _amend(event.turnId, (turn) => turn._settled(now))._resumed(event.turnId, now);
        return went
            ._write(event.turnId, now, (text) => text + event.text, event.text)
            .withState(ConversationState.responding);

      case AgentEventKind.reasoningDelta:
        if (event.text.isEmpty) {
          return this;
        }
        final began = _resumedAt[event.turnId] ?? now;
        return _amend(event.turnId, (turn) => turn._think(event.text, began), startingAt: now);

      case AgentEventKind.toolCallStarted ||
          AgentEventKind.toolCallProgress ||
          AgentEventKind.toolCallFinished:
        // Each carries the call's whole state, so the latest is the step. The router still sends
        // `tool_started`, `tool_updated` and `tool_ran` beside them, which are left alone so that
        // no call is shown twice.
        final call = event.toolCallState;
        if (call == null) {
          return this;
        }
        // Only a call's first frame starts a turn this never saw begin, as any other event that
        // begins something does; a later one for such a turn is left alone.
        final tracked = _amend(
          call.turnId,
          (turn) => turn._tracked(call, now),
          startingAt: event.kind == AgentEventKind.toolCallStarted ? now : null,
        );
        // Stopped rather than declined, which the model answers: the router asks for no reply to
        // a call it stopped, so once none of the reply's calls is out, no turn carries it on.
        if (_isStopped(call) && _owed.contains(call.turnId) && !tracked._isCalling(call.turnId)) {
          return tracked._ended(call.turnId, now)._rested;
        }
        return tracked;

      case AgentEventKind.uiDelta:
        final delta = _text(event['delta']);
        final format = _text(event['format']);
        if (delta.isEmpty) {
          return this;
        }
        // Writing UI ends the round of thinking under way, as writing text does.
        final went = _amend(event.turnId, (turn) => turn._settled(now))._resumed(event.turnId, now);
        if (format.isEmpty) {
          return went;
        }
        final pending = (
          format: format,
          version: _optionalText(event['version']) ?? _uiWritten[event.turnId]?.version,
          mode: _nonEmptyOr(_text(event['mode']), 'replace'),
          raw: '${_uiWritten[event.turnId]?.raw ?? ''}$delta',
        );
        final written = went._with(uiWritten: {..._uiWritten, event.turnId: pending});
        // Only the line still being written grew, so no statement finished: nothing shown changes.
        final updated = format == TurnUI.openUI && !delta.contains('\n')
            ? written
            : written._writeUI(event.turnId, now, pending, _Keep.finished);
        return updated.withState(state is Working ? state : ConversationState.responding);

      case AgentEventKind.uiCompleted:
        final format = _text(event['format']);
        if (format.isEmpty) {
          return this;
        }
        final explicit = _text(event['content']);
        final pending = (
          format: format,
          version: _optionalText(event['version']) ?? _uiWritten[event.turnId]?.version,
          mode: _nonEmptyOr(_text(event['mode']), 'replace'),
          raw: explicit.isNotEmpty ? explicit : (_uiWritten[event.turnId]?.raw ?? ''),
        );
        final settled = _uiWritten.containsKey(event.turnId)
            ? _with(uiWritten: _without(event.turnId))
            : this;
        return settled._writeUI(event.turnId, now, pending, _Keep.all);

      case AgentEventKind.responded:
        // The final text is authoritative: the deltas are what was being written, this is
        // what was said. An empty one adds nothing, which is what a spoken-only turn is.
        final settled = _settleUI(event.turnId, now);
        final written = event.text.isEmpty
            ? settled
            : settled._write(event.turnId, now, (_) => event.text, event.text);
        // A reply whose tools or work are still to come is carried on by a turn of its own, and
        // stays open until that turn begins: the agent is still on it.
        final done = event['pending_work'] != true;
        final settledTurn = written
            ._resumed(event.turnId, null)
            ._amend(event.turnId, (turn) => done ? turn._finished(now) : turn._settled(now));
        final Conversation owing;
        if (done) {
          owing = settledTurn._owing(event.turnId, false);
        } else if (settledTurn._hasStopped(event.turnId) && !settledTurn._isCalling(event.turnId)) {
          // A call of it was stopped before this came, and none is still out: as after a call
          // stopped later, no turn carries it on.
          owing = settledTurn._ended(event.turnId, now);
        } else if (settledTurn.turns.any((t) => t.id == event.turnId && t.speaker.isAgent)) {
          owing = settledTurn._owing(event.turnId, true);
        } else {
          owing = settledTurn;
        }
        return owing.withState(owing._resting);

      case AgentEventKind.delegated:
        final delegated = [
          ..._delegated,
          (task: _text(event['task_id']), skill: _text(event['skill'])),
        ];
        return _with(state: Working(_skills(delegated)), delegated: delegated);

      case AgentEventKind.taskSettled || AgentEventKind.taskCancelled:
        // By its task, so one of two runs of a skill settles alone. A request refused before it
        // was handed over settles with no task, and a task this never saw handed over matches
        // nothing either: neither changes anything.
        final task = _text(event['task_id']);
        final index = _delegated.indexWhere((d) => d.task == task);
        if (index == -1) {
          return this;
        }
        final left = [..._delegated]..removeAt(index);
        var settled = _with(delegated: left);
        // The last one settled with nothing to tell: no turn carries on the replies that waited
        // only on it. One with a call that was not stopped is still answered.
        if (left.isEmpty && !_owesReply(event)) {
          for (final turnId in _owed) {
            if (_callsOf(turnId).every(_isStopped)) settled = settled._ended(turnId, now);
          }
        }
        // Somebody talking, a reply being written and a conversation that ended carry on.
        if (state is! Working) {
          return settled;
        }
        if (left.isNotEmpty) {
          return settled._with(state: Working(_skills(left)));
        }
        // The last one settled with something to tell: the agent answers with it.
        if (_owesReply(event)) {
          return settled._with(state: ConversationState.responding);
        }
        return settled.withState(settled._resting);

      case AgentEventKind.said:
        // A line the agent says as written, such as a call's greeting, which a voice reports in
        // place of `responded`, before any of it is heard. It is the whole turn, and done:
        // nothing more is written.
        return _write(event.turnId, now, (_) => event.text, event.text)
            ._amend(event.turnId, (turn) => turn.isDone ? turn : turn._copy(isDone: true))
            ._with(unspoken: {..._unspoken, event.turnId});

      case AgentEventKind.speaking:
        return _unspoken.contains(event.turnId)
            ? _with(unspoken: {..._unspoken}..remove(event.turnId))
            : this;

      case AgentEventKind.interrupted:
        final unspoken = _unspoken.contains(event.turnId)
            ? ({..._unspoken}..remove(event.turnId))
            : null;
        // A line said as written that was cut off before any of it was heard was never said, and
        // the transcript takes it back out. The router takes it out of what the model was told
        // when the voice refused it.
        if (unspoken != null && _text(event['synthesis_id']).isEmpty) {
          return _with(
            turns: [
              for (final turn in turns)
                if (turn.id != event.turnId || !turn.speaker.isAgent) turn,
            ],
            unspoken: unspoken,
          );
        }
        final ended = _ended(event.turnId, now)._cutOff(event.turnId);
        final cut = unspoken == null ? ended : ended._with(unspoken: unspoken);
        return cut.withState(cut._resting);

      case AgentEventKind.error:
        // Flagged by the prompt injection screen, or held because the screen could not check it
        // in time: either way the router drops the reply, so its text must not stay on screen.
        final error = event.error!;
        final refused =
            error.code == 'prompt_injection' || error.code == 'prompt_injection_unchecked'
            ? _refused()
            : this;
        // The model failed writing the reply, so nothing more of it comes. Another part failing,
        // such as the hearing or the voice, ends no reply, and neither does an error naming no
        // part, which is the router refusing a frame it could not read.
        final failed = _text(event['context']) == 'llm' ? refused._endedOpenReplies(now) : refused;
        return failed._with(
          failure: ReportedException(
            code: error.code,
            type: error.type,
            docUrl: error.docUrl,
            context: error.context,
            message: error.message,
          ),
        );

      case AgentEventKind.joined:
        // Sent each time voice starts or stops, `on_call` saying which: the one frame that says
        // so of a change made on another device. A router from before it sends none. Only the
        // change from on a call to off one ends a call: each text agent's `joined` says off.
        if (event['on_call'] case final bool onCall) {
          return _with(
            isOnCall: onCall,
            onCallReports: _onCallReports + 1,
          )._leftCall(wasOnCall: isOnCall, now: now);
        }
        return this;

      case AgentEventKind.left:
        // The router sends only the `left` of the agent the session is on, never that of one a
        // switch of voice moved off, so this is the agent leaving the conversation.
        return _with(state: ConversationState.ended, delegated: const [], owed: const {});

      case AgentEventKind.resumed:
        // A socket opened again after missing frames the router no longer has: a reply still
        // being written is finished, unless the question it answers is still being answered,
        // since nothing more of it will come. A router that restarted settles none of the work
        // it had handed off either.
        final asked = switch (event['command']) {
          final Map<Object?, Object?> receipt => receipt['state'],
          _ => null,
        };
        if (event['complete'] != false || asked != null && !_settledCommands.contains(asked)) {
          return this;
        }
        var ended = _with(delegated: const [], owed: const {});
        for (final turn in turns) {
          if (turn.speaker.isAgent && !turn.isDone) {
            ended = ended._ended(turn.id, now);
          }
        }
        return ended.withState(ConversationState.idle);

      default:
        return this;
    }
  }

  /// The states of a question's receipt that say the router is done with it: nothing more of
  /// its reply will come.
  static const _settledCommands = {'completed', 'failed', 'cancelled', 'interrupted'};

  /// What the agent is doing between replies: working on what it handed to skills, still on a
  /// reply whose tools or work are to come, or waiting to be spoken to.
  ConversationState get _resting => _delegated.isNotEmpty
      ? Working(_skills(_delegated))
      : _owed.isNotEmpty
      ? ConversationState.responding
      : ConversationState.idle;

  /// This conversation, once the agent went off the call when it [wasOnCall]. A call that ended
  /// carries on none of its replies still owed their work, but those with a call still running
  /// or waiting, which settles as usual: on a call every reply is owed while the agent speaks
  /// it, and nothing would carry it on after.
  Conversation _leftCall({required bool wasOnCall, required DateTime now}) {
    if (!wasOnCall || isOnCall) return this;
    final spoken = [
      for (final turnId in _owed)
        if (!_isCalling(turnId)) turnId,
    ];
    if (spoken.isEmpty) return this;
    final ended = spoken.fold(this, (conversation, turnId) => conversation._ended(turnId, now));
    return ended.state == ConversationState.responding ? ended.withState(ended._resting) : ended;
  }

  /// This conversation, resting as [_resting] says, unless somebody is talking or it is over.
  Conversation get _rested => state is Listening || state is Ended ? this : withState(_resting);

  /// This conversation with agent turn [turnId] owed its work, or no longer.
  Conversation _owing(String turnId, bool owed) {
    if (_owed.contains(turnId) == owed) return this;
    return _with(owed: owed ? {..._owed, turnId} : ({..._owed}..remove(turnId)));
  }

  /// Whether [call] was stopped by the router, rather than declined, which the model answers.
  static bool _isStopped(ToolCallState call) =>
      call.status == ToolCallStatus.cancelled && call.rejectedAt == null;

  /// The tool calls of agent turn [turnId].
  Iterable<ToolCallState> _callsOf(String turnId) =>
      turns.reversed
          .where((turn) => turn.id == turnId && turn.speaker.isAgent)
          .firstOrNull
          ?.toolCalls ??
      const [];

  /// Whether a call of agent turn [turnId] is still running or waiting for a person.
  bool _isCalling(String turnId) => _callsOf(turnId).any(
    (call) => call.status == ToolCallStatus.inProgress || call.status == ToolCallStatus.waiting,
  );

  /// Whether a call of agent turn [turnId] was stopped.
  bool _hasStopped(String turnId) => _callsOf(turnId).any(_isStopped);

  /// Every agent turn still open ended, with what it wrote so far, as a turn cut off: none of
  /// them is carried on. The agent rests, unless somebody is talking or it is over.
  Conversation _endedOpenReplies(DateTime now) {
    var ended = _with(owed: const {});
    for (final turn in turns) {
      if (turn.speaker.isAgent && !turn.isDone) {
        ended = ended._ended(turn.id, now)._cutOff(turn.id);
      }
    }
    return ended._rested;
  }

  /// Whether the router follows a settled task with a reply: for an answer, a question, a
  /// failure, or work cancelled for running out of time. The other cancellations mean the
  /// premise is gone, and nobody is owed anything for those.
  static bool _owesReply(AgentEvent event) => event.kind == AgentEventKind.taskCancelled
      ? _text(event['reason']) == 'deadline'
      : [event['text'], event['question'], event['error']].any((field) => _text(field).isNotEmpty);

  static List<String> _skills(List<_Delegation> delegated) => [for (final d in delegated) d.skill];

  /// The oldest question typed here, not heard back yet, that [text] is.
  ///
  /// Not only the last turn: a second question can be typed, or a reply begun, before the first
  /// is heard back. The router hears back and answers a question as typed, but for a note it adds
  /// after a blank line, such as what the person did in a card. What was typed is shown trimmed
  /// but sent as typed, so [text] is compared trimmed, and space typed before the note is skipped.
  String? _typedAndUnheard(String text) {
    final words = text.trim();
    for (final turn in turns) {
      if (!turn.speaker.isAgent &&
          _unheard.contains(turn.id) &&
          (words == turn.text ||
              words.startsWith(turn.text) &&
                  _noteAfter.hasMatch(words.substring(turn.text.length)))) {
        return turn.id;
      }
    }
    return null;
  }

  /// The blank line the router puts between a typed question and a note it adds, after any space
  /// typed at the end of the question.
  static final _noteAfter = RegExp(r'^\s*\n\n');

  /// This conversation with the question [prompt] being answered.
  ///
  /// An echo of it heard back is used up, or else the oldest typed question of those words is
  /// answered without one, so a line said later in the same words is not taken for its echo. A
  /// reply carrying on after its tools names no question.
  Conversation _answering(String prompt) {
    final words = prompt.trim();
    if (words.isEmpty) {
      return this;
    }
    final echo = _echoed.indexOf(words);
    if (echo != -1) {
      return _with(echoed: [..._echoed]..removeAt(echo));
    }
    final typed = _typedAndUnheard(words);
    return typed == null ? this : _with(unheard: {..._unheard}..remove(typed));
  }

  /// Changes the agent turn this event belongs to, starting one if the router sent a delta
  /// for a turn we never saw begin.
  Conversation _write(String turnId, DateTime now, String Function(String) change, String fresh) {
    final index = turns.lastIndexWhere((turn) => turn.id == turnId && turn.speaker.isAgent);
    if (index == -1) {
      return _with(
        turns: [
          ...turns,
          Turn(id: turnId, speaker: Speaker.agent, text: fresh, at: now),
        ],
      );
    }
    final changed = [...turns];
    changed[index] = turns[index]._withText(change(turns[index].text));
    return _with(turns: changed);
  }

  /// Changes agent turn [turnId], starting it at [startingAt] if this never saw it begin.
  Conversation _amend(String turnId, Turn Function(Turn) change, {DateTime? startingAt}) {
    final index = turns.lastIndexWhere((turn) => turn.id == turnId && turn.speaker.isAgent);
    if (index == -1) {
      if (startingAt == null) return this;
      return _with(
        turns: [
          ...turns,
          change(Turn(id: turnId, speaker: Speaker.agent, text: '', at: startingAt)),
        ],
      );
    }
    final changed = change(turns[index]);
    if (identical(changed, turns[index])) return this;
    return _with(turns: [...turns]..[index] = changed);
  }

  Conversation _resumed(String turnId, DateTime? at) {
    if (at == null) {
      return _resumedAt.containsKey(turnId)
          ? _with(resumedAt: {..._resumedAt}..remove(turnId))
          : this;
    }
    return _with(resumedAt: {..._resumedAt, turnId: at});
  }

  /// Ends agent turn [turnId]: its UI settled, the turn done, and no longer owed its work.
  Conversation _ended(String turnId, DateTime now) => _owing(
    turnId,
    false,
  )._settleUI(turnId, now)._resumed(turnId, null)._amend(turnId, (turn) => turn._finished(now));

  /// What a refused reply streamed is not the answer: its text and UI go, as from a kept
  /// conversation, and its steps stay.
  Conversation _refused() {
    final index = turns.lastIndexWhere((turn) => turn.speaker.isAgent);
    if (index == -1 || turns[index].isDone) return this;
    final turn = turns[index];
    final cleared = _uiWritten.containsKey(turn.id) ? _with(uiWritten: _without(turn.id)) : this;
    if (turn.text.isEmpty && turn.ui == null) return cleared;
    return cleared._with(turns: [...turns]..[index] = turn._withText('')._withUI(null));
  }

  /// The turn ended with no `ui_completed`, as an interrupted reply does: the router dropped its
  /// UI block with the turn. What was written shows, but for a statement it ended in the middle
  /// of, and the UI is complete, since nothing more of it will come.
  Conversation _settleUI(String turnId, DateTime now) {
    final pending = _uiWritten[turnId];
    if (pending == null) return this;
    return _with(uiWritten: _without(turnId))._writeUI(turnId, now, pending, _Keep.closed);
  }

  Conversation _cutOff(String turnId) =>
      turns.any((turn) => turn.id == turnId && turn.speaker.isAgent && turn.ui != null)
      ? _with(cut: {..._cut, turnId})
      : this;

  /// Sets [pending] as agent turn [turnId]'s UI, starting the turn if this never saw it begin.
  ///
  /// Of OpenUI, only the statements [keep] says count, and nothing is set until one does. A patch
  /// merges onto the latest earlier card that is complete, non-empty and not cut off; with none,
  /// or one that is not OpenUI, the turn shows no UI, and Stream Chat's copy, which the router
  /// merged, is the one that shows.
  Conversation _writeUI(String turnId, DateTime now, _PendingUI pending, _Keep keep) {
    final openUI = pending.format == TurnUI.openUI;
    var content = openUI && keep != _Keep.all
        ? _splitOpenUIStatements(pending.raw, keep: keep).join('\n')
        : pending.raw;
    if (openUI && keep != _Keep.all && content.isEmpty) return this;
    final index = turns.lastIndexWhere((turn) => turn.id == turnId && turn.speaker.isAgent);
    if (pending.mode == 'patch' && openUI) {
      final earlier = index == -1 ? turns : turns.sublist(0, index);
      final base = earlier.reversed
          .where(
            (turn) =>
                turn.speaker.isAgent &&
                turn.id != turnId &&
                !_cut.contains(turn.id) &&
                (turn.ui?._isBase ?? false),
          )
          .firstOrNull
          ?.ui;
      if (base == null || base.format != TurnUI.openUI) {
        return index == -1 ? this : _showing(index, null);
      }
      content = _mergeOpenUIStatements(base.content, content);
    }
    final streaming = keep == _Keep.finished;
    final ui = TurnUI(
      format: pending.format,
      version: pending.version,
      isStreaming: streaming,
      content: content,
    );
    if (index == -1) {
      return _with(
        turns: [
          ...turns,
          Turn(id: turnId, speaker: Speaker.agent, text: '', at: now, ui: ui),
        ],
      );
    }
    return _showing(index, ui);
  }

  Conversation _showing(int index, TurnUI? ui) {
    if (turns[index].ui == ui) return this;
    final changed = [...turns];
    changed[index] = turns[index]._withUI(ui);
    return _with(turns: changed);
  }

  Map<String, _PendingUI> _without(String turnId) => {..._uiWritten}..remove(turnId);

  Conversation _with({
    List<Turn>? turns,
    ConversationState? state,
    Object? failure = _keep,
    Map<String, _PendingUI>? uiWritten,
    Map<String, DateTime>? resumedAt,
    List<_Delegation>? delegated,
    Set<String>? cut,
    Set<String>? unheard,
    Set<String>? unspoken,
    List<String>? echoed,
    bool? isOnCall,
    Set<String>? owed,
    int? onCallReports,
  }) => Conversation._(
    turns ?? this.turns,
    state ?? this.state,
    identical(failure, _keep) ? this.failure : failure as AgentsException?,
    uiWritten ?? _uiWritten,
    resumedAt ?? _resumedAt,
    delegated ?? _delegated,
    cut ?? _cut,
    unheard ?? _unheard,
    unspoken ?? _unspoken,
    echoed ?? _echoed,
    isOnCall ?? this.isOnCall,
    owed ?? _owed,
    onCallReports ?? _onCallReports,
  );

  List<Object?> get _props => [
    state,
    failure,
    turns,
    _uiWritten,
    _resumedAt,
    _delegated,
    _cut,
    _unheard,
    _unspoken,
    _echoed,
    isOnCall,
    _owed,
    _onCallReports,
  ];

  /// The UI written so far, [_resumedAt], the turns cut off, the questions not heard back yet,
  /// the lines said as written that nobody has heard yet, the echoes not answered yet, the
  /// replies owed their work and the `joined` frames read count, or a frame that changes only
  /// them would be lost to a holder that skips equal values, and the next one would land on stale
  /// state. [isOnCall] counts for the same reason: a `joined` from another device may change
  /// nothing else.
  @override
  bool operator ==(Object other) =>
      identical(this, other) || (other is Conversation && deepEquals(_props, other._props));

  @override
  int get hashCode => deepHash(_props);
}

extension on TurnUI {
  bool get _isBase => !isStreaming && content.isNotEmpty;
}

/// A skill the agent handed work to, by the task the router named.
typedef _Delegation = ({String task, String skill});

/// What a turn's UI was written to.
typedef _PendingUI = ({String format, String? version, String mode, String raw});

/// Which statements of an OpenUI program count: [all] of them; those [closed], leaving out one a
/// bracket or a string left open; or those [finished], also leaving out the line no newline has
/// ended, which is still being written.
enum _Keep { all, closed, finished }

final _openUIIdent = RegExp(r'^\$?[A-Za-z_][A-Za-z0-9_]*$');

typedef _ParsedOpenUI = ({List<String> order, Map<String, String> byIdent});

/// Small bounded cache of parsed base OpenUI programs so streaming patch deltas do not re-parse
/// the same base on every newline.
final _openUIBaseCache = <String, _ParsedOpenUI>{};
const _maxOpenUIBaseCache = 4;

_ParsedOpenUI _parseOpenUIBase(String base) {
  final cached = _openUIBaseCache[base];
  if (cached != null) return cached;
  final order = <String>[];
  final byIdent = <String, String>{};
  for (final raw in _splitOpenUIStatements(base)) {
    final parsed = _parseOpenUIAssignment(raw);
    if (parsed == null) continue;
    if (!byIdent.containsKey(parsed.ident)) {
      order.add(parsed.ident);
    }
    byIdent[parsed.ident] = raw;
  }
  final parsedBase = (order: order, byIdent: byIdent);
  if (_openUIBaseCache.length >= _maxOpenUIBaseCache) {
    _openUIBaseCache.remove(_openUIBaseCache.keys.first);
  }
  _openUIBaseCache[base] = parsedBase;
  return parsedBase;
}

/// Merges an OpenUI statement patch onto an earlier OpenUI program, updating matching
/// identifiers in place, removing component identifiers assigned `null`, and appending newly
/// introduced identifiers at the end.
String _mergeOpenUIStatements(String base, String patch) {
  if (base.trim().isEmpty) return patch;
  if (patch.trim().isEmpty) return base;

  final parsedBase = _parseOpenUIBase(base);
  final order = [...parsedBase.order];
  final byIdent = {...parsedBase.byIdent};

  for (final raw in _splitOpenUIStatements(patch)) {
    final parsed = _parseOpenUIAssignment(raw);
    if (parsed == null) continue;
    if (parsed.rhs == 'null' && !parsed.ident.startsWith(r'$')) {
      byIdent.remove(parsed.ident);
      order.remove(parsed.ident);
      continue;
    }
    if (!byIdent.containsKey(parsed.ident)) {
      order.add(parsed.ident);
    }
    byIdent[parsed.ident] = '${parsed.ident} = ${parsed.rhs}';
  }

  return [
    for (final ident in order)
      if (byIdent[ident] case final String stmt) stmt,
  ].join('\n');
}

/// A program's statements: each line, or the lines a bracket or a string left open joined to the
/// one that closes it. Blank and comment lines are left out, and so is what [keep] leaves out.
List<String> _splitOpenUIStatements(String program, {_Keep keep = _Keep.all}) {
  final stmts = <String>[];
  final current = StringBuffer();
  var quote = '';
  var escaped = false;
  var depth = 0;

  final lines = program.split('\n');
  if (keep == _Keep.finished) {
    // What follows the last newline is still being written.
    lines.removeLast();
  }
  for (final line in lines) {
    if (quote.isEmpty && depth == 0) {
      final trimmed = line.trim();
      if (trimmed.isEmpty || trimmed.startsWith('//') || trimmed.startsWith('#')) {
        continue;
      }
    }
    if (current.isNotEmpty) {
      current.write('\n');
    }
    current.write(line);

    for (var i = 0; i < line.length; i++) {
      final ch = line[i];
      if (escaped) {
        escaped = false;
        continue;
      }
      if (quote.isNotEmpty) {
        if (ch == r'\') {
          escaped = true;
        } else if (ch == quote) {
          quote = '';
        }
        continue;
      }
      if (ch == '/' && i + 1 < line.length && line[i + 1] == '/') {
        break;
      }
      if (ch == '"' || ch == "'") {
        quote = ch;
      } else if (ch == '(' || ch == '[' || ch == '{') {
        depth++;
      } else if ((ch == ')' || ch == ']' || ch == '}') && depth > 0) {
        depth--;
      }
    }

    if (quote.isEmpty && depth == 0) {
      final finished = current.toString().trim();
      if (finished.isNotEmpty) {
        stmts.add(finished);
      }
      current.clear();
    }
  }

  final tail = current.toString().trim();
  if (tail.isNotEmpty && keep == _Keep.all) {
    stmts.add(tail);
  }
  return stmts;
}

({String ident, String rhs})? _parseOpenUIAssignment(String stmt) {
  for (var i = 0; i < stmt.length; i++) {
    if (stmt[i] != '=') continue;
    final prev = i > 0 ? stmt[i - 1] : '';
    if (prev == '!' || prev == '<' || prev == '>' || prev == '=') continue;
    if (i + 1 < stmt.length && stmt[i + 1] == '=') {
      i++;
      continue;
    }
    final ident = stmt.substring(0, i).trim();
    if (!_openUIIdent.hasMatch(ident)) return null;
    return (ident: ident, rhs: stmt.substring(i + 1).trim());
  }
  return null;
}

/// Leaves [Conversation.failure] as it is, where null clears it.
const _keep = Object();

final _random = Random();

String _localId() =>
    'local-${DateTime.now().microsecondsSinceEpoch}-${_random.nextInt(0x7fffffff)}';

String _text(Object? value) => value is String ? value : '';

String? _optionalText(Object? value) => value is String && value.isNotEmpty ? value : null;

String _nonEmptyOr(String value, String fallback) => value.isNotEmpty ? value : fallback;
