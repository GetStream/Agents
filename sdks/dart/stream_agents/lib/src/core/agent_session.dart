import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:meta/meta.dart';

import 'agent_event.dart';
import 'backend.dart';
import 'command.dart';
import 'conversation.dart';
import 'errors.dart';
import 'live_value.dart';
import 'models.dart';
import 'sessions.dart';
import 'socket.dart';
import 'tools.dart';

/// How many events are held for one caller of [AgentSession.events] who is not reading them.
///
/// Past this that caller's stream ends with a [FellBehindException] rather than the socket
/// stalled or events dropped without a word. Nothing is lost by it: the transcript and tool
/// calls are handled by the session, not by whoever is reading events.
const _bufferedEvents = 256;

/// A picture for the agent: a JPEG, and when the camera took it.
typedef CameraPicture = ({Uint8List jpeg, DateTime capturedAt});

/// Takes `limit` pictures, 1 to 8, for a question the agent took at `at`.
typedef CameraHandler = Future<List<CameraPicture>> Function(DateTime at, int limit);

/// Whether the socket is carrying the conversation.
sealed class Connection {
  const Connection();

  static const notStarted = NotStarted._();
  static const connected = Connected._();
}

/// [AgentSession.start] has not been called.
final class NotStarted extends Connection {
  const NotStarted._();
}

/// The socket is open.
final class Connected extends Connection {
  const Connected._();
}

/// The socket has stopped, for good.
final class Disconnected extends Connection {
  const Disconnected([this.failure]);

  /// Why, or null for a conversation that ended normally or was closed here.
  final AgentsException? failure;

  @override
  bool operator ==(Object other) => other is Disconnected && other.failure == failure;

  @override
  int get hashCode => failure.hashCode;
}

/// A live conversation, as state a UI can build from.
///
/// The state is two [LiveValue]s, [conversation] and [connection], so a widget rebuilds from
/// exactly what it shows. They change in one place, the read loop below, and nowhere else.
/// Tool calls are answered in that loop too, so answering one never depends on anybody
/// listening to anything.
final class AgentSession {
  @internal
  AgentSession(
    Session session, {
    required this._backend,
    required this._sessions,
    List<AgentTool> tools = const [],
    this._watch = true,
  }) : _session = session,
       _tools = {for (final tool in tools.reversed) tool.name: tool};

  /// Where this conversation is held, and who is holding it.
  Backend get backend => _backend;

  /// The session the router opened, as of the last [update].
  Session get session => _session;
  Session _session;

  /// Asking the agent something, this conversation's turns as the router wrote them down,
  /// and rewinding to one.
  ///
  /// What is asked here shows in [conversation] at once, before the router has answered. A
  /// question the router refused, or one that never left the device, is taken back out.
  late final Responses responses = heldResponses(_sessions, session.id, asking: _asked);

  /// Takes pictures with this device's camera when the agent asks to see, or null to leave
  /// the asking to somebody else.
  ///
  /// Set by `VoiceSession` while the call's camera is on, and not for apps. It is called
  /// with the moment the question was taken and how many pictures are wanted, 1 to 8, and
  /// returns JPEGs with when each was taken. None at all tells the agent the camera has shown
  /// nothing recent.
  @internal
  CameraHandler? camera;

  /// Whether this session was opened to be followed, rather than with `watch: false`, which
  /// opens no socket: only a followed one has events to listen to.
  @internal
  bool get isWatched => _watch;

  final Backend _backend;
  final Sessions _sessions;

  /// Whether the conversation is followed over a socket. False is `SessionOptions.watch`
  /// false: read and written over HTTP, with nothing here to send to.
  final bool _watch;

  /// The tools whose calls are answered here, by name.
  final Map<String, AgentTool> _tools;

  /// The tools whose adding or removing got no answer that settles it, so the router may or
  /// may not offer them: none at all, one that cannot be read, or a failure other than a 4xx,
  /// which a gateway in front of the router can answer after the router made the change.
  final Set<String> _unsettled = {};

  /// The change of tools under way, which the next one waits for ([_oneAtATime]).
  Future<void> _changingTools = Future.value();

  final _conversation = LiveValueController(const Conversation());
  final _connection = LiveValueController<Connection>(Connection.notStarted);
  final _approvals = LiveValueController<List<ToolApprovalRequest>>(const []);
  final _toolCalls = LiveValueController<Map<String, ToolCallState>>(const {});
  final Set<_Subscriber> _subscribers = {};

  /// The calls running here, by id, each with its cancellation, which the router cancelling
  /// the call, or the session stopping, completes.
  final Map<String, Completer<void>> _running = {};

