import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:meta/meta.dart';

import 'agent_event.dart';
import 'backend.dart';
import 'command.dart';
import 'conversation.dart';
import 'device_watch.dart';
import 'equality.dart';
import 'errors.dart';
import 'live_value.dart';
import 'models.dart';
import 'recovery.dart';
import 'sessions.dart';
import 'socket.dart';
import 'tools.dart';
import 'turn_message.dart';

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

/// How long a dropped socket's waits between attempts to open it again are, and how long a
/// socket must stay open, or a question be waited on, to count.
@internal
@immutable
final class Reconnection {
  const Reconnection({
    this.firstRetry = const Duration(seconds: 1),
    this.lastRetry = const Duration(seconds: 25),
    this.steadyAfter = const Duration(seconds: 10),
    this.askAgainWithin = const Duration(minutes: 5),
    this.askingAgainLimit = const Duration(seconds: 30),
  });

  /// The wait before the second attempt; the first is at once. Each wait doubles after it.
  final Duration firstRetry;

  /// The longest wait between two attempts.
  final Duration lastRetry;

  /// How long a socket stays open before its drop starts the waits over, at once: one router
  /// healthcheck interval.
  final Duration steadyAfter;

  /// How recently a question must have been asked to be asked again once the router says it
  /// stopped answering it on its way down.
  final Duration askAgainWithin;

  /// How long closing waits for a question being asked again: as long as a request has to be
  /// answered.
  final Duration askingAgainLimit;
}

/// What a dropped socket opens again with: resumable, and with the router's healthchecks.
const _resumable = {'resumable': 'true', 'healthcheck': 'true'};

/// The code the router closes a resumable socket with when it goes down.
const _routerRestarting = 1012;

/// A live conversation, as state a UI can build from.
///
/// The state is [LiveValue]s, such as [conversation], [isConnected] and [failure], so a widget
/// rebuilds from exactly what it shows. They change in one place, the read loop below, and
/// nowhere else. Tool calls are answered in that loop too, so answering one never depends on
/// anybody listening to anything.
final class AgentSession {
  /// Creates a live session handle for [session].
  @internal
  AgentSession(
    Session session, {
    required this._backend,
    required this._sessions,
    List<AgentTool> tools = const [],
    this._watch = true,
  }) : _session = session,
       _tools = {for (final tool in tools.reversed) tool.name: tool},
       // Seeded with whether the session was opened on its call, which `joined` then follows.
       _conversation = LiveValueController(const Conversation().onCall(session.callId.isNotEmpty));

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

  final LiveValueController<Conversation> _conversation;
  final _isConnected = LiveValueController(false);
  final _failure = LiveValueController<AgentsException?>(null);
  final _approvals = LiveValueController<List<ToolApprovalRequest>>(const []);
  LiveValueController<List<TurnMessage>>? _turnMessages;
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

  /// The waits between attempts to open a dropped socket again.
  @internal
  Reconnection reconnection = const Reconnection();

  /// The cursor of the last frame read, which a socket opened again carries on after.
  String _cursor = '';

  /// The question asked through [responses] last, which a socket opened again asks after.
  _Awaiting? _awaiting;

  /// A question being asked again, which [close] waits for before it stops the session.
  Future<void>? _askingAgain;

  /// The results of calls answered here that the router has not said it settled, by call id,
  /// oldest first: sent again on a socket opened again.
  final Map<String, ToolResultCommand> _kept = {};

  /// Why the socket dropped, while it is opened again: what a command sent meanwhile fails
  /// with.
  SocketClosedException? _dropped;

  /// The attempts to open a dropped socket again, while they run.
  Future<void>? _reconnecting;

  /// Whether the router closed the socket normally, which is how it says it read a close.
  bool _hungUp = false;

  /// The wait before the next attempt, carried from one drop to the next.
  Duration _retryWait = Duration.zero;

  /// When the socket followed now opened, by [_clock].
  Duration? _openedAt;
  final _clock = Stopwatch()..start();
  final _random = Random();

  /// Completed once nothing here follows the conversation any more, closed, detached or
  /// stopped: cuts every wait short.
  final _released = Completer<void>();

  /// Completed with why the conversation stopped being followed here, once it has.
  final _stopped = Completer<AgentsException?>();

  /// What the device said of its network and the app, since the watch began.
  Recovery _recovery = Recovery();
  DeviceWatch? _deviceWatch;

  /// What the router holds this session by, which addresses it and its socket.
  String get id => session.id;

  /// Whether nothing about this session is recorded.
  bool get isIncognito => session.isIncognito;

