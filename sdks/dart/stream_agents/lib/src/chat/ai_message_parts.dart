import 'dart:convert';

import 'package:flutter/foundation.dart';

/// One attachment of a message as [AIMessagePart.parseAll] reads it: its `type` and custom fields.
typedef AIMessagePartAttachment = ({String type, Map<String, Object?> payload});

/// What kind of step an [AIMessagePart] is, such as `ai_reasoning` or `ai_tool_call`.
extension type const AIMessagePartKind(String _) implements String {
  /// A round of the model's reasoning (`ai_reasoning`).
  static const reasoning = AIMessagePartKind('ai_reasoning');

  /// A tool the agent called (`ai_tool_call`).
  static const toolCall = AIMessagePartKind('ai_tool_call');

  /// The step kinds built into this package.
  static const values = [reasoning, toolCall];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// Where a round of reasoning is — the `status` of an `ai_reasoning` step.
extension type const AIReasoningStatus(String _) implements String {
  /// The model is still thinking.
  static const streaming = AIReasoningStatus('streaming');

  /// The round of reasoning has finished.
  static const completed = AIReasoningStatus('completed');

  /// The known reasoning statuses.
  static const values = [streaming, completed];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// A round of the model's reasoning — the typed view of an `ai_reasoning` step.
@immutable
final class AIReasoningPart {
  /// Creates an [AIReasoningPart].
  const AIReasoningPart({
    required this.id,
    this.status = AIReasoningStatus.completed,
    this.summary,
    this.preview,
    this.durationMs,
  });

  /// Reads an `ai_reasoning` payload leniently without throwing on missing or wrong-typed fields.
  factory AIReasoningPart.fromJson(Map<String, Object?> json, {required String id}) {
    final fields = _PartFields(json);
    return AIReasoningPart(
      id: id,
      status: switch (fields.string('status')) {
        final status? => AIReasoningStatus(status),
        null => AIReasoningStatus.completed,
      },
      summary: fields.string('summary'),
      preview: fields.string('preview'),
      durationMs: fields.count('duration_ms'),
    );
  }

  /// The step's stable identity.
  final String id;

  /// Where the round is. Defaults to [AIReasoningStatus.completed].
  final AIReasoningStatus status;

  /// A one-line summary of the reasoning once done.
  final String? summary;

  /// A capped excerpt: the latest thoughts while streaming, or the opening once done.
  final String? preview;

  /// How long the round took, in milliseconds.
  final int? durationMs;

  /// [durationMs] as a [Duration].
  Duration? get duration => durationMs == null ? null : Duration(milliseconds: durationMs!);

  /// Whether the model is still thinking.
  bool get isStreaming => status == AIReasoningStatus.streaming;

  /// Returns a copy of this part with the given fields replaced.
  AIReasoningPart copyWith({
    String? id,
    AIReasoningStatus? status,
    String? summary,
    String? preview,
    int? durationMs,
  }) => AIReasoningPart(
    id: id ?? this.id,
    status: status ?? this.status,
    summary: summary ?? this.summary,
    preview: preview ?? this.preview,
    durationMs: durationMs ?? this.durationMs,
  );

  /// Encodes this reasoning part back to its JSON payload shape.
  Map<String, Object?> toJson() => {
    'id': id,
    'v': AIMessagePart.supportedVersion,
    'status': status,
    'summary': ?summary,
    'preview': ?preview,
    'duration_ms': ?durationMs,
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIReasoningPart &&
          other.id == id &&
          other.status == status &&
          other.summary == summary &&
          other.preview == preview &&
          other.durationMs == durationMs;

  @override
  int get hashCode => Object.hash(id, status, summary, preview, durationMs);

  @override
  String toString() =>
      'AIReasoningPart(id: $id, status: $status, summary: $summary, durationMs: $durationMs)';
}

/// Lifecycle status of an `ai_tool_call` step.
extension type const AIToolCallStatus(String _) implements String {
  /// The call is running.
  static const running = AIToolCallStatus('running');

  /// Waiting for the targeted user to allow or decline the call.
  static const awaitingApproval = AIToolCallStatus('awaiting_approval');

  /// Waiting for the targeted user to sign in at an external provider.
  static const awaitingAuthorization = AIToolCallStatus('awaiting_authorization');

  /// Waiting for the targeted client device to execute the tool.
  static const awaitingClient = AIToolCallStatus('awaiting_client');

