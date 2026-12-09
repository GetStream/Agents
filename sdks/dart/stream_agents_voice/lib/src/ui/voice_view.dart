// Sibling Flutter package bridging internal UI helpers in stream_agents_ui.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/internal.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';

import 'voice_camera_preview.dart';
import 'voice_captions.dart';
import 'voice_tool_approval_card.dart';
import 'voice_tool_calls.dart';
import 'voice_builder.dart';
import 'voice_theme.dart';
import 'voice_visualizations.dart';

/// Visual style for the voice agent visualizer in [VoiceView] and [VoiceIndicator].
enum VoiceVisual {
  /// Soft drifting orb powered by [VoiceGlow].
  glow,

  /// Flowing audio waveform powered by [VoiceWave].
  wave,
}

/// Drop-in voice call view powered by an [VoiceController].
///
/// Displays an optional top bar, local camera preview, an animated audio-reactive voice visualizer
/// ([VoiceIndicator] in [VoiceVisual.glow] or [VoiceVisual.wave]) with live status label,
/// closed captions ([VoiceCaptions]), the live generative UI card of the agent's latest reply
/// ([uiBuilder], then [ui]), the tool
/// calls of the agent's answer ([VoiceToolCalls], or [toolCallsBuilder]), pending tool approval
/// cards ([VoiceToolApprovalCard]), permission and error banners with retry, and a
/// voice call control bar ([VoiceControls]).
///
/// Each slot subscribes narrowly to the [VoiceController] listenables it renders, so high-rate
/// audio-level updates never rebuild controls, camera preview, captions, or approval cards.
class VoiceView extends StatefulWidget {
  /// Creates an [VoiceView] bound to [voice].
  const VoiceView({
    super.key,
    required this.voice,
    this.visual = VoiceVisual.glow,
    this.autoStart = false,
    this.onRequestPermission,
    this.backgroundColor,
    this.topBarBuilder,
    this.showCameraPreview = true,
    this.showCaptions = true,
    this.showApprovalBanner = true,
    this.showStatusLabel = true,
    this.visualizerBuilder,
    this.captionBuilder,
    this.uiBuilder,
    this.ui,
    this.controlsBuilder,
    this.cameraPreviewBuilder,
    this.toolCallsBuilder,
    this.approvalBuilder,
    this.errorBuilder,
    this.onClose,
  });

  /// Voice controller managing the call lifecycle, presence, captions, camera, and approvals.
  final VoiceController voice;

  /// Built-in visualizer style when [visualizerBuilder] is `null`.
  final VoiceVisual visual;

  /// Whether to automatically start [voice] once on mount when idle. Defaults to `false`.
  final bool autoStart;

  /// Optional microphone/camera permission check invoked before starting [voice].
  final Future<bool> Function()? onRequestPermission;

  /// Optional background color wrapping the voice view.
  final Color? backgroundColor;

  /// Optional top bar widget placed above the camera preview and visualizer.
  final Widget Function(BuildContext context, VoiceSnapshot snapshot)? topBarBuilder;

  /// Whether to display the local camera preview region.
  final bool showCameraPreview;

  /// Whether to display closed captions.
  final bool showCaptions;

  /// Whether to display pending tool approval cards.
  final bool showApprovalBanner;

  /// Whether to display the agent status label beneath the default visualizer.
  final bool showStatusLabel;

  /// Optional replacement for the default [VoiceIndicator].
  final Widget Function(BuildContext context, VoiceSnapshot snapshot)? visualizerBuilder;

  /// Optional replacement for the default [VoiceCaptions].
  final Widget Function(BuildContext context, VoiceCaption? caption)? captionBuilder;

  /// Optional format-agnostic Generative UI builder rendered when [VoiceSnapshot.liveUITurn]
  /// carries a live [TurnUI] during the voice call.
  /// Asked first; `null` falls through to [ui].
  final Widget? Function(BuildContext context, Turn turn, AIUIDocument document)? uiBuilder;

  /// Optional host that draws the generated UI of [VoiceSnapshot.liveUITurn] with its renderers
  /// when [uiBuilder] builds nothing, as `AgentSessionView(ui:)` does in the chat. What the person
  /// does in it reaches the agent through the host's `send`.
  ///
  /// Each turn's UI is kept in the host, by the turn's id, until the host is disposed: give the
  /// call a host of its own, disposed with the call's screen, to free it with the call.
  final AIUIHost? ui;

  /// Optional replacement for the default [VoiceControls].
  final Widget Function(BuildContext context, VoiceSnapshot snapshot)? controlsBuilder;

