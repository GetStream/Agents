// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/rtc/rtc.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_approval_banner.dart';
import 'agent_caption_view.dart';
import 'agent_chat_view.dart';
import 'agent_starter_grid.dart';
import 'agent_voice_theme.dart';
import 'agent_voice_view.dart';
import 'stream_agents_theme.dart';

AgentMessage _previewMessage({required String id, required bool isAgent, required String text}) {
  final turn = Turn(
    id: id,
    speaker: isAgent ? Speaker.agent : const ParticipantSpeaker(),
    text: text,
    at: DateTime.utc(2026, 1, 1, 12, 0),
    isDone: true,
  );
  final turnMessage = TurnMessage.messages(
    Conversation(turns: [turn]),
    userId: 'preview-user',
    isConnected: false,
  ).single;
  // ignore: invalid_use_of_internal_member
  return AgentMessage.fromTurn(turnMessage);
}

class _PreviewSessionHost extends StatefulWidget {
  const _PreviewSessionHost({required this.createController, required this.builder});

  final AISessionController Function() createController;
  final Widget Function(BuildContext context, AISessionController controller) builder;

  @override
  State<_PreviewSessionHost> createState() => _PreviewSessionHostState();
}

class _PreviewSessionHostState extends State<_PreviewSessionHost> {
  late final AISessionController _controller = widget.createController();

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

class _PreviewVoiceHost extends StatefulWidget {
  const _PreviewVoiceHost({required this.createController, required this.builder});

  final AIVoiceController Function() createController;
  final Widget Function(BuildContext context, AIVoiceController controller) builder;

  @override
  State<_PreviewVoiceHost> createState() => _PreviewVoiceHostState();
}

class _PreviewVoiceHostState extends State<_PreviewVoiceHost> {
  late final AIVoiceController _controller = widget.createController();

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

const List<AgentStarter> _previewStarters = <AgentStarter>[
  AgentStarter(
    title: 'Track an order',
    subtitle: 'Live courier updates',
    prompt: 'Where is my order A-1042?',
    icon: Icons.local_shipping_outlined,
  ),
  AgentStarter(
    title: 'Start a return',
    subtitle: 'Instant return label',
    prompt: 'I would like to return an item from my last order.',
    icon: Icons.assignment_return_outlined,
  ),
  AgentStarter(
    title: 'Compare plans',
    subtitle: 'Pricing & features',
    prompt: 'Compare the Starter and Pro plans.',
    icon: Icons.compare_arrows_rounded,
  ),
  AgentStarter(
    title: 'Talk to support',
    subtitle: 'Billing or account help',
    prompt: 'I need help updating my billing address.',
    icon: Icons.support_agent_rounded,
  ),
];

/// Widget preview of a full [AgentChatView] with seeded messages and [StreamAgentsThemeData.light].
@Preview(group: 'Chat View', name: 'Seeded Conversation', size: Size(390, 680))
Widget agentChatViewSeededPreview() => _PreviewSessionHost(
  createController: () => AISessionController.preview(
    messages: [
      _previewMessage(id: 'm1', isAgent: false, text: 'Where is my order A-1042?'),
      _previewMessage(
        id: 'm2',
        isAgent: true,
        text: 'Order **A-1042** is out for delivery and scheduled to arrive before 5:00 PM today.',
      ),
    ],
    onSend: (text) async => 'Preview reply to "$text".',
  ),
  builder: (context, controller) =>
      AgentChatView(controller: controller, starterCards: _previewStarters, onVoicePressed: () {}),
);

/// Widget preview of an empty [AgentChatView] displaying [AgentStarterGrid] cards.
@Preview(group: 'Chat View', name: 'Empty with Starter Cards', size: Size(390, 680))
Widget agentChatViewStarterCardsPreview() => _PreviewSessionHost(
  createController: () =>
      AISessionController.preview(onSend: (text) async => 'Preview reply to "$text".'),
  builder: (context, controller) =>
      AgentChatView(controller: controller, starterCards: _previewStarters, onVoicePressed: () {}),
);

/// Widget preview of a full [AgentVoiceView] in speaking state with fading captions.
@Preview(group: 'Voice View', name: 'Speaking with Fading Captions', size: Size(390, 680))
Widget agentVoiceViewSpeakingPreview() => _PreviewVoiceHost(
  createController: () => AIVoiceController.preview(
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

/// Widget preview of [AgentApprovalBanner] in the idle state.
@Preview(group: 'Approval Banner', name: 'Idle', size: Size(360, 200))
Widget agentApprovalBannerIdlePreview() => _previewFrame(
  child: AgentApprovalBanner.fromApproval(
    approval: const AIToolApproval(
      title: 'Issue refund for order A-1042?',
      reason: 'to refund the damaged item from your delivery',
      message: 'Refunds \$42.00 back to your original payment method.',
      allowTitle: 'Approve refund',
      declineTitle: 'Decline',
    ),
    onApprove: () {},
    onDecline: () {},
  ),
);

/// Widget preview of [AgentApprovalBanner] while submitting an approval.
@Preview(group: 'Approval Banner', name: 'Submitting', size: Size(360, 200))
Widget agentApprovalBannerSendingPreview() => _previewFrame(
  child: AgentApprovalBanner.fromApproval(
    approval: const AIToolApproval(
      title: 'Share your current location?',
      message: 'Only your city is shared with the agent.',
    ),
    state: const AIToolApprovalSending(AIToolApprovalDecision.allowed),
    onApprove: () {},
    onDecline: () {},
  ),
);

/// Widget preview of [AgentApprovalBanner] after a failed submission.
@Preview(group: 'Approval Banner', name: 'Failed', size: Size(360, 220))
Widget agentApprovalBannerFailedPreview() => _previewFrame(
  child: AgentApprovalBanner.fromApproval(
    approval: const AIToolApproval(
      title: 'Create calendar reminder?',
      message: 'Adds "Call mum" at 6:00 PM today.',
    ),
    state: const AIToolApprovalFailed(AIToolApprovalDecision.allowed, 'Network offline'),
    onApprove: () {},
    onDecline: () {},
  ),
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
