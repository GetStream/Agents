import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart' as genui_ai;
import 'package:stream_chat_flutter_ai_a2ui/stream_chat_flutter_ai_a2ui.dart';
import 'package:stream_chat_flutter_ai_openui/stream_chat_flutter_ai_openui.dart';
import 'package:stream_core_flutter/core.dart';

import 'agent_chat.dart';
import 'brand_theme.dart';
import 'permissions.dart';
import 'smooth_size.dart';
import 'trip_components.dart';

/// Talking to Juno, full screen, in the conversation that was open.
///
/// Backed by [VoiceController] (`chat.voice`), which starts voice on the chat's own session,
/// tracks smoothed speaker activity, speech-paced captions, live generated UI turns, camera feed,
/// and tool approvals, and hands cleanly back to chat on leave.
class VoiceScreen extends StatefulWidget {
  const VoiceScreen({super.key, required this.chat});

  /// The open conversation whose attached [VoiceController] drives this call.
  final AgentChat chat;

  @override
  State<VoiceScreen> createState() => _VoiceScreenState();
}

class _VoiceScreenState extends State<VoiceScreen> with WidgetsBindingObserver {
  String? _permissionFailure;

  /// The permission [_permissionFailure] says the person denied, which they give in Settings.
  Permission? _refused;

  VoiceController get _voice => widget.chat.voice;

  /// Follows whether the agent is on the call, once the call's session is known.
  StreamSubscription<Conversation>? _onCall;

