// Sibling Flutter package bridging internal UI helpers in stream_agents.
// ignore_for_file: invalid_use_of_internal_member

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:stream_agents/internal.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'agent_caption_view.dart';
import 'agent_voice_view.dart';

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

Widget _previewFrame({required Widget child}) => EnsureStreamTheme(
  child: Material(
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Center(child: child),
    ),
  ),
);

Widget _voiceStatePreview({
  required AIVoiceAgentState state,
  required String statusLabel,
  AgentVoiceStyle style = AgentVoiceStyle.orb,
  bool isUserSpeaking = false,
}) {
  return _previewFrame(
    child: Builder(
      builder: (context) {
        final voiceTheme = AgentVoiceTheme.of(context);
        final colors = isUserSpeaking ? voiceTheme.userColors : voiceTheme.agentColors;
        return Column(
          mainAxisSize: MainAxisSize.min,
          spacing: 12,
          children: [
            SizedBox.square(
              dimension: 180,
              child: switch (style) {
                AgentVoiceStyle.orb => AIVoiceGlowView(state: state, colors: colors),
                AgentVoiceStyle.wave => AIVoiceWaveView(state: state, colors: colors),
              },
            ),
            Text(statusLabel, style: context.streamTextTheme.bodyEmphasis),
          ],
        );
      },
    ),
  );
}

/// Widget preview of a full [AgentVoiceView] in speaking state with fading captions.
@Preview(group: 'Voice View', name: 'Speaking with Fading Captions', size: Size(390, 680))
Widget agentVoiceViewSpeakingPreview() => _PreviewHost<AIVoiceController>(
  create: () => AIVoiceController.preview(
    isJoined: true,
    presence: const VoicePresence(
      agentState: AIVoiceAgentState.speaking,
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
      AgentVoiceView(voice: voice, captionStyle: AgentCaptionStyle.fading, onClose: () {}),
);

/// Widget preview of the voice visualizer in the idle state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Idle', size: Size(260, 260))
Widget agentVoiceIdlePreview() =>
    _voiceStatePreview(state: AIVoiceAgentState.idle, statusLabel: 'Ready');

/// Widget preview of the voice visualizer in the listening state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Listening', size: Size(260, 260))
Widget agentVoiceListeningPreview() => _voiceStatePreview(
  state: AIVoiceAgentState.listening,
  statusLabel: 'Listening',
  isUserSpeaking: true,
);

/// Widget preview of the voice visualizer in the thinking state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Thinking', size: Size(260, 260))
Widget agentVoiceThinkingPreview() =>
    _voiceStatePreview(state: AIVoiceAgentState.thinking, statusLabel: 'Thinking');

/// Widget preview of the voice visualizer in the speaking state.
@Preview(group: 'Voice Visualizer', name: 'Orb - Speaking', size: Size(260, 260))
Widget agentVoiceSpeakingPreview() =>
    _voiceStatePreview(state: AIVoiceAgentState.speaking, statusLabel: 'Speaking');

/// Widget preview of the wave voice visualizer in the speaking state.
@Preview(group: 'Voice Visualizer', name: 'Wave - Speaking', size: Size(260, 260))
Widget agentVoiceWaveSpeakingPreview() => _voiceStatePreview(
  state: AIVoiceAgentState.speaking,
  statusLabel: 'Speaking',
  style: AgentVoiceStyle.wave,
);

/// Widget preview of [AgentCaptionView] for an agent transcript.
@Preview(group: 'Caption View', name: 'Agent Caption', size: Size(360, 140))
Widget agentCaptionAgentPreview() => _previewFrame(
  child: const AgentCaptionView(
    caption: VoiceCaption(
      text: 'Your order A-1042 is out for delivery and should arrive before 5 PM today.',
      isUser: false,
    ),
  ),
);

/// Widget preview of [AgentCaptionView] for a long user transcript demonstrating 2-line tail fit.
@Preview(group: 'Caption View', name: 'User Caption (Long Tail-Fit)', size: Size(320, 140))
Widget agentCaptionUserLongPreview() => _previewFrame(
  child: const AgentCaptionView(
    caption: VoiceCaption(
      text:
          'I ordered two ceramic mugs last Tuesday and one of them arrived cracked in the box, '
          'could you check whether a replacement can ship out tomorrow morning?',
      isUser: true,
    ),
  ),
);
