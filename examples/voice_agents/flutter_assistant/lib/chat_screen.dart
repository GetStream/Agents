import 'dart:async';
import 'dart:ui' show ImageFilter;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_core_flutter/core.dart';

import 'agent_chat.dart';
import 'assistant.dart';
import 'brand_theme.dart';
import 'smooth_size.dart';
import 'voice_screen.dart';

/// One conversation: the messages, the frosted composer, and the way into voice mode.
///
/// Backed by [AISessionController] (via [AgentChat]), which opens a new session lazily on draft
/// and deletes it if left unsent, attaches progressively to existing sessions so history renders
/// while the socket connects, and hands off seamlessly into [VoiceScreen] via `controller.voice`.
class ChatScreen extends StatefulWidget {
  const ChatScreen({super.key, required this.sessionId, required this.onStarted});

  /// The conversation to carry on, or null for a new one.
  final String? sessionId;

  /// Called with the session a new conversation became, once it is first written or talked to.
  final ValueChanged<String> onStarted;

  @override
  State<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends State<ChatScreen> {
  static const _starters = [
    "What's on my calendar today?",
    'Remind me to call mum at 6pm',
    'Plan a weekend in Ohrid',
    'What should I cook tonight?',
  ];

  static final _thinkHarder = ChatOption(
    id: AgentChat.thinkHarder,
    text: 'Think harder',
    description: 'More time to reason before answering',
    // Core has no thinking glyph; its bolt reads as "more effort".
    icon: StreamIcons().bolt,
  );

  final _composer = ChatComposerController(chatOptions: [_thinkHarder], maxAttachments: 10);

  late final _chat = AgentChat(
    widget.sessionId,
    composer: _composer,
    onSessionStarted: widget.sessionId == null ? widget.onStarted : null,
  );

  /// How tall the composer floating over the bottom of the conversation is, which the
  /// conversation keeps its latest message clear of.
  var _barHeight = 0.0;

  /// Stream's components: the composer with the way into voice mode beside the message box.
  /// Its button and its field float over the conversation, so they are frosted rather than
  /// filled.
  ///
  /// Made once, since new builders rebuild every component that reads them.
  late final _components = StreamComponentBuilders(
    extensions: streamAIComponentBuilders(
      composerLeading: (context, props) => _AddButton(props: props),
      composerInput: (context, props) => _Frosted(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.all(context.streamRadius.xxxl)),
        child: ChatComposerInput(props: props),
      ),
      composerTrailing: (context, props) => StreamButton.icon(
        tooltip: 'Talk to Juno',
        onPressed: _talk,
        // Core has no waveform glyph.
        icon: const Icon(Icons.graphic_eq),
      ),
      // A reply's text gives way to its UI as the UI arrives, rather than jumping. Only then:
      // a reply that is only text grows as it streams, which an animation would hold back. And
      // only while it is written: a reply shown again, such as in a conversation from the list,
      // holds still as its cards fill in.
      assistantMessage: (context, props) => SmoothSize(
        duration: const Duration(milliseconds: 350),
        curve: Curves.easeInOut,
        animates: props.message.uiDocument != null && props.isGenerating,
        child: AIAssistantMessageView(
          text: props.text,
          isGenerating: props.isGenerating,
          parts: props.parts,
          attachments: props.attachments,
          approver: props.approver,
          reasoningText: props.message.reasoningText,
          onAttachmentTap: props.onAttachmentTap,
        ),
      ),
    ),
  );

  @override
  void dispose() {
    _chat.dispose();
    _composer.dispose();
    super.dispose();
  }

