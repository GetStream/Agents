import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/fixtures.dart';
import '../support/preview_host.dart';

WidgetbookFolder buildToolsApprovalsFolder() => WidgetbookFolder(
  name: '04 · Tools & Approvals',
  children: [
    _buildToolCallViewComponent(),
    _buildToolCallsPanelComponent(),
    _buildToolApprovalCardComponent(),
    _buildToolAuthorizationCardComponent(),
  ],
);

WidgetbookComponent _buildToolCallViewComponent() => WidgetbookComponent(
  name: 'AIToolCallView',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Status',
      builder: (context) {
        final status = context.knobs.object.dropdown<AIToolCallStatus>(
          label: 'Status',
          options: const [
            AIToolCallStatus.running,
            AIToolCallStatus.awaitingApproval,
            AIToolCallStatus.awaitingAuthorization,
            AIToolCallStatus.awaitingClient,
            AIToolCallStatus.completed,
            AIToolCallStatus.failed,
            AIToolCallStatus.cancelled,
          ],
          initialOption: AIToolCallStatus.completed,
          labelBuilder: (value) => value,
        );
        final title = context.knobs.string(
          label: 'Display Title',
          initialValue: 'Looked up order A-1042',
        );
        final summary = context.knobs.string(
          label: 'Summary',
          initialValue: 'Status: Out for delivery · ETA 4:30 PM',
        );
        return WidgetbookSurface(
          child: AIToolCallView(
            call: AIToolCallPart(
              id: 'tc-demo',
              name: 'lookup_order',
              displayTitle: title,
              status: status,
              summary: summary.isEmpty ? null : summary,
              durationMs: status == AIToolCallStatus.running ? null : 420,
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildToolCallsPanelComponent() => WidgetbookComponent(
  name: 'AIToolCallsPanel',
  useCases: [
    WidgetbookUseCase(
      name: 'Multi-Step Panel (Running + Completed + Failed)',
      builder: (context) {
        final showToolCalls = context.knobs.boolean(
          label: 'AIShowToolCalls Enabled',
          initialValue: true,
        );
        return WidgetbookSurface(
          child: AIShowToolCalls(
            showToolCalls: showToolCalls,
            child: AIToolCallsPanel(toolCalls: previewActiveToolCalls),
          ),
        );
      },
    ),
  ],
);

enum _ApprovalPreviewState { idle, sendingAllow, sendingDecline, sentAllowed, sentDeclined, failed }

WidgetbookComponent _buildToolApprovalCardComponent() => WidgetbookComponent(
  name: 'AIToolApprovalCard',
  useCases: [
    WidgetbookUseCase(
      name: 'All Submission States',
      builder: (context) {
        final selected = context.knobs.object.dropdown<_ApprovalPreviewState>(
          label: 'State',
          options: _ApprovalPreviewState.values,
          initialOption: _ApprovalPreviewState.idle,
          labelBuilder: (value) => value.name,
        );
        final state = switch (selected) {
          _ApprovalPreviewState.idle => const AIToolApprovalIdle(),
          _ApprovalPreviewState.sendingAllow => const AIToolApprovalSending(
            AIToolApprovalDecision.allowed,
          ),
          _ApprovalPreviewState.sendingDecline => const AIToolApprovalSending(
            AIToolApprovalDecision.declined,
          ),
          _ApprovalPreviewState.sentAllowed => const AIToolApprovalSent(
            AIToolApprovalDecision.allowed,
          ),
          _ApprovalPreviewState.sentDeclined => const AIToolApprovalSent(
            AIToolApprovalDecision.declined,
          ),
          _ApprovalPreviewState.failed => const AIToolApprovalFailed(
            AIToolApprovalDecision.allowed,
            'Network offline — tap Approve to retry.',
          ),
        };
        return WidgetbookSurface(
          child: AIToolApprovalCard(
            approval: previewToolApproval,
            state: state,
            onApprove: () => showPreviewAction(context, 'Approved refund'),
            onDecline: () => showPreviewAction(context, 'Declined refund'),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'From ToolApprovalRequest (.fromRequest)',
      builder: (context) => WidgetbookSurface(
        child: AIToolApprovalCard.fromRequest(
          request: previewToolApprovalRequest,
          onApprove: (req) => showPreviewAction(context, 'Approved ${req.call.name}'),
          onDecline: (req) => showPreviewAction(context, 'Declined ${req.call.name}'),
        ),
      ),
    ),
  ],
);

enum _AuthPreviewState { idle, connecting, declining, connected, declined, failed, expired }

WidgetbookComponent _buildToolAuthorizationCardComponent() => WidgetbookComponent(
  name: 'AIToolAuthorizationCard',
  useCases: [
    WidgetbookUseCase(
      name: 'All OAuth States',
      builder: (context) {
        final selected = context.knobs.object.dropdown<_AuthPreviewState>(
          label: 'State',
          options: _AuthPreviewState.values,
          initialOption: _AuthPreviewState.idle,
          labelBuilder: (value) => value.name,
        );
        final authorization = selected == _AuthPreviewState.expired
            ? AIToolAuthorization(
                provider: previewToolAuthorization.provider,
                providerName: previewToolAuthorization.providerName,
                title: previewToolAuthorization.title,
                message: previewToolAuthorization.message,
                url: previewToolAuthorization.url,
                status: AIToolAuthorizationStatus.expired,
              )
            : previewToolAuthorization;
        final state = switch (selected) {
          _AuthPreviewState.idle || _AuthPreviewState.expired => const AIToolAuthorizationIdle(),
          _AuthPreviewState.connecting => const AIToolAuthorizationConnecting(),
          _AuthPreviewState.declining => const AIToolAuthorizationDeclining(),
          _AuthPreviewState.connected => const AIToolAuthorizationConnected(),
          _AuthPreviewState.declined => const AIToolAuthorizationDeclined(),
          _AuthPreviewState.failed => const AIToolAuthorizationFailed('OAuth callback cancelled'),
        };
        return WidgetbookSurface(
          child: AIToolAuthorizationCard(
            authorization: authorization,
            state: state,
            onConnect: () => showPreviewAction(context, 'Opening OAuth flow…'),
            onDecline: () => showPreviewAction(context, 'Declined connector sign-in'),
          ),
        );
      },
    ),
  ],
);
