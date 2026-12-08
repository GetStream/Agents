// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/fixtures.dart';
import '../support/preview_host.dart';

WidgetbookFolder buildMessagesContentFolder() => WidgetbookFolder(
  name: '03 · Messages & Content',
  children: [
    _buildUserMessageComponent(),
    _buildAttachmentsComponent(),
    _buildAudioNoteBubbleComponent(),
    _buildAssistantMessageComponent(),
    _buildMessagePartsComponent(),
    _buildStreamingMessageComponent(),
    _buildStreamingReasoningComponent(),
    _buildMarkdownBodyComponent(),
    _buildMathViewComponent(),
    _buildCodeBlockComponent(),
    _buildSourcesRowComponent(),
    _buildReplyActionsComponent(),
    _buildTypingIndicatorComponent(),
  ],
);

WidgetbookComponent _buildUserMessageComponent() => WidgetbookComponent(
  name: 'UserMessageItem',
  useCases: [
    WidgetbookUseCase(
      name: 'Plain Text',
      builder: (context) {
        final text = context.knobs.string(
          label: 'Message Text',
          initialValue: 'Where is my order A-1042? Could you also check the courier ETA?',
          maxLines: 3,
        );
        return WidgetbookSurface(child: UserMessageItem(text: text));
      },
    ),
    WidgetbookUseCase(
      name: 'Text + Media Attachments',
      builder: (context) => WidgetbookSurface(
        child: UserMessageItem(
          text: 'Here is a photo of the damaged parcel and my invoice.',
          attachments: previewAttachments.take(3).toList(),
          onAttachmentTap: (a) => showPreviewAction(context, 'Tapped ${a.name ?? a.kind}'),
        ),
      ),
    ),
  ],
);

WidgetbookComponent _buildAttachmentsComponent() => WidgetbookComponent(
  name: 'MessageAttachmentsView',
  useCases: [
    WidgetbookUseCase(
      name: 'Image, Audio, PDF & Video',
      builder: (context) => WidgetbookSurface(
        child: MessageAttachmentsView(
          attachments: previewAttachments,
          onAttachmentTap: (a) => showPreviewAction(context, 'Opened ${a.name ?? a.kind}'),
        ),
      ),
    ),
    WidgetbookUseCase(
      name: 'Broken Image Fallback',
      builder: (context) => const WidgetbookSurface(
        child: MessageAttachmentsView(attachments: [MessageAttachment.image(name: 'missing.png')]),
      ),
    ),
  ],
);