  /// Switches to voice mode on this conversation, using the session's attached [AIVoiceController].
  Future<void> _talk() async {
    if (!mounted) return;
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        fullscreenDialog: true,
        builder: (context) => VoiceScreen(chat: _chat),
      ),
    );
  }

  String? _failureText(AISessionSnapshot snapshot, String? toolFailure) {
    if (snapshot.conversation.error case final error?) {
      return error is AIAgentError ? error.localizedMessage(AITranslations.of(context)) : '$error';
    }
    return snapshot.error?.message ?? toolFailure;
  }

  VoidCallback? _retryAction(AISessionSnapshot snapshot) {
    if (snapshot.conversation.error != null) return snapshot.conversation.retry;
    if (snapshot.error != null && !snapshot.canSend) {
      return () => unawaited(_chat.controller.retryOpen());
    }
    return null;
  }

  @override
  Widget build(BuildContext context) {
    return StreamComponentFactory(
      builders: _components,
      child: AgentSessionBuilder(
        controller: _chat.controller,
        builder: (context, snapshot, _) {
          final conversation = snapshot.conversation;
          final activity = conversation.activity;
          final showInitialLoader =
              snapshot.isOpening && snapshot.messages.isEmpty && !snapshot.canSend;
          final isWelcoming =
              snapshot.messages.isEmpty &&
              conversation.pendingMessage == null &&
              !showInitialLoader;

          return Stack(
            children: [
              Positioned.fill(
                child: showInitialLoader
                    ? const Center(child: CircularProgressIndicator.adaptive())
                    : NotificationListener<ScrollUpdateNotification>(
                        onNotification: (notification) {
                          if (notification.dragDetails != null) {
                            FocusManager.instance.primaryFocus?.unfocus();
                          }
                          return false;
                        },
                        child: AgentChatScope(
                          chat: _chat,
                          child: BrandThemeScope(
                            child: AIConversationView.conversation(
                              conversation: conversation,
                              ui: _chat.ui,
                              footer: snapshot.status.isAnswering && activity?.text != null
                                  ? AITypingIndicatorView(text: activity!.text!)
                                  : null,
                              emptyContent: Padding(
                                padding: EdgeInsets.only(bottom: _barHeight),
                                child: const _Welcome(),
                              ),
                              padding: EdgeInsets.fromLTRB(16, 0, 16, 16 + _barHeight),
                            ),
                          ),
                        ),
                      ),
              ),
              Positioned(
                left: 0,
                right: 0,
                bottom: 0,
                child: _Measured(
                  onHeight: (height) {
                    if (mounted) setState(() => _barHeight = height);
                  },
                  child: ValueListenableBuilder<String?>(
                    valueListenable: _chat.toolFailure,
                    builder: (context, toolFailure, _) => _composerBar(
                      snapshot: snapshot,
                      isWelcoming: isWelcoming,
                      toolFailure: toolFailure,
                    ),
                  ),
                ),
              ),
            ],
          );
        },
      ),
    );
  }

  /// The starters, status/error pills, and frosted composer over the bottom of the conversation.
  Widget _composerBar({
    required AISessionSnapshot snapshot,
    required bool isWelcoming,
    required String? toolFailure,
  }) {
    final colors = context.streamColorScheme;
    final surface = colors.backgroundApp;
    final failure = _failureText(snapshot, toolFailure);
    final retry = _retryAction(snapshot);

    return DecoratedBox(
      decoration: BoxDecoration(
        gradient: LinearGradient(
          begin: Alignment.topCenter,
          end: Alignment.bottomCenter,
          colors: [surface.withValues(alpha: 0), surface.withValues(alpha: 0.85), surface],
          stops: const [0, 0.4, 1],
        ),
      ),
      child: SafeArea(
        top: false,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (isWelcoming && snapshot.canSend)
              AISuggestionsView(
                suggestions: _starters,
                onSuggestionSelected: (text) => unawaited(_chat.controller.send(text)),
              ),
            if (snapshot.isReconnecting && failure == null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: _Frosted(
                  shape: const StadiumBorder(),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      spacing: 8,
                      children: [
                        const SizedBox.square(
                          dimension: 12,
                          child: CircularProgressIndicator.adaptive(strokeWidth: 2),
                        ),
                        Text(
                          'Reconnecting…',
                          style: context.streamTextTheme.captionDefault.copyWith(
                            color: colors.textSecondary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            if (failure != null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: _Frosted(
                  shape: const StadiumBorder(),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      spacing: 8,
                      children: [
                        Flexible(
                          child: Text(
                            failure,
                            style: context.streamTextTheme.captionDefault.copyWith(
                              color: colors.accentError,
                            ),
                          ),
                        ),
                        if (retry != null)
                          StreamButton(
                            onPressed: retry,
                            type: .ghost,
                            size: .small,
                            child: const Text('Try again'),
                          ),
                      ],
                    ),
                  ),
                ),
              ),
            // The composer's button and field float over the conversation, so they are
            // frosted rather than filled.
            IgnorePointer(
              ignoring: !snapshot.canSend,
              child: Opacity(
                opacity: snapshot.canSend ? 1 : 0.5,
                child: ComposerTheme(
                  data: ComposerThemeData(
                    fillColor: colors.backgroundSurfaceStrong.withValues(alpha: 0.6),
                    borderColor: Colors.transparent,
                  ),
                  child: ChatComposer.conversation(
                    conversation: snapshot.conversation,
                    enableSpeechToText: true,
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// The composer's way to add photos, frosted rather than filled.
class _AddButton extends StatelessWidget {
  const _AddButton({required this.props});

  final ChatComposerLeadingProps props;

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    return _Frosted(
      shape: const CircleBorder(),
      child: ListenableBuilder(
        listenable: props.controller,
        builder: (context, _) => StreamButton.icon(
          icon: Icon(context.streamIcons.plus),
          style: .secondary,
          type: .outline,
          tooltip: AITranslations.of(context).addPhotos,
          onPressed: props.controller.isGenerating ? null : props.openAttachmentSheet,
          themeStyle: StreamButtonThemeStyle(
            tapTargetSize: .shrinkWrap,
            backgroundColor: WidgetStatePropertyAll(
              colors.backgroundSurfaceStrong.withValues(alpha: 0.6),
            ),
            borderColor: const WidgetStatePropertyAll(Colors.transparent),
          ),
        ),
      ),
    );
  }
}

/// A frosted glass that lets the conversation show through, blurred, where something floats
/// over it.
class _Frosted extends StatelessWidget {
  const _Frosted({required this.shape, required this.child});

  final ShapeBorder shape;
  final Widget child;

  @override
  Widget build(BuildContext context) => ClipPath(
    clipper: ShapeBorderClipper(shape: shape),
    child: BackdropFilter(filter: ImageFilter.blur(sigmaX: 16, sigmaY: 16), child: child),
  );
}

/// What a new conversation shows before anything is said.
class _Welcome extends StatelessWidget {
  const _Welcome();

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final text = context.streamTextTheme;
    final spacing = context.streamSpacing;
    return Padding(
      padding: EdgeInsets.all(spacing.xl),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        spacing: spacing.xs,
        children: [
          Icon(context.streamIcons.messageBubbles, size: 44, color: colors.accentPrimary),
          Text(
            _greeting,
            style: text.headingMd.copyWith(color: colors.textPrimary),
            textAlign: TextAlign.center,
          ),
          Text(
            'Ask me anything, show me a photo, or tap the waveform to talk.',
            style: text.bodyDefault.copyWith(color: colors.textSecondary),
            textAlign: TextAlign.center,
          ),
        ],
      ),
    );
  }

  String get _greeting => 'Good ${_partOfDay(DateTime.now().hour)}, ${Assistant.userName}';

  static String _partOfDay(int hour) {
    if (hour < 12) return 'morning';
    if (hour < 18) return 'afternoon';
    return 'evening';
  }
}

/// A box that reports its child's height whenever it changes.
class _Measured extends SingleChildRenderObjectWidget {
  const _Measured({required this.onHeight, required super.child});

  final ValueChanged<double> onHeight;

  @override
  RenderObject createRenderObject(BuildContext context) => _RenderMeasured(onHeight);

  @override
  void updateRenderObject(BuildContext context, _RenderMeasured renderObject) =>
      renderObject.onHeight = onHeight;
}

class _RenderMeasured extends RenderProxyBox {
  _RenderMeasured(this.onHeight);

  ValueChanged<double> onHeight;
  double? _height;

  @override
  void performLayout() {
    super.performLayout();
    final height = size.height;
    if (height == _height) return;
    _height = height;
    WidgetsBinding.instance.addPostFrameCallback((_) => onHeight(height));
  }
}