  /// Optional replacement for the default [VoiceCameraPreview].
  final Widget Function(BuildContext context, VoiceSnapshot snapshot)? cameraPreviewBuilder;

  /// Optional replacement for the default [VoiceToolCalls]: the tools the agent calls for its
  /// latest answer on the call ([VoiceController.toolCalls]), as the chat's rows show them. Shown
  /// only while there is one.
  final Widget Function(BuildContext context, List<AIToolCallPart> toolCalls)? toolCallsBuilder;

  /// Optional replacement for the default [ToolApprovalCard].
  final Widget Function(
    BuildContext context,
    ToolApprovalRequest request,
    AIToolApprovalState state,
  )?
  approvalBuilder;

  /// Optional replacement for the default error banner when [VoiceSnapshot.failure] is non-null.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  errorBuilder;

  /// Callback invoked when the user taps the end/leave call button. Defaults to `voice.leave()`.
  final VoidCallback? onClose;

  @override
  State<VoiceView> createState() => _VoiceViewState();
}

class _VoiceViewState extends State<VoiceView> {
  bool _permissionDenied = false;

  @override
  void initState() {
    super.initState();
    if (widget.autoStart) {
      _scheduleAutoStart();
    }
  }

  @override
  void didUpdateWidget(VoiceView oldWidget) {
    super.didUpdateWidget(oldWidget);
    final controllerChanged = !identical(oldWidget.voice, widget.voice);
    if (controllerChanged && _permissionDenied) {
      _permissionDenied = false;
    }
    if (widget.autoStart && (!oldWidget.autoStart || controllerChanged)) {
      _scheduleAutoStart();
    }
  }

  void _scheduleAutoStart() {
    if (widget.voice.isJoined.value || widget.voice.isStarting.value) return;
    scheduleMicrotask(() {
      if (mounted) {
        unawaited(_handleStart(onlyIfIdle: true));
      }
    });
  }

  Future<void> _handleStart({bool? camera, CameraFacing? facing, bool onlyIfIdle = false}) async {
    if (!mounted) return;
    final voice = widget.voice;
    if (onlyIfIdle && (voice.isJoined.value || voice.isStarting.value)) {
      return;
    }

    final requestPermission = widget.onRequestPermission;
    if (requestPermission != null) {
      final granted = await requestPermission();
      if (!mounted) return;
      if (!granted) {
        if (!_permissionDenied) {
          setState(() => _permissionDenied = true);
        }
        return;
      }
    }

    if (_permissionDenied && mounted) {
      setState(() => _permissionDenied = false);
    }

    await voice.start(
      camera: camera ?? voice.isCameraEnabled.value,
      facing: facing ?? voice.cameraFacing.value,
    );
  }

  void _retry() => unawaited(
    _handleStart(
      camera: widget.voice.isCameraEnabled.value,
      facing: widget.voice.cameraFacing.value,
    ),
  );