  /// The call finished and produced a result.
  static const completed = AIToolCallStatus('completed');

  /// The call ran and failed.
  static const failed = AIToolCallStatus('failed');

  /// The call was stopped or declined before finishing.
  static const cancelled = AIToolCallStatus('cancelled');

  /// The known tool-call statuses.
  static const values = [
    running,
    awaitingApproval,
    awaitingAuthorization,
    awaitingClient,
    completed,
    failed,
    cancelled,
  ];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);

  /// Whether the call has settled ([completed], [failed], or [cancelled]).
  bool get isFinished => this == completed || this == failed || this == cancelled;
}

/// Who executes an `ai_tool_call` step (`server` or `client`).
extension type const AIToolExecutor(String _) implements String {
  /// The agent's backend.
  static const server = AIToolExecutor('server');

  /// A person's device.
  static const client = AIToolExecutor('client');

  /// The known tool executors.
  static const values = [server, client];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// How a person answered a tool approval request (`allowed` or `declined`).
extension type const AIToolApprovalDecision(String _) implements String {
  /// The user allowed the tool call to proceed.
  static const allowed = AIToolApprovalDecision('allowed');

  /// The user declined the tool call.
  static const declined = AIToolApprovalDecision('declined');

  /// The known approval decisions.
  static const values = [allowed, declined];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// Submission state of an interactive tool approval card.
@immutable
sealed class AIToolApprovalState {
  /// Creates an [AIToolApprovalState].
  const AIToolApprovalState();
}

/// Waiting for the user to choose allow or decline.
final class AIToolApprovalIdle extends AIToolApprovalState {
  /// Creates an [AIToolApprovalIdle] state.
  const AIToolApprovalIdle();

  @override
  bool operator ==(Object other) => other is AIToolApprovalIdle;

  @override
  int get hashCode => 0x101;
}

/// The user's [decision] is currently being sent to the agent.
final class AIToolApprovalSending extends AIToolApprovalState {
  /// Creates an [AIToolApprovalSending] state for [decision].
  const AIToolApprovalSending(this.decision);

  /// The decision currently in flight.
  final AIToolApprovalDecision decision;

  @override
  bool operator ==(Object other) =>
      identical(this, other) || other is AIToolApprovalSending && other.decision == decision;

  @override
  int get hashCode => Object.hash(0x102, decision);
}

/// The user's [decision] was accepted by the agent.
final class AIToolApprovalSent extends AIToolApprovalState {
  /// Creates an [AIToolApprovalSent] state for [decision].
  const AIToolApprovalSent(this.decision);

  /// The decision that was sent.
  final AIToolApprovalDecision decision;

  @override
  bool operator ==(Object other) =>
      identical(this, other) || other is AIToolApprovalSent && other.decision == decision;

  @override
  int get hashCode => Object.hash(0x103, decision);
}

/// Sending the user's [decision] failed with [error]; the user can retry.
final class AIToolApprovalFailed extends AIToolApprovalState {
  /// Creates an [AIToolApprovalFailed] state for [decision] and [error].
  const AIToolApprovalFailed(this.decision, this.error);

  /// The decision that failed to send.
  final AIToolApprovalDecision decision;

  /// The error thrown while sending.
  final Object error;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIToolApprovalFailed && other.decision == decision && other.error == error;

  @override
  int get hashCode => Object.hash(0x104, decision, error);
}

/// What a tool call asks the user before running, and how they answered.
@immutable
final class AIToolApproval {
  /// Creates an [AIToolApproval].
  const AIToolApproval({
    this.title,
    this.message,
    this.reason,
    this.allowTitle,
    this.declineTitle,
    this.decision,
  });

  /// Reads an `approval` JSON object leniently.
  factory AIToolApproval.fromJson(Map<String, Object?> json) {
    final fields = _PartFields(json);
    return AIToolApproval(
      title: fields.string('title'),
      message: fields.string('message'),
      reason: fields.string('reason'),
      allowTitle: fields.string('allow_title'),
      declineTitle: fields.string('decline_title'),
      decision: switch (fields.string('decision')) {
        final decision? => AIToolApprovalDecision(decision),
        null => null,
      },
    );
  }

  /// Heading question shown on the card, e.g. `"Share your location?"`.
  final String? title;

  /// Optional explanation of what allowing the tool does.
  final String? message;

  /// Optional agent-supplied rationale for invoking the tool.
  final String? reason;

  /// Optional custom label for the allow button.
  final String? allowTitle;

