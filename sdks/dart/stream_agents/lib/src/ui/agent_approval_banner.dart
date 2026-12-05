import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Displays an interactive tool-approval banner backed by [AIToolApprovalCard].
///
/// Can be driven in three ways:
///
/// * Directly with a [ToolApprovalRequest] via [AgentApprovalBanner.new].
/// * Bound to an [AIVoiceController] via [AgentApprovalBanner.voice], automatically observing
///   [AIVoiceController.pendingApproval] and [AIVoiceController.approvalState].
/// * Directly with an [AIToolApproval] payload via [AgentApprovalBanner.fromApproval] (useful for
///   custom approval flows or static widget previews).
///
/// Renders [SizedBox.shrink] whenever there is no active request or approval.
class AgentApprovalBanner extends StatelessWidget {
  /// Creates an [AgentApprovalBanner] driven by an explicit [request] and callbacks.
  const AgentApprovalBanner({
    super.key,
    required this.request,
    this.state = const AIToolApprovalIdle(),
    this.onApprove,
    this.onDecline,
    this.theme,
  }) : voice = null,
       approval = null,
       toolName = null,
       _onApproveApproval = null,
       _onDeclineApproval = null;

  /// Creates an [AgentApprovalBanner] that observes [voice]'s [AIVoiceController.pendingApproval]
  /// and [AIVoiceController.approvalState] and submits answers through [AIVoiceController.approve]
  /// and [AIVoiceController.decline].
  const AgentApprovalBanner.voice({super.key, required AIVoiceController this.voice, this.theme})
    : request = null,
      state = const AIToolApprovalIdle(),
      onApprove = null,
      onDecline = null,
      approval = null,
      toolName = null,
      _onApproveApproval = null,
      _onDeclineApproval = null;

  /// Creates an [AgentApprovalBanner] directly from an [AIToolApproval] model.
  const AgentApprovalBanner.fromApproval({
    super.key,
    required this.approval,
    this.toolName,
    this.state = const AIToolApprovalIdle(),
    VoidCallback? onApprove,
    VoidCallback? onDecline,
    this.theme,
  }) : voice = null,
       request = null,
       onApprove = null,
       onDecline = null,
       _onApproveApproval = onApprove,
       _onDeclineApproval = onDecline;

  /// The voice controller observed when constructed via [AgentApprovalBanner.voice].
  final AIVoiceController? voice;

  /// The approval model shown when constructed via [AgentApprovalBanner.fromApproval].
  final AIToolApproval? approval;

  /// Optional tool name fallback shown when constructed via [AgentApprovalBanner.fromApproval].
  final String? toolName;

  final VoidCallback? _onApproveApproval;
  final VoidCallback? _onDeclineApproval;

  /// The pending tool approval request, or `null` to hide the banner.
  final ToolApprovalRequest? request;

  /// Submission state of the approval when constructed directly.
  final AIToolApprovalState state;

  /// Called when the user approves [request].
  final ValueChanged<ToolApprovalRequest>? onApprove;

  /// Called when the user declines [request].
  final ValueChanged<ToolApprovalRequest>? onDecline;

  /// Optional theme overrides forwarded to [AIToolApprovalCard].
  final ToolApprovalThemeData? theme;

  Widget _buildFromRequest({
    required ToolApprovalRequest? activeRequest,
    required AIToolApprovalState activeState,
    required ValueChanged<ToolApprovalRequest>? approve,
    required ValueChanged<ToolApprovalRequest>? decline,
  }) {
    if (activeRequest == null) return const SizedBox.shrink();

    final formattedToolName = activeRequest.call.name.replaceAll('_', ' ').trim();
    return _buildCard(
      cardKey: ValueKey(activeRequest.id),
      approvalData: AIToolApproval(
        title: activeRequest.approval.title,
        message: activeRequest.approval.message,
        reason: activeRequest.reason.isEmpty ? null : activeRequest.reason,
        allowTitle: activeRequest.approval.allowTitle,
        declineTitle: activeRequest.approval.declineTitle,
      ),
      resolvedToolName: formattedToolName.isEmpty ? null : formattedToolName,
      activeState: activeState,
      onApproveTap: () => approve?.call(activeRequest),
      onDeclineTap: () => decline?.call(activeRequest),
    );
  }

  Widget _buildCard({
    Key? cardKey,
    required AIToolApproval approvalData,
    required String? resolvedToolName,
    required AIToolApprovalState activeState,
    required VoidCallback onApproveTap,
    required VoidCallback onDeclineTap,
  }) {
    return EnsureStreamTheme(
      child: AIToolApprovalCard(
        key: cardKey,
        approval: approvalData,
        toolName: resolvedToolName,
        state: activeState,
        theme: theme,
        onAnswer: (decision) {
          if (decision == AIToolApprovalDecision.allowed) {
            onApproveTap();
          } else if (decision == AIToolApprovalDecision.declined) {
            onDeclineTap();
          }
        },
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final boundVoice = voice;
    if (boundVoice != null) {
      return ListenableBuilder(
        listenable: boundVoice,
        builder: (context, _) => _buildFromRequest(
          activeRequest: boundVoice.pendingApproval.value,
          activeState: boundVoice.approvalState.value,
          approve: (req) => unawaited(boundVoice.approve(req)),
          decline: (req) => unawaited(boundVoice.decline(req)),
        ),
      );
    }

    if (approval case final directApproval?) {
      return _buildCard(
        approvalData: directApproval,
        resolvedToolName: toolName,
        activeState: state,
        onApproveTap: () => _onApproveApproval?.call(),
        onDeclineTap: () => _onDeclineApproval?.call(),
      );
    }

    return _buildFromRequest(
      activeRequest: request,
      activeState: state,
      approve: onApprove,
      decline: onDecline,
    );
  }
}
