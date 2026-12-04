import 'dart:async';

import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;
import 'package:stream_agents/src/core/core.dart';

import 'call_phase.dart';
import 'camera_jpeg.dart';
import 'camera_shots.dart';
import 'connect_options.dart';
import 'voice_agent_state.dart';

const _kind = 'video';

/// The app's own Stream Video client.
extension VideoClients on StreamAgents {
  /// Hands over the app's own Stream Video client, so every call is joined on it.
  ///
  /// It is kept whoever [setUser] names next. It must be connected as the user [setUser]
  /// names, and [disconnect] leaves it alone.
  void useVideo(video.StreamVideo client) => backend.give(_kind, client);
}

/// This device's side of a spoken conversation.
///
/// The call it is on, whether its microphone is muted and its camera on, and why the last join
/// or change failed.
final class VoiceState {
  const VoiceState({this.call, this.isMuted = false, this.isCameraEnabled = false, this.failure});

  /// The Stream call this device is on, once it has joined.
  final video.Call? call;
  final bool isMuted;
  final bool isCameraEnabled;

  /// Why the last join or change failed, or why the session stopped under the joined call, or
  /// null once a join or change has worked. A join or change that worked keeps a dropped
  /// socket's failure, which is still true.
  ///
  /// Kept rather than thrown, so a join that nobody awaits still reports why it failed. A
  /// session that ended normally while the call was joined leaves the call, and this is a
  /// [StateError] saying so. One whose socket dropped keeps the call, since the agent may still
  /// be on it, and this is the session's [AgentSession.failure].
  final Object? failure;

  bool get isJoined => call != null;

  VoiceState _with({
    video.Call? call,
    bool? isMuted,
    bool? isCameraEnabled,
    Object? failure = _keep,
  }) => VoiceState(
    call: call ?? this.call,
    isMuted: isMuted ?? this.isMuted,
    isCameraEnabled: isCameraEnabled ?? this.isCameraEnabled,
    failure: identical(failure, _keep) ? this.failure : failure,
  );
}

/// Leaves [VoiceState.failure] as it is, where null clears it.
const _keep = Object();

/// Joining or changing the call failed; [message] is what Stream Video said.
final class CallFailure implements Exception {
  const CallFailure(this.message);

  final String message;

  @override
  String toString() => message;
}

/// A spoken conversation: the agent on a call, and this device on the same call.
///
/// Two things happen, in this order, and the order matters:
///
/// 1. The router starts a session, which puts the agent on the session's own call,
///    `agent:<session id>`.
/// 2. Stream Video joins it with the agents' key, user and token, and audio starts flowing.
///
/// The transcript comes over the session socket rather than out of the call, so what is said
/// is readable even before anybody is listening to it. That is [session], the same
/// [AgentSession] a text conversation uses.
final class VoiceSession {
  VoiceSession._(this.session, {required this._createdLocally});

  /// Starts an agent on a new session's call and prepares to join it, so a person tapping
  /// "talk to the agent" needs no id from anywhere.
  static Future<VoiceSession> start(
    StreamAgents agents, {
    String? agent,
    SessionOptions options = const SessionOptions(),
  }) async {
    final session = await (agent == null
        ? agents.voice(options)
        : agents.agent(agent).voice(options));
    return VoiceSession._(session, createdLocally: true);
  }

  /// Joins a call an agent is already on, without creating a session.
  ///
  /// [sessionId] is the id the router holds the session by. A session this user did not open
  /// is not found, since reading one is reading a conversation.
  static Future<VoiceSession> attach(
    StreamAgents agents,
    String sessionId, {
    List<AgentTool> tools = const [],
  }) async => VoiceSession._(await agents.attach(sessionId, tools: tools), createdLocally: false);

  /// The conversation: the transcript, and what the agent is doing.
  final AgentSession session;

  /// True when this device called [start]. Leaving closes only a session this device owns.
  final bool _createdLocally;
  final _state = LiveValueController(const VoiceState());

  /// Whether the call is being joined, is joined or was left, which says what a join, a leave
  /// and a change arriving at each other's awaits may do.
  CallPhase _phase = const CallPhase();

  /// Follows [session] while the call is joined, to hang up when it ends.
  StreamSubscription<Connection>? _following;

  /// Why the call was left when [session] ended under it, which a later join says again.
  StateError? _hungUp;
  late final _shots = CameraShots(_shot, cameraJpeg);

  LiveValue<VoiceState> get state => _state;
  video.Call? get call => _state.value.call;

