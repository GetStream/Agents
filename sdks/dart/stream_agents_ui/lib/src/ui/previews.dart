// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/widget_previews.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';

import 'agent_session_view.dart';
import 'suggestions_view.dart';
import 'tool_approval_card.dart';
import 'stream_agents_theme.dart';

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

const List<AIStarter> _previewStarters = <AIStarter>[
  AIStarter(
    title: 'Track an order',
    subtitle: 'Live courier updates',
    prompt: 'Where is my order A-1042?',
    icon: Icons.local_shipping_outlined,
  ),
  AIStarter(
    title: 'Start a return',
    subtitle: 'Instant return label',
    prompt: 'I would like to return an item from my last order.',
    icon: Icons.assignment_return_outlined,
  ),
  AIStarter(
    title: 'Compare plans',
    subtitle: 'Pricing & features',
    prompt: 'Compare the Starter and Pro plans.',
    icon: Icons.compare_arrows_rounded,
  ),
  AIStarter(
    title: 'Talk to support',
    subtitle: 'Billing or account help',
    prompt: 'I need help updating my billing address.',
    icon: Icons.support_agent_rounded,
  ),
];

/// Widget preview of a full [AgentSessionView] with seeded messages and [StreamAgentsThemeData.light].
@Preview(group: 'Chat View', name: 'Seeded Conversation', size: Size(390, 680))
Widget aiChatViewSeededPreview() => _PreviewHost<AgentSessionController>(
  create: () => AgentSessionController.preview(
    messages: [
      AIMessage(id: 'm1', role: MessageRole.user, text: 'Where is my order A-1042?'),
      AIMessage(
        id: 'm2',
        role: MessageRole.assistant,
        text: 'Order **A-1042** is out for delivery and scheduled to arrive before 5:00 PM today.',
      ),
    ],
    onSend: (text) async => 'Preview reply to "$text".',
  ),
  builder: (context, controller) => AgentSessionView(
    controller: controller,
    starterCards: _previewStarters,
    onVoicePressed: () {},
  ),
);

/// Widget preview of an empty [AgentSessionView] displaying [AIStarterGrid] cards.
@Preview(group: 'Chat View', name: 'Empty with Starter Cards', size: Size(390, 680))
Widget aiChatViewStarterCardsPreview() => _PreviewHost<AgentSessionController>(
  create: () => AgentSessionController.preview(onSend: (text) async => 'Preview reply to "$text".'),
  builder: (context, controller) => AgentSessionView(
    controller: controller,
    starterCards: _previewStarters,
    onVoicePressed: () {},
  ),
);

/// Widget preview of [ToolApprovalCard] in the idle state.
@Preview(group: 'Approval Card', name: 'Idle', size: Size(360, 200))
Widget aiToolApprovalCardIdlePreview() => _previewFrame(
  child: ToolApprovalCard(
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

/// Widget preview of [ToolApprovalCard] while submitting an approval.
@Preview(group: 'Approval Card', name: 'Submitting', size: Size(360, 200))
Widget aiToolApprovalCardSendingPreview() => _previewFrame(
  child: ToolApprovalCard(
    approval: const AIToolApproval(
      title: 'Share your current location?',
      message: 'Only your city is shared with the agent.',
    ),
    state: const AIToolApprovalSending(AIToolApprovalDecision.allowed),
    onApprove: () {},
    onDecline: () {},
  ),
);

/// Widget preview of [ToolApprovalCard] after a failed submission.
@Preview(group: 'Approval Card', name: 'Failed', size: Size(360, 220))
Widget aiToolApprovalCardFailedPreview() => _previewFrame(
  child: ToolApprovalCard(
    approval: const AIToolApproval(
      title: 'Create calendar reminder?',
      message: 'Adds "Call mum" at 6:00 PM today.',
    ),
    state: const AIToolApprovalFailed(AIToolApprovalDecision.allowed, 'Network offline'),
    onApprove: () {},
    onDecline: () {},
  ),
);