  @override
  Widget build(BuildContext context) {
    final voice = widget.voice;
    final aiTheme = AITheme.of(context);
    final voiceTheme = VoiceTheme.of(context);
    final padding = voiceTheme.contentPadding ?? const EdgeInsets.all(16);

    final Widget? cameraWidget;
    if (!widget.showCameraPreview) {
      cameraWidget = null;
    } else if (widget.cameraPreviewBuilder case final buildCamera?) {
      cameraWidget = VoiceBuilder(
        controller: voice,
        builder: (context, snapshot, _) => buildCamera(context, snapshot),
      );
    } else {
      cameraWidget = ListenableBuilder(
        listenable: Listenable.merge([voice.isCameraEnabled, voice.call, voice.localParticipant]),
        builder: (context, _) {
          final active =
              voice.isCameraEnabled.value &&
              voice.call.value != null &&
              voice.localParticipant.value != null;
          if (!active) return const SizedBox.shrink();
          return SizedBox(
            height: 220,
            width: double.infinity,
            child: VoiceCameraPreview(voice: voice),
          );
        },
      );
    }

    final Widget visualizer = widget.visualizerBuilder != null
        ? VoiceBuilder(
            controller: voice,
            builder: (context, snapshot, _) => widget.visualizerBuilder!(context, snapshot),
          )
        : ValueListenableBuilder<VoicePresence>(
            valueListenable: voice.presence,
            builder: (context, presence, _) => VoiceIndicator(
              state: presence.agentState,
              visual: widget.visual,
              audioLevel: presence.audioLevel,
              statusLabel: presence.statusLabel,
              isUserSpeaking: presence.isUserSpeaking,
              showStatusLabel: widget.showStatusLabel,
            ),
          );

    final content = SafeArea(
      child: Padding(
        padding: padding,
        child: Column(
          spacing: 16,
          children: [
            if (widget.topBarBuilder case final buildTopBar?)
              VoiceBuilder(
                controller: voice,
                builder: (context, snapshot, _) => buildTopBar(context, snapshot),
              ),
            ?cameraWidget,
            Expanded(child: Center(child: visualizer)),
            if (widget.showCaptions)
              if (widget.captionBuilder case final buildCaption?)
                ValueListenableBuilder<VoiceCaption?>(
                  valueListenable: voice.caption,
                  builder: (context, caption, _) => buildCaption(context, caption),
                )
              else
                VoiceCaptions.controller(voice),
            if (widget.uiBuilder != null || widget.ui != null)
              ValueListenableBuilder<Turn?>(
                valueListenable: voice.liveUITurn,
                builder: (context, turn, _) {
                  final turnUI = turn?.ui;
                  if (turn == null || turnUI == null) return const SizedBox.shrink();
                  final document = AIUIDocument.fromTurnUI(turnUI);
                  var uiWidget = widget.uiBuilder?.call(context, turn, document);
                  if (uiWidget == null) {
                    if (widget.ui case final host?) {
                      final view = AIUIView(host: host, document: document, messageId: turn.id);
                      if (view.canShow) uiWidget = view;
                    }
                  }
                  if (uiWidget == null) return const SizedBox.shrink();
                  return ConstrainedBox(
                    constraints: const BoxConstraints(maxHeight: 280),
                    child: SingleChildScrollView(child: uiWidget),
                  );
                },
              ),
            ValueListenableBuilder<List<AIToolCallPart>>(
              valueListenable: voice.toolCalls,
              builder: (context, toolCalls, _) {
                if (toolCalls.isEmpty) return const SizedBox.shrink();
                return widget.toolCallsBuilder?.call(context, toolCalls) ??
                    VoiceToolCalls(toolCalls: toolCalls);
              },
            ),
            if (widget.showApprovalBanner)
              if (widget.approvalBuilder case final buildApproval?)
                ListenableBuilder(
                  listenable: Listenable.merge([voice.pendingApproval, voice.approvalState]),
                  builder: (context, _) {
                    final request = voice.pendingApproval.value;
                    if (request == null) return const SizedBox.shrink();
                    return buildApproval(context, request, voice.approvalState.value);
                  },
                )
              else
                VoiceToolApprovalCard(voice: voice),
            if (_permissionDenied)
              AIStatusBanner(
                icon: Icons.mic_off_rounded,
                message: 'Microphone permission is required to start voice.',
                actionLabel: 'Try again',
                isError: false,
                padding: EdgeInsets.zero,
                onAction: _retry,
              ),
            ValueListenableBuilder<AgentsException?>(
              valueListenable: voice.failure,
              builder: (context, failure, _) {
                if (failure == null) return const SizedBox.shrink();
                return widget.errorBuilder?.call(context, failure, _retry) ??
                    AIStatusBanner(
                      icon: Icons.error_outline_rounded,
                      message: failure.message,
                      padding: EdgeInsets.zero,
                      onAction: _retry,
                    );
              },
            ),
            if (widget.controlsBuilder case final buildControls?)
              VoiceBuilder(
                controller: voice,
                builder: (context, snapshot, _) => buildControls(context, snapshot),
              )
            else
              VoiceControls(
                voice: voice,
                onStart: _retry,
                onClose: widget.onClose ?? () => unawaited(voice.leave()),
              ),
          ],
        ),
      ),
    );

    final effectiveBg =
        widget.backgroundColor ??
        aiTheme.backgroundColor ??
        Theme.of(context).scaffoldBackgroundColor;
    return ColoredBox(color: effectiveBg, child: content);
  }
}

/// Standalone audio-reactive voice visualizer with an animated status label.
class VoiceIndicator extends StatelessWidget {
  /// Creates an [VoiceIndicator].
  const VoiceIndicator({
    super.key,
    required this.state,
    this.visual = VoiceVisual.glow,
    this.audioLevel,
    this.statusLabel,
    this.isUserSpeaking = false,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  });

  /// Creates an [VoiceIndicator] from an [VoiceSnapshot].
  VoiceIndicator.fromSnapshot(
    VoiceSnapshot snapshot, {
    super.key,
    this.visual = VoiceVisual.glow,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  }) : state = snapshot.agentState,
       audioLevel = snapshot.presence.audioLevel,
       statusLabel = snapshot.statusLabel,
       isUserSpeaking = snapshot.isUserSpeaking;