WidgetbookComponent _buildAudioNoteBubbleComponent() => WidgetbookComponent(
  name: 'AIAudioNoteBubble',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Playback',
      builder: (context) {
        final isPlaying = context.knobs.boolean(label: 'Playing');
        final progress = context.knobs.double.slider(
          label: 'Progress',
          min: 0,
          max: 1,
          initialValue: 0.4,
          precision: 2,
        );
        final showDuration = context.knobs.boolean(label: 'Show Duration', initialValue: true);
        final seconds = context.knobs.int.slider(
          label: 'Duration (s)',
          min: 3,
          max: 180,
          initialValue: 24,
        );
        return WidgetbookSurface(
          child: AIAudioNoteBubble(
            note: previewAudioNote.copyWith(duration: Duration(seconds: seconds)),
            isPlaying: isPlaying,
            progress: progress,
            showDuration: showDuration,
            onPlayToggle: () => showPreviewAction(context, isPlaying ? 'Paused' : 'Playing'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildAssistantMessageComponent() => WidgetbookComponent(
  name: 'AssistantMessageItem',
  useCases: [
    WidgetbookUseCase(
      name: 'Rich Complete Reply',
      builder: (context) {
        final showToolCalls = context.knobs.boolean(label: 'Show Tool Calls', initialValue: true);
        final showReplyActions = context.knobs.boolean(
          label: 'Show Reply Actions',
          initialValue: true,
        );
        final isGenerating = context.knobs.boolean(label: 'Generating');
        return WidgetbookSurface(
          maxWidth: 560,
          child: PreviewControllerHost<AgentSessionController, String>(
            config: 'assistant-msg-controller',
            create: (_) => AgentSessionController.preview(onSignIn: (_) async => true),
            builder: (context, controller) => AssistantMessageItem(
              message: AIMessage(
                id: previewRichAssistantMessage.id,
                role: MessageRole.assistant,
                text: previewRichAssistantMessage.text,
                isGenerating: isGenerating,
                parts: previewRichAssistantMessage.parts,
                sources: previewRichAssistantMessage.sources,
                uiDocument: previewRichAssistantMessage.uiDocument,
              ),
              controller: controller,
              showToolCalls: showToolCalls,
              showReplyActions: showReplyActions,
              useDollarDelimitersForMath: true,
              uiBuilder: (ctx, doc, _, _) => buildMockGenerativeUICard(ctx, doc),
              onShare: () => showPreviewAction(context, 'Share tapped'),
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildMessagePartsComponent() => WidgetbookComponent(
  name: 'AIMessagePartsView',
  useCases: [
    WidgetbookUseCase(
      name: 'Reasoning, Tool Calls, Approval & OAuth',
      builder: (context) {
        final showToolCalls = context.knobs.boolean(label: 'Show Tool Calls', initialValue: true);
        final parts = [
          ...previewRichParts,
          MessagePart(
            id: 'tool-auth',
            kind: MessagePartKind.toolCall,
            payload: const {
              'id': 'tool-auth',
              'name': 'send_receipt_email',
              'display_title': 'Email refund receipt',
              'status': 'awaiting_authorization',
              'authorization': {
                'provider': 'gmail',
                'provider_name': 'Gmail',
                'title': 'Connect Gmail to send receipt',
                'message': 'Allows sending a single confirmation email.',
                'url': 'https://example.com/oauth/gmail',
              },
            },
          ),
        ];
        return WidgetbookSurface(
          maxWidth: 520,
          child: PreviewControllerHost<AgentSessionController, String>(
            config: 'parts-controller',
            create: (_) => AgentSessionController.preview(onSignIn: (_) async => true),
            builder: (context, controller) => AIMessagePartsView(
              parts: parts,
              controller: controller,
              showToolCalls: showToolCalls,
              onApproveTool: (c) => showPreviewAction(context, 'Approved ${c.name}'),
              onDeclineTool: (c) => showPreviewAction(context, 'Declined ${c.name}'),
              onAuthorizeTool: (c) => showPreviewAction(context, 'Connecting ${c.name}'),
              onDeclineAuthorization: (c) => showPreviewAction(context, 'Declined OAuth ${c.name}'),
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildStreamingMessageComponent() => WidgetbookComponent(
  name: 'StreamingMessageView',
  useCases: [
    WidgetbookUseCase(
      name: 'Typewriter Reveal',
      builder: (context) {
        final msPerChar = context.knobs.int.slider(
          label: 'Typing Speed (ms/char)',
          min: 4,
          max: 60,
          initialValue: 18,
        );
        return WidgetbookSurface(
          maxWidth: 540,
          child: _StreamingMessagePlayground(typingSpeed: Duration(milliseconds: msPerChar)),
        );
      },
    ),
  ],
);

class _StreamingMessagePlayground extends StatefulWidget {
  const _StreamingMessagePlayground({required this.typingSpeed});

  final Duration typingSpeed;

  @override
  State<_StreamingMessagePlayground> createState() => _StreamingMessagePlaygroundState();
}

class _StreamingMessagePlaygroundState extends State<_StreamingMessagePlayground> {
  int _run = 0;
  TypewriterState _state = TypewriterState.idle;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      spacing: 12,
      children: [
        Row(
          spacing: 12,
          children: [
            FilledButton.tonalIcon(
              onPressed: () => setState(() => _run++),
              icon: const Icon(Icons.replay_rounded, size: 18),
              label: const Text('Replay'),
            ),
            Chip(label: Text('State: ${_state.name}')),
          ],
        ),
        StreamingMessageView(
          key: ValueKey(_run),
          text:
              'Order **A-1042** is 3 stops away in Oakland.\n\n'
              '- Carrier: Express Van #14\n'
              '- Estimated arrival: **4:15 – 4:45 PM**\n\n'
              '```dart\nprint("Delivery ETA confirmed");\n```',
          typingSpeed: widget.typingSpeed,
          onTypewriterStateChanged: (next) {
            if (_state != next) setState(() => _state = next);
          },
        ),
      ],
    );
  }
}

WidgetbookComponent _buildStreamingReasoningComponent() => WidgetbookComponent(
  name: 'StreamingReasoningView',
  useCases: [
    WidgetbookUseCase(
      name: 'Thinking vs Completed',
      builder: (context) {
        final isThinking = context.knobs.boolean(label: 'Actively Thinking', initialValue: true);
        return WidgetbookSurface(
          maxWidth: 520,
          child: StreamingReasoningView(
            isThinking: isThinking,
            text:
                'Checking order A-1042 ledger entry...\n'
                'Cross-referencing courier GPS coordinates with Oakland depot schedule.\n'
                'Item #2 ("Ceramic Mug — Ivory") qualifies for instant \$42.00 refund without '
                'return shipment under the fragile-item SLA.',
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildMarkdownBodyComponent() => WidgetbookComponent(
  name: 'AIMarkdownBody',
  useCases: [
    WidgetbookUseCase(
      name: 'Rich GFM + Math + Code',
      builder: (context) {
        final useDollarMath = context.knobs.boolean(
          label: r'Dollar Math Delimiters ($...$)',
          initialValue: true,
        );
        return WidgetbookSurface(
          maxWidth: 560,
          child: AIMarkdownBody(
            data: previewSampleMarkdown,
            useDollarDelimitersForMath: useDollarMath,
            onTapLink: (text, href, _) => showPreviewAction(context, 'Link tapped: $href'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildMathViewComponent() => WidgetbookComponent(
  name: 'AIMathView',
  useCases: [
    WidgetbookUseCase(
      name: 'Inline & Display Formulas',
      builder: (context) {
        final isDisplay = context.knobs.boolean(label: 'Display Block Mode', initialValue: true);
        final tex = context.knobs.string(
          label: 'LaTeX',
          initialValue: r'\hat{p} = \frac{1}{1 + e^{-(\beta_0 + \beta_1 x)}}',
        );
        return WidgetbookSurface(
          child: AIMathView(tex: tex, isDisplay: isDisplay),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildCodeBlockComponent() => WidgetbookComponent(
  name: 'CodeBlockView',
  useCases: [
    WidgetbookUseCase(
      name: 'Dart Snippet',
      builder: (context) => const WidgetbookSurface(
        maxWidth: 560,
        child: CodeBlockView(code: previewCodeDart, language: 'dart'),
      ),
    ),
    WidgetbookUseCase(
      name: 'Python Snippet (No Language Optional)',
      builder: (context) {
        final showLanguage = context.knobs.boolean(
          label: 'Show Language Label',
          initialValue: true,
        );
        return WidgetbookSurface(
          maxWidth: 560,
          child: CodeBlockView(code: previewCodePython, language: showLanguage ? 'python' : null),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildSourcesRowComponent() => WidgetbookComponent(
  name: 'SourcesRow',
  useCases: [
    WidgetbookUseCase(
      name: 'Citation Chips',
      builder: (context) {
        final maxChipWidth = context.knobs.double.slider(
          label: 'Max Chip Width',
          min: 120,
          max: 320,
          initialValue: 220,
        );
        return WidgetbookSurface(
          maxWidth: 520,
          child: SourcesRow(
            sources: previewSources,
            maxChipWidth: maxChipWidth,
            onSourceTap: (source) => showPreviewAction(context, 'Open: ${source.url}'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildReplyActionsComponent() => WidgetbookComponent(
  name: 'AIReplyActionsView',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Rating & Actions',
      builder: (context) => const WidgetbookSurface(child: _ReplyActionsPlayground()),
    ),
  ],
);

class _ReplyActionsPlayground extends StatefulWidget {
  const _ReplyActionsPlayground();

  @override
  State<_ReplyActionsPlayground> createState() => _ReplyActionsPlaygroundState();
}

class _ReplyActionsPlaygroundState extends State<_ReplyActionsPlayground> {
  AIMessageRating? _rating;

  @override
  Widget build(BuildContext context) {
    return AIReplyActionsView(
      text: 'Order A-1042 is out for delivery and scheduled before 5:00 PM today.',
      rating: _rating,
      onRate: (next) {
        setState(() => _rating = next);
        showPreviewAction(context, 'Rating: ${next?.name ?? 'cleared'}');
      },
      onShare: () => showPreviewAction(context, 'Share tapped'),
      onRegenerate: () => showPreviewAction(context, 'Regenerate tapped'),
    );
  }
}

WidgetbookComponent _buildTypingIndicatorComponent() => WidgetbookComponent(
  name: 'AITypingIndicatorView',
  useCases: [
    WidgetbookUseCase(
      name: 'Animated Dots + Label',
      builder: (context) {
        final label = context.knobs.string(label: 'Activity Label', initialValue: 'Thinking…');
        return WidgetbookSurface(child: AITypingIndicatorView(text: label));
      },
    ),
  ],
);