  /// The label a person finds this conversation by, as of the last [update].
  String get title => session.title;

  /// The Stream Chat channel this conversation is kept in, or empty for a call or incognito session.
  String get conversationId => session.conversationId;

  /// The agent config's name this session was opened against.
  String get agent => session.agent;

  /// The transcript and what the agent is doing.
  LiveValue<Conversation> get conversation => _conversation;

  /// Whether the socket is carrying the conversation: false before [start], while a socket
  /// that dropped is opened again, when [failure] is still null, and once it stopped.
  LiveValue<bool> get isConnected => _isConnected;

  /// Why the socket stopped for good, or null. A conversation that ended normally has none,
  /// and nor does the socket while it is opened again.
  LiveValue<AgentsException?> get failure => _failure;

  /// Calls of tools that ask first, waiting for the person to answer with [decide], oldest
  /// first.
  LiveValue<List<ToolApprovalRequest>> get approvals => _approvals;

  /// The conversation as [TurnMessage]s, updated whenever [conversation], [approvals] or
  /// [isConnected] changes.
  LiveValue<List<TurnMessage>> get turnMessagesLive {
    final existing = _turnMessages;
    if (existing != null) return existing;
    final controller = _turnMessages = LiveValueController<List<TurnMessage>>(
      _computeTurnMessages(),
    );
    if (_stopped.isCompleted) {
      controller.close();
    }
    return controller;
  }

  /// The turns observed in this conversation so far, oldest first.
  List<Turn> get turns => _conversation.value.turns;

  /// The current conversation activity state.
  ConversationState get state => _conversation.value.state;

  /// Whether the agent is on the session's call: voice started here or on another device, and
  /// not stopped since.
  ///
  /// [session]'s `callId` says only what this device last heard from a request. Observe it as
  /// [conversation]'s [Conversation.isOnCall].
  bool get isOnCall => _conversation.value.isOnCall;

  /// Completes with why this stopped following the conversation, once it has: null for a
  /// session that ended, was closed or was let go of, or the failure of a socket that stopped
  /// for good. A `left` event is not this: the router sends one whenever the agent moves between
  /// a call and writing, and the socket stays open.
  @internal
  Future<AgentsException?> get stopped => _stopped.future;

  /// Whether this stopped following the conversation, as [stopped] says once it has.
  @internal
  bool get hasStopped => _stopped.isCompleted;

