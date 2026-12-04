import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/rtc/rtc.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_approval_banner.dart';
import 'agent_builders.dart';
import 'agent_camera_preview.dart';
import 'agent_caption_view.dart';
import 'agent_voice_theme.dart';

/// Visual style for the voice agent visualizer in [AgentVoiceView] and [AgentVoiceIndicator].
enum AgentVoiceStyle {
  /// Soft drifting orb powered by [AIVoiceGlowView].
  orb,

  /// Flowing audio waveform powered by [AIVoiceWaveView].
  wave,
}

/// Drop-in voice call view powered by an [AIVoiceController].
///
/// Displays an optional top bar, local camera preview, an animated audio-reactive voice visualizer
/// ([AgentVoiceIndicator] in [AgentVoiceStyle.orb] or [AgentVoiceStyle.wave]) with live status
/// label, tail-fitted or fading closed captions, pending tool approval cards, permission and error
/// banners with retry, and a voice call control bar ([AgentVoiceControls]).
///
/// Every visual region can be replaced individually with a slot builder. Works out of the box
/// inside a plain [MaterialApp] without manual [StreamTheme] or [AgentVoiceTheme] registration.
class AgentVoiceView extends StatefulWidget {
  /// Creates an [AgentVoiceView] bound to [voice].
  const AgentVoiceView({
    super.key,
    required this.voice,
    this.style = AgentVoiceStyle.orb,
    this.captionStyle = AgentCaptionStyle.pill,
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
    this.controlsBuilder,
    this.cameraPreviewBuilder,
    this.approvalBuilder,
    this.errorBuilder,
    this.onClose,
  });

  /// Voice controller managing the call lifecycle, presence, captions, camera, and approvals.
  final AIVoiceController voice;

  /// Built-in visualizer style when [visualizerBuilder] is `null`.
  final AgentVoiceStyle style;

  /// Presentation style forwarded to the default [AgentCaptionView] when [captionBuilder] is
  /// `null`. Defaults to [AgentCaptionStyle.pill].
  final AgentCaptionStyle captionStyle;

  /// Whether to automatically start [voice] once on mount when it is neither joined nor starting.
  ///
  /// Defaults to `false`. When [onRequestPermission] is also provided, permission is requested
  /// first before calling [AIVoiceController.start].
  final bool autoStart;

  /// Optional microphone/camera permission check invoked before starting [voice].
  ///
  /// When this returns `false`, [AIVoiceController.start] is skipped and a permission-needed
  /// message with a retry action is displayed instead.
  final Future<bool> Function()? onRequestPermission;

  /// Optional background color wrapping the voice view.
  ///
  /// When non-null, wraps the view in a [ColoredBox] (supporting [Colors.transparent] over custom
  /// gradients or backdrops).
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

  /// Optional replacement for the default [AgentVoiceIndicator].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? visualizerBuilder;

  /// Optional replacement for the default [AgentCaptionView].
  final Widget Function(BuildContext context, VoiceCaption? caption)? captionBuilder;

  /// Optional replacement for the default [AgentVoiceControls].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? controlsBuilder;

  /// Optional replacement for the default [AgentCameraPreview].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? cameraPreviewBuilder;

  /// Optional replacement for the default [AgentApprovalBanner].
  final Widget Function(
    BuildContext context,
    ToolApprovalRequest request,
    AIToolApprovalState state,
  )?
  approvalBuilder;

  /// Optional replacement for the default error banner when [AIVoiceSnapshot.failure] is non-null.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  errorBuilder;

  /// Callback invoked when the user taps the end/leave call button.
  ///
  /// Defaults to calling [AIVoiceController.leave].
  final VoidCallback? onClose;

  @override
  State<AgentVoiceView> createState() => _AgentVoiceViewState();
}

class _AgentVoiceViewState extends State<AgentVoiceView> {
  bool _permissionDenied = false;

  @override
  void initState() {
    super.initState();
    if (widget.autoStart) {
      _scheduleAutoStart();
    }
  }

