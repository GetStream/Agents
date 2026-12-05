// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

import 'call_phase.dart';
import 'camera_jpeg.dart';
import 'camera_shots.dart';
import 'connect_options.dart';
import 'voice_agent_state.dart';
import 'voice_captions.dart';
import 'voice_presence.dart';
import 'voice_speaker.dart';

const _kind = 'video';

/// The app's own Stream Video client.
extension VideoClients on StreamAgents {
  /// Hands over the app's own Stream Video client, so every call is joined on it.
  ///
  /// It is kept whoever [setUser] names next. It must be connected as the user [setUser]
  /// names, and [disconnect] leaves it alone.
  void useVideo(video.StreamVideo client) => backend.give(_kind, client);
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
/// [AgentSession] a text conversation uses. A chat moved onto its call joins it on its own
/// session with [of].
final class VoiceSession {
  VoiceSession._(this.session, this._holding);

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
    return VoiceSession._(session, _Holding.owned);
  }

  /// Joins a call an agent is already on, without creating a session.
  ///
  /// [sessionId] is the id the router holds the session by. A session this user did not open
  /// is not found, since reading one is reading a conversation.
  static Future<VoiceSession> attach(
    StreamAgents agents,
    String sessionId, {
    List<AgentTool> tools = const [],
  }) async =>
      VoiceSession._(await agents.sessions.attach(sessionId, tools: tools), _Holding.watching);

  /// Joins the call of a session that already has voice on, on that session: a chat moved onto
  /// its call with [AgentSession.startVoice].
  ///
  /// There is no second socket: the chat's runs its tools and holds its approvals, since the
  /// conversation outlives the call. [leave] leaves the call only, and [session] goes on being
  /// followed; [end] closes it. Throws a [ConfigurationException] for a session held in writing,
  /// which has no call to join.
  static VoiceSession of(AgentSession session) {
    if (session.session.callId.isEmpty) {
      throw const ConfigurationException(
        'this conversation is held in writing, so there is no call to join: start voice with '
        'session.startVoice() first',
      );
    }
    return VoiceSession._(session, _Holding.handed);
  }

  /// How often smoothed speaker activity and captions tick while a call is joined and observed.
  static const _meterInterval = Duration(milliseconds: 33);

  /// The conversation: the transcript, and what the agent is doing.
  final AgentSession session;

  /// How [session] came, which says what [leave] does to it.
  final _Holding _holding;
  final _call = LiveValueController<video.Call?>(null);
  final _isMuted = LiveValueController(false);
  final _isCameraEnabled = LiveValueController(false);
  final _cameraFacing = LiveValueController(CameraFacing.back);
  LiveValueController<AgentsException?> _failure = LiveValueController(null);

  /// Whether the call is being joined, is joined or was left, which says what a join, a leave
  /// and a change arriving at each other's awaits may do.
  CallPhase _phase = const CallPhase();

  /// Whether all controllers and subscriptions have been closed (via [CallStep.ended] or [dispose]).
  bool _closed = false;

  /// Follows [session] while the call is joined, to hang up when it ends.
  StreamSubscription<AgentsException?>? _following;

  /// Why the call was left when [session] ended under it, which a later join says again.
  ConfigurationException? _hungUp;
  late final _shots = CameraShots(_shot, cameraJpeg);

  /// The Stream call this device is on, once it has joined, or null.
  LiveValue<video.Call?> get call => _call;

  /// Whether this device's microphone is off.
  LiveValue<bool> get isMuted => _isMuted;

  /// Whether this device's camera is on.
  LiveValue<bool> get isCameraEnabled => _isCameraEnabled;

  /// Which camera lens this device is configured to use.
  LiveValue<CameraFacing> get cameraFacing => _cameraFacing;

  /// Why the last join, mute, camera or speaker change failed, or why the session stopped under
  /// the joined call, or null.
  ///
  /// A join that works clears it; a mute, camera or speaker change that works leaves it as it is.
  /// Kept rather than thrown, so a join that nobody awaits still reports why it failed. A session
  /// that ended normally while the call was joined leaves the call, and this is a
  /// [ConfigurationException] saying so. One whose socket stopped for good keeps the call, since
  /// the agent may still be on it, and this is the session's [AgentSession.failure]. A socket
  /// that stopped for good before a join is shown again just after the join clears it. A socket
  /// that dropped and is being opened again is neither. A call Stream Video
  /// would not join or change is a [CallFailedException], and what Stream Video, the microphone
  /// or the camera threw is a [TransportException] holding it.
  LiveValue<AgentsException?> get failure => _failure;