  /// Optional custom label for the decline button.
  final String? declineTitle;

  /// Recorded user decision once answered, or `null` while pending.
  final AIToolApprovalDecision? decision;

  /// Whether the user allowed the call.
  bool get isAllowed => decision == AIToolApprovalDecision.allowed;

  /// Whether the user declined the call.
  bool get isDeclined => decision == AIToolApprovalDecision.declined;

  /// Whether the user has already answered.
  bool get isAnswered => decision != null;

  /// Returns a copy with the given fields replaced.
  AIToolApproval copyWith({
    String? title,
    String? message,
    String? reason,
    String? allowTitle,
    String? declineTitle,
    AIToolApprovalDecision? decision,
  }) => AIToolApproval(
    title: title ?? this.title,
    message: message ?? this.message,
    reason: reason ?? this.reason,
    allowTitle: allowTitle ?? this.allowTitle,
    declineTitle: declineTitle ?? this.declineTitle,
    decision: decision ?? this.decision,
  );

  /// Encodes this approval back to its JSON payload shape.
  Map<String, Object?> toJson() => {
    'title': ?title,
    'message': ?message,
    'reason': ?reason,
    'allow_title': ?allowTitle,
    'decline_title': ?declineTitle,
    'decision': ?decision,
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIToolApproval &&
          other.title == title &&
          other.message == message &&
          other.reason == reason &&
          other.allowTitle == allowTitle &&
          other.declineTitle == declineTitle &&
          other.decision == decision;

  @override
  int get hashCode => Object.hash(title, message, reason, allowTitle, declineTitle, decision);

  @override
  String toString() => 'AIToolApproval(title: $title, decision: $decision)';
}

/// How a user signs in for a connector tool (`oauth`).
extension type const AIToolAuthorizationKind(String _) implements String {
  /// Browser-based OAuth consent flow.
  static const oauth = AIToolAuthorizationKind('oauth');

  /// The known authorization kinds.
  static const values = [oauth];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// How a connector sign-in ended, absent while still waiting.
extension type const AIToolAuthorizationStatus(String _) implements String {
  /// The user connected their account.
  static const connected = AIToolAuthorizationStatus('connected');

  /// The user declined to sign in.
  static const declined = AIToolAuthorizationStatus('declined');

  /// The sign-in link expired before completion.
  static const expired = AIToolAuthorizationStatus('expired');

  /// The sign-in flow failed without connecting.
  static const failed = AIToolAuthorizationStatus('failed');

  /// The known authorization statuses.
  static const values = [connected, declined, expired, failed];

  /// Whether this is one of [values].
  bool get isKnown => values.contains(this);
}

/// Submission state of an interactive tool authorization card.
@immutable
sealed class AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationState].
  const AIToolAuthorizationState();
}

/// Waiting for the user to tap Connect or Not now.
final class AIToolAuthorizationIdle extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationIdle] state.
  const AIToolAuthorizationIdle();

  @override
  bool operator ==(Object other) => other is AIToolAuthorizationIdle;

  @override
  int get hashCode => 0x201;
}

/// The browser/OAuth sign-in flow is currently open.
final class AIToolAuthorizationConnecting extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationConnecting] state.
  const AIToolAuthorizationConnecting();

  @override
  bool operator ==(Object other) => other is AIToolAuthorizationConnecting;

  @override
  int get hashCode => 0x202;
}

/// The user connected their account successfully.
final class AIToolAuthorizationConnected extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationConnected] state.
  const AIToolAuthorizationConnected();

  @override
  bool operator ==(Object other) => other is AIToolAuthorizationConnected;

  @override
  int get hashCode => 0x203;
}

/// The user's decline request is currently in flight.
final class AIToolAuthorizationDeclining extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationDeclining] state.
  const AIToolAuthorizationDeclining();

  @override
  bool operator ==(Object other) => other is AIToolAuthorizationDeclining;

  @override
  int get hashCode => 0x204;
}

/// The user declined the sign-in request.
final class AIToolAuthorizationDeclined extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationDeclined] state.
  const AIToolAuthorizationDeclined();

  @override
  bool operator ==(Object other) => other is AIToolAuthorizationDeclined;

  @override
  int get hashCode => 0x205;
}

/// Connecting or declining failed with [error].
final class AIToolAuthorizationFailed extends AIToolAuthorizationState {
  /// Creates an [AIToolAuthorizationFailed] state with [error].
  const AIToolAuthorizationFailed(this.error);

