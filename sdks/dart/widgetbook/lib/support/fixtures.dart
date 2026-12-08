import 'dart:convert';
import 'dart:typed_data';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

/// Valid 64x64 Stream Blue gradient PNG decoded in memory so image previews never touch the network.
final Uint8List previewSamplePngBytes = base64Decode(
  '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'
  'kSuQmCC',
);

const List<AIStarter> previewStarters = [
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

const List<String> previewSuggestionChips = [
  'Where is my order A-1042?',
  'Summarize my recent invoices',
  'Issue a partial refund',
  'Explain WebRTC audio buffering',
];

const List<ChatOption> previewChatOptions = [
  ChatOption(
    id: 'think_harder',
    text: 'Think harder',
    description: 'Spend extra reasoning tokens before replying',
    icon: Icons.psychology_outlined,
  ),
  ChatOption(
    id: 'web_search',
    text: 'Search web',
    description: 'Cite live web results alongside internal docs',
    icon: Icons.public_rounded,
  ),
];

const List<AISource> previewSources = [
  AISource(
    id: 'src-1',
    title: 'Stream Agents Docs — Session Lifecycle',
    url: 'https://getstream.io/agents/docs/sessions',
  ),
  AISource(
    id: 'src-2',
    title: 'Order Fulfillment SLA Policy (2026)',
    url: 'https://example.com/policies/fulfillment',
  ),
  AISource(
    id: 'src-3',
    title: 'Carrier Tracking API Reference & Webhook Events',
    url: 'https://example.com/api/tracking',
  ),
];

const AIAudioNote previewAudioNote = AIAudioNote(
  duration: Duration(seconds: 24),
  title: 'Voice note.m4a',
  mimeType: 'audio/mp4',
);

final List<AIMessageAttachment> previewAttachments = [
  AIMessageAttachment.image(
    bytes: previewSamplePngBytes,
    name: 'damaged-parcel.png',
    mimeType: 'image/png',
  ),
  previewAudioNote.toAttachment(),
  AIMessageAttachment.file(
    Uri.parse('https://example.com/files/invoice-1042.pdf'),
    name: 'invoice-1042.pdf',
    mimeType: 'application/pdf',
  ),
  AIMessageAttachment(
    kind: AIMessageAttachmentKind.video,
    url: Uri.parse('https://example.com/files/unboxing.mp4'),
    name: 'unboxing-clip.mp4',
    mimeType: 'video/mp4',
  ),
];

final List<AIToolCallUIState> previewActiveToolCalls = [
  AIToolCallUIState(
    id: 'tc-lookup',
    name: 'lookup_order',
    title: 'Looking up order A-1042',
    status: AIToolCallUIStatus.completed,
    duration: const Duration(milliseconds: 340),
  ),
  AIToolCallUIState(
    id: 'tc-carrier',
    name: 'query_courier_eta',
    title: 'Checking courier live ETA',
    status: AIToolCallUIStatus.running,
    detail: 'Polling regional hub #4',
    startedAt: DateTime.now().subtract(const Duration(seconds: 2)),
  ),
  AIToolCallUIState(
    id: 'tc-warehouse',
    name: 'check_replacement_stock',
    title: 'Checking warehouse inventory',
    status: AIToolCallUIStatus.failed,
    detail: 'Inventory service timed out',
    duration: const Duration(seconds: 3),
  ),
];

const AIToolApproval previewToolApproval = AIToolApproval(
  title: 'Issue refund for order A-1042?',
  reason: 'to refund the damaged ceramic mug from your delivery',
  message: 'Refunds \$42.00 back to your original payment method ending in 4242.',
  allowTitle: 'Approve refund',
  declineTitle: 'Decline',
);

final ToolApprovalRequest previewToolApprovalRequest = ToolApprovalRequest.preview(
  call: const ToolCall(
    id: 'call-refund-1042',
    name: 'issue_refund',
    arguments: '{"order_id":"A-1042","amount":42,"reason":"damaged item"}',
  ),
  approval: const ToolApproval(
    title: 'Issue refund for order A-1042?',
    message: 'Refunds \$42.00 back to your original payment method ending in 4242.',
    reasonArgument: 'reason',
    allowTitle: 'Approve refund',
    declineTitle: 'Decline',
  ),
);

final AIToolAuthorization previewToolAuthorization = AIToolAuthorization(
  provider: 'gmail',
  providerName: 'Gmail',
  title: 'Connect Gmail to draft the return receipt',
  message: 'Grants read/draft access for this conversation only. You can revoke anytime.',
  url: Uri.parse('https://example.com/oauth/gmail'),
  expiresAt: DateTime.now().toUtc().add(const Duration(minutes: 30)),
);

final List<AIMessagePart> previewRichParts = [
  AIMessagePart(
    id: 'reason-1',
    kind: AIMessagePartKind.reasoning,
    payload: const {
      'id': 'reason-1',
      'status': 'completed',
      'summary': 'Checked order ledger and courier telemetry',
      'preview':
          'Order A-1042 left the Oakland distribution hub at 08:15 AM and is 3 stops away '
          'with an estimated arrival window of 4:15–4:45 PM.',
      'duration_ms': 1420,
    },
  ),
  AIMessagePart(
    id: 'tool-1',
    kind: AIMessagePartKind.toolCall,
    payload: const {
      'id': 'tool-1',
      'name': 'lookup_order',
      'display_title': 'Looked up order A-1042',
      'status': 'completed',
      'summary': 'Status: Out for delivery · 2 items',
      'duration_ms': 380,
    },
  ),
  AIMessagePart(
    id: 'tool-2',
    kind: AIMessagePartKind.toolCall,
    payload: const {
      'id': 'tool-2',
      'name': 'issue_refund',
      'display_title': 'Issue partial refund',
      'status': 'awaiting_approval',
      'approval': {
        'title': 'Issue refund for order A-1042?',
        'reason': 'to refund the damaged ceramic mug',
        'message': 'Refunds \$42.00 back to Visa •••• 4242.',
        'allow_title': 'Approve refund',
        'decline_title': 'Decline',
      },
    },
  ),
];

const String previewSampleMarkdown = r'''
### Order **A-1042** Delivery Summary

Your package is **out for delivery** and scheduled to arrive before **5:00 PM today**.

| Item | Qty | Status |
| --- | :---: | --- |
| Ceramic Mug — Slate | 1 | Delivered intact |
| Ceramic Mug — Ivory | 1 | Refund eligible ($42.00) |

> Need a replacement instead of a refund? Tap **Approve** below or reply with your preferred color.

Delivery confidence score: $\hat{p} = \frac{1}{1 + e^{-z}} \approx 0.96$

```dart
final session = AISessionController(
  agents: agents,
  agent: 'support',
);
```

More details in the [Fulfillment SLA](https://getstream.io/agents/docs/sessions).
''';

const String previewCodeDart = '''
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

Widget buildSupportChat(AISessionController session) {
  return StreamAgentsTheme(
    data: StreamAgentsThemeData.light(),
    child: AIChatView(
      controller: session,
      starters: const ['Track my order', 'Start a return'],
      onVoicePressed: () => session.voice.start(),
    ),
  );
}
''';

const String previewCodePython = '''
from vision_agents import Agent, Tool

@Tool(approval="Issue refund for order?")
async def issue_refund(order_id: str, amount_cents: int) -> dict:
    return {"order_id": order_id, "refunded": amount_cents / 100}
''';

final AIMessage previewRichAssistantMessage = AIMessage(
  id: 'msg-assistant-rich',
  role: AIMessageRole.assistant,
  text: previewSampleMarkdown,
  parts: previewRichParts,
  sources: previewSources,
  uiDocument: const AIUIDocument(
    format: AIUIFormat.openUI,
    version: '1',
    isStreaming: false,
    content: 'OrderCard(id="A-1042", eta="4:30 PM", status="Out for delivery")',
  ),
);

final List<AIMessage> previewSeededMessages = [
  AIMessage(
    id: 'm1',
    role: AIMessageRole.user,
    text: 'Where is my order A-1042? One mug also arrived cracked.',
    attachments: [
      AIMessageAttachment.image(
        bytes: previewSamplePngBytes,
        name: 'mug-photo.png',
        mimeType: 'image/png',
      ),
    ],
  ),
  previewRichAssistantMessage,
];

final List<AIMessage> previewLongConversation = [
  AIMessage(id: 'l1', role: AIMessageRole.user, text: 'Can you check my last three orders?'),
  AIMessage(
    id: 'l2',
    role: AIMessageRole.assistant,
    text:
        'You have three orders from the last 30 days:\n\n'
        '1. **A-1042** — Out for delivery today\n'
        '2. **A-1019** — Delivered Nov 18\n'
        '3. **A-0994** — Delivered Nov 04',
  ),
  AIMessage(id: 'l3', role: AIMessageRole.user, text: 'Where is my order A-1042 right now?'),
  previewRichAssistantMessage,
];

final Turn previewVoiceLiveUITurn = Turn(
  id: 'voice-turn-ui-1',
  speaker: Speaker.agent,
  text: 'Here is the live courier summary for order A-1042.',
  at: DateTime(2026, 12, 7, 16, 20),
  ui: const TurnUI(
    format: TurnUI.openUI,
    version: '1',
    isStreaming: false,
    content: 'CourierCard(order="A-1042", eta="4:30 PM", stopsAway=3)',
  ),
  isDone: true,
);

/// Sample custom Generative UI card demonstrating `uiBuilder` slots in chat and voice views.
Widget buildMockGenerativeUICard(BuildContext context, AIUIDocument document) {
  final aiTheme = AITheme.of(context);
  return DecoratedBox(
    decoration: BoxDecoration(
      color: aiTheme.surfaceSubtleColor,
      borderRadius: BorderRadius.circular(14),
      border: Border.all(color: aiTheme.borderColor ?? Theme.of(context).colorScheme.outline),
    ),
    child: Padding(
      padding: const EdgeInsets.all(14),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        spacing: 8,
        children: [
          Row(
            spacing: 8,
            children: [
              Icon(Icons.local_shipping_rounded, size: 18, color: aiTheme.primaryColor),
              Expanded(
                child: Text(
                  'Order A-1042 · Live Courier',
                  style: TextStyle(
                    color: aiTheme.textPrimaryColor,
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                decoration: BoxDecoration(
                  color: (aiTheme.primaryColor ?? Colors.blue).withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Text(
                  document.format,
                  style: TextStyle(
                    color: aiTheme.primaryColor,
                    fontSize: 11,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          Text(
            '3 stops away · Arriving between 4:15 PM and 4:45 PM',
            style: TextStyle(color: aiTheme.textSecondaryColor, fontSize: 13),
          ),
          LinearProgressIndicator(
            value: 0.78,
            borderRadius: BorderRadius.circular(999),
            color: aiTheme.primaryColor,
          ),
        ],
      ),
    ),
  );
}