  /// What the agent is doing on the call, for Stream Chat's `AIVoiceGlowView` or
  /// `AIVoiceWaveView`.
  ///
  /// Connecting until this device has joined, then speaking or listening as the call's active
  /// speakers say, and between turns thinking while the session works on a reply. Speaking comes
  /// from the call, since a reply is written before it is spoken. Idle once this device has left
  /// the call, a join failed, or the session's socket dropped.
  LiveValue<AIVoiceAgentState> get agentState {
    if (_agentFollowing.isEmpty && _phase.step != CallStep.ended) _followAgent();
    return _agentState;
  }

  late final _agentState = LiveValueController(_agentNow());

  /// What [agentState] follows, from its first read until the call is left.
  final _agentFollowing = <StreamSubscription<Object?>>[];

  /// The joined call's own state, which says who is speaking on it.
  StreamSubscription<Object?>? _speakers;
  video.Call? _heard;

  /// Joins the call from this device.
  ///
  /// The agent is already there: it joined when the session was created. The microphone is
  /// on unless [setMuted] turned it off before, and the speaker is the loudspeaker; the camera
  /// is off unless [camera] is true, and starts on the back lens, since what an agent is shown
  /// is whatever the caller points at. Both are join settings rather than changed afterwards,
  /// so no front-facing frame is ever published. While the camera is on, the agent can look
  /// through it, as [setCameraEnabled] says.
  ///
  /// It joins on the client handed over with `useVideo`, or else on one built from the
  /// agents' key, user and token, which every voice session then shares. Without a key there is
  /// nothing to join with, which is an [ArgumentError]. No user set is a [StateError], as is a
  /// client connected as somebody other than the user `setUser` named: the call is not theirs.
  /// So is a built client disconnected while it opens, by signing out, another user or
  /// [StreamAgents.disconnect].
  ///
  /// A join while one is under way, or once joined, does nothing. After [leave] or [end] it
  /// joins nothing and sets [VoiceState.failure] to a [StateError]; start or attach a new
  /// voice session instead. Leaving while a join is under way wins: the call it joined is left
  /// again. A join that failed can be tried again. Once [session] has ended it joins nothing,
  /// and sets [VoiceState.failure] to a [StateError] saying so.
  Future<void> join({bool camera = false}) async {
    final next = _phase.join();
    if (next == null) {
      if (_phase.step == CallStep.leaving || _phase.step == CallStep.ended) {
        _state.value = _state.value._with(
          failure:
              _hungUp ??
              StateError(
                'this voice session has left its call; start or attach a voice session again',
              ),
        );
      }
      return;
    }
    if (_sessionEnded) {
      _state.value = _state.value._with(failure: _ended());
      return;
    }
    _phase = next;
    final generation = next.generation;
    Object? error;
    video.Call? dialed;
    video.Call? published;
    var joinedMuted = false;
    try {
      final joined = (await _client()).makeCall(
        callType: video.StreamCallType.fromString(session.session.callType),
        id: session.session.callId,
      );
      if (!_phase.isCurrent(generation)) {
        return;
      }
      if (_sessionEnded) {
        error = _ended();
        return;
      }
      dialed = joined;
      joinedMuted = _state.value.isMuted;
      // `join` creates the call too: which of the agent and this device arrives first is a
      // race.
      final result = await joined.join(
        connectOptions: connectOptions(muted: joinedMuted, camera: camera),
      );
      if (result case video.Failure(error: final failure)) {
        error = CallFailure(failure.message);
        return;
      }
      final on = _phase.joined(generation);
      if (on == null) {
        return;
      }
      _phase = on;
      _state.value = _state.value._with(
        call: joined,
        isCameraEnabled: camera,
        failure: session.failure,
      );
      _following = session.connection.stream.listen(_hangUpWhenEnded);
      published = joined;
      if (camera) {
        _look(joined);
      }
    } on Exception catch (exception) {
      error = exception;
    } finally {
      // Joined but not published, because it threw, failed or lost to a leave: left again
      // rather than kept open with its microphone on and nobody to hang it up.
      // Before the phase lets a join be tried again, so a retry is not dialled while this
      // call is still being left. One whose leave threw is reported, unless the join already
      // failed for a reason of its own.
      if (dialed != null && !identical(dialed, published)) {
        try {
          await dialed.leave();
        } on Exception catch (exception) {
          error ??= exception;
        }
      }
      // A join a leave overtook reports nothing: leaving is what was asked for.
      if (_phase.failed(generation) case final idle?) {
        _phase = idle;
        if (error != null) {
          _state.value = _state.value._with(failure: error);
        }
      }
    }
    // Muted or unmuted while the call was being joined, which [setMuted] could only remember:
    // the call ends as the last word on it said, or shows what it joined with when that fails.
    if (published != null && _state.value.isMuted != joinedMuted) {
      try {
        await _setMicrophone(published, muted: _state.value.isMuted, failedShows: joinedMuted);
      } on Exception catch (exception) {
        if (identical(call, published)) {
          _state.value = _state.value._with(isMuted: joinedMuted, failure: exception);
        }
      }
    }
  }