  /// What the agent is doing on the call, for Stream Chat's `AIVoiceGlowView` or
  /// `AIVoiceWaveView`.
  ///
  /// Connecting until this device has joined, then speaking or listening as the call's active
  /// speakers say, and between turns thinking while the session works on a reply. Speaking comes
  /// from the call, since a reply is written before it is spoken. Idle once this device has left
  /// the call, a join failed, or the session's socket stopped for good.
  LiveValue<AIVoiceAgentState> get agentState {
    final existing = _agentState;
    if (existing != null) return existing;
    final created = _agentState = LiveValueController(_agentNow());
    if (_closed || _phase.step == CallStep.ended) {
      created.close();
    } else {
      _ensureFollowing();
    }
    return created;
  }

  /// Combined smoothed voice presence: indicator state, human-readable status label, who is
  /// speaking (with echo-tail suppression and user onset debounce), and active skills.
  ///
  /// Lazily initialized on first read. Starts a lightweight periodic update timer only while a
  /// call is actively joined, and stops it immediately when the call leaves or [dispose] is
  /// called.
  LiveValue<VoicePresence> get presence {
    final existing = _presence;
    if (existing != null) return existing;
    final created = _presence = LiveValueController(_presenceNow());
    if (_closed || _phase.step == CallStep.ended) {
      created.close();
    } else {
      _ensureFollowing();
      _syncMeter();
      _updateVoiceActivity();
    }
    return created;
  }

  /// Live closed caption for the spoken conversation, paced to the agent's audible speech and
  /// fading out after silence, or null before anything has been captioned.
  ///
  /// Lazily initialized on first read. Starts a lightweight periodic update timer only while a
  /// call is actively joined, and stops it immediately when the call leaves or [dispose] is
  /// called.
  LiveValue<VoiceCaption?> get caption {
    final existing = _caption;
    if (existing != null) return existing;
    final created = _caption = LiveValueController<VoiceCaption?>(null);
    if (_closed || _phase.step == CallStep.ended) {
      created.close();
    } else {
      _ensureFollowing();
      _syncMeter();
      _updateVoiceActivity();
    }
    return created;
  }

  LiveValueController<AIVoiceAgentState>? _agentState;
  LiveValueController<VoicePresence>? _presence;
  LiveValueController<VoiceCaption?>? _caption;

  /// What [agentState], [presence], and [caption] follow, from first read until ended or disposed.
  final _agentFollowing = <StreamSubscription<Object?>>[];

  /// The joined call's own state, which says who is speaking on it.
  StreamSubscription<Object?>? _speakers;
  video.Call? _heard;

  final _clock = Stopwatch();
  VoiceSpeakerTracker? _speakerTracker;
  VoiceCaptionTracker? _captionTracker;
  VoiceSpeaker? _speaker;
  Timer? _meter;

