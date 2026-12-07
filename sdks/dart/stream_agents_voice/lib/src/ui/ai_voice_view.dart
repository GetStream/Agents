// Sibling Flutter package bridging internal UI helpers in stream_agents.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/internal.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';

import 'ai_camera_preview.dart';
import 'ai_caption_view.dart';
import 'ai_voice_builder.dart';
import 'ai_voice_visualizations.dart';

/// Visual style for the voice agent visualizer in [AIVoiceView] and [AIVoiceIndicator].
enum AIVoiceStyle {
  /// Soft drifting orb powered by [AIVoiceGlowView].
  orb,

  /// Flowing audio waveform powered by [AIVoiceWaveView].
  wave,
}

/// Drop-in voice call view powered by an [AIVoiceController].
///
/// Displays an optional top bar, local camera preview, an animated audio-reactive voice visualizer
/// ([AIVoiceIndicator] in [AIVoiceStyle.orb] or [AIVoiceStyle.wave]) with live status label,
/// closed captions ([AICaptionView]), optional live generative UI card ([uiBuilder]), pending
/// tool approval cards ([AIToolApprovalCard]), permission and error banners with retry, and a
/// voice call control bar ([AIVoiceControls]).
class AIVoiceView extends StatefulWidget {
  /// Creates an [AIVoiceView] bound to [voice].
  const AIVoiceView({
    super.key,
    required this.voice,
    this.style = AIVoiceStyle.orb,
    this.captionStyle = AICaptionStyle.pill,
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
    this.controlsBuilder,
    this.cameraPreviewBuilder,
    this.approvalBuilder,
    this.errorBuilder,
    this.onClose,
  });

  /// Voice controller managing the call lifecycle, presence, captions, camera, and approvals.
  final AIVoiceController voice;

  /// Built-in visualizer style when [visualizerBuilder] is `null`.
  final AIVoiceStyle style;

  /// Presentation style forwarded to the default [AICaptionView]. Defaults to [AICaptionStyle.pill].
  final AICaptionStyle captionStyle;

  /// Whether to automatically start [voice] once on mount when idle. Defaults to `false`.
  final bool autoStart;

  /// Optional microphone/camera permission check invoked before starting [voice].
  final Future<bool> Function()? onRequestPermission;

  /// Optional background color wrapping the voice view.
  final Color? backgroundColor;

  /// Optional top bar widget placed above the camera preview and visualizer.
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? topBarBuilder;

  /// Whether to display the local camera preview region.
  final bool showCameraPreview;

  /// Whether to display closed captions.
  final bool showCaptions;

  /// Whether to display pending tool approval cards.
  final bool showApprovalBanner;

  /// Whether to display the agent status label beneath the default visualizer.
  final bool showStatusLabel;

  /// Optional replacement for the default [AIVoiceIndicator].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? visualizerBuilder;

  /// Optional replacement for the default [AICaptionView].
  final Widget Function(BuildContext context, VoiceCaption? caption)? captionBuilder;

  /// Optional format-agnostic Generative UI builder rendered when [AIVoiceSnapshot.liveUITurn]
  /// carries a live [TurnUI] during the voice call.
  final Widget? Function(BuildContext context, Turn turn, AIUIDocument document)? uiBuilder;

  /// Optional replacement for the default [AIVoiceControls].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? controlsBuilder;

  /// Optional replacement for the default [AICameraPreview].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? cameraPreviewBuilder;

  /// Optional replacement for the default [AIToolApprovalCard].
  final Widget Function(
    BuildContext context,
    ToolApprovalRequest request,
    AIToolApprovalState state,
  )?
  approvalBuilder;

  /// Optional replacement for the default error banner when [AIVoiceSnapshot.failure] is non-null.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  errorBuilder;

  /// Callback invoked when the user taps the end/leave call button. Defaults to `voice.leave()`.
  final VoidCallback? onClose;

  @override
  State<AIVoiceView> createState() => _AIVoiceViewState();
}

class _AIVoiceViewState extends State<AIVoiceView> {
  bool _permissionDenied = false;

  @override
  void initState() {
    super.initState();
    if (widget.autoStart) {
      _scheduleAutoStart();
    }
  }

