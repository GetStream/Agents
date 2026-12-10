// Sibling Flutter package bridging internal hooks in stream_agents_ui and stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:stream_agents_ui/internal.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

final Expando<VoiceController> _sessionVoiceControllers = Expando<VoiceController>(
  'AgentSessionController.voice',
);

/// Adds WebRTC voice and camera handoff to [AgentSessionController].
extension AgentSessionVoice on AgentSessionController {
  /// First-class voice controller attached to this session for seamless chat-to-voice handoff.
  ///
  /// Lazily allocated on first access and cached for the lifetime of this [AgentSessionController].
  /// Calling [AgentSessionController.close] leaves any active voice call before closing the
  /// underlying [AgentSession], and [AgentSessionController.dispose] disposes this controller
  /// automatically.
  ///
  /// Throws a [StateError] if accessed for the first time after this session has already been
  /// disposed.
  VoiceController get voice {
    final existing = _sessionVoiceControllers[this];
    if (existing != null) return existing;
    if (isDisposed) {
      throw StateError('Cannot access voice on a disposed AgentSessionController.');
    }
    final created = VoiceController._forSession(this);
    _sessionVoiceControllers[this] = created;
    return created;
  }
}

/// Idle voice presence used before a voice session starts and after it leaves.
const _idlePresence = VoicePresence(agentState: VoiceAgentState.idle, statusLabel: '');

/// Connecting voice presence shown while starting and joining a voice session.
const _connectingPresence = VoicePresence(
  agentState: VoiceAgentState.connecting,
  statusLabel: 'Connecting',
);

/// Listening voice presence used when a preview voice session starts.
const _listeningPresence = VoicePresence(
  agentState: VoiceAgentState.listening,
  statusLabel: 'Listening',
);

/// Speaking voice presence used as the default for an already-joined preview voice session.
const _speakingPresence = VoicePresence(
  agentState: VoiceAgentState.speaking,
  statusLabel: 'Speaking',
);

/// Unified Flutter state holder for a Stream Agents voice call.
///
/// Works both standalone ([VoiceController.standalone]) and attached to an [AgentSessionController]
/// via `session.voice` ([AgentSessionVoice]) so text conversations can transition seamlessly into
/// voice and back without leaking sockets or overlapping hang-ups.
///
/// Every reactive property is exposed as a [ValueListenable] for granular rebuilds and also
/// notifies [VoiceController] listeners on change.
final class VoiceController extends ChangeNotifier {
  factory VoiceController._forSession(AgentSessionController session) {
    final controller = session.isPreview
        ? VoiceController.preview()
        : VoiceController.attached(openSession: session.openAndMarkUsed);
    controller._detachFromSession = session.attachLifecycleHooks(
      onBeforeClose: controller._beforeSessionClose,
      onDispose: controller.dispose,
    );
    return controller;
  }

  /// Creates a standalone voice controller that opens its own voice session via [agents].
  VoiceController.standalone({
    required StreamAgents this._agents,
    this._agent,
    this._options = const SessionOptions(),
  }) : _openSession = null,
       _ownsSession = true,
       _isPreview = false;

  /// Creates a voice controller attached to an existing session provider (such as
  /// [AgentSessionController]).
  ///
  /// [leave] leaves the call and calls [AgentSession.stopVoice] while keeping the underlying chat
  /// session open.
  @visibleForTesting
  VoiceController.attached({required Future<AgentSession> Function() this._openSession})
    : _agents = null,
      _agent = null,
      _options = const SessionOptions(),
      _ownsSession = false,
      _isPreview = false;

