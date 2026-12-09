import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';

import 'ai_markdown_body.dart';
import 'tool_approval_card.dart';
import 'tool_authorization_card.dart';
import 'ai_tool_call_view.dart';
import 'tool_calls_panel.dart';
import 'streaming_reasoning_view.dart';

/// Renders the ordered [MessagePart] steps (reasoning rounds, tool calls, inline approvals, and
/// connector authorizations) of an assistant reply.
class AIMessagePartsView extends StatelessWidget {
  /// Creates an [AIMessagePartsView].
  const AIMessagePartsView({
    super.key,
    required this.parts,
    this.text = '',
    this.canAsk = true,
    this.controller,
    this.reasoningText,
    this.showToolCalls,
    this.onTapLink,
    this.onApproveTool,
    this.onDeclineTool,
    this.onAuthorizeTool,
    this.onDeclineAuthorization,
  });

  /// Ordered AI steps to render.
  final List<MessagePart> parts;

  /// The reply's text. Once it begins, the reply's finished tool calls go, as
  /// [AIToolCallPart.shown] keeps them, but failed ones stay to say what went wrong.
  final String text;

  /// Whether the tool calls in [parts] may ask the person to allow them or to sign in
  /// ([AIMessage.canAsk]). When `false`, a waiting call shows as a row, with no card.
  final bool canAsk;

  /// Optional session controller used to resolve current user id, approval/authorization states,
  /// and direct decision/authorization callbacks.
  final AgentSessionController? controller;

  /// Optional resolver returning the full live reasoning text for a reasoning step.
  final String? Function(AIReasoningPart step)? reasoningText;

  /// Optional override controlling whether non-approval tool calls are shown, but for a sign-in
  /// the person can retry. Defaults to [ShowToolCalls.of].
  final bool? showToolCalls;

  /// Optional link handler for links inside reasoning traces.
  final MarkdownTapLinkCallback? onTapLink;

  /// Optional explicit approval handler overriding [controller]'s `decideTool`.
  final ValueChanged<AIToolCallPart>? onApproveTool;

  /// Optional explicit decline handler overriding [controller]'s `decideTool`.
  final ValueChanged<AIToolCallPart>? onDeclineTool;

  /// Optional explicit sign-in handler overriding [controller]'s `authorizeTool`.
  final ValueChanged<AIToolCallPart>? onAuthorizeTool;

  /// Optional explicit decline-authorization handler overriding [controller]'s
  /// `declineToolAuthorization`.
  final ValueChanged<AIToolCallPart>? onDeclineAuthorization;

  @override
  Widget build(BuildContext context) {
    if (parts.isEmpty) return const SizedBox.shrink();

    final effectiveShowToolCalls = showToolCalls ?? ShowToolCalls.of(context);
    final userId = controller?.currentUserId;
    final children = <Widget>[];
    final seenIds = <String, int>{};

    for (final part in parts) {
      final count = (seenIds[part.id] ?? 0) + 1;
      seenIds[part.id] = count;
      final partKey = ValueKey<String>(count == 1 ? part.id : '${part.id}#$count');

      if (part.reasoning case final reasoning?) {
        children.add(
          StreamingReasoningView.part(
            reasoning,
            key: partKey,
            text: reasoningText?.call(reasoning),
            onTapLink: onTapLink,
          ),
        );
        continue;
      }

      if (part.toolCall case final call?) {
        if (AIToolCallPart.shown([call], saying: text, keepingFailures: true).isEmpty) continue;
        if (canAsk && call.isAwaitingApproval(userId: userId)) {
          Widget buildApproval(AIToolApprovalState state) => ToolApprovalCard(
            approval: call.approval ?? const AIToolApproval(),
            toolName: call.displayName.isEmpty ? null : call.displayName,
            state: state,
            onApprove: () {
              if (onApproveTool case final cb?) {
                cb(call);
              } else if (controller case final ctrl?) {
                unawaited(ctrl.decideTool(call.id, allowed: true));
              }
            },
            onDecline: () {
              if (onDeclineTool case final cb?) {
                cb(call);
              } else if (controller case final ctrl?) {
                unawaited(ctrl.decideTool(call.id, allowed: false));
              }
            },
          );

          children.add(
            controller != null
                ? ValueListenableBuilder<Map<String, AIToolApprovalState>>(
                    key: partKey,
                    valueListenable: controller!.toolApprovalStates,
                    builder: (_, states, _) =>
                        buildApproval(states[call.id] ?? const AIToolApprovalIdle()),
                  )
                : KeyedSubtree(key: partKey, child: buildApproval(const AIToolApprovalIdle())),
          );
          continue;
        }

        if (canAsk && call.isAwaitingAuthorization(userId: userId) && call.authorization != null) {
          final canConnect = onAuthorizeTool != null || (controller?.hasSignInHandler ?? false);
          final canDecline = onDeclineAuthorization != null || controller != null;
          Widget buildAuthorization(AIToolAuthorizationState state) => ToolAuthorizationCard(
            authorization: call.authorization!,
            state: state,
            onConnect: !canConnect
                ? null
                : () {
                    if (onAuthorizeTool case final cb?) {
                      cb(call);
                    } else if (controller case final ctrl?) {
                      unawaited(ctrl.authorizeTool(call));
                    }
                  },
            onDecline: !canDecline
                ? null
                : () {
                    if (onDeclineAuthorization case final cb?) {
                      cb(call);
                    } else if (controller case final ctrl?) {
                      unawaited(ctrl.declineToolAuthorization(call));
                    }
                  },
          );

          children.add(
            controller != null
                ? ValueListenableBuilder<Map<String, AIToolAuthorizationState>>(
                    key: partKey,
                    valueListenable: controller!.toolAuthorizationStates,
                    builder: (_, states, _) =>
                        buildAuthorization(states[call.id] ?? const AIToolAuthorizationIdle()),
                  )
                : KeyedSubtree(
                    key: partKey,
                    child: buildAuthorization(const AIToolAuthorizationIdle()),
                  ),
          );
          continue;
        }

        // A sign-in the person can retry shows even with tool calls hidden.
        if (effectiveShowToolCalls || (call.authorization?.canRetry ?? false)) {
          final canRetryAuth =
              canAsk &&
              call.canRetryAuthorization(userId: userId) &&
              (onAuthorizeTool != null || (controller?.hasSignInHandler ?? false));
          children.add(
            AIToolCallView(
              key: partKey,
              call: call,
              onRetryAuthorization: !canRetryAuth
                  ? null
                  : (retryCall) {
                      if (onAuthorizeTool case final cb?) {
                        cb(retryCall);
                      } else if (controller case final ctrl?) {
                        unawaited(ctrl.authorizeTool(retryCall));
                      }
                    },
            ),
          );
        }
      }
    }

    if (children.isEmpty) return const SizedBox.shrink();
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 8,
      children: children,
    );
  }
}