  /// The calls the router cancelled, which nothing here answers or runs.
  final Set<String> _cancelled = {};

  /// The calls answered or run here, so a call answered twice, by id or as shown, is answered
  /// once, and one the router sends again is not asked about or run again.
  final Set<String> _answered = {};

  /// Calls allowed from the conversation without their arguments, run once the router sends
  /// them.
  final Set<String> _allowedShown = {};
  int _pictures = 0;
  SessionSocket? _socket;
  StreamSubscription<AgentEvent>? _pump;
  Future<void>? _starting;
  Future<void>? _closing;

  /// Where the conversation is in its life. It starts once, unless its socket never opened,
  /// and once closed or detached it stays so.
  _Phase _phase = _Phase.idle;

  /// What the router holds this session by, which addresses it and its socket.
  String get id => session.id;

  /// The transcript and what the agent is doing.
  LiveValue<Conversation> get conversation => _conversation;

  /// Whether the socket is carrying the conversation, and why it stopped.
  LiveValue<Connection> get connection => _connection;

  /// Calls of tools that ask first, waiting for the person to answer with [decide], oldest
  /// first.
  LiveValue<List<ToolApprovalRequest>> get approvals => _approvals;

  /// Every tool call of the session by its id, as it was last reported: running, waiting for a
  /// person's approval, or how it ended, whichever process runs it. Finished calls stay.
  LiveValue<Map<String, ToolCallState>> get toolCalls => _toolCalls;

  /// The calls one agent turn made, in the order they started: the ones to show under that
  /// turn's message. Build it from [toolCalls]' stream to redraw as they change.
  List<ToolCallState> toolCallsForTurn(String turnId) => [
    for (final call in _toolCalls.value.values)
      if (call.turnId == turnId) call,
  ];

  List<Turn> get turns => _conversation.value.turns;
  ConversationState get state => _conversation.value.state;
  bool get isConnected => _connection.value is Connected;

  /// Why the socket stopped, or null. A conversation that ended normally has none.
  AgentsException? get failure => switch (_connection.value) {
    Disconnected(:final failure) => failure,
    _ => null,
  };

  /// Opens the socket and starts following the conversation. Calling it again, even while it
  /// is opening, opens nothing more, and after [close] it opens nothing at all.
  ///
  /// Throws a [TransportException] when the socket cannot be opened, and a [StateError] for a
  /// session opened with `watch: false`. A socket that never opened, such as one the router
  /// refused, leaves the conversation as it was, so calling this again tries again. A refused
  /// socket is dialled once more with a fresh token before this throws, since an expired token
  /// is the likeliest reason for it. One that stopped once open is not opened again: nothing
  /// resumes where it left off, so attach to the session again instead.
  Future<void> start() {
    _watched();
    return _starting ??= _start();
  }

  Future<void> _start() async {
    // Closed or detached before it started.
    if (_phase != _Phase.idle) {
      return;
    }
    _phase = _Phase.connecting;
    final Stream<AgentEvent>? events;
    try {
      events = await _open();
    } on Object {
      // Nothing was opened, so starting again may work.
      _starting = null;
      if (_phase == _Phase.connecting) {
        _phase = _Phase.idle;
        _socket = null;
      }
      rethrow;
    }
    if (events == null) {
      return;
    }
    if (_phase != _Phase.connecting) {
      await _socket?.close();
      return;
    }
    _phase = _Phase.connected;
    _connection.value = Connection.connected;
    _pump = events.listen(
      _apply,
      onError: (Object error) =>
          _stopped(error is AgentsException ? error : TransportException(error)),
      onDone: () => _stopped(null),
    );
  }

  /// Opens the socket, or returns null when the session was closed or detached while its
  /// token was fetched.
  ///
  /// A refused upgrade is dialled once more, unless the session was closed meanwhile, with the
  /// token it sent dropped so a fresh one is asked for. A second refusal is not the token's age.
  Future<Stream<AgentEvent>?> _open({bool redialled = false}) async {
    // Read before the token is: a refusal is dialled again only while they are still the one
    // set.
    final sentFor = _backend.user?.id;
    final uri = await _backend.socketUri('/v1/agents/sessions/${Uri.encodeComponent(id)}/events', {
      // Decisions arrive several times a second and are for somebody watching a call, not
      // for an app holding one.
      'decisions': 'false',
    });
    if (_phase != _Phase.connecting) {
      return null;
    }
    final socket = _socket = SessionSocket(uri);
    try {
      return await socket.open();
    } on TransportException catch (error) {
      final sent = {'Authorization': 'Bearer ${uri.queryParameters['token']}'};
      if (redialled ||
          error.cause is! RefusedUpgrade ||
          _phase != _Phase.connecting ||
          !expireBackendToken(_backend, sent, sentFor: sentFor)) {
        rethrow;
      }
      // Commands sent while the fresh token is asked for are refused as before a start.
      _socket = null;
      return _open(redialled: true);
    }
  }

