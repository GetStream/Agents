import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/state/state.dart';

/// Displays an interactive tool-approval card bound to an [AIVoiceController].
///
/// Observes [AIVoiceController.pendingApproval] and [AIVoiceController.approvalState] and submits
/// user decisions through [AIVoiceController.approve] and [AIVoiceController.decline]. Renders
/// [SizedBox.shrink] whenever there is no active pending approval.
class AIVoiceApprovalBanner extends StatelessWidget {
  /// Creates an [AIVoiceApprovalBanner] observing [voice].
  const AIVoiceApprovalBanner({super.key, required this.voice});

  /// The voice controller whose pending approval and submission state are observed.
  final AIVoiceController voice;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([voice.pendingApproval, voice.approvalState]),
    builder: (context, _) {
      final request = voice.pendingApproval.value;
      if (request == null) return const SizedBox.shrink();
      return AIToolApprovalCard.fromRequest(
        request: request,
        state: voice.approvalState.value,
        onApprove: (req) => unawaited(voice.approve(req)),
        onDecline: (req) => unawaited(voice.decline(req)),
      );
    },
  );
}