  @override
  void didUpdateWidget(AgentVoiceView oldWidget) {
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
    return EnsureStreamTheme(
      child: AgentVoiceBuilder(
        controller: widget.voice,
        builder: (context, snapshot, _) {
          final voiceTheme = AgentVoiceTheme.of(context);
          final padding = voiceTheme.contentPadding ?? const EdgeInsets.all(16);

          final hasActiveCameraFeed =
              snapshot.isCameraEnabled &&
              snapshot.call != null &&
              snapshot.localParticipant != null;

          final Widget? cameraWidget;
          if (!widget.showCameraPreview) {
            cameraWidget = null;
          } else if (widget.cameraPreviewBuilder case final buildCamera?) {
            cameraWidget = buildCamera(context, snapshot);
          } else if (hasActiveCameraFeed) {
            cameraWidget = SizedBox(
              height: 220,
              width: double.infinity,
              child: AgentCameraPreview(voice: widget.voice),
            );
          } else {
            cameraWidget = null;
          }

          final visualizer =
              widget.visualizerBuilder?.call(context, snapshot) ??
              AgentVoiceIndicator.fromSnapshot(
                snapshot,
                style: widget.style,
                showStatusLabel: widget.showStatusLabel,
              );

          void retry() => unawaited(
            _handleStart(camera: snapshot.isCameraEnabled, facing: snapshot.cameraFacing),
          );

          final pendingApproval = snapshot.pendingApproval;
          final failure = snapshot.failure;

          Widget content = SafeArea(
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
                        AgentCaptionView(caption: snapshot.caption, style: widget.captionStyle),
                  if (widget.showApprovalBanner && pendingApproval != null)
                    widget.approvalBuilder?.call(
                          context,
                          pendingApproval,
                          snapshot.approvalState,
                        ) ??
                        AgentApprovalBanner(
                          request: pendingApproval,
                          state: snapshot.approvalState,
                          onApprove: (req) => unawaited(widget.voice.approve(req)),
                          onDecline: (req) => unawaited(widget.voice.decline(req)),
                        ),
                  if (_permissionDenied) _DefaultPermissionBanner(onRetry: retry),
                  if (failure != null)
                    widget.errorBuilder?.call(context, failure, retry) ??
                        _DefaultVoiceErrorBanner(error: failure, onRetry: retry),
                  widget.controlsBuilder?.call(context, snapshot) ??
                      AgentVoiceControls(
                        voice: widget.voice,
                        snapshot: snapshot,
                        onStart: retry,
                        onClose: widget.onClose ?? () => unawaited(widget.voice.leave()),
                      ),
                ],
              ),
            ),
          );

          if (widget.backgroundColor case final bg?) {
            content = ColoredBox(color: bg, child: content);
          }
          return content;
        },
      ),
    );
  }
}

/// Standalone audio-reactive voice visualizer with smoothed audio-level interpolation and an
/// animated status label.
///
/// Renders either [AIVoiceGlowView] ([AgentVoiceStyle.orb]) or [AIVoiceWaveView]
/// ([AgentVoiceStyle.wave]) using colors resolved from [colors] or [AgentVoiceTheme.of]. Works
/// standalone inside custom voice screens and any [MaterialApp].
class AgentVoiceIndicator extends StatelessWidget {
  /// Creates an [AgentVoiceIndicator].
  const AgentVoiceIndicator({
    super.key,
    required this.state,
    this.style = AgentVoiceStyle.orb,
    this.audioLevel,
    this.statusLabel,
    this.isUserSpeaking = false,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  });

  /// Creates an [AgentVoiceIndicator] from an [AIVoiceSnapshot].
  AgentVoiceIndicator.fromSnapshot(
    AIVoiceSnapshot snapshot, {
    super.key,
    this.style = AgentVoiceStyle.orb,
    this.showStatusLabel = true,
    this.colors,
    this.size = 320,
  }) : state = snapshot.agentState,
       audioLevel = snapshot.presence.audioLevel,
       statusLabel = snapshot.statusLabel,
       isUserSpeaking = snapshot.isUserSpeaking;

  /// Current voice agent state driving the visualizer animation.
  final AIVoiceAgentState state;

  /// Built-in visualizer style ([AgentVoiceStyle.orb] or [AgentVoiceStyle.wave]).
  final AgentVoiceStyle style;

  /// Optional normalized audio level in `[0.0, 1.0]` smoothly interpolated via
  /// [TweenAnimationBuilder].
  final double? audioLevel;

  /// Optional human-readable status label rendered beneath the visualizer.
  final String? statusLabel;

  /// Whether the local user is currently speaking (selects [AgentVoiceTheme.userColors] when
  /// [colors] is omitted).
  final bool isUserSpeaking;

  /// Whether to show [statusLabel] beneath the visualizer. Defaults to `true`.
  final bool showStatusLabel;

  /// Optional explicit color palette overriding [AgentVoiceTheme.agentColors] /
  /// [AgentVoiceTheme.userColors].
  final List<Color>? colors;