  /// Everything the conversation did from now on, until it ends.
  ///
  /// Each call is a stream of its own, so two listeners each see every event. A listener that
  /// falls 256 events behind reads the ones it holds, in order, and then gets a
  /// [FellBehindException] and is done, rather than being buffered without bound or ended as
  /// though the conversation had. The session goes on, and [events] again reads what comes
  /// next.
  Stream<AgentEvent> events() => _events();

  /// A stream of its own for one caller, held to [_bufferedEvents] unless it is for [kind].
  Stream<AgentEvent> _events({AgentEventKind? kind}) {
    _watched();
    final subscriber = _Subscriber(kind: kind);
    if (_connection.value is Disconnected) {
      subscriber.controller.close();
      return subscriber.controller.stream;
    }
    _subscribers.add(subscriber);
    subscriber.controller.onCancel = () => _subscribers.remove(subscriber);
    return subscriber.controller.stream.map((event) {
      subscriber.pending--;
      return event;
    });
  }

  /// Calls [handler] with every event of [kind], such as [AgentEventKind.toolCallFinished],
  /// until the subscription is cancelled or the conversation ends.
  ///
  /// The handler is called as each event arrives, so it never falls behind as a listener of
  /// [events] can; a paused subscription holds what arrives until it resumes.
  StreamSubscription<AgentEvent> on(AgentEventKind kind, void Function(AgentEvent event) handler) =>
      _events(kind: kind).listen(handler);

  /// Speaks this without going through the model.
  ///
  /// [interrupt] stops what the agent is saying first, rather than waiting for it to finish.
  void say(String text, {bool interrupt = false}) {
    final socket = _held();
    if (interrupt) {
      socket.send(const InterruptCommand());
    }
    socket.send(SayCommand(text));
  }

  /// Abandons the reply in flight.
  ///
  /// With [requestId], the `request_id` a reply answers (as `command_accepted` and its tool
  /// calls carry it), only that reply is abandoned and the router reports `command_stopped`.
  /// An id the router does not know, or any id on a conversation that keeps no commands,
  /// comes back as an `error` event.
  void interrupt({String requestId = ''}) => _held().send(InterruptCommand(requestId: requestId));

  /// Answers a call waiting in [approvals].
  ///
  /// Allowed, the tool runs and its result goes back as it would have. Declined, it never
  /// runs: the model is told the person declined, and the call's step shows [summary]. A call
  /// that is not waiting is left alone, so answering twice does nothing; one the conversation
  /// shows waiting that this session was never asked is answered with [decideShown]. If the
  /// answer cannot be sent, the call goes on waiting.
  void decide(String toolCallId, {required bool allowed, String summary = ''}) {
    final waiting = _approvals.value;
    final index = waiting.indexWhere((request) => request.id == toolCallId);
    if (index < 0) {
      return;
    }
    final request = waiting[index];
    final call = request.call;
    _held().send(
      ToolApprovalCommand(
        call.id,
        allowed: allowed,
        summary: summary,
        requestId: call.requestId,
        turnId: call.turnId,
      ),
    );
    _answered.add(call.id);
    _approvals.value = [...waiting]..removeAt(index);
    if (allowed) {
      _run(call, request._tool);
    } else {
      _held().send(
        ToolResultCommand(
          call.id,
          error: 'The person declined this call.',
          requestId: call.requestId,
          turnId: call.turnId,
        ),
      );
    }
  }