  /// The failure reported by the sign-in or decline callback.
  final Object error;

  @override
  bool operator ==(Object other) =>
      identical(this, other) || other is AIToolAuthorizationFailed && other.error == error;

  @override
  int get hashCode => Object.hash(0x206, error);
}

/// A sign-in a tool call waits for (such as "Connect Gmail") and how it ended.
@immutable
final class AIToolAuthorization {
  /// Creates an [AIToolAuthorization].
  const AIToolAuthorization({
    this.kind = AIToolAuthorizationKind.oauth,
    this.provider = '',
    this.providerName,
    required this.title,
    this.message,
    required this.url,
    this.handoffToken,
    this.expiresAt,
    this.status,
  });

  /// Reads an `authorization` JSON object leniently, returning `null` when missing a title or
  /// valid HTTPS (or loopback HTTP) URL.
  static AIToolAuthorization? fromJson(Map<String, Object?> json) {
    final fields = _PartFields(json);
    final title = fields.string('title');
    final url = switch (fields.string('url')) {
      final raw? => Uri.tryParse(raw),
      null => null,
    };
    if (title == null || title.trim().isEmpty || url == null || !_isWebPage(url)) {
      return null;
    }
    return AIToolAuthorization(
      kind: switch (fields.string('type')) {
        final kind? => AIToolAuthorizationKind(kind),
        null => AIToolAuthorizationKind.oauth,
      },
      provider: fields.string('provider') ?? '',
      providerName: fields.string('provider_name'),
      title: title,
      message: fields.string('message'),
      url: url,
      handoffToken: fields.string('handoff_token'),
      expiresAt: fields.date('expires_at'),
      status: switch (fields.string('status')) {
        final status? => AIToolAuthorizationStatus(status),
        null => null,
      },
    );
  }

  static bool _isWebPage(Uri url) => switch (url.scheme) {
    'https' => url.host.isNotEmpty,
    'http' => _isLoopback(url.host),
    _ => false,
  };

  static bool _isLoopback(String host) =>
      host == 'localhost' || host == '::1' || RegExp(r'^127(\.\d{1,3}){3}$').hasMatch(host);

  /// Authorization mechanism kind, defaulting to [AIToolAuthorizationKind.oauth].
  final AIToolAuthorizationKind kind;

  /// Machine identifier of the provider, e.g. `gmail`.
  final String provider;

  /// Human-readable provider name, e.g. `Gmail`.
  final String? providerName;

  /// Prompt heading, e.g. `Connect Gmail`.
  final String title;

  /// Optional explanation shown beneath [title].
  final String? message;

  /// Sign-in page URL (`https`, or loopback `http`).
  final Uri url;

  /// Optional one-time handoff token appended in the URL fragment by [launchUrl].
  final String? handoffToken;

  /// Optional UTC expiry timestamp for the sign-in request.
  final DateTime? expiresAt;

  /// Terminal outcome once settled, or `null` while pending.
  final AIToolAuthorizationStatus? status;

  /// The full sign-in URL to launch, embedding `#handoff_token=...` when [handoffToken] is set.
  Uri get launchUrl {
    final token = handoffToken;
    if (token == null) return url;
    return Uri.parse('${url.removeFragment()}#handoff_token=${_encodeFragmentValue(token)}');
  }

  static String _encodeFragmentValue(String value) {
    final encoded = StringBuffer();
    for (final byte in utf8.encode(value)) {
      if (_isFragmentSafe(byte)) {
        encoded.writeCharCode(byte);
      } else {
        encoded.write('%${byte.toRadixString(16).toUpperCase().padLeft(2, '0')}');
      }
    }
    return encoded.toString();
  }

  static bool _isFragmentSafe(int byte) =>
      (byte >= 0x30 && byte <= 0x39) ||
      (byte >= 0x41 && byte <= 0x5A) ||
      (byte >= 0x61 && byte <= 0x7A) ||
      r"!$'()*,-./:;?@_~".codeUnits.contains(byte);

  /// Returns a copy with the given fields replaced.
  AIToolAuthorization copyWith({
    AIToolAuthorizationKind? kind,
    String? provider,
    String? providerName,
    String? title,
    String? message,
    Uri? url,
    String? handoffToken,
    DateTime? expiresAt,
    AIToolAuthorizationStatus? status,
  }) => AIToolAuthorization(
    kind: kind ?? this.kind,
    provider: provider ?? this.provider,
    providerName: providerName ?? this.providerName,
    title: title ?? this.title,
    message: message ?? this.message,
    url: url ?? this.url,
    handoffToken: handoffToken ?? this.handoffToken,
    expiresAt: expiresAt ?? this.expiresAt,
    status: status ?? this.status,
  );