  /// Creates a zero-network voice controller pre-populated with preview state for widget
  /// previews, demos, and tests.
  ///
  /// Performs no router, Stream Video, or hardware I/O. Interactive controls ([start], [leave],
  /// [end], [toggleMute], [setMuted], [toggleCamera], [setCameraEnabled], [switchCamera],
  /// [setCameraFacing], [setSpeakerEnabled], [approve], and [decline]) update the exposed
  /// [ValueListenable]s directly in memory.
  VoiceController.preview({
    VoicePresence? presence,
    VoiceCaption? caption,
    bool isStarting = false,
    bool isJoined = false,
    bool isMuted = false,
    bool isCameraEnabled = false,
    CameraFacing cameraFacing = CameraFacing.back,
    AgentsException? failure,
    Turn? liveUITurn,
    ToolApprovalRequest? pendingApproval,
    List<AIToolCallPart> toolCalls = const [],
    AIToolApprovalState approvalState = const AIToolApprovalIdle(),
  }) : _agents = null,
       _agent = null,
       _options = const SessionOptions(),
       _openSession = null,
       _ownsSession = false,
       _isPreview = true {
    _presence.value =
        presence ??
        (isJoined
            ? _speakingPresence
            : isStarting
            ? _connectingPresence
            : _idlePresence);
    _caption.value = caption;
    _isStarting.value = isStarting;
    _isJoined.value = isJoined;
    _isMuted.value = isMuted;
    _isCameraEnabled.value = isCameraEnabled;
    _cameraFacing.value = cameraFacing;
    _failure.value = failure;
    _liveUITurn.value = liveUITurn;
    _toolCalls.value = List<AIToolCallPart>.unmodifiable(toolCalls);
    _pendingApproval.value = pendingApproval;
    _approvalState.value = approvalState;
  }

  final StreamAgents? _agents;
  final String? _agent;
  final SessionOptions _options;
  final Future<AgentSession> Function()? _openSession;
  final bool _ownsSession;
  final bool _isPreview;

  final _presence = ValueNotifier<VoicePresence>(_idlePresence);
  final _caption = ValueNotifier<VoiceCaption?>(null);
  final _isStarting = ValueNotifier<bool>(false);
  final _isJoined = ValueNotifier<bool>(false);
  final _isMuted = ValueNotifier<bool>(false);
  final _isCameraEnabled = ValueNotifier<bool>(false);
  final _cameraFacing = ValueNotifier<CameraFacing>(CameraFacing.back);
  final _failure = ValueNotifier<AgentsException?>(null);
  final _call = ValueNotifier<video.Call?>(null);
  final _localParticipant = ValueNotifier<video.CallParticipantState?>(null);
  final _liveUITurn = ValueNotifier<Turn?>(null);
  final _toolCalls = ValueNotifier<List<AIToolCallPart>>(const []);
  final _pendingApproval = ValueNotifier<ToolApprovalRequest?>(null);
  final _approvalState = ValueNotifier<AIToolApprovalState>(const AIToolApprovalIdle());

  final _subscriptions = <StreamSubscription<Object?>>[];
  StreamSubscription<video.CallParticipantState?>? _localParticipantSub;
  final _approvalStates = <String, AIToolApprovalState>{};
  VoidCallback? _detachFromSession;

  VoiceSession? _voice;
  AgentSession? _session;
  Set<String> _turnsBeforeVoice = const {};
  final _toolCallStarts = <String, DateTime>{};
  bool? _pendingMuted;

  AgentsException? _startFailure;
  AgentsException? _voiceFailure;
  AgentsException? _agentError;

  int _generation = 0;
  bool _endRequested = false;
  Future<void>? _creating;
  Future<void>? _starting;
  Future<void>? _stopping;
  bool _disposed = false;

  /// Combined voice presence (glow/wave indicator state, status label, speaker, active skills).
  ValueListenable<VoicePresence> get presence => _presence;

  /// Live closed caption for the current spoken turn, or null before anything is captioned.
  ValueListenable<VoiceCaption?> get caption => _caption;

  /// Whether [start] is currently creating or joining the voice call.
  ValueListenable<bool> get isStarting => _isStarting;