  /// Answers a call the conversation shows waiting for the person that this session's socket
  /// was never asked: one the router holds itself, such as a connector's call under
  /// `require_approval` or one of the agent's scheduling tools setting up a repeating task, or
  /// an approval card shown from the channel after the session was carried on or the app
  /// restarted. A call waiting in [approvals] is answered as [decide] answers it.
  ///
  /// The router settles a client call only with its result, so a declined one is told the
  /// person declined, and an allowed one of this session's tools runs here. One whose arguments
  /// the conversation left out runs when the router sends the call, which it does to a session
  /// that attaches while the call waits. An allowed call of a tool this session lacks is left
  /// to whoever has it, the router included. A call answered or run here before is left alone,
  /// so answering twice does nothing, and so is one the router cancelled; one answered here is
  /// neither asked about nor run again when the router sends it. Answer only a call whose step
  /// is `awaiting_approval`: the router ignores an answer to one that is not, but an allowed
  /// one would still run here. If the answer cannot be sent, it can be answered again.
  ///
  /// Read [call] from the channel with `session.shownToolCall(messages, toolCallId)`, which
  /// takes it only from a reply the agent wrote, still waiting and asking this user: anybody in
  /// the channel can post a card, and an allowed call runs with the arguments it shows. A call
  /// written by anybody but the agent, [Session.agentId], or waiting for another user than
  /// [Backend.user] is refused with an [ArgumentError], and nothing is sent or run. On a
  /// session that names no agent no reply is the agent's, so every call is refused there, with
  /// a [StateError].
  void decideShown(ShownToolCall call, {required bool allowed, String summary = ''}) {
    if (session.agentId.isEmpty) {
      throw StateError(
        'this session names no agent, so no tool call shown in the conversation is known to be '
        'the agent\'s',
      );
    }
    if (call.writtenBy != session.agentId) {
      throw ArgumentError(
        'tool call ${call.id} is shown on a message ${call.writtenBy} wrote, not on the agent\'s '
        'reply: only the agent asks for a tool',
      );
    }
    if (call.targetUserId.isNotEmpty && call.targetUserId != _backend.user?.id) {
      throw ArgumentError(
        'tool call ${call.id} waits for ${call.targetUserId}, whose it is to answer, not '
        '${_backend.user?.id}',
      );
    }
    final socket = _held();
    if (_cancelled.contains(call.id) || _answered.contains(call.id)) {
      return;
    }
    if (_approvals.value.any((request) => request.id == call.id)) {
      decide(call.id, allowed: allowed, summary: summary);
      return;
    }
    socket.send(
      ToolApprovalCommand(
        call.id,
        allowed: allowed,
        summary: summary,
        requestId: call.requestId,
        turnId: call.turnId,
      ),
    );
    _answered.add(call.id);
    if (!allowed) {
      socket.send(
        ToolResultCommand(
          call.id,
          error: 'The person declined this call.',
          requestId: call.requestId,
          turnId: call.turnId,
        ),
      );
      return;
    }
    final tool = _tools[call.name];
    if (tool == null) {
      return;
    }
    if (call.arguments case final arguments?) {
      _run(
        ToolCall(
          id: call.id,
          name: call.name,
          arguments: arguments,
          requestId: call.requestId,
          turnId: call.turnId,
        ),
        tool,
      );
    } else {
      _allowedShown.add(call.id);
    }
  }

  /// Declines the sign-in that a call of one of the agent's connectors waits for, whose step in
  /// the conversation is `awaiting_authorization`. The router answers the call itself, so it
  /// runs nothing and the agent is told the person did not connect. A call that is not waiting
  /// is left alone.
  void declineLogin(String toolCallId) =>
      _held().send(ToolApprovalCommand(toolCallId, allowed: false));

  /// Gives the agent more of your tools while the conversation runs, such as the ones a card
  /// shown in it brings. Their calls are answered here, as those of the tools the session was
  /// opened with are.
  ///
  /// The router waits for the reply in progress, and every call it made, to finish, and the
  /// model is offered the tools from the next turn. So do not wait for this from inside one of
  /// this session's tools: it waits for that call. A tool named as one this session already
  /// has is refused: to change one, [removeTool] it first, so that no call of it runs half
  /// under each. Only a session this device opened takes tools from it, and a name the agent
  /// has of its own, such as a connector's tool, is refused.
  Future<void> addTools(List<AgentTool> tools) async {
    // A conversation nothing is watching has nowhere to be asked for a call.
    _watched();
    if (tools.isEmpty) {
      return;
    }
    await _oneAtATime(() async {
      // A name whose adding was never answered may or may not be the router's: it is
      // withdrawn first, so the router and this session agree on which tool it is.
      for (final tool in tools) {
        if (_unsettled.contains(tool.name)) {
          await _withdraw(tool.name);
        }
      }
      // Answered from before the router says they are added: the next turn can call one
      // while that answer is still on its way here. A name already answered here keeps its
      // handler, since the router refuses to add it again.
      final added = <String>{};
      for (final tool in tools) {
        if (!_tools.containsKey(tool.name)) {
          _tools[tool.name] = tool;
          added.add(tool.name);
        }
      }
      try {
        await addSessionTools(_sessions, id, tools);
      } on Object catch (error) {
        if (error case RouterException(status: >= 400 && < 500)) {
          // Refused, so the router offers none of them.
          added.forEach(_tools.remove);
        } else {
          // Whether the router offers them is unknown, so they stay answered until a later
          // add or remove of the name settles it.
          _unsettled.addAll(added);
        }
        rethrow;
      }
    });
  }

