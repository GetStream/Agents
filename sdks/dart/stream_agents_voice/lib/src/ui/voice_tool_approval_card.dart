import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/state/state.dart';

/// Displays an interactive tool-approval card bound to an [VoiceController].
///
/// Observes [VoiceController.pendingApproval] and [VoiceController.approvalState] and submits
/// user decisions through [VoiceController.approve] and [VoiceController.decline]. Renders
/// [SizedBox.shrink] whenever there is no active pending approval.
class VoiceToolApprovalCard extends StatelessWidget {
  /// Creates an [VoiceToolApprovalCard] observing [voice].
  const VoiceToolApprovalCard({super.key, required this.voice});

  /// The voice controller whose pending approval and submission state are observed.
  final VoiceController voice;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([voice.pendingApproval, voice.approvalState]),
    builder: (context, _) {
      final request = voice.pendingApproval.value;
      if (request == null) return const SizedBox.shrink();
      return ToolApprovalCard.fromRequest(
        request: request,
        state: voice.approvalState.value,
        onApprove: (req) => unawaited(voice.approve(req)),
        onDecline: (req) => unawaited(voice.decline(req)),
      );
    },
  );
}