  /// Whether this device is currently joined to the voice call.
  ValueListenable<bool> get isJoined => _isJoined;

  /// Whether this device's microphone is muted.
  ValueListenable<bool> get isMuted => _isMuted;

  /// Whether this device's camera is enabled on the call.
  ValueListenable<bool> get isCameraEnabled => _isCameraEnabled;

  /// Which camera lens is currently configured.
  ValueListenable<CameraFacing> get cameraFacing => _cameraFacing;

  /// Unified failure covering start/join errors, [VoiceSession.failure], and agent-side error
  /// events (automatically cleared when the agent hears, responds, or speaks again).
  ValueListenable<AgentsException?> get failure => _failure;

  /// The active Stream Video [video.Call], or null when not joined.
  ValueListenable<video.Call?> get call => _call;

  /// Distinct local participant updates from [call], for rendering a camera preview.
  ValueListenable<video.CallParticipantState?> get localParticipant => _localParticipant;

  /// Latest agent turn with generated UI that arrived after voice mode started, or null.
  ValueListenable<Turn?> get liveUITurn => _liveUITurn;

  /// The tool calls of the agent's answer on the call, as the chat shows them
  /// ([AIToolCallPart.latestAnswer]): all of them until the agent starts to talk, then only those
  /// still running, and none once the answer is done. Turns from before the call are left out.
  ValueListenable<List<AIToolCallPart>> get toolCalls => _toolCalls;

  /// First tool approval request currently waiting for the user on this voice session, or null.
  ValueListenable<ToolApprovalRequest?> get pendingApproval => _pendingApproval;

  /// Approval submission state for [pendingApproval].
  ValueListenable<AIToolApprovalState> get approvalState => _approvalState;

  /// Escape hatch exposing the active [VoiceSession], or null when not started.
  VoiceSession? get voiceSession => _voice;

  /// Current submission state for a specific tool approval request [requestId].
  AIToolApprovalState approvalStateOf(String requestId) =>
      _approvalStates[requestId] ?? const AIToolApprovalIdle();

  /// Starts and joins the voice call in a single step.
  ///
  /// Serializes against any in-flight [leave] or [end] transition. Errors from opening the
  /// session, starting voice, or joining the call are published to [failure] rather than thrown.
  Future<void> start({bool camera = false, CameraFacing facing = CameraFacing.back}) {
    if (_disposed) return Future<void>.value();
    if (_isPreview) {
      _batchUpdate(() {
        var changed = false;
        if (_set(_isStarting, false)) changed = true;
        if (_set(_isJoined, true)) changed = true;
        if (_set(_presence, _listeningPresence)) changed = true;
        if (_set(_failure, null)) changed = true;
        if (_set(_isCameraEnabled, camera)) changed = true;
        if (_set(_cameraFacing, facing)) changed = true;
        return changed;
      });
      return Future<void>.value();
    }
    if (_starting case final inFlight?) return inFlight;
    if (_voice?.call.value != null) return Future<void>.value();

    late final Future<void> tracked;
    tracked = _runStart(camera: camera, facing: facing).whenComplete(() {
      if (identical(_starting, tracked)) {
        _starting = null;
      }
    });
    _starting = tracked;
    return tracked;
  }