  /// Withdraws one of your tools, one the session was opened with or one added since. The
  /// router waits for the reply in progress, and every call it made, to finish, as [addTools]
  /// does, so once this returns no call of the tool can still arrive, and its handler goes.
  /// Its name can then be added again, with another tool.
  Future<void> removeTool(String name) => _oneAtATime(() => _withdraw(name));

  /// Puts the agent on this session's own call, `agent:<session id>`, and returns [session]
  /// as it now is.
  Future<Session> startVoice() async => _session = await _sessions.startVoice(id);

  /// Takes the agent off this session's call; the conversation goes on in writing.
  Future<Session> stopVoice() async => _session = await _sessions.stopVoice(id);

  /// Renames, relabels, pins or unpins this conversation, and returns [session] as it now is.
  ///
  /// A field left null is left as it is. [custom] replaces the labels whole, and an empty map
  /// clears them. [pinned] true pins it and false unpins it.
  Future<Session> update({
    String? title,
    String? description,
    Map<String, Object?>? custom,
    bool? pinned,
  }) async => _session = await _sessions.update(
    id,
    title: title,
    description: description,
    custom: custom,
    pinned: pinned,
  );

  /// Pins this conversation, and returns [session] as it now is, with [Session.pinnedAt] set.
  Future<Session> pin() => update(pinned: true);

  /// Unpins this conversation, and returns [session] as it now is.
  Future<Session> unpin() => update(pinned: false);

  /// Continues this conversation as a new session, leaving this one as it was.
  ///
  /// The fork keeps this session's tools as they are now, those added since it opened and not
  /// those removed, as the router gives it them: they are here in this process, and a
  /// conversation continued without them would offer the model tools it cannot run. One whose
  /// adding or removing got no answer that settles it is unsettled in the fork too, so the
  /// fork's own next change of it settles it. It is returned unstarted.
  ///
  /// It waits for a change of tools under way, so the router and the fork are given the same
  /// ones, and that change waits for the reply in progress and every call it made. So do not
  /// wait for this from inside one of this session's tools while its tools are changing: it
  /// waits for that call.
  Future<AgentSession> fork([ForkOptions options = const ForkOptions()]) => _oneAtATime(
    () async => AgentSession(
      await _sessions.fork(id, options),
      backend: _backend,
      sessions: _sessions,
      tools: _tools.values.toList(),
      watch: _watch,
    ).._unsettled.addAll(_unsettled),
  );

  /// Stops the session and closes the socket. Safe to call more than once, and while
  /// [start] is still opening it.
  ///
  /// Over an open socket, the router is asked to stop and given up to 5 seconds to hang up
  /// before this side closes: a socket closed straight after the frame can lose it behind a
  /// proxy, leaving the agent running with nobody on it. Any other session, one never
  /// connected, whose socket closed or whose router did not hang up in time, is stopped with a
  /// request instead, once an opening still under way is over. The opening is waited for up to
  /// 15 seconds and the request up to 30, the app's token provider included, so a provider that
  /// never answers cannot keep this from returning.
  ///
  /// Telling the router is a best effort: offline or refused, this still lets go of everything
  /// here and returns, and the router ends the session on its own timeout.
  ///
  /// What the conversation recorded and remembered is kept; [delete] takes it away.
  Future<void> close() => _closing ??= _close();

  Future<void> _close() async {
    _phase = _Phase.closing;
    _cancelRunning();
    final socket = _socket;
    var told = false;
    if (isConnected && socket != null) {
      try {
        socket.send(const CloseCommand());
        // Only a router that hung up is known to have read the frame.
        told = await _connection.stream
            .any((connection) => connection is Disconnected)
            .timeout(_routerHangsUp, onTimeout: () => false);
      } on SocketClosedException {
        // Gone before the frame left, so only a request reaches the router.
      }
    }
    // Everything here is let go of before the router is told, so a router out of reach
    // cannot keep it.
    await _hangUp();
    if (told) {
      return;
    }
    // An opening still under way is over before the stop, so it cannot start the conversation
    // again after it. An opening still waiting for its token when closed opens nothing, and
    // one past it gives up on the socket within these 15 seconds.
    await _starting?.then((_) {}, onError: (_) {}).timeout(_opening, onTimeout: () {});
    await _stopQuietly().timeout(_stopping, onTimeout: () {});
  }