  /// Encodes this authorization back to its JSON payload shape.
  Map<String, Object?> toJson() => {
    'type': kind,
    if (provider.isNotEmpty) 'provider': provider,
    'provider_name': ?providerName,
    'title': title,
    'message': ?message,
    'url': url.toString(),
    'handoff_token': ?handoffToken,
    'expires_at': ?expiresAt?.toUtc().toIso8601String(),
    'status': ?status,
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIToolAuthorization &&
          other.kind == kind &&
          other.provider == provider &&
          other.providerName == providerName &&
          other.title == title &&
          other.message == message &&
          other.url == url &&
          other.handoffToken == handoffToken &&
          other.expiresAt == expiresAt &&
          other.status == status;

  @override
  int get hashCode => Object.hash(
    kind,
    provider,
    providerName,
    title,
    message,
    url,
    handoffToken,
    expiresAt,
    status,
  );

  @override
  String toString() => 'AIToolAuthorization(provider: $provider, title: $title, status: $status)';
}

/// A tool the agent called — the typed view of an `ai_tool_call` step.
@immutable
final class AIToolCallPart {
  /// Creates an [AIToolCallPart].
  const AIToolCallPart({
    required this.id,
    required this.name,
    this.displayTitle,
    this.status = AIToolCallStatus.running,
    this.executor = AIToolExecutor.server,
    this.targetUserId,
    this.targetClientId,
    this.arguments,
    this.summary,
    this.durationMs,
    this.approval,
    this.authorization,
    this.hasPayloadId = true,
  }) : assert(durationMs == null || durationMs >= 0, 'durationMs must not be negative');

  /// Reads an `ai_tool_call` payload leniently without throwing on missing or wrong-typed fields.
  factory AIToolCallPart.fromJson(Map<String, Object?> json, {required String id}) {
    final fields = _PartFields(json);
    final status = switch (fields.string('status')) {
      final status? => AIToolCallStatus(status),
      null => AIToolCallStatus.running,
    };
    final approval = switch (fields.object('approval')) {
      final approval? => AIToolApproval.fromJson(approval),
      null => null,
    };
    final authorization = switch (fields.object('authorization')) {
      final authorization? => AIToolAuthorization.fromJson(authorization),
      null => null,
    };
    return AIToolCallPart(
      id: id,
      name: fields.string('name') ?? '',
      displayTitle: fields.string('display_title'),
      status: status,
      executor: switch (fields.string('executor')) {
        final executor? => AIToolExecutor(executor),
        null => AIToolExecutor.server,
      },
      targetUserId: fields.string('target_user_id'),
      targetClientId: fields.string('target_client_id'),
      arguments: fields.object('arguments'),
      summary: fields.string('summary'),
      durationMs: fields.count('duration_ms'),
      approval: approval,
      authorization: authorization,
      hasPayloadId: fields.string('id') != null,
    );
  }

  /// The call's identity.
  final String id;

  /// Whether [id] came from the agent's payload rather than a positional fallback.
  final bool hasPayloadId;

  /// Raw tool name, e.g. `get_weather`.
  final String name;

  /// Human-readable description of what the call is doing.
  final String? displayTitle;

  /// Current lifecycle status.
  final AIToolCallStatus status;

  /// Whether the call runs on the server or client.
  final AIToolExecutor executor;

  /// User targeted by an approval, authorization, or client tool call.
  final String? targetUserId;

  /// Optional client install targeted by a client tool call.
  final String? targetClientId;

  /// Tool arguments when present.
  final Map<String, Object?>? arguments;

  /// Short outcome or progress summary.
  final String? summary;

  /// Elapsed or final duration in milliseconds.
  final int? durationMs;

  /// Approval details when the call asks the user first.
  final AIToolApproval? approval;

  /// Authorization details when the call requires connector sign-in.
  final AIToolAuthorization? authorization;

  /// [durationMs] as a [Duration].
  Duration? get duration => durationMs == null ? null : Duration(milliseconds: durationMs!);

