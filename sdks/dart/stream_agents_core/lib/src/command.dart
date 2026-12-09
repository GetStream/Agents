import 'package:meta/meta.dart';

import 'models.dart';

/// One thing a client can do to a running conversation over its socket.
///
/// These are the commands `readCommands` in the router accepts, less `respond`, since asking
/// goes through `responses.create`, and `say`, which the router takes only from a backend.
/// Everything else a caller might want is a request rather than a frame. A separate type from
/// [AgentEvent], because a frame going in and one coming out have nothing to share.
@immutable
sealed class Command {
  const Command();

  /// Serializes this command into the JSON frame sent over the session socket.
  Map<String, Object?> toJson();
}

/// Abandon the reply in flight, or only the one answering [requestId].
final class InterruptCommand extends Command {
  /// Creates an interrupt command for [requestId], or the current reply when empty.
  const InterruptCommand({this.requestId = ''});

  /// The `request_id` of the request the reply answers, as `command_accepted` and its tool calls
  /// carry it. Empty abandons whichever reply is current.
  final String requestId;

  @override
  Map<String, Object?> toJson() => {
    'type': 'interrupt',
    if (requestId.isNotEmpty) 'request_id': requestId,
  };
}

/// Answer a tool call. One of [output] or [error] says how it went, and [images] are pictures
/// beside the output.
final class ToolResultCommand extends Command {
  /// Creates a tool result command answering [toolCallId].
  const ToolResultCommand(
    this.toolCallId, {
    this.output,
    this.error,
    this.images = const [],
    this.requestId = '',
    this.turnId = '',
  });

  /// The identifier of the tool call being answered.
  final String toolCallId;

  /// The tool's text output, if it succeeded.
  final String? output;

  /// The error message reported back to the model, if the tool failed.
  final String? error;

  /// Pictures returned alongside [output].
  final List<AgentImage> images;

  /// Repeated from the call when it carried one, so the result cannot be adopted by another
  /// request or turn.
  final String requestId;

  /// The turn identifier repeated from the tool call, when present.
  final String turnId;

  @override
  Map<String, Object?> toJson() => {
    'type': 'tool_result',
    'tool_call_id': toolCallId,
    // The router reads both off one struct and treats the empty string as absent, so sending
    // the empty string and sending nothing are the same thing. Pictures make the output an
    // array of parts, which is how the router takes them.
    'output': images.isEmpty ? output ?? '' : _parts(output ?? '', images),
    'error': error ?? '',
    // Only with a request id: a turn id on its own routes the result to the voice path,
    // which refuses it for a conversation kept in chat.
    if (requestId.isNotEmpty) ...{'request_id': requestId, 'turn_id': turnId},
  };
}

/// A person's answer to a tool call that waited for them. A declined call's step shows
/// [summary]. The call is still answered with [ToolResultCommand] either way, except a
/// connector's sign-in declined with [allowed] false, which the router answers itself.
final class ToolApprovalCommand extends Command {
  /// Creates a tool approval command answering [toolCallId] with [allowed].
  const ToolApprovalCommand(
    this.toolCallId, {
    required this.allowed,
    this.summary = '',
    this.requestId = '',
    this.turnId = '',
  });

  /// The identifier of the tool call waiting for approval.
  final String toolCallId;

  /// Whether the user allowed the tool call to proceed.
  final bool allowed;

  /// Optional reason shown on a declined tool call step.
  final String summary;

  /// The request identifier repeated from the call, when present.
  final String requestId;

  /// The turn identifier repeated from the call, when present.
  final String turnId;

  @override
  Map<String, Object?> toJson() => {
    'type': 'tool_approval',
    'tool_call_id': toolCallId,
    'allowed': allowed,
    if (summary.isNotEmpty) 'summary': summary,
    if (requestId.isNotEmpty) 'request_id': requestId,
    if (turnId.isNotEmpty) 'turn_id': turnId,
  };
}

/// End the session.
final class CloseCommand extends Command {
  /// Creates a command instructing the router to close the session.
  const CloseCommand();

  @override
  Map<String, Object?> toJson() => {'type': 'close'};
}

/// A tool's output as the router reads one that is not just words.
List<Map<String, Object?>> _parts(String text, List<AgentImage> images) => [
  if (text.isNotEmpty) {'type': 'text', 'text': text},
  for (final image in images)
    {
      'type': 'image_url',
      'image_url': {'url': image.url, 'detail': ?image.detail?.name},
    },
];
