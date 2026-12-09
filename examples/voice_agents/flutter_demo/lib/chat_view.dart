// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

import 'demo.dart';
import 'notice.dart';

/// A written conversation backed by [AgentSessionController] and [AgentSessionView].
///
/// Nothing is transcribed and nothing is spoken, so no call is joined. Everything between
/// hearing a question and answering it is the same as on a call: the same instructions, the
/// same knowledge, the same skills and the same tools running on this phone.
///
/// An [incognito] conversation keeps no channel and is never listed.
class ChatView extends StatefulWidget {
  const ChatView({super.key, this.incognito = false, this.controller});

  final bool incognito;
  final AgentSessionController? controller;

  @override
  State<ChatView> createState() => _ChatViewState();
}

class _ChatViewState extends State<ChatView> {
  static const _starters = [
    'Where is order A-1042?',
    'Can I return order A-1043?',
    "I'd like a refund for order A-1042",
  ];

  late final bool _ownsController = widget.controller == null;
  late final AgentSessionController _controller =
      widget.controller ??
      AgentSessionController(
        agents: Demo.agents,
        agent: Demo.agentName,
        options: SessionOptions(
          tools: Demo.tools,
          incognito: widget.incognito ? true : null,
        ),
      );

  @override
  void dispose() {
    if (_ownsController) {
      _controller.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AgentSessionView(
      controller: _controller,
      suggestions: _starters,
      emptyBuilder: (context) => widget.incognito
          ? const Notice(
              icon: Icons.lock_outline_rounded,
              title: 'Incognito chat',
              message:
                  'This conversation is not kept. Ask about order A-1042 or A-1043.',
            )
          : const Notice(
              icon: Icons.inventory_2_outlined,
              title: 'Ask about an order',
              message: 'Orders A-1042 and A-1043 are on this account.',
            ),
    );
  }
}