  /// [displayTitle] or humanized [name] with underscores turned into spaces.
  String get displayName {
    final title = displayTitle?.trim();
    if (title != null && title.isNotEmpty) return title;
    return name.replaceAll('_', ' ').trim();
  }

  /// Non-blank [summary], or `null`.
  String? get summaryText {
    final summary = this.summary;
    return summary == null || summary.trim().isEmpty ? null : summary;
  }

  /// Whether the user declined the call or its authorization.
  bool get isDeclined =>
      (approval?.isDeclined ?? false) ||
      authorization?.status == AIToolAuthorizationStatus.declined;

  /// Whether this call is awaiting approval from [userId] (or anyone if `targetUserId` is unset).
  bool isAwaitingApproval({String? userId}) =>
      hasPayloadId &&
      status == AIToolCallStatus.awaitingApproval &&
      !(approval?.isAnswered ?? false) &&
      (targetUserId == null || targetUserId!.isEmpty || userId == null || targetUserId == userId);

  /// Whether this call is awaiting authorization from [userId] (or anyone if `targetUserId` is
  /// unset).
  bool isAwaitingAuthorization({String? userId}) =>
      hasPayloadId &&
      status == AIToolCallStatus.awaitingAuthorization &&
      authorization != null &&
      authorization!.status == null &&
      (targetUserId == null || targetUserId!.isEmpty || userId == null || targetUserId == userId);

  /// Returns a copy with the given fields replaced.
  AIToolCallPart copyWith({
    String? id,
    String? name,
    String? displayTitle,
    AIToolCallStatus? status,
    AIToolExecutor? executor,
    String? targetUserId,
    String? targetClientId,
    Map<String, Object?>? arguments,
    String? summary,
    int? durationMs,
    AIToolApproval? approval,
    AIToolAuthorization? authorization,
    bool? hasPayloadId,
  }) => AIToolCallPart(
    id: id ?? this.id,
    name: name ?? this.name,
    displayTitle: displayTitle ?? this.displayTitle,
    status: status ?? this.status,
    executor: executor ?? this.executor,
    targetUserId: targetUserId ?? this.targetUserId,
    targetClientId: targetClientId ?? this.targetClientId,
    arguments: arguments == null
        ? this.arguments
        : deepUnmodifiableJson(arguments)! as Map<String, Object?>,
    summary: summary ?? this.summary,
    durationMs: durationMs ?? this.durationMs,
    approval: approval ?? this.approval,
    authorization: authorization ?? this.authorization,
    hasPayloadId: hasPayloadId ?? this.hasPayloadId,
  );

  /// Encodes this tool call back to its JSON payload shape.
  Map<String, Object?> toJson() => {
    if (hasPayloadId) 'id': id,
    'v': AIMessagePart.supportedVersion,
    'name': name,
    'display_title': ?displayTitle,
    'status': status,
    'executor': executor,
    'target_user_id': ?targetUserId,
    'target_client_id': ?targetClientId,
    'arguments': ?arguments,
    'summary': ?summary,
    'duration_ms': ?durationMs,
    'approval': ?approval?.toJson(),
    'authorization': ?authorization?.toJson(),
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIToolCallPart &&
          other.id == id &&
          other.hasPayloadId == hasPayloadId &&
          other.name == name &&
          other.displayTitle == displayTitle &&
          other.status == status &&
          other.executor == executor &&
          other.targetUserId == targetUserId &&
          other.targetClientId == targetClientId &&
          deepJsonEquals(other.arguments, arguments) &&
          other.summary == summary &&
          other.durationMs == durationMs &&
          other.approval == approval &&
          other.authorization == authorization;

  @override
  int get hashCode => Object.hash(
    id,
    hasPayloadId,
    name,
    displayTitle,
    status,
    executor,
    targetUserId,
    targetClientId,
    deepJsonHash(arguments),
    summary,
    durationMs,
    approval,
    authorization,
  );

  @override
  String toString() => 'AIToolCallPart(id: $id, name: $name, status: $status, executor: $executor)';
}

/// One step an agent took while replying, such as a round of reasoning or a tool call.
@immutable
final class AIMessagePart {
  /// Creates an [AIMessagePart], decoding [reasoning] or [toolCall] when supported.
  factory AIMessagePart({
    required String id,
    required AIMessagePartKind kind,
    int version = supportedVersion,
    Map<String, Object?> payload = const {},
  }) {
    final copy = deepUnmodifiableJson(payload)! as Map<String, Object?>;
    final readable = version >= 1 && version <= supportedVersion;
    return AIMessagePart._(
      id: id,
      kind: kind,
      version: version,
      payload: copy,
      reasoning: readable && kind == AIMessagePartKind.reasoning
          ? AIReasoningPart.fromJson(copy, id: id)
          : null,
      toolCall: readable && kind == AIMessagePartKind.toolCall
          ? AIToolCallPart.fromJson(copy, id: id)
          : null,
    );
  }