  Future<void> _runStart({required bool camera, required CameraFacing facing}) async {
    final generation = ++_generation;
    _endRequested = false;
    _startFailure = null;
    _voiceFailure = null;
    _agentError = null;
    _toolCallStarts.clear();
    _batchUpdate(() {
      var changed = false;
      if (_set(_isStarting, true)) changed = true;
      if (_toolCalls.value.isNotEmpty && _set(_toolCalls, const <AIToolCallPart>[])) changed = true;
      if (_set(_presence, _connectingPresence)) changed = true;
      if (_set(_failure, null)) changed = true;
      return changed;
    });

    // Wait for any previous leave/end to complete before starting a new call.
    if (_stopping case final stopping?) {
      await stopping.then<void>((_) {}, onError: (Object _) {});
    }
    if (_disposed || generation != _generation) {
      return;
    }

    try {
      VoiceSession? voice = _voice;
      // Reuse a voice session whose previous join failed only if its session is still alive.
      if (voice != null && voice.session.hasStopped) {
        _unbindVoice();
        voice.dispose();
        voice = null;
      }
      // A session kept from a join that failed: what was said before this try is not the call's.
      if (voice != null) _turnsBeforeVoice = {for (final turn in voice.session.turns) turn.id};

      if (voice == null) {
        final creating = _createVoiceSession(generation);
        _creating = creating;
        try {
          voice = await creating;
        } finally {
          if (identical(_creating, creating)) {
            _creating = null;
          }
        }
        if (voice == null) return;
        if (_disposed || generation != _generation) {
          voice.dispose();
          return;
        }
        _bindVoice(voice);
      }

      if (_pendingMuted case final muted?) {
        _pendingMuted = null;
        await voice.setMuted(muted);
        if (_disposed || generation != _generation) return;
      }

      await voice.join(camera: camera, facing: facing);
      if (!_disposed && generation == _generation) {
        // Re-sync in case a retried join failed with an equal AgentsException instance.
        final nextPresence = voice.presence.value;
        _voiceFailure = voice.failure.value;
        _batchUpdate(() {
          var changed = false;
          if (_set(_failure, _computeFailure())) changed = true;
          if (_set(_presence, nextPresence)) changed = true;
          return changed;
        });
      }
    } on Object catch (error) {
      if (!_disposed && generation == _generation) {
        _startFailure = AgentsException.reporting(error);
        _batchUpdate(() {
          var changed = false;
          if (_set(_failure, _computeFailure())) changed = true;
          if (_voice == null && _set(_presence, _idlePresence)) changed = true;
          return changed;
        });
      }
    } finally {
      if (!_disposed && generation == _generation) {
        _batchUpdate(() {
          var changed = false;
          if (_set(_isStarting, false)) changed = true;
          if (_voice == null && _set(_presence, _idlePresence)) changed = true;
          return changed;
        });
      }
    }
  }

  Future<VoiceSession?> _createVoiceSession(int generation) async {
    final openSession = _openSession;
    if (openSession == null) {
      final voice = await VoiceSession.start(_agents!, agent: _agent, options: _options);
      if (_disposed || generation != _generation) {
        await voice.end().then<void>((_) {}, onError: (Object _) {});
        return null;
      }
      _session = voice.session;
      _turnsBeforeVoice = {for (final turn in voice.session.turns) turn.id};
      return voice;
    }

    final session = await openSession();
    if (_disposed || generation != _generation) {
      if (_endRequested) {
        await session.close().then<void>((_) {}, onError: (Object _) {});
      }
      return null;
    }
    try {
      await session.startVoice();
    } on Object {
      if ((_disposed || generation != _generation) && _endRequested) {
        await session.close().then<void>((_) {}, onError: (Object _) {});
      }
      rethrow;
    }
    if (_disposed || generation != _generation) {
      if (_endRequested) {
        await session.close().then<void>((_) {}, onError: (Object _) {});
      } else {
        await session.stopVoice().then<void>((_) {}, onError: (Object _) {});
      }
      return null;
    }
    _session = session;
    _turnsBeforeVoice = {for (final turn in session.turns) turn.id};
    return VoiceSession.of(session);
  }

  /// Leaves the active voice call.
  ///
  /// When attached to a chat session ([_ownsSession] is false), also calls
  /// [AgentSession.stopVoice] concurrently (ignoring already-stopped errors) while the agent is
  /// still on the call ([AgentSession.isOnCall]), keeping the chat session open. When standalone,
  /// closes the owned voice session.
  Future<void> leave() => _stop(endSession: _ownsSession);

