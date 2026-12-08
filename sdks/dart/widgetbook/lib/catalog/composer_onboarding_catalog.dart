// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/fixtures.dart';
import '../support/preview_host.dart';

WidgetbookFolder buildComposerOnboardingFolder() => WidgetbookFolder(
  name: '02 · Composer & Onboarding',
  children: [
    _buildChatComposerComponent(),
    _buildStarterGridComponent(),
    _buildSuggestionsViewComponent(),
  ],
);

WidgetbookComponent _buildChatComposerComponent() => WidgetbookComponent(
  name: 'MessageComposer',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive (Session-Bound)',
      builder: (context) {
        final isGenerating = context.knobs.boolean(label: 'Generating (Stop Button)');
        final isDictating = context.knobs.boolean(label: 'Dictating');
        final showVoice = context.knobs.boolean(label: 'Voice Button', initialValue: true);
        final showAttachments = context.knobs.boolean(
          label: 'Attachment Picker',
          initialValue: true,
        );
        final withOptions = context.knobs.boolean(label: 'Chat Options', initialValue: true);
        final enabled = context.knobs.boolean(label: 'Enabled', initialValue: true);
        final hintText = context.knobs.string(label: 'Hint Text', initialValue: 'Message agent…');

        final config = (isGenerating: isGenerating, withOptions: withOptions);

        return WidgetbookSurface(
          scrollable: false,
          padding: EdgeInsets.zero,
          child: Align(
            alignment: Alignment.bottomCenter,
            child: PreviewControllerHost<AgentSessionController, Object>(
              config: config,
              create: (_) {
                final composer = MessageComposerController(
                  chatOptions: withOptions ? previewChatOptions : const [],
                );
                return AgentSessionController.preview(
                  composer: composer,
                  status: isGenerating
                      ? AIConversationStatus.streaming
                      : AIConversationStatus.ready,
                  onSend: (text) async => 'Sent: $text',
                );
              },
              builder: (context, session) => MessageComposer(
                session: session,
                enabled: enabled,
                hintText: hintText,
                isDictating: isDictating,
                onVoicePressed: showVoice
                    ? () => showPreviewAction(context, 'Start voice tapped')
                    : null,
                onDictate: () => showPreviewAction(context, 'Dictate toggled'),
                onPickAttachments: showAttachments
                    ? (_) async => [
                        ComposerAttachment.fromBytes(
                          name: 'parcel-photo.png',
                          bytes: previewSamplePngBytes,
                          mimeType: 'image/png',
                        ),
                      ]
                    : null,
              ),
            ),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'Standalone — Queued Attachments & Option',
      builder: (context) => WidgetbookSurface(
        scrollable: false,
        padding: EdgeInsets.zero,
        child: Align(
          alignment: Alignment.bottomCenter,
          child: PreviewControllerHost<MessageComposerController, String>(
            config: 'composer-queued',
            create: (_) {
              final ctrl = MessageComposerController(
                chatOptions: previewChatOptions,
                initialChatOption: previewChatOptions.first,
              )..text = 'Can you inspect this cracked mug and issue a refund?';
              ctrl.addAttachments([
                ComposerAttachment.fromBytes(
                  name: 'cracked-mug.png',
                  bytes: previewSamplePngBytes,
                  mimeType: 'image/png',
                ),
              ]);
              return ctrl;
            },
            builder: (context, controller) => MessageComposer.standalone(
              controller: controller,
              onSend: (text, attachments, option) => showPreviewAction(
                context,
                'Sent "${text.trim()}" (${attachments.length} attachment, option: ${option?.id})',
              ),
              onStop: () => showPreviewAction(context, 'Stop generating tapped'),
              onVoicePressed: () => showPreviewAction(context, 'Voice tapped'),
            ),
          ),
        ),
      ),
    ),
  ],
);

WidgetbookComponent _buildStarterGridComponent() => WidgetbookComponent(
  name: 'AIStarterGrid',
  useCases: [
    WidgetbookUseCase(
      name: 'Default Grid',
      builder: (context) {
        final columns = context.knobs.int.slider(
          label: 'Columns',
          min: 1,
          max: 3,
          initialValue: 2,
          divisions: 2,
        );
        return WidgetbookSurface(
          maxWidth: 640,
          child: AIStarterGrid(
            starters: previewStarters,
            crossAxisCount: columns,
            onSelected: (starter) => showPreviewAction(context, 'Selected: ${starter.title}'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildSuggestionsViewComponent() => WidgetbookComponent(
  name: 'SuggestionsView',
  useCases: [
    WidgetbookUseCase(
      name: 'Horizontal Chips',
      builder: (context) => WidgetbookSurface(
        maxWidth: 520,
        child: SuggestionsView(
          suggestions: previewSuggestionChips,
          onSuggestionSelected: (prompt) => showPreviewAction(context, 'Prompt: $prompt'),
        ),
      ),
    ),
  ],
);