  @override
  void didUpdateWidget(AIVoiceView oldWidget) {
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

  @override
  Widget build(BuildContext context) {
    return AIVoiceBuilder(
      controller: widget.voice,
      builder: (context, snapshot, _) {
        final aiTheme = AITheme.of(context);
        final voiceTheme = AIVoiceTheme.of(context);
        final padding = voiceTheme.contentPadding ?? const EdgeInsets.all(16);

        final hasActiveCameraFeed =
            snapshot.isCameraEnabled && snapshot.call != null && snapshot.localParticipant != null;

        final Widget? cameraWidget;
        if (!widget.showCameraPreview) {
          cameraWidget = null;
        } else if (widget.cameraPreviewBuilder case final buildCamera?) {
          cameraWidget = buildCamera(context, snapshot);
        } else if (hasActiveCameraFeed) {
          cameraWidget = SizedBox(
            height: 220,
            width: double.infinity,
            child: AICameraPreview(voice: widget.voice),
          );
        } else {
          cameraWidget = null;
        }

        final visualizer =
            widget.visualizerBuilder?.call(context, snapshot) ??
            AIVoiceIndicator.fromSnapshot(
              snapshot,
              style: widget.style,
              showStatusLabel: widget.showStatusLabel,
            );

        void retry() => unawaited(
          _handleStart(camera: snapshot.isCameraEnabled, facing: snapshot.cameraFacing),
        );

        Widget? liveUIWidget;
        if (widget.uiBuilder case final buildUI?) {
          if (snapshot.liveUITurn case final turn? when turn.ui != null) {
            liveUIWidget = buildUI(context, turn, AIUIDocument.fromTurnUI(turn.ui!));
          }
        }

        final pendingApproval = snapshot.pendingApproval;
        final failure = snapshot.failure;

        final content = SafeArea(
          child: Padding(
            padding: padding,
            child: Column(
              spacing: 16,
              children: [
                if (widget.topBarBuilder case final buildTopBar?) buildTopBar(context, snapshot),
                ?cameraWidget,
                Expanded(child: Center(child: visualizer)),
                if (widget.showCaptions)
                  widget.captionBuilder?.call(context, snapshot.caption) ??
                      AICaptionView(caption: snapshot.caption, style: widget.captionStyle),
                if (liveUIWidget != null)
                  ConstrainedBox(
                    constraints: const BoxConstraints(maxHeight: 280),
                    child: SingleChildScrollView(child: liveUIWidget),
                  ),
                if (widget.showApprovalBanner && pendingApproval != null)
                  widget.approvalBuilder?.call(context, pendingApproval, snapshot.approvalState) ??
                      AIToolApprovalCard.fromRequest(
                        request: pendingApproval,
                        state: snapshot.approvalState,
                        onApprove: (req) => unawaited(widget.voice.approve(req)),
                        onDecline: (req) => unawaited(widget.voice.decline(req)),
                      ),
                if (_permissionDenied)
                  AIStatusBanner(
                    icon: Icons.mic_off_rounded,
                    message: 'Microphone permission is required to start voice.',
                    actionLabel: 'Try again',
                    isError: false,
                    padding: EdgeInsets.zero,
                    onAction: retry,
                  ),
                if (failure != null)
                  widget.errorBuilder?.call(context, failure, retry) ??
                      AIStatusBanner(
                        icon: Icons.error_outline_rounded,
                        message: failure.message,
                        padding: EdgeInsets.zero,
                        onAction: retry,
                      ),
                widget.controlsBuilder?.call(context, snapshot) ??
                    AIVoiceControls(
                      voice: widget.voice,
                      snapshot: snapshot,
                      onStart: retry,
                      onClose: widget.onClose ?? () => unawaited(widget.voice.leave()),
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
      },
    );
  }
}

/// Standalone audio-reactive voice visualizer with smoothed audio-level interpolation and an
/// animated status label.
class AIVoiceIndicator extends StatelessWidget {
  /// Creates an [AIVoiceIndicator].
  const AIVoiceIndicator({
    super.key,
    required this.state,
    this.style = AIVoiceStyle.orb,
    this.audioLevel,
    this.statusLabel,
    this.isUserSpeaking = false,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  });

  /// Creates an [AIVoiceIndicator] from an [AIVoiceSnapshot].
  AIVoiceIndicator.fromSnapshot(
    AIVoiceSnapshot snapshot, {
    super.key,
    this.style = AIVoiceStyle.orb,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  }) : state = snapshot.agentState,
       audioLevel = snapshot.presence.audioLevel,
       statusLabel = snapshot.statusLabel,
       isUserSpeaking = snapshot.isUserSpeaking;

  /// Current voice agent state driving the visualizer animation.
  final AIVoiceAgentState state;

  /// Built-in visualizer style ([AIVoiceStyle.orb] or [AIVoiceStyle.wave]).
  final AIVoiceStyle style;

  /// Optional normalized audio level in `[0.0, 1.0]`.
  final double? audioLevel;

  /// Optional human-readable status label rendered beneath the visualizer.
  final String? statusLabel;

  /// Whether the local user is currently speaking.
  final bool isUserSpeaking;

  /// Whether to show [statusLabel] beneath the visualizer. Defaults to `true`.
  final bool showStatusLabel;

  /// Optional explicit color palette overriding [AIVoiceTheme].
  final List<Color>? colors;

  /// Maximum width and height of the square visualizer canvas. Defaults to `320`.
  final double size;

  @override
  Widget build(BuildContext context) {
    final rawLevel = audioLevel;
    final hasAudioLevel = rawLevel != null && rawLevel.isFinite;
    final targetLevel = hasAudioLevel ? rawLevel.clamp(0.0, 1.0).toDouble() : 0.0;
    final label = statusLabel?.trim() ?? '';

    final aiTheme = AITheme.of(context);
    final voiceTheme = AIVoiceTheme.of(context);
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    final resolvedColors =
        colors ?? (isUserSpeaking ? voiceTheme.userColors : voiceTheme.agentColors);

    final indicatorCanvas = TweenAnimationBuilder<double>(
      tween: Tween<double>(end: targetLevel),
      duration: reduceMotion ? Duration.zero : const Duration(milliseconds: 140),
      curve: Curves.easeOut,
      builder: (context, smoothedLevel, _) {
        final effectiveLevel = hasAudioLevel ? smoothedLevel : null;
        return switch (style) {
          AIVoiceStyle.orb => AIVoiceGlowView(
            state: state,
            colors: resolvedColors,
            audioLevel: effectiveLevel,
          ),
          AIVoiceStyle.wave => AIVoiceWaveView(
            state: state,
            colors: resolvedColors,
            audioLevel: effectiveLevel,
          ),
        };
      },
    );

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

/// Standalone circular voice call controls bar bound to an [AIVoiceController].
class AIVoiceControls extends StatelessWidget {
  /// Creates an [AIVoiceControls] bar bound to [voice].
  const AIVoiceControls({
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
  final AIVoiceController voice;

  /// Optional pre-captured [AIVoiceSnapshot].
  final AIVoiceSnapshot? snapshot;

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

  Widget _buildControls(BuildContext context, AIVoiceSnapshot current) {
    final voiceTheme = AIVoiceTheme.of(context);
    final spacing = voiceTheme.controlSpacing ?? 24;
    final defaultBg = voiceTheme.controlBackgroundColor ?? Colors.grey.shade200;
    final defaultFg = voiceTheme.controlForegroundColor ?? Colors.black87;
    final activeBg =
        voiceTheme.activeControlBackgroundColor ?? Theme.of(context).colorScheme.primary;
    final activeFg = voiceTheme.activeControlForegroundColor ?? Colors.white;
    final endBg = voiceTheme.endCallBackgroundColor ?? Colors.red;
    final endFg = voiceTheme.endCallForegroundColor ?? Colors.white;

    if (showStartWhenIdle && !current.isJoined && !current.isStarting) {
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
          icon: current.isMuted ? Icons.mic_off_rounded : Icons.mic_rounded,
          tooltip: current.isMuted ? 'Unmute' : 'Mute',
          backgroundColor: current.isMuted ? endBg : defaultBg,
          foregroundColor: current.isMuted ? endFg : defaultFg,
          isSelected: current.isMuted,
          onPressed: () => unawaited(voice.toggleMute()),
        ),
        if (showCamera)
          _ControlButton(
            icon: current.isCameraEnabled ? Icons.videocam_rounded : Icons.videocam_off_rounded,
            tooltip: current.isCameraEnabled ? 'Turn camera off' : 'Turn camera on',
            backgroundColor: current.isCameraEnabled ? activeBg : defaultBg,
            foregroundColor: current.isCameraEnabled ? activeFg : defaultFg,
            isSelected: current.isCameraEnabled,
            onPressed: () => unawaited(voice.toggleCamera()),
          ),
        if (showCamera && current.isCameraEnabled)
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
    if (snapshot != null) {
      return _buildControls(context, snapshot!);
    }
    return AIVoiceBuilder(
      controller: voice,
      builder: (context, current, _) => _buildControls(context, current),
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