  /// Joins the call from this device.
  ///
  /// The agent is already there: it joined when the session was created. The microphone is
  /// on unless [setMuted] turned it off before, and the speaker is the loudspeaker; the camera
  /// is off unless [camera] is true, and starts on [facing] (the back lens by default, since what
  /// an agent is shown is whatever the caller points at). Both are join settings rather than
  /// changed afterwards, so no frame from the wrong lens is ever published. While the camera is
  /// on, the agent can look through it, as [setCameraEnabled] says.
  ///
  /// It joins on the client handed over with `useVideo`, or else on one built from the
  /// agents' key, user and token, which every voice session then shares. A join that fails with
  /// an exception reports it in [failure] rather than throwing it. With no user set,
  /// or with no key and no client handed over, it joins nothing and that is a
  /// [ConfigurationException]. So is a client connected as somebody other than the user
  /// `setUser` named, or still connected once no user is set, since the call is not theirs, and
  /// a built client disconnected while it opens, by signing out, another user or
  /// [StreamAgents.disconnect].
  ///
  /// A join while one is under way, or once joined, does nothing. After [leave] or [end] it
  /// joins nothing and sets [failure] to a [ConfigurationException]; start or attach
  /// a new voice session instead. Leaving while a join is under way wins: the call it joined is
  /// left again. A join that failed can be tried again. Once [session] has ended it joins
  /// nothing, and sets [failure] to a [ConfigurationException] saying so.
  Future<void> join({bool camera = false, CameraFacing facing = CameraFacing.back}) async {
    final next = _phase.join();
    if (next == null) {
      if (_phase.step == CallStep.leaving || _phase.step == CallStep.ended) {
        _setFailure(
          _hungUp ??
              const ConfigurationException(
                'this voice session has left its call; start or attach a voice session again',
              ),
        );
      }
      return;
    }
    if (_sessionEnded) {
      _setFailure(_ended());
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
      joinedMuted = _isMuted.value;
      // `join` creates the call too: which of the agent and this device arrives first is a
      // race.
      final result = await joined.join(
        connectOptions: connectOptions(muted: joinedMuted, camera: camera, facing: facing),
      );
      if (result case video.Failure(error: final failure)) {
        error = CallFailedException(failure.message);
        return;
      }
      final on = _phase.joined(generation);
      if (on == null) {
        return;
      }
      _phase = on;
      _isCameraEnabled.value = camera;
      _cameraFacing.value = facing;
      _setFailure(null);
      _call.value = joined;
      _following = session.stopped.asStream().listen(_hangUpWhenEnded);
      published = joined;
      _syncMeter();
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
          _setFailure(AgentsException.reporting(error));
        }
      }
    }
    // Muted or unmuted while the call was being joined, which [setMuted] could only remember:
    // the call ends as the last word on it said, or shows what it joined with when that fails.
    if (published != null && _isMuted.value != joinedMuted) {
      try {
        await _setMicrophone(published, muted: _isMuted.value, failedShows: joinedMuted);
      } on Exception catch (exception) {
        if (identical(_call.value, published)) {
          _isMuted.value = joinedMuted;
          _setFailure(AgentsException.reporting(exception));
        }
      }
    }
  }

  /// Whether [session] ended normally, so there is no conversation left to join.
  bool get _sessionEnded => session.hasStopped && session.failure.value == null;

  /// Turns this device's microphone on or off. The agent stays on the call either way.
  ///
  /// Before the call is joined it says how to join: muted, the microphone is never turned on.
  /// While the call is being joined, the join ends as the last word on it said.
  Future<void> setMuted(bool muted) async {
    final call = _call.value;
    if (call == null) {
      _isMuted.value = muted;
      return;
    }
    await _setMicrophone(call, muted: muted);
  }

  /// Turns this device's camera on or off.
  ///
  /// When [facing] is given, switches to that lens; otherwise keeps [cameraFacing]. While it is
  /// on, the agent can look through it: when its vision skill asks, [session] answers with
  /// pictures the camera takes then. Nothing is taken until it asks.
  Future<void> setCameraEnabled(bool enabled, {CameraFacing? facing}) async {
    final call = _call.value;
    if (call == null) {
      return;
    }
    final targetFacing = facing ?? _cameraFacing.value;
    // Stopped before Stream Video turns the camera off, not after: a look under way would
    // otherwise find the camera off first and hand the agent what it had already taken.
    final wasLooking = !enabled && _isCameraEnabled.value;
    if (!enabled) {
      _stopLooking();
    }
    try {
      final result = await call.setCameraEnabled(
        enabled: enabled,
        constraints: video.CameraConstraints(facingMode: facingModeOf(targetFacing)),
      );
      if (!identical(_call.value, call)) {
        return;
      }
      if (_failed(result)) {
        // The camera is still on, so the agent can still look through it.
        if (wasLooking) {
          _look(call);
        }
        return;
      }
      _isCameraEnabled.value = enabled;
      _cameraFacing.value = targetFacing;
      if (enabled) {
        _look(call);
      }
    } on Exception catch (exception) {
      if (identical(_call.value, call)) {
        if (wasLooking) {
          _look(call);
        }
        _setFailure(AgentsException.reporting(exception));
      }
    }
  }

  /// Switches between the front and back camera lenses.
  ///
  /// Does nothing before the call is joined. When the camera is on, flips the active camera track
  /// and updates [cameraFacing] on success (reporting any failure in [failure]). When the camera
  /// is off, toggles [cameraFacing] so turning it back on opens the other lens.
  Future<void> switchCamera() async {
    final call = _call.value;
    if (call == null) {
      return;
    }
    final next = _cameraFacing.value == CameraFacing.back ? CameraFacing.front : CameraFacing.back;
    if (!_isCameraEnabled.value) {
      _cameraFacing.value = next;
      return;
    }
    try {
      final result = await call.flipCamera();
      if (!identical(_call.value, call)) {
        return;
      }
      if (_failed(result)) {
        return;
      }
      _cameraFacing.value = next;
    } on Exception catch (exception) {
      if (identical(_call.value, call)) {
        _setFailure(AgentsException.reporting(exception));
      }
    }
  }

  /// Routes call audio to the loudspeaker when [enabled], or the earpiece when false.
  ///
  /// Does nothing before the call is joined. Failures are reported in [failure].
  Future<void> setSpeakerEnabled(bool enabled) async {
    final call = _call.value;
    if (call == null) {
      return;
    }
    try {
      final enumerated = await video.RtcMediaDeviceNotifier.instance.enumerateDevices(
        kind: video.RtcMediaDeviceKind.audioOutput,
      );
      if (!identical(_call.value, call)) {
        return;
      }
      final List<video.RtcMediaDevice> devices;
      switch (enumerated) {
        case video.Success(:final data):
          devices = data;
        case video.Failure(:final error):
          _setFailure(CallFailedException(error.message));
          return;
        default:
          return;
      }
      final device = _audioOutputFor(devices, speaker: enabled);
      if (device == null) {
        _setFailure(
          CallFailedException(
            'no ${enabled ? 'speaker' : 'earpiece'} audio output device available',
          ),
        );
        return;
      }
      final result = await call.setAudioOutputDevice(device);
      if (!identical(_call.value, call)) {
        return;
      }
      _failed(result);
    } on Exception catch (exception) {
      if (identical(_call.value, call)) {
        _setFailure(AgentsException.reporting(exception));
      }
    }
  }

  /// Leaves this device's call.
  ///
  /// Closes the router session only if this device started it; an attached device navigating
  /// away leaves it running and closes only its own socket; a session handed over with [of] is
  /// left as it was, still followed, since whoever handed it over carries on with it. The Video
  /// client stays connected for the next call, until the user signs out or changes, or
  /// [StreamAgents.disconnect].
  Future<void> leave() => _leave(_holding);

  /// Hangs up: leaves the call and ends the agent session, however it came.
  Future<void> end() => _leave(_Holding.owned);

  /// Releases this voice session's subscriptions, timers and live values without calling [leave]
  /// or [end].
  ///
  /// Idempotent. Call when discarding a [VoiceSession] after a failed [join] or without leaving
  /// so no subscriptions linger on [session].
  void dispose() {
    if (_closed) {
      return;
    }
    _stopLooking();
    if (_phase.step != CallStep.ended) {
      _phase = _phase.leave().left();
    }
    _isCameraEnabled.value = false;
    _call.value = null;
    _finishEnded();
  }

  /// Hangs up when [session] stops following the conversation under the joined call.
  ///
  /// Ended normally, such as closed from another screen or ended by the router, the
  /// conversation is over and so is the call: it is left, and [failure] says why. A socket that
  /// stopped for good, such as one the router refused back, is not proof of that, since the
  /// router may still hold the call with the agent on it, so the call is kept and only the
  /// failure is shown. A socket that dropped is opened again, and is not this either, nor is the
  /// agent moving between the call and writing, which sends a `left` that ends the
  /// conversation's state but not the socket.
  void _hangUpWhenEnded(AgentsException? failure) {
    if (failure != null) {
      _setFailure(failure);
      return;
    }
    final ended = _hungUp = _ended();
    // Nobody awaits this leave, so a call whose leave threw says so here.
    unawaited(
      _leave(
        _holding == _Holding.handed ? _Holding.handed : _Holding.watching,
        because: ended,
      ).catchError((Object error) {
        _setFailure(AgentsException.reporting(error));
      }),
    );
  }

  void _ensureFollowing() {
    if (_agentFollowing.isNotEmpty || _closed || _phase.step == CallStep.ended) {
      return;
    }
    _agentFollowing
      ..add(_call.stream.listen((_) => _stateChanged()))
      ..add(_failure.stream.listen((_) => _stateChanged()))
      ..add(session.conversation.stream.listen((_) => _stateChanged()))
      ..add(session.failure.stream.listen((_) => _stateChanged()));
  }

  void _stateChanged() {
    if (_closed) {
      return;
    }
    final call = _call.value;
    if (!identical(call, _heard)) {
      unawaited(_speakers?.cancel());
      _heard = call;
      _speakers = call?.state.valueStream.listen((_) => _stateChanged());
    }
    _syncMeter();
    if (_agentState case final state?) {
      state.value = _agentNow();
    }
    if (_presence != null || _caption != null) {
      _updateVoiceActivity();
    }
    if (_phase.step == CallStep.ended) {
      _finishEnded();
    }
  }

  void _syncMeter() {
    final needsMeter =
        !_closed &&
        _phase.step == CallStep.joined &&
        _call.value != null &&
        (_presence != null || _caption != null);
    if (needsMeter && _meter == null) {
      if (!_clock.isRunning) {
        _clock.start();
      }
      _meter = Timer.periodic(_meterInterval, (_) => _tick());
    } else if (!needsMeter && _meter != null) {
      _stopMeter();
    }
  }

  void _stopMeter() {
    _meter?.cancel();
    _meter = null;
  }

  void _tick() {
    if (_closed || _call.value == null) {
      _stopMeter();
      return;
    }
    _updateVoiceActivity();
  }

  void _updateVoiceActivity() {
    final call = _call.value;
    if (call != null) {
      if (!_clock.isRunning) {
        _clock.start();
      }
      final now = _clock.elapsed;
      final participants = call.state.value.callParticipants;
      final local = participants.where((p) => p.isLocal).firstOrNull;
      final agent = participants.where((p) => !p.isLocal && p.isAudioEnabled).firstOrNull;
      final agentIsAudible = agent?.isSpeaking ?? false;

      if (_presence != null) {
        final tracker = _speakerTracker ??= VoiceSpeakerTracker(elapsed: () => _clock.elapsed);
        _speaker = tracker.update(
          agentIsSpeaking: agentIsAudible,
          agentLevel: agent?.audioLevel ?? 0.0,
          userIsSpeaking: local?.isSpeaking ?? false,
          userLevel: local?.audioLevel ?? 0.0,
          now: now,
        );
      }

      if (_caption case final caption?) {
        final tracker = _captionTracker ??= VoiceCaptionTracker(elapsed: () => _clock.elapsed);
        caption.value = tracker.update(
          turn: session.turns.lastOrNull,
          agentIsAudible: agentIsAudible,
          agentIsAnswering: switch (session.state) {
            Responding() || Working() => true,
            _ => false,
          },
          now: now,
        );
      }
    } else {
      _speaker = null;
      _speakerTracker?.reset();
      if (_caption case final caption?) {
        _captionTracker?.reset();
        caption.value = null;
      }
    }

    if (_presence case final presence?) {
      presence.value = _presenceNow();
    }
  }

  bool get _isOver {
    final step = _phase.step;
    return _closed ||
        step == CallStep.leaving ||
        step == CallStep.ended ||
        session.failure.value != null ||
        (_failure.value != null && _call.value == null);
  }

  AIVoiceAgentState _agentNow() {
    final call = _call.value;
    return voiceAgentState(
      over: _isOver,
      joined: call != null,
      speakers: [
        for (final speaker
            in call?.state.value.activeSpeakers ?? const <video.CallParticipantState>[])
          speaker.isLocal,
      ],
      state: session.state,
    );
  }

  VoicePresence _presenceNow() {
    final call = _call.value;
    return computeVoicePresence(
      over: _isOver,
      joined: call != null,
      state: session.state,
      speaker: call != null ? _speaker : null,
    );
  }

  void _cancelSubscriptions() {
    unawaited(_following?.cancel());
    _following = null;
    for (final subscription in [..._agentFollowing, ?_speakers]) {
      unawaited(subscription.cancel());
    }
    _agentFollowing.clear();
    _speakers = null;
    _heard = null;
  }

  void _finishEnded() {
    if (_closed) {
      return;
    }
    _stopMeter();
    _speaker = null;
    _speakerTracker?.reset();
    _captionTracker?.reset();
    if (_agentState case final state?) {
      state.value = _agentNow();
    }
    if (_presence case final presence?) {
      presence.value = _presenceNow();
    }
    if (_caption case final caption?) {
      caption.value = null;
    }
    _cancelSubscriptions();
    _closed = true;
    _call.close();
    _isMuted.close();
    _isCameraEnabled.close();
    _cameraFacing.close();
    _failure.close();
    _agentState?.close();
    _presence?.close();
    _caption?.close();
  }

  void _setFailure(AgentsException? next) {
    if (_closed) {
      if (next == _failure.value) {
        return;
      }
      _failure = LiveValueController<AgentsException?>(next)..close();
      return;
    }
    _failure.value = next;
  }

  ConfigurationException _ended() =>
      const ConfigurationException('this session has ended; start or attach a voice session again');

  Future<void> _leave(_Holding held, {AgentsException? because}) async {
    // A leave of its own is not the session ending under the call.
    unawaited(_following?.cancel());
    _following = null;
    _phase = _phase.leave();
    _stopMeter();
    _stopLooking();
    final call = _call.value;
    _isCameraEnabled.value = false;
    if (because != null) {
      _setFailure(because);
    }
    _call.value = null;
    try {
      if (call != null) {
        await call.leave();
      }
    } finally {
      // Even when the call's leave threw: the session is let go of either way.
      _phase = _phase.left();
      _finishEnded();
      switch (held) {
        case _Holding.owned:
          await session.close();
        case _Holding.watching:
          await session.detach();
        case _Holding.handed:
          break;
      }
    }
  }

  /// Turns [call]'s microphone off when [muted], or on.
  ///
  /// Failing, it shows [failedShows] as [isMuted] when given, which is what the call still has.
  Future<void> _setMicrophone(video.Call call, {required bool muted, bool? failedShows}) async {
    final result = await call.setMicrophoneEnabled(enabled: !muted);
    if (!identical(_call.value, call)) {
      // Left while unmuting: turn the microphone back off on the call it left.
      if (!muted && result is! video.Failure) {
        await call.setMicrophoneEnabled(enabled: false);
      }
      return;
    }
    if (_failed(result)) {
      if (failedShows != null) {
        _isMuted.value = failedShows;
      }
      return;
    }
    _isMuted.value = muted;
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
    backend.checkConnectedAs('video', client.currentUser.id, 'call');
    return client;
  }

  /// Lets [session] answer the agent with pictures from the call's camera.
  ///
  /// A call left while its camera was being turned on is not looked through.
  void _look(video.Call call) {
    if (!identical(_call.value, call)) {
      return;
    }
    session.camera = _shots.look;
  }

  void _stopLooking() {
    _shots.stop();
    session.camera = null;
  }

  /// The picture to take with the call's camera now, or null when it is not sending video.
  CameraShot? _shot() {
    // Only while the call is sending video: a camera turned off some other way, by Stream
    // Video's own controls or the app's, has no frame to give.
    final call = _call.value;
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
      _setFailure(CallFailedException(error.message));
      return true;
    }
    return false;
  }

  static video.RtcMediaDevice? _audioOutputFor(
    List<video.RtcMediaDevice> devices, {
    required bool speaker,
  }) {
    final wanted = speaker ? 'speaker' : 'earpiece';
    for (final device in devices) {
      if (device.id.toLowerCase() == wanted) {
        return device;
      }
    }
    if (!speaker) {
      if (!kIsWeb && defaultTargetPlatform == TargetPlatform.iOS) {
        return const video.RtcMediaDevice(
          id: 'earpiece',
          kind: video.RtcMediaDeviceKind.audioOutput,
          label: 'Earpiece',
        );
      }
      for (final device in devices) {
        if (device.id.toLowerCase() != 'speaker') {
          return device;
        }
      }
    }
    return null;
  }
}

/// How a voice session holds its [AgentSession], which says what [VoiceSession.leave] does to it.
enum _Holding {
  /// [VoiceSession.start] opened it: leaving closes it, ending the session.
  owned,

  /// [VoiceSession.attach] opened a socket of its own on a session something else holds:
  /// leaving detaches it.
  watching,

  /// Handed over by whoever holds it, such as a chat moved onto its call: leaving leaves the
  /// call only.
  handed,
}