  /// Current voice agent state driving the visualizer animation.
  final VoiceAgentState state;

  /// Built-in visualizer style ([VoiceVisual.glow] or [VoiceVisual.wave]).
  final VoiceVisual visual;

  /// Optional normalized audio level in `[0.0, 1.0]`.
  final double? audioLevel;

  /// Optional human-readable status label rendered beneath the visualizer.
  final String? statusLabel;

  /// Whether the local user is currently speaking.
  final bool isUserSpeaking;

  /// Whether to show [statusLabel] beneath the visualizer. Defaults to `true`.
  final bool showStatusLabel;

  /// Optional explicit color palette overriding [VoiceTheme].
  final List<Color>? colors;

  /// Maximum width and height of the square visualizer canvas. Defaults to `320`.
  final double size;

  @override
  Widget build(BuildContext context) {
    final rawLevel = audioLevel;
    final effectiveLevel = rawLevel != null && rawLevel.isFinite
        ? rawLevel.clamp(0.0, 1.0).toDouble()
        : null;
    final label = statusLabel?.trim() ?? '';

    final aiTheme = AITheme.of(context);
    final voiceTheme = VoiceTheme.of(context);
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    final resolvedColors =
        colors ?? (isUserSpeaking ? voiceTheme.userColors : voiceTheme.agentColors);

    // VoiceVisualizationDriver smooths audioLevel internally at 60 Hz; pass directly without
    // spawning a redundant TweenAnimationBuilder.
    final indicatorCanvas = switch (visual) {
      VoiceVisual.glow => VoiceGlow(
        state: state,
        colors: resolvedColors,
        audioLevel: effectiveLevel,
      ),
      VoiceVisual.wave => VoiceWave(
        state: state,
        colors: resolvedColors,
        audioLevel: effectiveLevel,
      ),
    };

    final statusWidget = showStatusLabel && label.isNotEmpty
        ? AnimatedSwitcher(
            duration: reduceMotion ? Duration.zero : const Duration(milliseconds: 200),
            child: Text(
              label,
              key: ValueKey(label),
              style: TextStyle(
                color: aiTheme.textSecondaryColor,
                fontSize: 15,
                fontWeight: FontWeight.w500,
              ),
            ),
          )
        : null;

    return LayoutBuilder(
      builder: (context, constraints) {
        final Widget boundedVisual = constraints.hasBoundedHeight
            ? Flexible(
                child: ConstrainedBox(
                  constraints: BoxConstraints(maxWidth: size, maxHeight: size),
                  child: AspectRatio(aspectRatio: 1, child: indicatorCanvas),
                ),
              )
            : SizedBox.square(dimension: size, child: indicatorCanvas);

        return Column(
          mainAxisSize: MainAxisSize.min,
          mainAxisAlignment: MainAxisAlignment.center,
          spacing: 16,
          children: [boundedVisual, ?statusWidget],
        );
      },
    );
  }
}

/// Standalone circular voice call controls bar bound to an [VoiceController].
class VoiceControls extends StatelessWidget {
  /// Creates an [VoiceControls] bar bound to [voice].
  const VoiceControls({
    super.key,
    required this.voice,
    this.snapshot,
    this.onStart,
    this.onClose,
    this.showStartWhenIdle = false,
    this.showCamera = true,
    this.startLabel = 'Talk',
  });

  /// Voice controller receiving mute, camera, start, and leave actions.
  final VoiceController voice;

  /// Optional pre-captured [VoiceSnapshot].
  final VoiceSnapshot? snapshot;

  /// Optional callback invoked when the idle start button is tapped.
  final VoidCallback? onStart;

  /// Optional callback invoked when the end call button is tapped.
  final VoidCallback? onClose;

  /// Whether to render a prominent start button when idle. Defaults to `false`.
  final bool showStartWhenIdle;

  /// Whether to include the camera toggle and lens-switch buttons. Defaults to `true`.
  final bool showCamera;

  /// Label for the idle start button. Defaults to `'Talk'`.
  final String startLabel;