  /// Whether [session] ended normally, so there is no conversation left to join.
  bool get _sessionEnded => session.connection.value is Disconnected && session.failure == null;

  /// Turns this device's microphone on or off. The agent stays on the call either way.
  ///
  /// Before the call is joined it says how to join: muted, the microphone is never turned on.
  /// While the call is being joined, the join ends as the last word on it said.
  Future<void> setMuted(bool muted) async {
    final call = this.call;
    if (call == null) {
      _state.value = _state.value._with(isMuted: muted);
      return;
    }
    await _setMicrophone(call, muted: muted);
  }

  /// Turns this device's camera on or off. Turning it back on keeps the back lens.
  ///
  /// While it is on, the agent can look through it: when its vision skill asks, [session]
  /// answers with pictures the camera takes then. Nothing is taken until it asks.
  Future<void> setCameraEnabled(bool enabled) async {
    final call = this.call;
    if (call == null) {
      return;
    }
    // Stopped before Stream Video turns the camera off, not after: a look under way would
    // otherwise find the camera off first and hand the agent what it had already taken.
    final wasLooking = !enabled && _state.value.isCameraEnabled;
    if (!enabled) {
      _stopLooking();
    }
    final result = await call.setCameraEnabled(
      enabled: enabled,
      constraints: const video.CameraConstraints(facingMode: video.FacingMode.environment),
    );
    if (!identical(this.call, call)) {
      return;
    }
    if (_failed(result)) {
      // The camera is still on, so the agent can still look through it.
      if (wasLooking) {
        _look(call);
      }
      return;
    }
    _state.value = _state.value._with(isCameraEnabled: enabled, failure: session.failure);
    if (enabled) {
      _look(call);
    }
  }

  /// Leaves this device's call.
  ///
  /// Closes the router session only if this device started it; an attached device navigating
  /// away leaves it running and closes only its own socket. The Video client stays connected
  /// for the next call, until the user signs out or changes, or [StreamAgents.disconnect].
  Future<void> leave() => _leave(closeSession: _createdLocally);

  /// Hangs up: leaves the call and ends the agent session, whoever started it.
  Future<void> end() => _leave(closeSession: true);

  /// Hangs up when [session] stops following the conversation under the joined call.
  ///
  /// Ended normally, such as closed from another screen or ended by the router, the
  /// conversation is over and so is the call: it is left, and [VoiceState.failure] says why. A
  /// socket that dropped is not proof of that, since the router may still hold the call with
  /// the agent on it, so the call is kept and only the failure is shown. The agent moving
  /// between the call and writing sends a `left` that ends the conversation's state but not
  /// the socket, and is not this.
  void _hangUpWhenEnded(Connection connection) {
    if (connection case Disconnected(:final failure)) {
      if (failure != null) {
        _state.value = _state.value._with(failure: failure);
        return;
      }
      final ended = _hungUp = _ended();
      // Nobody awaits this leave, so a call whose leave threw says so here.
      unawaited(
        _leave(closeSession: false, because: ended).catchError((Object error) {
          _state.value = _state.value._with(failure: error);
        }),
      );
    }
  }

  void _followAgent() {
    _agentFollowing
      ..add(_state.stream.listen((_) => _agentChanged()))
      ..add(session.conversation.stream.listen((_) => _agentChanged()))
      ..add(session.connection.stream.listen((_) => _agentChanged()));
  }

  void _agentChanged() {
    final call = this.call;
    if (!identical(call, _heard)) {
      unawaited(_speakers?.cancel());
      _heard = call;
      _speakers = call?.state.valueStream.listen((_) => _agentChanged());
    }
    _agentState.value = _agentNow();
    if (_phase.step == CallStep.ended) {
      // Left for good: a voice session joins no call again.
      for (final subscription in [..._agentFollowing, ?_speakers]) {
        unawaited(subscription.cancel());
      }
      _agentFollowing.clear();
      _speakers = null;
      _heard = null;
    }
  }

