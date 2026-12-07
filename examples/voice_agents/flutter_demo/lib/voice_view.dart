import 'dart:async';
import 'dart:io' show Platform;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_core_flutter/core.dart';

import 'demo.dart';

/// A spoken conversation powered by [AIVoiceController] and [AgentVoiceView].
///
/// Tapping talk starts a voice session and joins it over Stream Video. [AgentVoiceView] drives
/// the visualizer, status label, live closed captions, and inline tool approval cards.
class VoiceView extends StatefulWidget {
  const VoiceView({super.key, required this.style, this.voice});

  final AgentVoiceStyle style;
  final AIVoiceController? voice;

  @override
  State<VoiceView> createState() => _VoiceViewState();
}

class _VoiceViewState extends State<VoiceView> {
  late final bool _ownsVoice = widget.voice == null;
  late final AIVoiceController _voice =
      widget.voice ??
      AIVoiceController.standalone(
        agents: Demo.agents,
        agent: Demo.agentName,
        options: SessionOptions(tools: Demo.tools),
      );

  String? _permissionFailure;

  @override
  void dispose() {
    if (_ownsVoice) {
      _voice.dispose();
    }
    super.dispose();
  }

  Future<void> _start() async {
    if (_permissionFailure != null) {
      setState(() => _permissionFailure = null);
    }
    if (Platform.isAndroid && !await Permission.microphone.request().isGranted) {
      if (mounted) {
        setState(() => _permissionFailure = 'Talking to the agent needs the microphone.');
      }
      return;
    }
    await _voice.start();
  }

  @override
  Widget build(BuildContext context) {
    return AgentVoiceView(
      voice: _voice,
      style: widget.style,
      showCameraPreview: false,
      onClose: () => unawaited(_voice.end()),
      errorBuilder: (context, error, _) => Text(
        error.message,
        textAlign: TextAlign.center,
        style: context.streamTextTheme.captionDefault.copyWith(
          color: context.streamColorScheme.accentError,
        ),
      ),
      controlsBuilder: (context, snapshot) => _VoiceControls(
        voice: _voice,
        snapshot: snapshot,
        permissionFailure: _permissionFailure,
        onStart: _start,
      ),
    );
  }
}

class _VoiceControls extends StatelessWidget {
  const _VoiceControls({
    required this.voice,
    required this.snapshot,
    required this.permissionFailure,
    required this.onStart,
  });

  final AIVoiceController voice;
  final AIVoiceSnapshot snapshot;
  final String? permissionFailure;
  final VoidCallback onStart;

  @override
  Widget build(BuildContext context) {
    final icons = context.streamIcons;
    final active = snapshot.isStarting || snapshot.isJoined;
    if (!active) {
      return Column(
        mainAxisSize: MainAxisSize.min,
        spacing: 16,
        children: [
          if (permissionFailure case final failure?)
            Text(
              failure,
              textAlign: TextAlign.center,
              style: context.streamTextTheme.captionDefault.copyWith(
                color: context.streamColorScheme.accentError,
              ),
            ),
          StreamButton(
            size: .large,
            onPressed: onStart,
            iconLeft: Icon(icons.phoneFill),
            child: const Text('Talk to the agent'),
          ),
        ],
      );
    }

    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      spacing: 24,
      children: [
        StreamButton.icon(
          style: .secondary,
          size: .large,
          isSelected: snapshot.isMuted,
          tooltip: snapshot.isMuted ? 'Unmute' : 'Mute',
          onPressed: snapshot.isJoined ? () => unawaited(voice.toggleMute()) : null,
          icon: Icon(snapshot.isMuted ? icons.voiceOffFill : icons.voiceFill),
        ),
        StreamButton.icon(
          style: .destructive,
          size: .large,
          tooltip: 'Hang up',
          onPressed: () => unawaited(voice.end()),
          icon: Icon(icons.phoneDownFill),
        ),
      ],
    );
  }
}

/// The orb and the wave, each moving as it would on a call, to pick how the agent is shown.
class VoiceStyleSheet extends StatelessWidget {
  const VoiceStyleSheet({super.key, required this.style, required this.onChanged});

  final AgentVoiceStyle style;
  final ValueChanged<AgentVoiceStyle> onChanged;

  static String _label(AgentVoiceStyle option) => switch (option) {
    AgentVoiceStyle.orb => 'Orb',
    AgentVoiceStyle.wave => 'Wave',
  };

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final text = context.streamTextTheme;
    final spacing = context.streamSpacing;
    final radius = BorderRadius.all(context.streamRadius.lg);
    return SafeArea(
      top: false,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          StreamSheetHeader(title: const Text('Voice style')),
          Padding(
            padding: EdgeInsets.fromLTRB(spacing.md, 0, spacing.md, spacing.md),
            child: Row(
              spacing: spacing.md,
              children: [
                for (final option in AgentVoiceStyle.values)
                  Expanded(
                    child: Semantics(
                      selected: option == style,
                      button: true,
                      child: InkWell(
                        borderRadius: radius,
                        onTap: () => onChanged(option),
                        child: Container(
                          padding: EdgeInsets.all(spacing.sm),
                          decoration: BoxDecoration(
                            borderRadius: radius,
                            border: Border.all(
                              color: option == style ? colors.accentPrimary : colors.borderDefault,
                              width: option == style ? 2 : 1,
                            ),
                          ),
                          child: Column(
                            spacing: spacing.xs,
                            children: [
                              AspectRatio(
                                aspectRatio: 1,
                                child: switch (option) {
                                  AgentVoiceStyle.orb => const AIVoiceGlowView(
                                    state: AIVoiceAgentState.speaking,
                                  ),
                                  AgentVoiceStyle.wave => const AIVoiceWaveView(
                                    state: AIVoiceAgentState.speaking,
                                  ),
                                },
                              ),
                              Row(
                                mainAxisAlignment: MainAxisAlignment.center,
                                spacing: 6,
                                children: [
                                  if (option == style)
                                    Icon(
                                      context.streamIcons.checkmark,
                                      size: 18,
                                      color: colors.accentPrimary,
                                    ),
                                  Text(
                                    _label(option),
                                    style: text.bodyEmphasis.copyWith(color: colors.textPrimary),
                                  ),
                                ],
                              ),
                            ],
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