  Widget _buildControls(
    BuildContext context, {
    required bool isJoined,
    required bool isStarting,
    required bool isMuted,
    required bool isCameraEnabled,
  }) {
    final voiceTheme = VoiceTheme.of(context);
    final spacing = voiceTheme.controlSpacing ?? 24;
    final defaultBg = voiceTheme.controlBackgroundColor ?? Colors.grey.shade200;
    final defaultFg = voiceTheme.controlForegroundColor ?? Colors.black87;
    final activeBg =
        voiceTheme.activeControlBackgroundColor ?? Theme.of(context).colorScheme.primary;
    final activeFg = voiceTheme.activeControlForegroundColor ?? Colors.white;
    final endBg = voiceTheme.endCallBackgroundColor ?? Colors.red;
    final endFg = voiceTheme.endCallForegroundColor ?? Colors.white;

    if (showStartWhenIdle && !isJoined && !isStarting) {
      final handleStart = onStart ?? () => unawaited(voice.start());
      return Row(
        mainAxisAlignment: MainAxisAlignment.center,
        spacing: spacing,
        children: [
          Semantics(
            button: true,
            label: startLabel,
            child: FilledButton.icon(
              onPressed: handleStart,
              icon: const Icon(Icons.mic_rounded, size: 22),
              label: Text(startLabel),
              style: FilledButton.styleFrom(
                backgroundColor: activeBg,
                foregroundColor: activeFg,
                shape: const StadiumBorder(),
                padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 16),
              ),
            ),
          ),
          if (onClose case final closeCallback?)
            _ControlButton(
              icon: Icons.close_rounded,
              tooltip: 'Close',
              backgroundColor: defaultBg,
              foregroundColor: defaultFg,
              onPressed: closeCallback,
            ),
        ],
      );
    }

    final handleClose = onClose ?? () => unawaited(voice.leave());
    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      spacing: spacing,
      children: [
        _ControlButton(
          icon: isMuted ? Icons.mic_off_rounded : Icons.mic_rounded,
          tooltip: isMuted ? 'Unmute' : 'Mute',
          backgroundColor: isMuted ? endBg : defaultBg,
          foregroundColor: isMuted ? endFg : defaultFg,
          isSelected: isMuted,
          onPressed: () => unawaited(voice.toggleMute()),
        ),
        if (showCamera)
          _ControlButton(
            icon: isCameraEnabled ? Icons.videocam_rounded : Icons.videocam_off_rounded,
            tooltip: isCameraEnabled ? 'Turn camera off' : 'Turn camera on',
            backgroundColor: isCameraEnabled ? activeBg : defaultBg,
            foregroundColor: isCameraEnabled ? activeFg : defaultFg,
            isSelected: isCameraEnabled,
            onPressed: () => unawaited(voice.toggleCamera()),
          ),
        if (showCamera && isCameraEnabled)
          _ControlButton(
            icon: Icons.cameraswitch_rounded,
            tooltip: 'Switch camera',
            backgroundColor: defaultBg,
            foregroundColor: defaultFg,
            onPressed: () => unawaited(voice.switchCamera()),
          ),
        _ControlButton(
          icon: Icons.call_end_rounded,
          tooltip: 'End call',
          backgroundColor: endBg,
          foregroundColor: endFg,
          onPressed: handleClose,
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    if (snapshot case final current?) {
      return _buildControls(
        context,
        isJoined: current.isJoined,
        isStarting: current.isStarting,
        isMuted: current.isMuted,
        isCameraEnabled: current.isCameraEnabled,
      );
    }
    return ListenableBuilder(
      listenable: Listenable.merge([
        voice.isJoined,
        voice.isStarting,
        voice.isMuted,
        voice.isCameraEnabled,
      ]),
      builder: (context, _) => _buildControls(
        context,
        isJoined: voice.isJoined.value,
        isStarting: voice.isStarting.value,
        isMuted: voice.isMuted.value,
        isCameraEnabled: voice.isCameraEnabled.value,
      ),
    );
  }
}

class _ControlButton extends StatelessWidget {
  const _ControlButton({
    required this.icon,
    required this.tooltip,
    required this.backgroundColor,
    required this.foregroundColor,
    required this.onPressed,
    this.isSelected = false,
  });

  final IconData icon;
  final String tooltip;
  final Color backgroundColor;
  final Color foregroundColor;
  final VoidCallback onPressed;
  final bool isSelected;

  @override
  Widget build(BuildContext context) {
    return Semantics(
      button: true,
      selected: isSelected,
      label: tooltip,
      child: Material(
        color: backgroundColor,
        shape: const CircleBorder(),
        clipBehavior: Clip.antiAlias,
        child: IconButton(
          tooltip: tooltip,
          iconSize: 26,
          padding: const EdgeInsets.all(14),
          color: foregroundColor,
          icon: Icon(icon),
          onPressed: onPressed,
        ),
      ),
    );
  }
}