  /// Maximum width and height of the square visualizer canvas. Defaults to `320`.
  final double size;

  @override
  Widget build(BuildContext context) {
    final rawLevel = audioLevel;
    final hasAudioLevel = rawLevel != null && rawLevel.isFinite;
    final targetLevel = hasAudioLevel ? rawLevel.clamp(0.0, 1.0).toDouble() : 0.0;
    final label = statusLabel?.trim() ?? '';

    return EnsureStreamTheme(
      child: Builder(
        builder: (context) {
          final voiceTheme = AgentVoiceTheme.of(context);
          final streamColors = context.streamColorScheme;
          final streamText = context.streamTextTheme;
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
                AgentVoiceStyle.orb => AIVoiceGlowView(
                  state: state,
                  colors: resolvedColors,
                  audioLevel: effectiveLevel,
                ),
                AgentVoiceStyle.wave => AIVoiceWaveView(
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
                    style: streamText.bodyEmphasis.copyWith(color: streamColors.textSecondary),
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
        },
      ),
    );
  }
}

/// Standalone circular voice call controls bar bound to an [AIVoiceController].
///
/// Provides mute/unmute, optional camera toggle and camera lens flip, and end/leave call buttons.
/// When [showStartWhenIdle] is `true` and the call is neither joined nor starting, displays a
/// prominent start ("Talk") action instead.
class AgentVoiceControls extends StatelessWidget {
  /// Creates an [AgentVoiceControls] bar bound to [voice].
  const AgentVoiceControls({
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
  ///
  /// When omitted, [AgentVoiceControls] observes [voice] directly via [AgentVoiceBuilder].
  final AIVoiceSnapshot? snapshot;

  /// Optional callback invoked when the idle start button is tapped.
  ///
  /// Defaults to calling [AIVoiceController.start].
  final VoidCallback? onStart;

  /// Optional callback invoked when the end call button is tapped.
  ///
  /// Defaults to calling [AIVoiceController.leave].
  final VoidCallback? onClose;

  /// Whether to render a prominent start button ([startLabel]) when the voice call is idle
  /// (`!isJoined && !isStarting`). Defaults to `false`.
  final bool showStartWhenIdle;

  /// Whether to include the camera toggle and lens-switch buttons. Defaults to `true`.
  final bool showCamera;

  /// Label for the idle start button when [showStartWhenIdle] is `true`. Defaults to `'Talk'`.
  final String startLabel;

  Widget _buildControls(BuildContext context, AIVoiceSnapshot current) {
    final voiceTheme = AgentVoiceTheme.of(context);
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
          backgroundColor: current.isMuted ? activeBg : defaultBg,
          foregroundColor: current.isMuted ? activeFg : defaultFg,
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
    return EnsureStreamTheme(
      child: snapshot != null
          ? Builder(builder: (context) => _buildControls(context, snapshot!))
          : AgentVoiceBuilder(
              controller: voice,
              builder: (context, current, _) => _buildControls(context, current),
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

class _DefaultPermissionBanner extends StatelessWidget {
  const _DefaultPermissionBanner({required this.onRetry});

  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final textTheme = context.streamTextTheme;
    return Semantics(
      liveRegion: true,
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: colors.backgroundSurfaceSubtle,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: colors.borderSubtle),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          child: Row(
            spacing: 8,
            children: [
              Icon(Icons.mic_off_rounded, size: 18, color: colors.textSecondary),
              Expanded(
                child: Text(
                  'Microphone permission is required to start voice.',
                  style: textTheme.captionDefault.copyWith(color: colors.textPrimary),
                ),
              ),
              TextButton(onPressed: onRetry, child: const Text('Try again')),
            ],
          ),
        ),
      ),
    );
  }
}

class _DefaultVoiceErrorBanner extends StatelessWidget {
  const _DefaultVoiceErrorBanner({required this.error, required this.onRetry});

  final AgentsException error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final textTheme = context.streamTextTheme;
    return Semantics(
      liveRegion: true,
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: colors.backgroundSurfaceSubtle,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: colors.accentError.withValues(alpha: 0.4)),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
          child: Row(
            spacing: 8,
            children: [
              Icon(Icons.error_outline_rounded, size: 18, color: colors.accentError),
              Expanded(
                child: Text(
                  error.message,
                  style: textTheme.captionDefault.copyWith(color: colors.accentError),
                ),
              ),
              TextButton(onPressed: onRetry, child: const Text('Retry')),
            ],
          ),
        ),
      ),
    );
  }
}