  /// Leaves the active voice call and ends the underlying [AgentSession].
  Future<void> end() => _stop(endSession: true);

  Future<void> _stop({required bool endSession}) {
    if (_disposed) return Future<void>.value();
    if (_isPreview) {
      _approvalStates.clear();
      _resetState();
      return Future<void>.value();
    }
    if (_voice == null && _creating == null && _session == null) {
      if (_stopping case final stopping?) return stopping;
      return Future<void>.value();
    }

    ++_generation;
    if (endSession) _endRequested = true;
    final previousStop = _stopping;
    final creating = _voice == null ? _creating : null;
    final voice = _voice;
    final session = _session;

    _unbindVoice();
    _session = null;
    _turnsBeforeVoice = const {};
    _approvalStates.clear();
    _startFailure = null;
    _voiceFailure = null;
    _agentError = null;
    _toolCallStarts.clear();
    _resetState();
    _batchUpdate(() => _toolCalls.value.isNotEmpty && _set(_toolCalls, const <AIToolCallPart>[]));

    return _scheduleStop(
      endSession: endSession,
      previousStop: previousStop,
      creating: creating,
      voice: voice,
      session: session,
    );
  }

  Future<void> _scheduleStop({
    required bool endSession,
    required Future<void>? previousStop,
    required Future<void>? creating,
    required VoiceSession? voice,
    required AgentSession? session,
  }) {
    late final Future<void> tracked;
    tracked =
        _performStop(
          endSession: endSession,
          previousStop: previousStop,
          creating: creating,
          voice: voice,
          session: session,
        ).whenComplete(() {
          if (identical(_stopping, tracked)) {
            _stopping = null;
          }
          if (_disposed) {
            _detachFromSession?.call();
            _detachFromSession = null;
          }
        });
    _stopping = tracked;
    return tracked;
  }

  Future<void> _performStop({
    required bool endSession,
    required Future<void>? previousStop,
    required Future<void>? creating,
    required VoiceSession? voice,
    required AgentSession? session,
  }) async {
    if (previousStop != null) {
      await previousStop.then<void>((_) {}, onError: (Object _) {});
    }
    if (creating != null) {
      await creating.then<void>((_) {}, onError: (Object _) {});
    }

    final activeVoice = voice;
    final activeSession = session ?? activeVoice?.session;

    if (endSession) {
      if (activeVoice != null) {
        await activeVoice.end().then<void>((_) {}, onError: (Object _) {});
      } else if (activeSession != null) {
        await activeSession.close().then<void>((_) {}, onError: (Object _) {});
      }
      return;
    }

    if (_openSession != null) {
      await Future.wait([
        if (activeVoice != null) activeVoice.leave().then<void>((_) {}, onError: (Object _) {}),
        // An agent that already left, as when voice stopped on another device, is not taken off
        // again, which would end a call started since.
        if (activeSession != null && activeSession.isOnCall)
          activeSession.stopVoice().then<void>((_) {}, onError: (Object _) {}),
      ]);
      return;
    }

    if (activeVoice != null) {
      await activeVoice.leave().then<void>((_) {}, onError: (Object _) {});
    }
  }

  /// Toggles microphone mute state.
  Future<void> toggleMute() => setMuted(!_isMuted.value);

  /// Turns the microphone off when [muted] is true, or on when false.
  Future<void> setMuted(bool muted) async {
    if (_disposed) return;
    if (_isPreview) {
      _batchUpdate(() => _set(_isMuted, muted));
      return;
    }
    final voice = _voice;
    if (voice == null) {
      _pendingMuted = muted;
      _batchUpdate(() => _set(_isMuted, muted));
      return;
    }
    await voice.setMuted(muted);
  }

  /// Toggles the camera on or off, optionally switching to [facing].
  Future<void> toggleCamera({CameraFacing? facing}) =>
      setCameraEnabled(!_isCameraEnabled.value, facing: facing);