  /// Creates a reasoning [AIMessagePart] from [reasoning].
  factory AIMessagePart.fromReasoning(AIReasoningPart reasoning) => AIMessagePart(
    id: reasoning.id,
    kind: AIMessagePartKind.reasoning,
    payload: reasoning.toJson(),
  );

  /// Creates a tool-call [AIMessagePart] from [toolCall].
  factory AIMessagePart.fromToolCall(AIToolCallPart toolCall) =>
      AIMessagePart(id: toolCall.id, kind: AIMessagePartKind.toolCall, payload: toolCall.toJson());

  const AIMessagePart._({
    required this.id,
    required this.kind,
    required this.version,
    required this.payload,
    required this.reasoning,
    required this.toolCall,
  });

  /// Attachment type prefix used by AI step attachments.
  static const typePrefix = 'ai_';

  /// Newest step schema version understood by this package.
  static const supportedVersion = 1;

  /// Decodes one step attachment, or returns `null` when [type] does not start with [typePrefix].
  static AIMessagePart? tryParse(String type, Map<String, Object?> payload, {int position = 0}) {
    if (!type.startsWith(typePrefix)) return null;
    final payloadId = _PartFields(payload).string('id');
    final id = payloadId ?? '$type-$position';
    return AIMessagePart(
      id: id,
      kind: AIMessagePartKind(type),
      version: _readVersion(payload),
      payload: payload,
    );
  }

  /// Decodes a part serialized by [toJson], or returns `null` if it is not an AI step.
  static AIMessagePart? fromJson(Map<String, Object?> json, {int position = 0}) {
    final type = json['type'];
    if (type is! String) return null;
    return tryParse(type, {...json}..remove('type'), position: position);
  }

  /// Decodes all AI step attachments in order, skipping non-AI attachments.
  static List<AIMessagePart> parseAll(Iterable<AIMessagePartAttachment> attachments) {
    final parts = <AIMessagePart>[];
    for (final attachment in attachments) {
      if (tryParse(attachment.type, attachment.payload, position: parts.length) case final part?) {
        parts.add(part);
      }
    }
    return List<AIMessagePart>.unmodifiable(parts);
  }

  static int _readVersion(Map<String, Object?> payload) {
    final value = payload['v'];
    if (value == null) return supportedVersion;
    final version = switch (value) {
      final int v => v,
      final double v when v.isFinite && v == v.roundToDouble() => v.toInt(),
      final String v => int.tryParse(v) ?? 0,
      _ => 0,
    };
    return version >= 1 ? version : 0;
  }

  /// Stable step identifier.
  final String id;

  /// Step kind (`ai_reasoning`, `ai_tool_call`, or a custom kind).
  final AIMessagePartKind kind;

  /// Step format version (`v`).
  final int version;

  /// Deeply unmodifiable raw payload map.
  final Map<String, Object?> payload;

  /// Typed reasoning view when [kind] is [AIMessagePartKind.reasoning] and version is supported.
  final AIReasoningPart? reasoning;

  /// Typed tool-call view when [kind] is [AIMessagePartKind.toolCall] and version is supported.
  final AIToolCallPart? toolCall;

  /// Whether this part has a built-in typed view ([reasoning] or [toolCall]).
  bool get isSupported => reasoning != null || toolCall != null;

  /// Whether [id] came from [payload] rather than a positional fallback.
  bool get hasPayloadId => switch (payload['id']) {
    final String id => id.isNotEmpty,
    _ => false,
  };

  /// Returns a copy with [reasoning] merged into [payload].
  AIMessagePart withReasoning(AIReasoningPart reasoning) => _merged(reasoning.toJson());

  /// Returns a copy with [toolCall] merged into [payload].
  AIMessagePart withToolCall(AIToolCallPart toolCall) => _merged(toolCall.toJson());

