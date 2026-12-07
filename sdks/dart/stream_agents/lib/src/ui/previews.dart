// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_approval_banner.dart';
import 'agent_chat_view.dart';
import 'agent_starter_grid.dart';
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
Widget agentChatViewSeededPreview() => _PreviewHost<AISessionController>(
  create: () => AISessionController.preview(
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
Widget agentChatViewStarterCardsPreview() => _PreviewHost<AISessionController>(
  create: () => AISessionController.preview(onSend: (text) async => 'Preview reply to "$text".'),
  builder: (context, controller) =>
      AgentChatView(controller: controller, starterCards: _previewStarters, onVoicePressed: () {}),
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
