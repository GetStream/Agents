// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/fixtures.dart';
import '../support/mock_camera_surface.dart';
import '../support/preview_host.dart';

WidgetbookFolder buildScreensFolder() => WidgetbookFolder(
  name: '01 · Screens',
  children: [
    _buildChatViewComponent(),
    _buildConversationViewComponent(),
    _buildVoiceViewComponent(),
    _buildHeadlessBuildersComponent(),
  ],
);

WidgetbookComponent _buildChatViewComponent() => WidgetbookComponent(
  name: 'AgentSessionView',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Playground',
      builder: (context) {
        final status = context.knobs.object.dropdown<AIConversationStatus>(
          label: 'Status',
          options: AIConversationStatus.values,
          initialOption: AIConversationStatus.ready,
          labelBuilder: (value) => value.name,
        );
        final isReconnecting = context.knobs.boolean(label: 'Reconnecting Banner');
        final isOffline = context.knobs.boolean(label: 'Offline Banner');
        final hasError = context.knobs.boolean(label: 'Inline Error Banner');
        final showActiveTools = context.knobs.boolean(label: 'Active Tool Calls Footer');
        final showToolCalls = context.knobs.boolean(label: 'Show Tool Calls', initialValue: true);
        final showReplyActions = context.knobs.boolean(
          label: 'Show Reply Actions',
          initialValue: true,
        );
        final showVoice = context.knobs.boolean(label: 'Voice Handoff Button', initialValue: true);

        final config = (
          status: status,
          isReconnecting: isReconnecting,
          isOffline: isOffline,
          hasError: hasError,
          showActiveTools: showActiveTools,
        );

        return Scaffold(
          appBar: AppBar(title: const Text('Stream Support')),
          body: PreviewControllerHost<AgentSessionController, Object>(
            config: config,
            create: (_) => AgentSessionController.preview(
              messages: previewSeededMessages,
              status: status,
              isReconnecting: isReconnecting,
              isOffline: isOffline,
              error: hasError
                  ? const RouterException(503, 'Agent temporarily unavailable', requestId: 'req_9f')
                  : null,
              activity: status.isAnswering
                  ? const AIAgentActivity(
                      state: AIAgentActivityState.thinking,
                      text: 'Checking courier updates…',
                    )
                  : null,
              activeToolCalls: showActiveTools ? previewActiveToolCalls : const [],
              onSend: (text) async => 'Preview reply to "$text".',
              onSignIn: (_) async => true,
            ),
            builder: (context, controller) => AgentSessionView(
              controller: controller,
              starterCards: previewStarters,
              showToolCalls: showToolCalls,
              showReplyActions: showReplyActions,
              useDollarDelimitersForMath: true,
              uiBuilder: (ctx, doc, _, _) => buildMockGenerativeUICard(ctx, doc),
              onVoicePressed: showVoice
                  ? () => showPreviewAction(context, 'Voice handoff tapped')
                  : null,
              onShare: (reply) => showPreviewAction(context, 'Shared reply (${reply.id})'),
            ),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'Empty — Starter Cards',
      builder: (context) => Scaffold(
        appBar: AppBar(title: const Text('New Chat')),
        body: PreviewControllerHost<AgentSessionController, String>(
          config: 'empty-starter-cards',
          create: (_) =>
              AgentSessionController.preview(onSend: (text) async => 'Preview reply to "$text".'),
          builder: (context, controller) => AgentSessionView(
            controller: controller,
            starterCards: previewStarters,
            onVoicePressed: () => showPreviewAction(context, 'Voice handoff tapped'),
          ),
        ),
      ),
    ),
    WidgetbookUseCase(
      name: 'Empty — Suggestion Chips',
      builder: (context) => Scaffold(
        appBar: AppBar(title: const Text('Quick Prompts')),
        body: PreviewControllerHost<AgentSessionController, String>(
          config: 'empty-suggestion-chips',
          create: (_) =>
              AgentSessionController.preview(onSend: (text) async => 'Preview reply to "$text".'),
          builder: (context, controller) => AgentSessionView(
            controller: controller,
            suggestions: previewSuggestionChips,
            onVoicePressed: () => showPreviewAction(context, 'Voice handoff tapped'),
          ),
        ),
      ),
    ),
    WidgetbookUseCase(
      name: 'Connecting (Initial Open)',
      builder: (context) => Scaffold(
        appBar: AppBar(title: const Text('Opening Session')),
        body: PreviewControllerHost<AgentSessionController, String>(
          config: 'connecting',
          create: (_) => AgentSessionController.preview(isOpening: true, isConnected: false),
          builder: (context, controller) => AgentSessionView(controller: controller),
        ),
      ),
    ),
    WidgetbookUseCase(
      name: 'Connection Failed (Full Screen)',
      builder: (context) {
        final offline = context.knobs.boolean(label: 'Offline Error', initialValue: true);
        return Scaffold(
          appBar: AppBar(title: const Text('Offline Session')),
          body: PreviewControllerHost<AgentSessionController, bool>(
            config: offline,
            create: (isOff) => AgentSessionController.preview(
              isConnected: false,
              isOffline: isOff,
              error: isOff
                  ? const TransportException('Network unreachable')
                  : const RouterException(502, 'Upstream gateway timed out', requestId: 'req_404'),
            ),
            builder: (context, controller) => AgentSessionView(controller: controller),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildConversationViewComponent() => WidgetbookComponent(
  name: 'MessageList',
  useCases: [
    WidgetbookUseCase(
      name: 'Multi-Turn Transcript',
      builder: (context) {
        final showToolCalls = context.knobs.boolean(label: 'Show Tool Calls', initialValue: true);
        final showReplyActions = context.knobs.boolean(
          label: 'Show Reply Actions',
          initialValue: true,
        );
        return Scaffold(
          body: PreviewControllerHost<AgentSessionController, String>(
            config: 'conversation-long',
            create: (_) => AgentSessionController.preview(
              messages: previewLongConversation,
              onSend: (text) async => 'Regenerated response for "$text".',
            ),
            builder: (context, controller) => MessageList(
              controller: controller,
              showToolCalls: showToolCalls,
              showReplyActions: showReplyActions,
              useDollarDelimitersForMath: true,
              uiBuilder: (ctx, doc, _, _) => buildMockGenerativeUICard(ctx, doc),
              onShare: (msg) => showPreviewAction(context, 'Shared ${msg.id}'),
            ),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'Empty State Slot',
      builder: (context) => Scaffold(
        body: PreviewControllerHost<AgentSessionController, String>(
          config: 'conversation-empty',
          create: (_) => AgentSessionController.preview(),
          builder: (context, controller) => MessageList(
            controller: controller,
            emptyContent: Column(
              mainAxisSize: MainAxisSize.min,
              spacing: 8,
              children: [
                Icon(Icons.auto_awesome_rounded, size: 36, color: AITheme.of(context).primaryColor),
                Text(
                  'Ask anything about your orders',
                  style: TextStyle(
                    color: AITheme.of(context).textPrimaryColor,
                    fontSize: 16,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    ),
  ],
);

WidgetbookComponent _buildVoiceViewComponent() => WidgetbookComponent(
  name: 'VoiceView',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Voice Call',
      builder: (context) {
        final agentState = context.knobs.object.dropdown<VoiceAgentState>(
          label: 'Agent State',
          options: VoiceAgentState.values,
          initialOption: VoiceAgentState.speaking,
          labelBuilder: (value) => value.name,
        );
        final style = context.knobs.object.segmented<VoiceVisual>(
          label: 'Visualizer Style',
          options: VoiceVisual.values,
          initialOption: VoiceVisual.glow,
          labelBuilder: (value) => value.name,
        );
        final captionStyle = context.knobs.object.segmented<VoiceCaptionStyle>(
          label: 'Caption Style',
          options: VoiceCaptionStyle.values,
          initialOption: VoiceCaptionStyle.fading,
          labelBuilder: (value) => value.name,
        );
        final isUserSpeaking = context.knobs.boolean(label: 'User Speaking');
        final isCameraEnabled = context.knobs.boolean(label: 'Mock Camera Enabled');
        final isMuted = context.knobs.boolean(label: 'Muted');
        final showApproval = context.knobs.boolean(label: 'Pending Tool Approval');
        final showLiveUI = context.knobs.boolean(label: 'Live Generative UI Card');
        final hasFailure = context.knobs.boolean(label: 'Failure Banner');
        final audioLevel = context.knobs.doubleOrNull.slider(
          label: 'Audio Level',
          min: 0,
          max: 1,
          initialValue: 0.65,
          precision: 2,
        );

        final config = (
          agentState: agentState,
          isUserSpeaking: isUserSpeaking,
          isCameraEnabled: isCameraEnabled,
          isMuted: isMuted,
          showApproval: showApproval,
          showLiveUI: showLiveUI,
          hasFailure: hasFailure,
          audioLevel: audioLevel,
        );

        final statusLabel = switch (agentState) {
          VoiceAgentState.idle => 'Ready',
          VoiceAgentState.connecting => 'Connecting',
          VoiceAgentState.listening => 'Listening',
          VoiceAgentState.thinking => 'Thinking',
          VoiceAgentState.speaking => 'Speaking',
        };

        return Scaffold(
          body: PreviewControllerHost<VoiceController, Object>(
            config: config,
            create: (_) => VoiceController.preview(
              isJoined:
                  agentState != VoiceAgentState.idle && agentState != VoiceAgentState.connecting,
              isStarting: agentState == VoiceAgentState.connecting,
              isMuted: isMuted,
              isCameraEnabled: isCameraEnabled,
              presence: VoicePresence(
                agentState: agentState,
                statusLabel: statusLabel,
                speaker: audioLevel == null
                    ? null
                    : VoiceSpeaker(isUser: isUserSpeaking, level: audioLevel),
              ),
              caption: VoiceCaption(
                text: isUserSpeaking
                    ? 'Could you check when order A-1042 will arrive at my doorstep?'
                    : 'Your order A-1042 is on the courier van now and should arrive before '
                          '5:00 PM today.',
                isUser: isUserSpeaking,
              ),
              pendingApproval: showApproval ? previewToolApprovalRequest : null,
              liveUITurn: showLiveUI ? previewVoiceLiveUITurn : null,
              failure: hasFailure
                  ? const TransportException('Audio route disconnected. Tap retry to rejoin.')
                  : null,
            ),
            builder: (context, voice) => VoiceView(
              voice: voice,
              visual: style,
              captionStyle: captionStyle,
              cameraPreviewBuilder: (ctx, snap) => MockCameraSurface(voice: voice, snapshot: snap),
              uiBuilder: (ctx, _, doc) => buildMockGenerativeUICard(ctx, doc),
              onClose: () => showPreviewAction(context, 'End voice call tapped'),
            ),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'Permission Denied Banner',
      builder: (context) => Scaffold(
        body: PreviewControllerHost<VoiceController, String>(
          config: 'voice-permission-denied',
          create: (_) => VoiceController.preview(),
          builder: (context, voice) => VoiceView(
            voice: voice,
            autoStart: true,
            onRequestPermission: () async => false,
            onClose: () => showPreviewAction(context, 'Close tapped'),
          ),
        ),
      ),
    ),
  ],
);

WidgetbookComponent _buildHeadlessBuildersComponent() => WidgetbookComponent(
  name: 'Headless Builders',
  useCases: [
    WidgetbookUseCase(
      name: 'AgentSessionBuilder Snapshot',
      builder: (context) => WidgetbookSurface(
        child: PreviewControllerHost<AgentSessionController, String>(
          config: 'session-builder',
          create: (_) => AgentSessionController.preview(
            messages: previewSeededMessages,
            activeToolCalls: previewActiveToolCalls,
          ),
          builder: (context, controller) => AgentSessionBuilder(
            controller: controller,
            builder: (context, snapshot, _) {
              final aiTheme = AITheme.of(context);
              return DecoratedBox(
                decoration: BoxDecoration(
                  color: aiTheme.surfaceSubtleColor,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: aiTheme.borderColor ?? Colors.grey),
                ),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    spacing: 6,
                    children: [
                      Text(
                        'AgentSessionBuilder · Live Snapshot',
                        style: TextStyle(
                          color: aiTheme.textPrimaryColor,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      Text('status: ${snapshot.status.name}'),
                      Text('messages: ${snapshot.messages.length}'),
                      Text('isConnected: ${snapshot.isConnected} · canSend: ${snapshot.canSend}'),
                      Text('activeToolCalls: ${snapshot.activeToolCalls.length}'),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ),
    ),
    WidgetbookUseCase(
      name: 'VoiceBuilder Snapshot',
      builder: (context) => WidgetbookSurface(
        child: PreviewControllerHost<VoiceController, String>(
          config: 'voice-builder',
          create: (_) => VoiceController.preview(
            isJoined: true,
            presence: const VoicePresence(
              agentState: VoiceAgentState.listening,
              statusLabel: 'Listening',
              speaker: VoiceSpeaker(isUser: true, level: 0.42),
            ),
          ),
          builder: (context, voice) => VoiceBuilder(
            controller: voice,
            builder: (context, snapshot, _) {
              final aiTheme = AITheme.of(context);
              return DecoratedBox(
                decoration: BoxDecoration(
                  color: aiTheme.surfaceSubtleColor,
                  borderRadius: BorderRadius.circular(14),
                  border: Border.all(color: aiTheme.borderColor ?? Colors.grey),
                ),
                child: Padding(
                  padding: const EdgeInsets.all(16),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    spacing: 6,
                    children: [
                      Text(
                        'VoiceBuilder · Live Snapshot',
                        style: TextStyle(
                          color: aiTheme.textPrimaryColor,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      Text('agentState: ${snapshot.agentState.name} (${snapshot.statusLabel})'),
                      Text('isJoined: ${snapshot.isJoined} · isMuted: ${snapshot.isMuted}'),
                      Text('audioLevel: ${snapshot.audioLevel.toStringAsFixed(2)}'),
                      const SizedBox(height: 6),
                      FilledButton.tonal(
                        onPressed: voice.toggleMute,
                        child: Text(snapshot.isMuted ? 'Unmute' : 'Toggle Mute'),
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
        ),
      ),
    ),
  ],
);
