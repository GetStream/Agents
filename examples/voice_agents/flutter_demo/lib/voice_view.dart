import 'dart:async';
import 'dart:io' show Platform;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

import 'demo.dart';

/// A spoken conversation powered by [VoiceController] and [VoiceView].
///
/// Tapping talk starts a voice session and joins it over Stream Video. [VoiceView] drives
/// the visualizer, status label, live closed captions, and inline tool approval cards.
class DemoVoiceView extends StatefulWidget {
  const DemoVoiceView({super.key, required this.style, this.voice});

  final VoiceVisual style;
  final VoiceController? voice;

  @override
  State<DemoVoiceView> createState() => _DemoVoiceViewState();
}

class _DemoVoiceViewState extends State<DemoVoiceView> {
  late final bool _ownsVoice = widget.voice == null;
  late final VoiceController _voice =
      widget.voice ??
      VoiceController.standalone(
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
    if (Platform.isAndroid &&
        !await Permission.microphone.request().isGranted) {
      if (mounted) {
        setState(
          () =>
              _permissionFailure = 'Talking to the agent needs the microphone.',
        );
      }
      return;
    }
    await _voice.start();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return VoiceView(
      voice: _voice,
      visual: widget.style,
      showCameraPreview: false,
      onClose: () => unawaited(_voice.end()),
      errorBuilder: (context, error, _) => Text(
        error.message,
        textAlign: TextAlign.center,
        style: theme.textTheme.bodySmall?.copyWith(
          color: theme.colorScheme.error,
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

  final VoiceController voice;
  final VoiceSnapshot snapshot;
  final String? permissionFailure;
  final VoidCallback onStart;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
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
              style: theme.textTheme.bodySmall?.copyWith(color: colors.error),
            ),
          FilledButton.icon(
            onPressed: onStart,
            icon: const Icon(Icons.phone_rounded),
            label: const Text('Talk to the agent'),
          ),
        ],
      );
    }

    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      spacing: 24,
      children: [
        IconButton.filledTonal(
          iconSize: 28,
          isSelected: snapshot.isMuted,
          tooltip: snapshot.isMuted ? 'Unmute' : 'Mute',
          onPressed: snapshot.isJoined
              ? () => unawaited(voice.toggleMute())
              : null,
          icon: Icon(
            snapshot.isMuted ? Icons.mic_off_rounded : Icons.mic_rounded,
          ),
        ),
        IconButton.filled(
          iconSize: 28,
          style: IconButton.styleFrom(
            backgroundColor: colors.error,
            foregroundColor: colors.onError,
          ),
          tooltip: 'Hang up',
          onPressed: () => unawaited(voice.end()),
          icon: const Icon(Icons.call_end_rounded),
        ),
      ],
    );
  }
}

/// The orb and the wave, each moving as it would on a call, to pick how the agent is shown.
class VoiceStyleSheet extends StatelessWidget {
  const VoiceStyleSheet({
    super.key,
    required this.style,
    required this.onChanged,
  });

  final VoiceVisual style;
  final ValueChanged<VoiceVisual> onChanged;

  static String _label(VoiceVisual option) => switch (option) {
    VoiceVisual.glow => 'Orb',
    VoiceVisual.wave => 'Wave',
  };

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final radius = BorderRadius.circular(16);
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          spacing: 16,
          children: [
            Text('Voice style', style: theme.textTheme.titleMedium),
            Row(
              spacing: 16,
              children: [
                for (final option in VoiceVisual.values)
                  Expanded(
                    child: Semantics(
                      selected: option == style,
                      button: true,
                      child: InkWell(
                        borderRadius: radius,
                        onTap: () => onChanged(option),
                        child: Container(
                          padding: const EdgeInsets.all(10),
                          decoration: BoxDecoration(
                            borderRadius: radius,
                            border: Border.all(
                              color: option == style
                                  ? colors.primary
                                  : colors.outlineVariant,
                              width: option == style ? 2 : 1,
                            ),
                          ),
                          child: Column(
                            spacing: 8,
                            children: [
                              AspectRatio(
                                aspectRatio: 1,
                                child: switch (option) {
                                  VoiceVisual.glow => const VoiceGlow(
                                    state: VoiceAgentState.speaking,
                                  ),
                                  VoiceVisual.wave => const VoiceWave(
                                    state: VoiceAgentState.speaking,
                                  ),
                                },
                              ),
                              Row(
                                mainAxisAlignment: MainAxisAlignment.center,
                                spacing: 6,
                                children: [
                                  if (option == style)
                                    Icon(
                                      Icons.check_rounded,
                                      size: 18,
                                      color: colors.primary,
                                    ),
                                  Text(
                                    _label(option),
                                    style: theme.textTheme.labelLarge?.copyWith(
                                      color: colors.onSurface,
                                    ),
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
          ],
        ),
      ),
    );
  }
}