  /// Closes this device's socket and leaves the session running on the router.
  ///
  /// For a conversation followed here that something else holds, such as a call's screen
  /// following a conversation a chat holds. [close] still stops it.
  Future<void> detach() {
    _phase = _Phase.closing;
    return _hangUp();
  }

  /// Deletes this conversation, stopping it if it is running: its turns and what it taught
  /// memory go with it.
  Future<void> delete() async {
    await _sessions.delete(id);
    // Deleting it stopped it, so closing it afterwards has nothing to tell the router.
    _closing ??= Future<void>.value();
    await _hangUp();
  }

  Future<void> _hangUp() async {
    _cancelRunning();
    await _socket?.close();
    await _pump?.cancel();
    _stopped(null);
  }

  /// [_stop] for a session nothing here follows any more: a failure is dropped, since there is
  /// nobody left to tell, and the router ends the session on its own timeout.
  Future<void> _stopQuietly() async {
    try {
      await _stop();
    } on Exception {
      // Offline, refused or with no token to send; see above. An error is a mistake in code,
      // so it is not dropped.
    }
  }

  /// Stops the session on the router, which may have stopped it already.
  Future<void> _stop() async {
    try {
      await _sessions.stop(id);
    } on RouterException catch (error) {
      if (error.status != 404) {
        rethrow;
      }
    }
  }

  /// Withdraws one of your tools and drops its handler. For a name whose adding or removing
  /// was never settled, the router having none by that name settles it as well as
  /// withdrawing it does. Refused with any other 4xx, the tool is left as it was.
  Future<void> _withdraw(String name) async {
    try {
      await removeSessionTool(_sessions, id, name);
    } on Object catch (error) {
      switch (error) {
        case RouterException(status: 404) when _unsettled.contains(name):
          break;
        case RouterException(status: >= 400 && < 500):
          rethrow;
        default:
          // Whether the router still offers it is unknown, so it stays answered until a later
          // add or remove of the name settles it.
          _unsettled.add(name);
          rethrow;
      }
    }
    _tools.remove(name);
    _unsettled.remove(name);
  }

  /// Runs one change of tools at a time, in the order they were asked for, and a fork between
  /// them, so the fork is given the tools the router gives it. A handler is put in place
  /// before the router is asked and taken back when it refuses, so two changes interleaved
  /// across their requests could take back what the other put in place.
  Future<T> _oneAtATime<T>(Future<T> Function() change) {
    final changed = _changingTools.then((_) => change());
    // The next change waits for this one to finish, however it finished.
    _changingTools = changed.then((_) {}, onError: (Object _) {});
    return changed;
  }

  void Function() _asked(String text) {
    final asked = _conversation.value.said(text.trim());
    final id = asked.turns.last.id;
    _conversation.value = asked;
    return () => _conversation.value = _conversation.value.withoutTurn(id);
  }

  void _watched() {
    if (!_watch) {
      throw StateError(
        'this conversation is not being watched, so there is nothing to send to: open it '
        'without watch: false, or use responses.create() and read the turn back through '
        'responses.items()',
      );
    }
  }

  SessionSocket _held() {
    _watched();
    final socket = _socket;
    if (socket == null) {
      throw StateError(
        'start() the session before talking to it: it has not started, or its last start() '
        'failed',
      );
    }
    return socket;
  }

  void _apply(AgentEvent event) {
    _conversation.value = _conversation.value.apply(event);
    if (event.toolCallState case final call?) {
      _toolCalls.value = {..._toolCalls.value, call.id: call};
    }
    switch (event.kind) {
      case AgentEventKind.toolCall:
        _answer(event.toolCall!);
      case AgentEventKind.toolCancel:
        final id = event['id'];
        if (id is String) {
          _cancelled.add(id);
          _running.remove(id)?.complete();
        }
        _approvals.value = [
          for (final request in _approvals.value)
            if (request.id != id) request,
        ];
      default:
        break;
    }
    for (final subscriber in [..._subscribers]) {
      if (subscriber.kind case final kind? when kind != event.kind) {
        continue;
      }
      if (subscriber.kind == null && subscriber.pending >= _bufferedEvents) {
        _subscribers.remove(subscriber);
        subscriber.controller
          ..addError(const FellBehindException(_bufferedEvents))
          ..close();
        continue;
      }
      subscriber.pending++;
      subscriber.controller.add(event);
    }
  }