  late final genui_ai.AIUIHost _voiceUI = genui_ai.AIUIHost(
    components: TripComponents.all,
    renderers: [
      A2UIRenderer(onError: (error, _) => debugPrint('Voice A2UI: $error')),
      OpenUIRenderer(onError: (error, _) => debugPrint('Voice OpenUI: $error')),
    ],
    send: (action) => widget.chat.sendUIAction(
      AIUIAction(
        messageId: action.messageId,
        format: AIUIFormat(action.format),
        name: action.name,
        label: action.label,
        payload: action.payload,
      ),
    ),
  );

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _voice.addListener(_onVoiceChanged);
    unawaited(_start());
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) unawaited(_permissionsChanged());
  }

  void _onVoiceChanged() {
    final session = _voice.voiceSession?.session;
    // The agent ending the conversation closes voice mode and returns to chat.
    if (session?.state is Ended) _close();
    // Voice stopped, here or on another device, carries the conversation on in writing: go back
    // to it. Only the agent leaving counts, not the call's session arriving.
    if (session != null && _onCall == null) {
      var wasOnCall = session.isOnCall;
      _onCall = session.conversation.stream.listen((conversation) {
        final left = wasOnCall && !conversation.isOnCall;
        wasOnCall = conversation.isOnCall;
        if (left) _close();
      });
    }
  }

  /// Looks at the permissions again once the app is back, such as from Settings or from the
  /// system's own question.
  Future<void> _permissionsChanged() async {
    final refused = _refused;
    if (refused != null) {
      if (!await Permissions.has([refused]) || !mounted || _refused != refused) return;
      setState(() {
        _permissionFailure = null;
        _refused = null;
      });
      if (refused == Permission.microphone && !_voice.isJoined.value && !_voice.isStarting.value) {
        unawaited(_start());
      }
      return;
    }
    if ((!_voice.isJoined.value && !_voice.isStarting.value) || _permissionFailure != null) return;
    if (await Permissions.has([Permission.microphone]) || !mounted || _permissionFailure != null) {
      return;
    }
    setState(() {
      _permissionFailure = 'Talking to Juno needs the microphone.';
      _refused = Permission.microphone;
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _voice.removeListener(_onVoiceChanged);
    unawaited(_onCall?.cancel());
    _voiceUI.dispose();
    unawaited(_voice.leave());
    super.dispose();
  }

  Future<void> _start() async {
    if (!await Permissions.allOf([Permission.microphone], needed: true)) {
      if (mounted) {
        setState(() {
          _permissionFailure = 'Talking to Juno needs the microphone.';
          _refused = Permission.microphone;
        });
      }
      return;
    }
    if (!mounted) return;
    await _voice.start();
  }

  /// Goes back to the chat, once: the agent ending the call can be heard more than once, and
  /// the person may already be on their way back.
  void _close() {
    if (mounted && (ModalRoute.of(context)?.isCurrent ?? false)) {
      Navigator.of(context).pop();
    }
  }

  Future<void> _toggleCamera(bool enabled) async {
    try {
      if (!enabled && !await Permissions.allOf([Permission.camera], needed: true)) {
        if (mounted) {
          setState(() {
            _permissionFailure = 'Showing Juno the camera needs the camera.';
            _refused = Permission.camera;
          });
        }
        return;
      }
      if (_permissionFailure != null) {
        setState(() {
          _permissionFailure = null;
          _refused = null;
        });
      }
      await _voice.setCameraEnabled(!enabled);
    } on Object catch (error) {
      if (mounted) setState(() => _permissionFailure = '$error');
    }
  }

  String? _failureText(AgentsException? error) {
    if (_permissionFailure case final permission?) return permission;
    if (error == null) return null;
    if (error is ReportedException) {
      return switch (error.context) {
        'stt' => "Juno can't hear you right now: speech recognition isn't working.",
        'llm' || 'sts' => "Juno can't answer right now: its model isn't working.",
        'tts' => "Juno can't speak right now: its voice isn't working.",
        _ => "Something went wrong on Juno's side.",
      };
    }
    return error.message;
  }

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final text = context.streamTextTheme;
    final voiceTheme = VoiceTheme.of(context);
    final reduceMotion = MediaQuery.disableAnimationsOf(context);

    return Scaffold(
      body: SafeArea(
        child: VoiceBuilder(
          controller: _voice,
          builder: (context, snapshot, _) {
            final failure = _failureText(snapshot.failure);
            final statusLabel = snapshot.statusLabel.isEmpty ? ' ' : snapshot.statusLabel;

            return Column(
              spacing: 16,
              children: [
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Align(
                    alignment: Alignment.centerRight,
                    child: StreamButton.icon(
                      style: .secondary,
                      type: .outline,
                      tooltip: 'Back to chat',
                      onPressed: _close,
                      icon: Icon(context.streamIcons.xmark),
                    ),
                  ),
                ),
                if (snapshot.isCameraEnabled && snapshot.call != null)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: SizedBox(
                      height: 260,
                      width: double.infinity,
                      child: VoiceCameraPreview(
                        voice: _voice,
                        borderRadius: BorderRadius.all(context.streamRadius.xl),
                        placeholder: ColoredBox(color: colors.backgroundSurfaceSubtle),
                      ),
                    ),
                  ),
                Expanded(
                  child: Column(
                    spacing: 16,
                    children: [
                      // The glow shrinks to what is left, as the camera's preview takes room.
                      Expanded(
                        child: Column(
                          mainAxisAlignment: MainAxisAlignment.center,
                          spacing: 16,
                          children: [
                            Flexible(
                              child: ConstrainedBox(
                                constraints: const BoxConstraints(maxWidth: 320, maxHeight: 320),
                                child: AspectRatio(
                                  aspectRatio: 1,
                                  child: VoiceGlow(
                                    state: snapshot.agentState,
                                    colors: snapshot.isUserSpeaking
                                        ? voiceTheme.userColors
                                        : voiceTheme.agentColors,
                                    audioLevel: snapshot.presence.audioLevel,
                                  ),
                                ),
                              ),
                            ),
                            AnimatedSwitcher(
                              duration: const Duration(milliseconds: 200),
                              child: Text(
                                statusLabel,
                                key: ValueKey(statusLabel),
                                style: text.bodyEmphasis.copyWith(color: colors.textSecondary),
                              ),
                            ),
                          ],
                        ),
                      ),
                      Column(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          // Two lines' room whether or not a caption is up, so the glow never moves.
                          SizedBox(
                            height: 72,
                            width: double.infinity,
                            child: Align(
                              alignment: Alignment.bottomCenter,
                              child: Padding(
                                padding: const EdgeInsets.symmetric(horizontal: 16),
                                child: VoiceCaptions(caption: snapshot.caption, showSpeaker: false),
                              ),
                            ),
                          ),
                          // The card comes up from below and grows as Juno writes it, which moves
                          // the glow above it: both ease into place. A newer card takes its place.
                          SmoothSize(
                            duration: const Duration(milliseconds: 400),
                            curve: Curves.easeOutCubic,
                            child: AnimatedSwitcher(
                              duration: reduceMotion
                                  ? Duration.zero
                                  : const Duration(milliseconds: 300),
                              transitionBuilder: (child, animation) => FadeTransition(
                                opacity: animation,
                                child: SlideTransition(
                                  position: animation.drive(
                                    Tween(
                                      begin: const Offset(0, 0.25),
                                      end: Offset.zero,
                                    ).chain(CurveTween(curve: Curves.easeOut)),
                                  ),
                                  child: child,
                                ),
                              ),
                              child: switch (snapshot.liveUITurn) {
                                final Turn turn => Padding(
                                  key: const ValueKey('card'),
                                  padding: const EdgeInsets.only(top: 16),
                                  child: ConstrainedBox(
                                    constraints: const BoxConstraints(maxHeight: 300),
                                    child: SingleChildScrollView(
                                      padding: const EdgeInsets.symmetric(horizontal: 16),
                                      child: AgentChatScope(
                                        chat: widget.chat,
                                        child: BrandThemeScope(
                                          child: _VoiceLiveUI(host: _voiceUI, turn: turn),
                                        ),
                                      ),
                                    ),
                                  ),
                                ),
                                _ => const SizedBox(width: double.infinity),
                              },
                            ),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
                // The tools Juno calls for its answer on the call, until it starts to talk.
                if (snapshot.toolCalls.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: VoiceToolCalls(toolCalls: snapshot.toolCalls),
                  ),
                if (snapshot.pendingApproval != null)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: VoiceToolApprovalCard(voice: _voice),
                  ),
                if (failure != null)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: Text(
                      failure,
                      textAlign: TextAlign.center,
                      style: text.captionDefault.copyWith(color: colors.accentError),
                    ),
                  ),
                if (_permissionFailure != null && _refused != null)
                  StreamButton(
                    onPressed: Permissions.openSettings,
                    type: .ghost,
                    size: .small,
                    child: const Text('Open settings'),
                  ),
                if (_refused != Permission.microphone)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 16),
                    child: _CallControls(
                      voice: _voice,
                      snapshot: snapshot,
                      onCamera: () => unawaited(_toggleCamera(snapshot.isCameraEnabled)),
                      onHangUp: _close,
                    ),
                  ),
              ],
            );
          },
        ),
      ),
    );
  }
}