  /// Enables or disables the camera on the active call, optionally selecting [facing].
  Future<void> setCameraEnabled(bool enabled, {CameraFacing? facing}) async {
    if (_disposed) return;
    if (_isPreview) {
      _batchUpdate(() {
        var changed = false;
        if (_set(_isCameraEnabled, enabled)) changed = true;
        if (facing != null && _set(_cameraFacing, facing)) changed = true;
        return changed;
      });
      return;
    }
    final voice = _voice;
    if (voice == null) return;
    await voice.setCameraEnabled(enabled, facing: facing);
  }

  /// Switches between the front and back camera lenses.
  Future<void> switchCamera() async {
    if (_disposed) return;
    if (_isPreview) {
      final next = _cameraFacing.value == CameraFacing.back
          ? CameraFacing.front
          : CameraFacing.back;
      _batchUpdate(() => _set(_cameraFacing, next));
      return;
    }
    final voice = _voice;
    if (voice == null) return;
    await voice.switchCamera();
  }

  /// Selects the specified camera lens [facing].
  Future<void> setCameraFacing(CameraFacing facing) async {
    if (_disposed) return;
    if (_isPreview) {
      _batchUpdate(() => _set(_cameraFacing, facing));
      return;
    }
    if (_cameraFacing.value == facing) return;
    final voice = _voice;
    if (voice == null) return;
    if (_isCameraEnabled.value) {
      await voice.setCameraEnabled(true, facing: facing);
    } else {
      await voice.switchCamera();
    }
  }

  /// Routes call audio to the loudspeaker when [enabled] is true, or the earpiece otherwise.
  Future<void> setSpeakerEnabled(bool enabled) async {
    if (_disposed || _isPreview) return;
    final voice = _voice;
    if (voice == null) return;
    await voice.setSpeakerEnabled(enabled);
  }

  /// Approves a pending tool call [request] on the active voice session.
  Future<void> approve(ToolApprovalRequest request) => _decideApproval(request, allowed: true);

  /// Declines a pending tool call [request] on the active voice session.
  Future<void> decline(ToolApprovalRequest request, {String summary = ''}) =>
      _decideApproval(request, allowed: false, summary: summary);

  Future<void> _decideApproval(
    ToolApprovalRequest request, {
    required bool allowed,
    String summary = '',
  }) async {
    if (_disposed) return;
    if (_isPreview) {
      _approvalStates.remove(request.id);
      if (_pendingApproval.value?.id == request.id) {
        _batchUpdate(() {
          var changed = false;
          if (_set(_pendingApproval, null)) changed = true;
          if (_set(_approvalState, const AIToolApprovalIdle())) changed = true;
          return changed;
        });
      }
      return;
    }
    final decision = allowed ? AIToolApprovalDecision.allowed : AIToolApprovalDecision.declined;
    final session = _voice?.session ?? _session;
    if (session == null) {
      _setApprovalState(
        request.id,
        AIToolApprovalFailed(decision, StateError('No active voice session')),
      );
      return;
    }

    _setApprovalState(request.id, AIToolApprovalSending(decision));
    try {
      session.decide(request.id, allowed: allowed, summary: summary);
      if (_disposed) return;
      _approvalStates[request.id] = AIToolApprovalSent(decision);
      _syncApprovals(session.approvals.value);
    } on Object catch (error) {
      if (_disposed) return;
      _setApprovalState(request.id, AIToolApprovalFailed(decision, error));
    }
  }

  void _setApprovalState(String requestId, AIToolApprovalState state) {
    _approvalStates[requestId] = state;
    if (_pendingApproval.value?.id == requestId) {
      _batchUpdate(() => _set(_approvalState, state));
    }
  }

