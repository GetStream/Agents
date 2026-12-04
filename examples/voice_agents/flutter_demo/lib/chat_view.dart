import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_core_flutter/core.dart';
import 'package:stream_agents/stream_agents.dart';

import 'demo.dart';
import 'notice.dart';

/// A written conversation.
///
/// Nothing is transcribed and nothing is spoken, so no call is joined. Everything between
/// hearing a question and answering it is the same as on a call: the same instructions, the
/// same knowledge, the same skills and the same tools running on this phone. What is new in
/// writing is that the reply shows its working, with Stream's AI components: the agent's
/// reasoning as it thinks, each tool call as it runs, and a question when a tool asks first.
///
/// An [incognito] conversation keeps no channel and is never listed.
class ChatView extends StatefulWidget {
  const ChatView({super.key, this.incognito = false});

  final bool incognito;

  @override
  State<ChatView> createState() => _ChatViewState();
}

class _ChatViewState extends State<ChatView> {
  AgentSession? _session;
  AIConversation<AgentMessage>? _conversation;
  String? _failure;

  // Whether a session is being opened, so a second tap on Try again opens no second one.
  var _opening = false;

  @override
  void initState() {
    super.initState();
    _open();
  }

  Future<void> _open() async {
    if (_opening) return;
    _opening = true;
    if (_failure != null) setState(() => _failure = null);
    try {
      final session = await Demo.agents
          .agent(Demo.agentName)
          .chat(
            SessionOptions(
              tools: Demo.tools,
              incognito: widget.incognito ? true : null,
            ),
          );
      final AIConversation<AgentMessage> conversation;
      try {
        conversation = await aiConversation(session);
      } on Object {
        // Nobody would show a session whose channel did not open, so it does not run on.
        unawaited(_close(session));
        rethrow;
      }
      if (!mounted) {
        conversation.dispose();
        await _close(session);
        return;
      }
      setState(() {
        _session = session;
        _conversation = conversation;
      });
    } on Object catch (error) {
      if (mounted) setState(() => _failure = '$error');
    } finally {
      _opening = false;
    }
  }

  @override
  void dispose() {
    _conversation?.dispose();
    if (_session case final session?) unawaited(_close(session));
    super.dispose();
  }

  static Future<void> _close(AgentSession session) async {
    try {
      await session.close();
    } on Object catch (error) {
      debugPrint('Closing the conversation failed: $error');
    }
  }

  @override
  Widget build(BuildContext context) {
    if ((_session, _conversation) case (final session?, final conversation?)) {
      return _AgentConversation(session: session, conversation: conversation);
    }
    if (_failure case final failure?) {
      return Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Notice(
              icon: context.streamIcons.exclamationTriangleFill,
              title: 'Could not start',
              message: failure,
            ),
            StreamButton(onPressed: _open, child: const Text('Try again')),
          ],
        ),
      );
    }
    return Center(child: StreamLoadingSpinner());
  }
}

class _AgentConversation extends StatefulWidget {
  const _AgentConversation({required this.session, required this.conversation});

  final AgentSession session;
  final AIConversation<AgentMessage> conversation;

  @override
  State<_AgentConversation> createState() => _AgentConversationState();
}

class _AgentConversationState extends State<_AgentConversation> {
  static const _starters = [
    'Where is order A-1042?',
    'Can I return order A-1043?',
    "I'd like a refund for order A-1042",
  ];

  AIConversation<AgentMessage> get _conversation => widget.conversation;

  AgentSession get _session => widget.session;

  // Why the session's socket stopped for good, or null: tools and approvals stop until a new
  // conversation is opened.
  final _sessionFailure = ValueNotifier<String?>(null);
  StreamSubscription<AgentsException?>? _connection;

  late final _shown = Listenable.merge([_conversation, _sessionFailure]);

  @override
  void initState() {
    super.initState();
    _connection = _session.failure.stream.listen(
      (failure) => _sessionFailure.value = failure?.message,
    );
  }

  // Stream's components, with the composer without its attachment button: a question goes to
  // the agent as text, and dictating one stays. Copy, share and rate show under each finished
  // reply through AIConversationActions.rate.
  late final _components = StreamComponentBuilders(
    extensions: streamAIComponentBuilders(
      composerLeading: (context, props) => ChatComposer.hidden,
    ),
  );

  @override
  void dispose() {
    unawaited(_connection?.cancel());
    _sessionFailure.dispose();
    super.dispose();
  }

  String _describe(BuildContext context, Object error) => error is AIAgentError
      ? error.localizedMessage(AITranslations.of(context))
      : '$error';

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    return StreamComponentFactory(
      builders: _components,
      child: ListenableBuilder(
        listenable: _shown,
        builder: (context, _) {
          final activity = _conversation.activity;
          final error = _conversation.error;
          final failure = error == null
              ? _sessionFailure.value
              : _describe(context, error);
          final isWelcoming =
              _conversation.messages.isEmpty &&
              _conversation.pendingMessage == null;
          return Column(
            children: [
              Expanded(
                child: AIConversationView.conversation(
                  conversation: _conversation,
                  footer:
                      _conversation.status.isAnswering && activity?.text != null
                      ? AITypingIndicatorView(text: activity!.text!)
                      : null,
                  emptyContent: _session.session.isIncognito
                      ? Notice(
                          icon: context.streamIcons.lock,
                          title: 'Incognito chat',
                          message:
                              'This conversation is not kept. Ask about order A-1042 or A-1043.',
                        )
                      : Notice(
                          icon: context.streamIcons.archive,
                          title: 'Ask about an order',
                          message:
                              'Orders A-1042 and A-1043 are on this account.',
                        ),
                ),
              ),
              if (isWelcoming)
                AISuggestionsView(
                  suggestions: _starters,
                  onSuggestionSelected: _conversation.send,
                ),
              if (failure != null)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 16),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    spacing: 8,
                    children: [
                      Flexible(
                        child: Text(
                          failure,
                          style: context.streamTextTheme.captionDefault
                              .copyWith(color: colors.accentError),
                        ),
                      ),
                      if (error != null)
                        StreamButton(
                          onPressed: _conversation.retry,
                          type: .ghost,
                          size: .small,
                          child: const Text('Try again'),
                        ),
                    ],
                  ),
                ),
              SafeArea(
                top: false,
                child: ChatComposer.conversation(
                  conversation: _conversation,
                  enableSpeechToText: true,
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}