/// The camera, mute, and back to the chat.
class _CallControls extends StatelessWidget {
  const _CallControls({
    required this.voice,
    required this.snapshot,
    required this.onCamera,
    required this.onHangUp,
  });

  final VoiceController voice;
  final VoiceSnapshot snapshot;
  final VoidCallback onCamera;
  final VoidCallback onHangUp;

  @override
  Widget build(BuildContext context) {
    final icons = context.streamIcons;
    final joined = snapshot.isJoined;
    final camera = snapshot.isCameraEnabled;
    final muted = snapshot.isMuted;

    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      spacing: 24,
      children: [
        StreamButton.icon(
          style: .secondary,
          size: .large,
          isSelected: camera,
          tooltip: camera ? 'Stop showing Juno' : 'Show Juno the camera',
          onPressed: joined ? onCamera : null,
          icon: Icon(camera ? icons.videoFill : icons.videoOffFill),
        ),
        StreamButton.icon(
          style: .secondary,
          size: .large,
          isSelected: muted,
          tooltip: muted ? 'Unmute' : 'Mute',
          onPressed: joined ? () => unawaited(voice.toggleMute()) : null,
          icon: Icon(muted ? icons.voiceOffFill : icons.voiceFill),
        ),
        StreamButton.icon(
          style: .destructive,
          size: .large,
          tooltip: 'Hang up',
          onPressed: onHangUp,
          icon: Icon(icons.phoneDownFill),
        ),
      ],
    );
  }
}

class _VoiceTurnMessage with genui_ai.AIMessage {
  _VoiceTurnMessage(this.turn, this.uiDocument);

  final Turn turn;

  @override
  final genui_ai.AIUIDocument uiDocument;

  @override
  String get id => turn.id;

  @override
  genui_ai.AIMessageRole get role => genui_ai.AIMessageRole.assistant;

  @override
  String get text => turn.text;

  @override
  bool get isGenerating => turn.ui?.isStreaming ?? false;

  @override
  List<genui_ai.AIMessagePart> get parts => const [];

  @override
  List<genui_ai.AIMessageAttachment> get attachments => const [];

  @override
  String? reasoningText(genui_ai.AIReasoningPart step) => null;
}

class _VoiceLiveUI extends StatelessWidget {
  const _VoiceLiveUI({required this.host, required this.turn});

  final genui_ai.AIUIHost host;
  final Turn turn;

  @override
  Widget build(BuildContext context) {
    final ui = turn.ui;
    if (ui == null) return const SizedBox.shrink();
    final document = genui_ai.AIUIDocument.fromCustomData({'ai_ui': ui.customData});
    if (document == null) return const SizedBox.shrink();
    host.receive([_VoiceTurnMessage(turn, document)]);
    return genui_ai.AIUIView(host: host, document: document, messageId: turn.id);
  }
}
