import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

/// Displays an interactive tool-approval banner bound to an [AIVoiceController].
///
/// Observes [AIVoiceController.pendingApproval] and [AIVoiceController.approvalState] and submits
/// user decisions through [AIVoiceController.approve] and [AIVoiceController.decline]. Renders
/// [SizedBox.shrink] whenever there is no active pending approval.
class AgentVoiceApprovalBanner extends StatelessWidget {
  /// Creates an [AgentVoiceApprovalBanner] observing [voice].
  const AgentVoiceApprovalBanner({super.key, required this.voice, this.theme});

  /// The voice controller whose pending approval and submission state are observed.
  final AIVoiceController voice;

  /// Optional theme overrides forwarded to [AgentApprovalBanner] / [AIToolApprovalCard].
  final ToolApprovalThemeData? theme;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([voice.pendingApproval, voice.approvalState]),
    builder: (context, _) => AgentApprovalBanner(
      request: voice.pendingApproval.value,
      state: voice.approvalState.value,
      theme: theme,
      onApprove: (req) => unawaited(voice.approve(req)),
      onDecline: (req) => unawaited(voice.decline(req)),
    ),
  );
}
