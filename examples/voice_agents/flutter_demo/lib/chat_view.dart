// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'demo.dart';
import 'notice.dart';

/// A written conversation backed by [AISessionController] and [AgentChatView].
///
/// Nothing is transcribed and nothing is spoken, so no call is joined. Everything between
/// hearing a question and answering it is the same as on a call: the same instructions, the
/// same knowledge, the same skills and the same tools running on this phone.
///
/// An [incognito] conversation keeps no channel and is never listed.
class ChatView extends StatefulWidget {
  const ChatView({super.key, this.incognito = false, this.controller});

  final bool incognito;
  final AISessionController? controller;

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
  late final AISessionController _controller =
      widget.controller ??
      AISessionController(
        agents: Demo.agents,
        agent: Demo.agentName,
        options: SessionOptions(tools: Demo.tools, incognito: widget.incognito ? true : null),
      );

  // Stream's components, with the composer without its attachment button: a question goes to
  // the agent as text, and dictating one stays.
  late final _components = StreamComponentBuilders(
    extensions: streamAIComponentBuilders(composerLeading: (context, props) => ChatComposer.hidden),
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
    return StreamComponentFactory(
      builders: _components,
      child: AgentChatView(
        controller: _controller,
        starters: _starters,
        enableSpeechToText: true,
        emptyBuilder: (context) => widget.incognito
            ? Notice(
                icon: context.streamIcons.lock,
                title: 'Incognito chat',
                message: 'This conversation is not kept. Ask about order A-1042 or A-1043.',
              )
            : Notice(
                icon: context.streamIcons.archive,
                title: 'Ask about an order',
                message: 'Orders A-1042 and A-1043 are on this account.',
              ),
      ),
    );
  }
}
