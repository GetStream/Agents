// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';

import 'voice_captions.dart';
import 'voice_theme.dart';
import 'voice_view.dart';
import 'voice_visualizations.dart';

class _PreviewHost<T extends ChangeNotifier> extends StatefulWidget {
  const _PreviewHost({required this.create, required this.builder});

  final T Function() create;
  final Widget Function(BuildContext context, T controller) builder;

  @override
  State<_PreviewHost<T>> createState() => _PreviewHostState<T>();
}

class _PreviewHostState<T extends ChangeNotifier> extends State<_PreviewHost<T>> {
  late final T _controller = widget.create();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return StreamAgentsTheme(
      data: StreamAgentsThemeData.light(),
      child: Material(child: widget.builder(context, _controller)),
    );
  }
}

Widget _previewFrame({required Widget child}) => StreamAgentsTheme(
  data: StreamAgentsThemeData.light(),
  child: Material(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Center(child: child),
    ),
  ),
);

Widget _voiceStatePreview({
  required VoiceAgentState state,
  required String statusLabel,
  VoiceVisual visual = VoiceVisual.glow,
  bool isUserSpeaking = false,
}) {
  return _previewFrame(
    child: Builder(
      builder: (context) {
        final voiceTheme = VoiceTheme.of(context);
        final colors = isUserSpeaking ? voiceTheme.userColors : voiceTheme.agentColors;
        return Column(
          mainAxisSize: MainAxisSize.min,
          spacing: 12,
          children: [
            SizedBox.square(
              dimension: 180,
              child: switch (visual) {
                VoiceVisual.glow => VoiceGlow(state: state, colors: colors),
                VoiceVisual.wave => VoiceWave(state: state, colors: colors),
              },
            ),
            Text(statusLabel, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w500)),
          ],
        );
      },
    ),
  );
}

/// Widget preview of a full [VoiceView] in speaking state with fading captions.
@Preview(group: 'Voice View', name: 'Speaking with Fading Captions', size: Size(390, 680))
Widget aiVoiceViewSpeakingPreview() => _PreviewHost<VoiceController>(
  create: () => VoiceController.preview(
    isJoined: true,
    presence: const VoicePresence(
      agentState: VoiceAgentState.speaking,
      statusLabel: 'Speaking',
      speaker: VoiceSpeaker(isUser: false, level: 0.65),
    ),
    caption: const VoiceCaption(
      text:
          'Your order A-1042 is on the courier van now and should arrive at your doorstep '
          'before 5:00 PM today.',
      isUser: false,
    ),
  ),
  builder: (context, voice) =>
      VoiceView(voice: voice, captionStyle: VoiceCaptionStyle.fading, onClose: () {}),
);

/// Widget preview of the voice visualizer in the idle state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Idle', size: Size(260, 260))
Widget aiVoiceIdlePreview() =>
    _voiceStatePreview(state: VoiceAgentState.idle, statusLabel: 'Ready');

/// Widget preview of the voice visualizer in the listening state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Listening', size: Size(260, 260))
Widget aiVoiceListeningPreview() => _voiceStatePreview(
  state: VoiceAgentState.listening,
  statusLabel: 'Listening',
  isUserSpeaking: true,
);

/// Widget preview of the voice visualizer in the thinking state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Thinking', size: Size(260, 260))
Widget aiVoiceThinkingPreview() =>
    _voiceStatePreview(state: VoiceAgentState.thinking, statusLabel: 'Thinking');

/// Widget preview of the voice visualizer in the speaking state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Speaking', size: Size(260, 260))
Widget aiVoiceSpeakingPreview() =>
    _voiceStatePreview(state: VoiceAgentState.speaking, statusLabel: 'Speaking');

/// Widget preview of the wave voice visualizer in the speaking state.
@Preview(group: 'Voice Visualizer', name: 'Wave - Speaking', size: Size(260, 260))
Widget aiVoiceWaveSpeakingPreview() => _voiceStatePreview(
  state: VoiceAgentState.speaking,
  statusLabel: 'Speaking',
  visual: VoiceVisual.wave,
);

/// Widget preview of [VoiceCaptions] for an agent transcript.
@Preview(group: 'Caption View', name: 'Agent Caption', size: Size(360, 140))
Widget aiCaptionAgentPreview() => _previewFrame(
  child: const VoiceCaptions(
    caption: VoiceCaption(
      text: 'Your order A-1042 is out for delivery and should arrive before 5 PM today.',
      isUser: false,
    ),
  ),
);

/// Widget preview of [VoiceCaptions] for a long user transcript demonstrating 2-line tail fit.
@Preview(group: 'Caption View', name: 'User Caption (Long Tail-Fit)', size: Size(320, 140))
Widget aiCaptionUserLongPreview() => _previewFrame(
  child: const VoiceCaptions(
    caption: VoiceCaption(
      text:
          'I ordered two ceramic mugs last Tuesday and one of them arrived cracked in the box, '
          'could you check whether a replacement can ship out tomorrow morning?',
      isUser: true,
    ),
  ),
);