  AIMessagePart _merged(Map<String, Object?> typed) {
    final merged = {...payload, ...typed};
    if (payload.containsKey('id')) {
      merged['id'] = payload['id'];
    } else {
      merged.remove('id');
    }
    if (payload.containsKey('v')) {
      merged['v'] = payload['v'];
    } else {
      merged.remove('v');
    }
    return AIMessagePart(id: id, kind: kind, version: version, payload: merged);
  }

  /// Decodes [payload] with a custom [fromJson], returning `null` and reporting on error.
  T? decode<T>(T Function(Map<String, Object?> json) fromJson) {
    try {
      return fromJson(payload);
    } on Object catch (error, stack) {
      FlutterError.reportError(
        FlutterErrorDetails(
          exception: error,
          stack: stack,
          library: 'stream_agents',
          context: ErrorDescription('while decoding $kind message part "$id"'),
        ),
      );
      return null;
    }
  }

  /// Encodes this part back to its attachment JSON representation.
  Map<String, Object?> toJson() => {
    ...payload,
    if (!payload.containsKey('v') && version != supportedVersion) 'v': version,
    'type': kind,
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIMessagePart &&
          other.id == id &&
          other.kind == kind &&
          other.version == version &&
          deepJsonEquals(other.payload, payload);

  @override
  int get hashCode => Object.hash(id, kind, version, deepJsonHash(payload));

  @override
  String toString() => 'AIMessagePart(id: $id, kind: $kind, version: $version)';
}

/// Lenient reader for step JSON fields.
final class _PartFields {
  const _PartFields(this._json);

  final Map<String, Object?> _json;

  String? string(String key) {
    final value = _json[key];
    return value is String && value.isNotEmpty ? value : null;
  }

  int? count(String key) {
    final value = _json[key];
    final parsed = switch (value) {
      final int v => v,
      final double v when v.isFinite && v == v.roundToDouble() => v.toInt(),
      final String v => int.tryParse(v),
      _ => null,
    };
    return parsed != null && parsed >= 0 ? parsed : null;
  }

  DateTime? date(String key) {
    final raw = string(key);
    if (raw == null) return null;
    return DateTime.tryParse(raw)?.toUtc();
  }

  Map<String, Object?>? object(String key) {
    var value = _json[key];
    if (value is String) {
      try {
        value = jsonDecode(value);
      } on FormatException {
        return null;
      }
    }
    if (value is! Map<Object?, Object?>) return null;
    return deepUnmodifiableJson(value)! as Map<String, Object?>;
  }
}

/// Returns a deeply unmodifiable JSON-compatible copy of [value].
Object? deepUnmodifiableJson(Object? value) {
  if (value is Map<Object?, Object?>) {
    return Map<String, Object?>.unmodifiable({
      for (final MapEntry(:key, :value) in value.entries)
        if (key is String) key: deepUnmodifiableJson(value),
    });
  }
  if (value is List<Object?>) {
    return List<Object?>.unmodifiable([for (final item in value) deepUnmodifiableJson(item)]);
  }
  return value;
}

/// Returns a mutable deep copy of a JSON-compatible [value].
Object? deepCopyJson(Object? value) {
  if (value is Map<Object?, Object?>) {
    return <String, Object?>{
      for (final MapEntry(:key, :value) in value.entries)
        if (key is String) key: deepCopyJson(value),
    };
  }
  if (value is List<Object?>) {
    return <Object?>[for (final item in value) deepCopyJson(item)];
  }
  return value;
}

/// Deep structural equality for JSON-compatible maps, lists, and primitives.
bool deepJsonEquals(Object? a, Object? b) {
  if (identical(a, b)) return true;
  if (a is Map<Object?, Object?> && b is Map<Object?, Object?>) {
    if (a.length != b.length) return false;
    for (final MapEntry(:key, :value) in a.entries) {
      if (!b.containsKey(key) || !deepJsonEquals(value, b[key])) return false;
    }
    return true;
  }
  if (a is List<Object?> && b is List<Object?>) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (!deepJsonEquals(a[i], b[i])) return false;
    }
    return true;
  }
  return a == b;
}

/// Order-independent map / order-dependent list deep hash for JSON-compatible values.
int deepJsonHash(Object? value) {
  if (value is Map<Object?, Object?>) {
    return Object.hashAllUnordered([
      for (final MapEntry(:key, :value) in value.entries)
        Object.hash(deepJsonHash(key), deepJsonHash(value)),
    ]);
  }
  if (value is List<Object?>) {
    return Object.hashAll([for (final item in value) deepJsonHash(item)]);
  }
  return value.hashCode;
}