  void _bindVoice(VoiceSession voice) {
    _voice = voice;
    final session = voice.session;

    _subscriptions
      ..add(voice.presence.stream.listen((next) => _batchUpdate(() => _set(_presence, next))))
      ..add(voice.caption.stream.listen((next) => _batchUpdate(() => _set(_caption, next))))
      ..add(voice.call.stream.listen(_onCallChanged))
      ..add(voice.isMuted.stream.listen((next) => _batchUpdate(() => _set(_isMuted, next))))
      ..add(
        voice.isCameraEnabled.stream.listen(
          (next) => _batchUpdate(() => _set(_isCameraEnabled, next)),
        ),
      )
      ..add(
        voice.cameraFacing.stream.listen((next) => _batchUpdate(() => _set(_cameraFacing, next))),
      )
      ..add(
        voice.failure.stream.listen((next) {
          _voiceFailure = next;
          _batchUpdate(() => _set(_failure, _computeFailure()));
        }),
      )
      ..add(session.conversation.stream.listen(_onConversationChanged))
      ..add(session.approvals.stream.listen(_syncApprovals));

    if (session.isWatched) {
      _subscriptions.add(session.events().listen(_onSessionEvent, onError: (Object _) {}));
    }

    _syncFromVoice(voice);
  }

  void _syncFromVoice(VoiceSession voice) {
    _voiceFailure = voice.failure.value;
    _onCallChanged(voice.call.value);
    _onConversationChanged(voice.session.conversation.value);
    _syncApprovals(voice.session.approvals.value);
    _batchUpdate(() {
      var changed = false;
      if (_set(_presence, voice.presence.value)) changed = true;
      if (_set(_caption, voice.caption.value)) changed = true;
      if (_set(_isMuted, voice.isMuted.value)) changed = true;
      if (_set(_isCameraEnabled, voice.isCameraEnabled.value)) changed = true;
      if (_set(_cameraFacing, voice.cameraFacing.value)) changed = true;
      if (_set(_failure, _computeFailure())) changed = true;
      return changed;
    });
  }

  void _unbindVoice() {
    _voice = null;
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    unawaited(_localParticipantSub?.cancel());
    _localParticipantSub = null;
  }

  void _onCallChanged(video.Call? next) {
    if (_disposed) return;
    final previous = _call.value;
    if (!identical(previous, next)) {
      unawaited(_localParticipantSub?.cancel());
      _localParticipantSub = null;
      if (next != null) {
        final initialLocal = next.state.value.localParticipant;
        _localParticipantSub = next.state.valueStream
            .map((state) => state.localParticipant)
            .distinct()
            .listen((participant) => _batchUpdate(() => _set(_localParticipant, participant)));
        _batchUpdate(() {
          var changed = false;
          if (_set(_call, next)) changed = true;
          if (_set(_isJoined, true)) changed = true;
          if (_set(_localParticipant, initialLocal)) changed = true;
          return changed;
        });
        return;
      }
    }
    _batchUpdate(() {
      var changed = false;
      if (_set(_call, next)) changed = true;
      if (_set(_isJoined, next != null)) changed = true;
      if (next == null && _set(_localParticipant, null)) changed = true;
      return changed;
    });
  }

  void _onConversationChanged(Conversation conversation) {
    if (_disposed) return;
    Turn? latest;
    final turns = conversation.turns;
    for (var i = turns.length - 1; i >= 0; i--) {
      final turn = turns[i];
      if (!_turnsBeforeVoice.contains(turn.id) && turn.speaker.isAgent && turn.ui != null) {
        latest = turn;
        break;
      }
    }
    final calls = AIToolCallPart.latestAnswer(
      conversation,
      excluding: _turnsBeforeVoice,
      startedAt: _toolCallStarts,
    );
    _batchUpdate(() {
      var changed = false;
      if (_set(_liveUITurn, latest)) changed = true;
      if (!listEquals(_toolCalls.value, calls) && _set(_toolCalls, calls)) changed = true;
      return changed;
    });
  }