  AIVoiceAgentState _agentNow() {
    final state = _state.value;
    final step = _phase.step;
    return voiceAgentState(
      over:
          step == CallStep.leaving ||
          step == CallStep.ended ||
          session.failure != null ||
          (state.failure != null && state.call == null),
      joined: state.call != null,
      speakers: [
        for (final speaker
            in state.call?.state.value.activeSpeakers ?? const <video.CallParticipantState>[])
          speaker.isLocal,
      ],
      state: session.state,
    );
  }

  StateError _ended() =>
      StateError('this session has ended; start or attach a voice session again');

  Future<void> _leave({required bool closeSession, Object? because}) async {
    // A leave of its own is not the session ending under the call.
    unawaited(_following?.cancel());
    _following = null;
    _phase = _phase.leave();
    _stopLooking();
    final call = this.call;
    _state.value = VoiceState(failure: because ?? _state.value.failure);
    try {
      if (call != null) {
        await call.leave();
      }
    } finally {
      // Even when the call's leave threw: the session is let go of either way.
      _phase = _phase.left();
      if (_agentFollowing.isNotEmpty) _agentChanged();
      if (closeSession) {
        await session.close();
      } else {
        await session.detach();
      }
    }
  }

  /// Turns [call]'s microphone off when [muted], or on.
  ///
  /// Failing, it shows [failedShows] as [VoiceState.isMuted] when given, which is what the call
  /// still has.
  Future<void> _setMicrophone(video.Call call, {required bool muted, bool? failedShows}) async {
    final result = await call.setMicrophoneEnabled(enabled: !muted);
    if (!identical(this.call, call)) {
      // Left while unmuting: turn the microphone back off on the call it left.
      if (!muted && result is! video.Failure) {
        await call.setMicrophoneEnabled(enabled: false);
      }
      return;
    }
    if (_failed(result)) {
      _state.value = _state.value._with(isMuted: failedShows);
      return;
    }
    _state.value = _state.value._with(isMuted: muted, failure: session.failure);
  }

  Future<video.StreamVideo> _client() async {
    final backend = session.backend;
    final client = await backend.shared<video.StreamVideo>(
      _kind,
      // `create` rather than the singleton constructor: a library installing Stream Video's
      // singleton would collide with a host that has its own.
      open: (credentials) async {
        final renew = backend.streamTokenRenewer(credentials.token);
        return video.StreamVideo.create(
          credentials.apiKey,
          user: video.User.regular(
            userId: credentials.user.id,
            name: credentials.user.name,
            image: credentials.user.image,
          ),
          userToken: credentials.token,
          // Asked when the token expires, which it does an hour in. Asking the agents' token
          // provider again is what keeps a long call from dropping.
          tokenLoader: (_) => renew(),
        );
      },
      disconnect: (client) => client.dispose(),
    );
    final user = backend.user;
    // With nobody set, the client is still the last user's, who signed out.
    if (client.currentUser.id != user?.id) {
      throw StateError(
        'the video client is connected as ${client.currentUser.id} but '
        '${user == null ? 'no user is set' : 'setUser named ${user.id}'}: connect it as the '
        'user setUser names, or the call is somebody else\'s',
      );
    }
    return client;
  }

  /// Lets [session] answer the agent with pictures from the call's camera.
  ///
  /// A call left while its camera was being turned on is not looked through.
  void _look(video.Call call) {
    if (!identical(this.call, call)) {
      return;
    }
    // ignore: invalid_use_of_internal_member
    session.camera = _shots.look;
  }

  void _stopLooking() {
    _shots.stop();
    // ignore: invalid_use_of_internal_member
    session.camera = null;
  }

  /// The picture to take with the call's camera now, or null when it is not sending video.
  CameraShot? _shot() {
    // Only while the call is sending video: a camera turned off some other way, by Stream
    // Video's own controls or the app's, has no frame to give.
    final call = this.call;
    final local = call?.state.value.localParticipant;
    if (call == null || local == null || !local.isVideoEnabled) {
      return null;
    }
    final track = call.getTrack(local.trackIdPrefix, video.SfuTrackType.video);
    if (track == null) {
      return null;
    }
    return (
      track: track.mediaTrack.id,
      take: () async => (await track.captureScreenshot())?.asUint8List(),
    );
  }

  bool _failed(video.Result<video.None> result) {
    if (result case video.Failure(:final error)) {
      _state.value = _state.value._with(failure: CallFailure(error.message));
      return true;
    }
    return false;
  }
}