  /// Opens the socket and starts following the conversation. Calling it again, even while it
  /// is opening, opens nothing more, and after [close] it opens nothing at all.
  ///
  /// Throws a [TransportException] when the socket cannot be opened, a [StateError] for a
  /// session opened with `watch: false`, and a [ConfigurationException] for a session whose id
  /// is empty, `.` or `..`. A socket that never opened, such as one the router
  /// refused, leaves the conversation as it was, so calling this again tries again. A refused
  /// socket is dialled once more with a fresh token before this throws, since an expired token
  /// is the likeliest reason for it.
  ///
  /// A socket that drops once open is opened again by itself, carrying on after the last event
  /// it read, one gone quiet included: it asks for the router's healthchecks, and once one has
  /// come, three of their intervals with nothing read is a lost connection. It is tried, as
  /// [isConnected] shows, until it opens, the router refuses it for good, which [failure] says,
  /// or the session is closed or let go of. No attempt is made while the device has no network
  /// or the app is in the background, unless a call keeps it running, and the first after
  /// either comes back is at once. One closed normally is the session ending, and is not. A
  /// call's socket is not opened again once the router closes it on its way down, which
  /// [failure] says, nor once the call ended while it was away: each attempt looks the session
  /// up first. Whether a session is on a call is decided as its socket first opens.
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
    // Before the socket opens, so a change of user while it opens lets go of it too.
    _backend.following(this, detach);
    // Whether it is on a call is decided now: a text session moved onto one later keeps the
    // rules of one in writing, as its conversation outlives the call.
    final call = _onCall;
    // Watched from before the socket opens, so nothing the device says meanwhile is missed.
    _watchDevice();
    final Stream<AgentEvent>? events;
    try {
      events = await _open(() => _phase == _Phase.connecting, _resumable);
    } on Object {
      // Nothing was opened, so starting again may work.
      _starting = null;
      if (_phase == _Phase.connecting) {
        _phase = _Phase.idle;
        _socket = null;
        _unwatchDevice();
        _backend.left(this);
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
    _connected(events, call: call, reconnected: false);
  }

  /// Follows [events], the socket just opened, as the one carrying the conversation.
  void _connected(Stream<AgentEvent> events, {required bool call, required bool reconnected}) {
    _phase = _Phase.connected;
    _dropped = null;
    _isConnected.value = true;
    _syncTurnMessages();
    _openedAt = _clock.elapsed;
    final socket = _socket;
    late final StreamSubscription<AgentEvent> pump;
    // A socket's events end with its failure, then are done: the done says nothing more.
    var failed = false;
    pump = _pump = events.listen(
      (event) => _read(event, pump, reconnected: reconnected),
      onError: (Object error) {
        failed = true;
        _dropping(socket, error, call: call);
      },
      onDone: () {
        if (!failed && identical(_socket, socket)) {
          _hungUp = true;
          _stopFollowing(null);
        }
      },
    );
    _letGoIfAway();
  }

  /// Opens the socket with [query], or returns null when [current] says the session was closed,
  /// detached or stopped while its token was fetched.
  ///
  /// A refused upgrade is dialled once more, unless the session was closed meanwhile, with the
  /// token it sent dropped so a fresh one is asked for. A second refusal is not the token's age.
  Future<Stream<AgentEvent>?> _open(
    bool Function() current,
    Map<String, String> query, {
    bool redialled = false,
  }) async {
    // Read before the token is: a refusal is dialled again only while they are still the one
    // set.
    final sentFor = _backend.user?.id;
    final protocols = await _backend.socketProtocols();
    final uri = await _backend.socketUri('/v1/agents/sessions/${Uri.encodeComponent(id)}/events', {
      // Decisions arrive several times a second and are for somebody watching a call, not
      // for an app holding one.
      'decisions': 'false',
      ...query,
    });
    if (!current()) {
      return null;
    }
    final socket = _socket = SessionSocket(uri, protocols: protocols);
    try {
      return await socket.open();
    } on TransportException catch (error) {
      final token = protocols
          .where((p) => p.startsWith(Backend.wsAuthPrefix))
          .map((p) => p.substring(Backend.wsAuthPrefix.length))
          .firstOrNull;
      final sent = {if (token != null) 'Authorization': 'Bearer $token'};
      if (redialled ||
          error.cause is! RefusedUpgrade ||
          !current() ||
          !expireBackendToken(_backend, sent, sentFor: sentFor)) {
        rethrow;
      }
      // Commands sent while the fresh token is asked for are refused as before a start.
      _socket = null;
      return _open(current, query, redialled: true);
    }
  }

  /// Takes one event of the socket carrying the conversation. The `resumed` a first socket
  /// starts with only says where its frames start, so it is not handed on; a reconnected one's
  /// says what the socket missed.
  void _read(AgentEvent event, StreamSubscription<AgentEvent> pump, {required bool reconnected}) {
    final resumed = event.kind == AgentEventKind.resumed;
    final missedSome = event['complete'] == false;
    // A reconnected socket's `resumed` names the newest frame, and the ones the socket missed
    // follow it: its cursor is taken only when they are not coming, so a drop before they are
    // read asks for them again.
    if (event['cursor'] case final String at
        when at.isNotEmpty && (!resumed || !reconnected || missedSome)) {
      _cursor = at;
    }
    if (resumed && !reconnected) {
      return;
    }
    _apply(event);
    // Before the frames after it, which answer the question if it is asked.
    if (resumed && missedSome) {
      if (_askAgain(event) case final asking?) {
        pump.pause(asking);
      }
      unawaited(_readOnCall());
    }
  }

  /// Reads the session again after a socket resumed without some of the frames it missed, one
  /// of which may have been a `joined` saying voice stopped or started on another device, and
  /// takes from it whether the agent is on the call, unless a `joined` read since says so more
  /// lately.
  ///
  /// When it cannot be read, as with no network, it stays as it was until the next `joined`.
  Future<void> _readOnCall() async {
    if (_phase == _Phase.closing || _phase == _Phase.closed) {
      return;
    }
    final reports = _conversation.value.onCallReports;
    final Session now;
    try {
      now = await _sessions.get(id);
    } on Object {
      return;
    }
    final conversation = _conversation.value;
    _conversation.value = conversation.onCall(
      conversation.onCallAnswering(now.callId, askedAfter: reports),
    );
  }

  /// Opens the socket again after [error] dropped it, unless it ends the conversation: a
  /// close the router meant, one this SDK cannot carry on from, or a call's socket the router
  /// closed on its way down, which took the call with it, where a watch on the next router would
  /// carry the conversation on in writing.
  void _dropping(SessionSocket? socket, Object error, {required bool call}) {
    if (!identical(_socket, socket)) {
      return;
    }
    // Being closed here, which says nothing went wrong.
    if (_phase == _Phase.closing) {
      _stopFollowing(null);
      return;
    }
    if (_phase == _Phase.connected &&
        error is SocketClosedException &&
        !(call && error.code == _routerRestarting)) {
      _dropped = error;
      _reconnecting = _reconnect(call: call);
      return;
    }
    _stopFollowing(AgentsException.reporting(error));
  }

  /// Opens the socket again after the last frame read, now that it dropped without the session
  /// ending, until it opens, the router refuses it for good, which stops following the
  /// conversation, or the session is closed or let go of.
  ///
  /// The package cannot read why an upgrade was refused, so a refusal, once dialled again with a
  /// fresh token, is followed by a look at the session: the router answering that with a 4xx
  /// other than 429, or saying the session ended, is for good; anything else is tried again. A
  /// rate limit, a 5xx or no answer at all are tried again. The waits between attempts grow from
  /// [Reconnection.firstRetry] to [Reconnection.lastRetry], each cut to a random point in its
  /// second half, and carry on from one drop to the next: only a socket that stayed open
  /// [Reconnection.steadyAfter] starts them over, with the first attempt at once. No attempt is
  /// made while the device has no network or the app is in the background, unless a call keeps
  /// it running, and either coming back cuts the wait short.
  ///
  /// Meanwhile nothing is let go: readers of [events] keep reading, calls waiting for the person
  /// keep waiting, and tools running keep running, what they return sent once it is back. Every
  /// result the router has not said it settled is sent again on the socket that opens. An error
  /// from the app's token provider that is not an [Exception] stops following the session.
  Future<void> _reconnect({required bool call}) async {
    _phase = _Phase.reconnecting;
    _isConnected.value = false;
    _syncTurnMessages();
    bool current() => _phase == _Phase.reconnecting;
    // A socket that stayed open a while was working, so this starts over from no failures, at
    // once. One dropped soon after it opened is one more failure, and waits longer.
    final openedAt = _openedAt;
    if (openedAt == null || _clock.elapsed - openedAt >= reconnection.steadyAfter) {
      _retryWait = Duration.zero;
    }
    while (current()) {
      // Somewhere in the second half of the wait, so phones a restart dropped together don't
      // all ask again at the same moment.
      await _recovery.pause(_retryWait * (0.5 + _random.nextDouble() / 2), _released.future);
      // None while the network is gone or the app is in the background, unless a call keeps it
      // running: the first after either is back is at once.
      await _recovery.untilMayTry(() => _onCall, _released.future);
      if (!current()) return;
      final doubled = _retryWait * 2;
      _retryWait = doubled < reconnection.firstRetry
          ? reconnection.firstRetry
          : doubled > reconnection.lastRetry
          ? reconnection.lastRetry
          : doubled;
      // A call that ended while its socket was away, as when the agent left it, is followed no
      // further: a watch would carry the conversation on in writing.
      if (call && !await _stillGoing()) return;
      if (!current()) return;
      final Stream<AgentEvent>? events;
      try {
        events = await _open(current, _resuming());
      } on TransportException catch (error) {
        if (error.cause is RefusedUpgrade && !await _stillGoing()) return;
        continue;
      } on ConfigurationException catch (error) {
        // Nobody to act for any more, as after signing out: no attempt would get through.
        _gaveUp(error);
        return;
      } on Exception {
        // No token to be had, such as with no network: tried again.
        continue;
      } on Object catch (error) {
        // An error, rather than an exception, from the app's token provider is a mistake no
        // later attempt gets past.
        _gaveUp(AgentsException.reporting(error));
        return;
      }
      if (events == null) return;
      if (!current()) {
        await _socket?.close();
        return;
      }
      final again = [..._kept.values];
      _connected(events, call: call, reconnected: true);
      again.forEach(_send);
      return;
    }
  }

  /// Looks the session up, and says whether to go on trying: not when the router refuses the
  /// look-up for good, nor when the session ended, both of which stop following it.
  Future<bool> _stillGoing() async {
    final Session now;
    try {
      now = await _sessions.get(id);
    } on RouterException catch (error) {
      // Who is asking or what the session is, which the router would say again.
      if (error.status >= 400 && error.status < 500 && error.status != 429) {
        _gaveUp(error);
        return false;
      }
      return true;
    } on ConfigurationException catch (error) {
      _gaveUp(error);
      return false;
    } on Exception {
      return true;
    } on Object catch (error) {
      // An error from the app's token provider, which no later look-up gets past.
      _gaveUp(AgentsException.reporting(error));
      return false;
    }
    if (now.state == SessionState.ended) {
      if (_phase == _Phase.reconnecting) _stopFollowing(null);
      return false;
    }
    return true;
  }

  /// Stops following the conversation over [error], unless it was closed or let go of
  /// meanwhile.
  void _gaveUp(AgentsException error) {
    if (_phase == _Phase.reconnecting) _stopFollowing(error);
  }

  /// What the socket is opened again with: after the last frame read, asking after the question
  /// waited on.
  Map<String, String> _resuming() => {
    ..._resumable,
    if (_cursor.isNotEmpty) 'cursor': _cursor,
    if (_awaiting case final awaiting?) 'request_id': awaiting.requestId,
  };

  /// Whether the session is on a call now, which keeps the app running in the background.
  bool get _onCall => session.callId.isNotEmpty;

  /// Watches the device's network and the app's state for this session, from before the socket
  /// opens.
  void _watchDevice() {
    if (_deviceWatch != null) return;
    // Afresh for each watch: what an earlier one heard, such as the app going away, may have
    // changed unheard since.
    _recovery = Recovery();
    final watch = _deviceWatch = DeviceWatch(_recovery, onCall: () => _onCall, lost: _lost);
    watch.start();
  }

  void _unwatchDevice() {
    _deviceWatch?.stop();
    _deviceWatch = null;
  }

  /// Lets the socket go as lost, as the device's network or the app's state says it can carry
  /// nothing more, so that it is opened again once one could get through. Only a socket
  /// carrying the conversation now: one being opened is left to that.
  void _lost(String reason) {
    if (_phase == _Phase.connected) _socket?.drop(reason);
  }

  /// Lets go of a socket that just opened when the app went to the background while it was
  /// opening and its grace period there is over: nothing would read it. It is opened again once
  /// the app is back.
  void _letGoIfAway() {
    if (_recovery.letsGoOnOpening(onCall: _onCall)) _lost('the app is in the background');
  }

  /// Asks the question waited on once more when [resumed] says the router stopped answering it
  /// on its way down, which it never answers again, under a request id of its own, and returns
  /// the asking. Asked once: one interrupted again is left as the router left it, and so is one
  /// asked too long ago to be waited on still. [conversation] does not show it again; a
  /// conversation kept in Stream Chat shows the person's message once more, as the router writes
  /// one for each request.
  Future<void>? _askAgain(AgentEvent resumed) {
    final receipt = resumed['command'];
    final waited = _awaiting;
    final again = waited?.again;
    if (receipt is! Map ||
        waited == null ||
        again == null ||
        receipt['state'] != 'interrupted' ||
        receipt['request_id'] != waited.requestId ||
        DateTime.now().difference(waited.at) >= reconnection.askAgainWithin ||
        _phase != _Phase.connected) {
      return null;
    }
    final (:requestId, :sent) = again();
    _awaiting = (requestId: requestId, at: DateTime.now(), again: null);
    // Asked on nobody's behalf, so nobody to throw to: if it fails, the reply stays as the
    // router left it, interrupted, which the transcript shows.
    final asking = _askingAgain = sent.then((_) {}, onError: (Object _) {});
    return asking.whenComplete(() => _askingAgain = null);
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
    if (_stopped.isCompleted) {
      subscriber.close();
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

  /// Abandons the reply in flight.
  ///
  /// With [requestId], the `request_id` a reply answers (as `command_accepted` and its tool
  /// calls carry it), only that reply is abandoned and the router reports `command_stopped`.
  /// An id the router does not know, or any id on a conversation that keeps no commands,
  /// comes back as an `error` event. While a socket that dropped is opened again, this throws the
  /// [SocketClosedException] it dropped with.
  void interrupt({String requestId = ''}) => _held().send(InterruptCommand(requestId: requestId));

  /// Answers a call waiting in [approvals].
  ///
  /// Allowed, the tool runs and its result goes back as it would have. Declined, it never
  /// runs: the model is told the person declined, and the call's step shows [summary]. A call
  /// that is not waiting is left alone, so answering twice does nothing; one the conversation
  /// shows waiting that this session was never asked is answered with [decideShown]. If the
  /// answer cannot be sent, such as while a socket that dropped is opened again, this throws the
  /// [SocketClosedException] it dropped with and the call goes on waiting.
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
    _syncTurnMessages();
    if (allowed) {
      _run(call, request._tool);
    } else {
      _deliver(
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
  /// [Backend.user] is refused with a [ConfigurationException], and nothing is sent or run. On
  /// a session that names no agent no reply is the agent's, so every call is refused there, in
  /// the same way.
  void decideShown(ShownToolCall call, {required bool allowed, String summary = ''}) {
    if (session.agentId.isEmpty) {
      throw const ConfigurationException(
        'this session names no agent, so no tool call shown in the conversation is known to be '
        'the agent\'s',
      );
    }
    if (call.writtenBy != session.agentId) {
      throw ConfigurationException(
        'tool call ${call.id} is shown on a message ${call.writtenBy} wrote, not on the agent\'s '
        'reply: only the agent asks for a tool',
      );
    }
    if (call.targetUserId.isNotEmpty && call.targetUserId != _backend.user?.id) {
      throw ConfigurationException(
        'tool call ${call.id} waits for ${call.targetUserId}, whose it is to answer, not '
        '${_backend.user?.id ?? 'no user'}',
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
      _deliver(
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

  /// Gives the agent one more of your tools while the conversation runs.
  ///
  /// Equivalent to calling [addTools] with a single-element list.
  Future<void> addTool(AgentTool tool) => addTools([tool]);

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
  Future<Session> startVoice() async {
    final reports = _conversation.value.onCallReports;
    return _took(await _sessions.startVoice(id), askedAfter: reports);
  }

  /// Takes the agent off this session's call; the conversation goes on in writing.
  Future<Session> stopVoice() async {
    final reports = _conversation.value.onCallReports;
    return _took(await _sessions.stopVoice(id), askedAfter: reports);
  }

  /// Renames, relabels, pins or unpins this conversation, and returns [session] as it now is.
  ///
  /// A field left null is left as it is. [custom] replaces the labels whole, and an empty map
  /// clears them. [pinned] true pins it and false unpins it.
  Future<Session> update({
    String? title,
    String? description,
    Map<String, Object?>? custom,
    bool? pinned,
  }) async {
    final reports = _conversation.value.onCallReports;
    final answer = await _sessions.update(
      id,
      title: title,
      description: description,
      custom: custom,
      pinned: pinned,
    );
    return _took(answer, askedAfter: reports);
  }

  /// Holds [answer], the session as the router answered a request sent when the socket had said
  /// [askedAfter] times whether the agent is on the call, and what it says of the call, unless a
  /// `joined` read since says so more lately.
  Session _took(Session answer, {required int askedAfter}) {
    _session = answer;
    final conversation = _conversation.value;
    _conversation.value = conversation.onCall(
      conversation.onCallAnswering(answer.callId, askedAfter: askedAfter),
    );
    return answer;
  }

  /// Pins this conversation, and returns [session] as it now is, with [Session.pinnedAt] set.
  Future<Session> pin() => update(pinned: true);

  /// Unpins this conversation, and returns [session] as it now is.
  Future<Session> unpin() => update(pinned: false);

  /// Continues this conversation as a new session held in writing, leaving this one as it was.
  ///
  /// The router offers the fork the tools this session has now, but nothing here answers their
  /// calls until the fork is followed with [Sessions.attach], passing those tools. Forking an
  /// incognito session is refused, since nothing was recorded to fork from.
  Future<Session> fork([ForkOptions options = const ForkOptions()]) => _sessions.fork(id, options);

  /// Stops the session and closes the socket. Safe to call more than once, and while
  /// [start] is still opening it.
  ///
  /// Over an open socket, the router is asked to stop and given up to 5 seconds to hang up
  /// before this side closes: a socket closed straight after the frame can lose it behind a
  /// proxy, and one whose network went without a word never delivers it, leaving the agent
  /// running with nobody on it. Any other session, one never connected, being opened again,
  /// whose socket closed or whose router did not hang up in time, is stopped with a request
  /// instead, once an opening still under way is over. The opening is waited for up to 15
  /// seconds and the request up to 30, the app's token provider included, so a provider that
  /// never answers cannot keep this from returning. A question being asked again, once the
  /// router said it stopped answering it on its way down, is over first, since the router
  /// carries an ended conversation on when it is asked something.
  ///
  /// Telling the router is a best effort: offline or refused, this still lets go of everything
  /// here and returns, and the router ends the session on its own timeout.
  ///
  /// What the conversation recorded and remembered is kept; [delete] takes it away.
  Future<void> close() => _closing ??= _close();

  Future<void> _close() async {
    final was = _phase;
    _phase = _Phase.closing;
    _cancelRunning();
    await _askingAgain?.timeout(reconnection.askingAgainLimit, onTimeout: () {});
    // Reading waits for a question being asked again; closing reads on, to hear the router hang up.
    if (_pump case final pump? when pump.isPaused) pump.resume();
    final socket = _socket;
    var told = false;
    if (was == _Phase.connected && socket != null) {
      try {
        socket.send(const CloseCommand());
        // Only a router that hung up is known to have read the frame: a socket that dropped
        // meanwhile may have lost it.
        told = await _stopped.future
            .then((_) => _hungUp)
            .timeout(routerHangsUpTimeout, onTimeout: () => false);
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
    // An opening still under way, the first or one after a drop, is over before the stop, so it
    // cannot start the conversation again after it. An opening still waiting for its token when
    // closed opens nothing, and one past it gives up on the socket within these 15 seconds.
    await Future.wait([
      for (final opening in [_starting, _reconnecting])
        if (opening != null) opening.then((_) {}, onError: (_) {}),
    ]).timeout(_opening, onTimeout: () => const []);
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
    _phase = _Phase.closing;
    await _hangUp();
  }

  Future<void> _hangUp() async {
    _cancelRunning();
    _release();
    await _socket?.close();
    await _pump?.cancel();
    _stopFollowing(null);
  }

  /// Cuts every wait short and stops watching the device: nothing here follows the
  /// conversation any more.
  void _release() {
    if (!_released.isCompleted) _released.complete();
    _unwatchDevice();
    _backend.left(this);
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
      await _sessions.close(id);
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

  /// Runs one change of tools at a time, in the order they were asked for. A handler is put in
  /// place before the router is asked and taken back when it refuses, so two changes interleaved
  /// across their requests could take back what the other put in place.
  Future<T> _oneAtATime<T>(Future<T> Function() change) {
    final changed = _changingTools.then((_) => change());
    // The next change waits for this one to finish, however it finished.
    _changingTools = changed.then((_) {}, onError: (Object _) {});
    return changed;
  }

  void Function() _asked(String text, String requestId, AskAgain again) {
    _awaiting = (requestId: requestId, at: DateTime.now(), again: again);
    final trimmed = text.trim();
    if (trimmed.isEmpty) return () {};
    final asked = _conversation.value.said(trimmed);
    final id = asked.turns.last.id;
    _conversation.value = asked;
    _syncTurnMessages();
    return () {
      _conversation.value = _conversation.value.withoutTurn(id);
      _syncTurnMessages();
    };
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

  /// The socket carrying the conversation. While a socket that dropped is opened again, a
  /// command fails with why it went, as one sent on it would.
  SessionSocket _held() {
    _watched();
    if (_phase == _Phase.reconnecting) {
      throw _dropped ?? const SocketClosedException(0, 'the socket is not open');
    }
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
    if (event.kind == AgentEventKind.resumed && event['complete'] == false) {
      // The router may have restarted, and then has none of the calls these ask about: allowing
      // one would run it for nothing. The ones it still waits on it asks about again after this,
      // and they wait here again. Nor would it take a result sent again: those resent on opening
      // are answered `tool_result_ignored`, and none is kept for the next drop.
      _approvals.value = const [];
      _kept.clear();
    }
    _conversation.value = _conversation.value.apply(event);
    switch (event.kind) {
      case AgentEventKind.toolCall:
        _answer(event.toolCall!);
      case AgentEventKind.toolCallFinished:
        if (event.toolCallState case final call?) _kept.remove(call.id);
      case AgentEventKind.toolRan:
        _kept.remove(event['tool_call_id']);
      case AgentEventKind.toolCancel:
        final id = event['id'];
        if (id is String) {
          _cancelled.add(id);
          _running.remove(id)?.complete();
          _kept.remove(id);
        }
        _approvals.value = [
          for (final request in _approvals.value)
            if (request.id != id) request,
        ];
      default:
        break;
    }
    _syncTurnMessages();
    for (final subscriber in [..._subscribers]) {
      if (subscriber.kind case final kind? when kind != event.kind) {
        continue;
      }
      if (subscriber.kind == null && subscriber.pending >= _bufferedEvents) {
        _subscribers.remove(subscriber);
        subscriber.controller.addError(const FellBehindException(_bufferedEvents));
        subscriber.close();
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
          error: toolFailure(error, call: call, onToolError: _backend.onToolError),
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
      if (cancellation.isCompleted || _cancelled.contains(call.id)) {
        return;
      }
      _deliver(result);
    }());
  }

  /// Cancels every call running here: nothing could send what they return.
  void _cancelRunning() {
    for (final cancellation in _running.values) {
      cancellation.complete();
    }
    _running.clear();
  }

  /// Sends a call's result, and keeps it until the router says the call settled: sent while the
  /// socket is opened again, or on one that was dropping, it goes on the socket that carries
  /// on. Once the conversation stopped being followed here there is nobody left to tell.
  void _deliver(ToolResultCommand result) {
    // Closing, the router may still read it until it hangs up.
    if (_phase == _Phase.closing) {
      return _send(result);
    }
    if (_phase != _Phase.connected && _phase != _Phase.reconnecting) {
      return;
    }
    _kept
      ..remove(result.toolCallId)
      ..[result.toolCallId] = result;
    if (_kept.length > _bufferedEvents) {
      _kept.remove(_kept.keys.first);
    }
    // Sent with the others kept once the socket carries on.
    if (_phase == _Phase.connected) {
      _send(result);
    }
  }

  /// Sends a kept result on the socket as it is now. Not sent, it goes on the socket that
  /// carries on.
  void _send(ToolResultCommand result) {
    try {
      _socket?.send(result);
    } on SocketClosedException {
      // Not sent, which the socket's own end says more of.
    }
  }

  /// Stops following the conversation, over [failure] or without one: for good, unlike a drop
  /// the socket is opened again after.
  void _stopFollowing(AgentsException? failure) {
    _phase = _Phase.closed;
    _release();
    if (_stopped.isCompleted) {
      return;
    }
    _stopped.complete(failure);
    _cancelRunning();
    _kept.clear();
    _failure.value = failure;
    _isConnected.value = false;
    _conversation.value = _conversation.value.withState(ConversationState.ended);
    for (final subscriber in _subscribers) {
      subscriber.close();
    }
    _subscribers.clear();
    _approvals.value = const [];
    _syncTurnMessages();
    _conversation.close();
    _isConnected.close();
    _failure.close();
    _approvals.close();
    _turnMessages?.close();
  }

  List<TurnMessage> _computeTurnMessages() => TurnMessage.messages(
    _conversation.value,
    approvals: _approvals.value,
    userId: _backend.user?.id ?? '',
    isConnected: _isConnected.value,
  );

  void _syncTurnMessages() {
    final controller = _turnMessages;
    if (controller == null) return;
    final next = _computeTurnMessages();
    if (!_sameTurnMessages(controller.value, next)) {
      controller.value = next;
    }
  }
}

bool _sameTurnMessages(List<TurnMessage> a, List<TurnMessage> b) {
  if (identical(a, b)) return true;
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}

enum _Phase { idle, connecting, connected, reconnecting, closing, closed }

/// The question asked through [AgentSession.responses] last: its request id, when it was asked,
/// and how to ask it once more, which is null once it was.
typedef _Awaiting = ({String requestId, DateTime at, AskAgain? again});

/// The tool the router asks for frames with. Answered by the session, never offered to the
/// model as one of the app's tools.
const _cameraTool = 'get_video_frames';

/// How long [AgentSession.close] waits for the router to hang up after asking it to stop.
@visibleForTesting
Duration routerHangsUpTimeout = const Duration(seconds: 5);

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
@immutable
final class ShownToolCall {
  /// Creates a reference to a tool call shown awaiting approval in a channel message.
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

  List<Object?> get _props => [id, name, arguments, writtenBy, targetUserId, requestId, turnId];

  @override
  bool operator ==(Object other) =>
      identical(this, other) || (other is ShownToolCall && deepEquals(_props, other._props));

  @override
  int get hashCode => deepHash(_props);

  @override
  String toString() =>
      'ShownToolCall(id: $id, name: $name, writtenBy: $writtenBy, targetUserId: $targetUserId, '
      'requestId: $requestId, turnId: $turnId)';
}

/// A call of one of your tools, waiting for the person to allow it.
@immutable
final class ToolApprovalRequest {
  ToolApprovalRequest._(this.call, this.approval, this._tool);

  /// Creates a [ToolApprovalRequest] for widget previews, demos, and tests with zero network I/O.
  ToolApprovalRequest.preview({required this.call, required this.approval})
    : _tool = AgentTool(name: call.name, description: '', run: (_) async => '');

  /// The pending tool call awaiting user approval.
  final ToolCall call;

  /// The question the tool asks.
  final ToolApproval approval;
  final AgentTool _tool;

  /// The identifier of [call].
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

  void close() => unawaited(controller.close());
}