  /// Runs a tool the model asked for, or holds the call for the person when the tool asks
  /// first.
  ///
  /// [ToolCall.run] is false when the router says another watcher runs this call.
  void _answer(ToolCall call) {
    // The request for frames is this device's only while its camera is on; otherwise a video
    // worker in the backend may own it.
    if (camera case final camera? when call.name == _cameraTool) {
      if (call.run) {
        _show(camera, call);
      }
      return;
    }
    if (!call.run) {
      return;
    }
    // Session events go to observers as well as to whoever owns the tool. A worker elsewhere
    // may own this one, and an observer must not answer it first.
    final tool = _tools[call.name];
    if (tool == null) {
      return;
    }
    // Allowed from the conversation before its arguments were known: this is the call that
    // answer was waiting for.
    final allowed = _allowedShown.remove(call.id);
    // A call this session already answered, is running or is asking about, sent again, as the
    // router does to a socket that attaches while it waits. Asking again would put a settled
    // question back in front of the person, and running it again would do what it does twice.
    if (!allowed &&
        (_answered.contains(call.id) ||
            _running.containsKey(call.id) ||
            _approvals.value.any((request) => request.id == call.id))) {
      return;
    }
    if (tool.approval case final approval? when !call.approved && !allowed) {
      _approvals.value = [..._approvals.value, ToolApprovalRequest._(call, approval, tool)];
    } else {
      _run(call, tool);
    }
  }

  /// Answers the router's request for frames with pictures [camera] takes: what they are,
  /// then the pictures, oldest first. A camera with nothing to show is said as the answer
  /// rather than as a failure, as the router's own video workers say it, so the agent can ask
  /// the person to show it again. A request the router cancels is not answered.
  void _show(CameraHandler camera, ToolCall call) {
    final arguments = call.argumentValues;
    final at = switch (arguments['at_ms']) {
      // Past what a DateTime holds is not a moment the router could have meant.
      final num ms when ms.abs() <= 8.64e15 => DateTime.fromMillisecondsSinceEpoch(ms.toInt()),
      _ => DateTime.now(),
    };
    final limit = switch (arguments['limit']) {
      // Clamped before it is made an int, which an infinite number cannot be.
      final num limit => limit.clamp(1, _mostPictures).toInt(),
      _ => 1,
    };
    _reply(call, () async {
      List<CameraPicture> pictures;
      try {
        pictures = [...await camera(at, limit)]
          ..sort((a, b) => a.capturedAt.compareTo(b.capturedAt));
      } catch (_) {
        // A camera that could not take a picture has shown nothing.
        pictures = const [];
      }
      final frames = <Map<String, Object>>[];
      for (final picture in pictures) {
        _pictures += 1;
        frames.add({
          'captured_at_ms': picture.capturedAt.millisecondsSinceEpoch,
          'frame_id': 'camera-$_pictures',
        });
      }
      final output = pictures.isEmpty
          ? const ToolOutput(text: _nothingRecent)
          : ToolOutput(
              text: jsonEncode({'clock': 'device_unix_ms', 'frames': frames, 'source': 'camera'}),
              images: [
                for (final picture in pictures)
                  AgentImage('data:image/jpeg;base64,${base64Encode(picture.jpeg)}'),
              ],
            );
      return ToolResultCommand(
        call.id,
        output: output.text,
        images: output.images,
        requestId: call.requestId,
        turnId: call.turnId,
      );
    });
  }

  /// Runs a tool and sends back what it returned.
  ///
  /// A tool that throws is answered with its error's message: the model is waiting, and can
  /// only say something useful about a tool that did not work if it is told so.
  void _run(ToolCall call, AgentTool tool) {
    // Answered by this session from here on, also once it has finished and left `_running`:
    // the same call sent again afterwards is not run again.
    _answered.add(call.id);
    // Cancelled while the person's answer to it was on its way, or asked for as the session
    // closes: nothing could send what it returns.
    if (_cancelled.contains(call.id) || _phase == _Phase.closing || _phase == _Phase.closed) {
      return;
    }
    _reply(call, () async {
      try {
        final output = await tool.run(call.argumentValues);
        return ToolResultCommand(
          call.id,
          output: output.text,
          images: output.images,
          requestId: call.requestId,
          turnId: call.turnId,
        );
      } catch (error) {
        return ToolResultCommand(
          call.id,
          error: toolFailure(error),
          requestId: call.requestId,
          turnId: call.turnId,
        );
      }
    });
  }