  void _onSessionEvent(AgentEvent event) {
    if (_disposed) return;
    switch (event.kind) {
      case AgentEventKind.error:
        if (event.error case final error?) {
          _agentError = ReportedException(
            code: error.code,
            context: error.context,
            message: error.message,
          );
          _batchUpdate(() => _set(_failure, _computeFailure()));
        }
      case AgentEventKind.heard || AgentEventKind.responding || AgentEventKind.spoke:
        if (_agentError != null) {
          _agentError = null;
          _batchUpdate(() => _set(_failure, _computeFailure()));
        }
      default:
        break;
    }
  }

  void _syncApprovals(List<ToolApprovalRequest> approvals) {
    if (_disposed) return;
    final activeIds = {for (final request in approvals) request.id};
    _approvalStates.removeWhere((id, _) => !activeIds.contains(id));
    final first = approvals.firstOrNull;
    final nextState = first == null
        ? const AIToolApprovalIdle()
        : (_approvalStates[first.id] ?? const AIToolApprovalIdle());
    _batchUpdate(() {
      var changed = false;
      if (_set(_pendingApproval, first)) changed = true;
      if (_set(_approvalState, nextState)) changed = true;
      return changed;
    });
  }

  AgentsException? _computeFailure() => _startFailure ?? _voiceFailure ?? _agentError;

  void _resetState() {
    _batchUpdate(() {
      var changed = false;
      if (_set(_isStarting, false)) changed = true;
      if (_set(_isJoined, false)) changed = true;
      if (_set(_presence, _idlePresence)) changed = true;
      if (_set(_caption, null)) changed = true;
      if (_set(_isCameraEnabled, false)) changed = true;
      if (_set(_failure, null)) changed = true;
      if (_set(_call, null)) changed = true;
      if (_set(_localParticipant, null)) changed = true;
      if (_set(_liveUITurn, null)) changed = true;
      if (_set(_pendingApproval, null)) changed = true;
      if (_set(_approvalState, const AIToolApprovalIdle())) changed = true;
      return changed;
    });
  }

  bool _set<T>(ValueNotifier<T> notifier, T next) {
    if (_disposed || notifier.value == next) return false;
    notifier.value = next;
    return true;
  }

  void _batchUpdate(bool Function() mutate) {
    if (_disposed) return;
    if (mutate() && !_disposed) {
      notifyListeners();
    }
  }

  Future<void> _beforeSessionClose() {
    if (_disposed) {
      return _stopping ?? Future<void>.value();
    }
    if (_isPreview) {
      if (_isJoined.value || _isStarting.value) {
        return leave();
      }
      return Future<void>.value();
    }
    if (_voice != null || _creating != null || _session != null || _stopping != null) {
      return leave();
    }
    return Future<void>.value();
  }

  @override
  void dispose() {
    if (_disposed) return;
    ++_generation;
    if (_ownsSession) _endRequested = true;
    final previousStop = _stopping;
    final creating = _voice == null ? _creating : null;
    final voice = _voice;
    final session = _session;

    _disposed = true;
    _unbindVoice();
    _session = null;
    _approvalStates.clear();

    _presence.dispose();
    _caption.dispose();
    _isStarting.dispose();
    _isJoined.dispose();
    _isMuted.dispose();
    _isCameraEnabled.dispose();
    _cameraFacing.dispose();
    _failure.dispose();
    _call.dispose();
    _localParticipant.dispose();
    _liveUITurn.dispose();
    _toolCalls.dispose();
    _pendingApproval.dispose();
    _approvalState.dispose();

    if (voice != null || creating != null || session != null) {
      unawaited(
        _scheduleStop(
          endSession: _ownsSession,
          previousStop: previousStop,
          creating: creating,
          voice: voice,
          session: session,
        ),
      );
    } else if (_stopping == null) {
      _detachFromSession?.call();
      _detachFromSession = null;
    }

    super.dispose();
  }
}