  /// Sends back the result [answer] comes to for [call], unless the call was cancelled or the
  /// conversation ended meanwhile.
  ///
  /// On its own, not awaited, so a slow answer holds up neither the transcript nor the
  /// `tool_cancel` that might be on its way for it. [answer] runs as the call, so
  /// `AgentTool.cancelled` tells it when the call is cancelled. [answer] does not throw.
  void _reply(ToolCall call, Future<ToolResultCommand> Function() answer) {
    final cancellation = Completer<void>();
    _running[call.id] = cancellation;
    unawaited(() async {
      final result = await runCall(cancellation, answer);
      if (_running[call.id] == cancellation) {
        _running.remove(call.id);
      }
      if (cancellation.isCompleted || _cancelled.contains(call.id) || !isConnected) {
        return;
      }
      try {
        _socket?.send(result);
      } on SocketClosedException {
        // The conversation ended while answering; there is nobody left to tell.
      }
    }());
  }

  /// Cancels every call running here: nothing could send what they return.
  void _cancelRunning() {
    for (final cancellation in _running.values) {
      cancellation.complete();
    }
    _running.clear();
  }

  void _stopped(AgentsException? failure) {
    _phase = _Phase.closed;
    if (_connection.value is Disconnected) {
      return;
    }
    _connection.value = Disconnected(failure);
    _cancelRunning();
    _conversation.value = _conversation.value.withState(ConversationState.ended);
    for (final subscriber in _subscribers) {
      subscriber.controller.close();
    }
    _subscribers.clear();
    _approvals.value = const [];
    _conversation.close();
    _connection.close();
    _approvals.close();
    _toolCalls.close();
  }
}

enum _Phase { idle, connecting, connected, closing, closed }

/// The tool the router asks for frames with. Answered by the session, never offered to the
/// model as one of the app's tools.
const _cameraTool = 'get_video_frames';

/// How long [AgentSession.close] waits for the router to hang up after asking it to stop.
const _routerHangsUp = Duration(seconds: 5);

/// How long [AgentSession.close] waits for an opening under way: as long as a socket has to
/// open.
const _opening = Duration(seconds: 15);

/// How long [AgentSession.close] waits for a stop request, its token included: as long as a
/// request has to be answered.
const _stopping = Duration(seconds: 30);

/// The most pictures one request for frames is answered with.
const _mostPictures = 8;

/// What the agent is told when the camera has shown nothing recent enough.
const _nothingRecent =
    'The camera has shown nothing in the last few seconds; ask them to point it at what they '
    'mean again.';

/// A tool call as the conversation shows it waiting for the person: the call's `ai_tool_call`
/// step on the reply, and the request and turn the reply was written for (its
/// `support_runtime`), for [AgentSession.decideShown] to answer a call this session's socket
/// was never asked.
final class ShownToolCall {
  const ShownToolCall({
    required this.id,
    required this.name,
    required this.arguments,
    required this.writtenBy,
    this.targetUserId = '',
    this.requestId = '',
    this.turnId = '',
  });

  /// The model provider's id for the call, the step's `id`.
  final String id;

  /// The tool's name, the step's `name`.
  final String name;

  /// The arguments as JSON, or null when the step keeps none, such as when they were too long.
  final String? arguments;

  /// Who wrote the message that shows the call, its author's user id. Anybody in the channel can
  /// post a step, and one they posted would run a tool here with arguments they chose, so
  /// [AgentSession.decideShown] answers only a call the agent wrote, [Session.agentId].
  final String writtenBy;

  /// Whom the call waits for, the step's `target_user_id`. Empty when the step names nobody,
  /// which is the user the conversation is with.
  final String targetUserId;

  /// The request the call is part of, `support_runtime.command_id`. Empty when the reply has
  /// none.
  final String requestId;

  /// The turn the call is part of, `support_runtime.turn_id`. Empty when the reply has none.
  final String turnId;
}

/// A call of one of your tools, waiting for the person to allow it.
final class ToolApprovalRequest {
  ToolApprovalRequest._(this.call, this.approval, this._tool);

  final ToolCall call;

  /// The question the tool asks.
  final ToolApproval approval;
  final AgentTool _tool;

  String get id => call.id;

  /// The model's own words for why it wants the call, from the argument the approval names,
  /// or the empty string.
  late final String reason = switch (approval.reasonArgument) {
    final name? => switch (call.argumentValues[name]) {
      final String text => text,
      _ => '',
    },
    null => '',
  };
}

final class _Subscriber {
  _Subscriber({this.kind});

  /// The only kind of event a handler given to `on` is sent, or null for a listener of
  /// `events`, which falling [_bufferedEvents] behind ends.
  final AgentEventKind? kind;
  final controller = StreamController<AgentEvent>();
  int pending = 0;
}
