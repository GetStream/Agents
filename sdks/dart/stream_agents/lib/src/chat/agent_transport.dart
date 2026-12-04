import 'dart:async';

import 'package:meta/meta.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'agent_message.dart';
import 'photos.dart';
import 'session_chat.dart';

/// Per-request options forwarded to [Responses.create] when [AgentTransport.send] asks the agent.
@immutable
final class AgentRequestOptions {
  /// Creates options for a single request sent through [AgentTransport].
  const AgentRequestOptions({
    this.maxOutputTokens,
    this.reasoningEffort,
    this.uiAction,
    this.audio,
  });

  /// Caps the answer, reasoning included. Left null, the session's own applies.
  final int? maxOutputTokens;

  /// How long the model may think first, one of the efforts the session's model accepts.
  final String? reasoningEffort;

  /// What the person did in an earlier reply's generated UI, such as `AIUIAction.toJson()`.
  final Map<String, Object?>? uiAction;

  /// A voice note to answer alongside or instead of text, such as one encoded with
  /// [AudioNotes.fromBytes].
  final AgentAudio? audio;

  /// Returns a copy of these options with the given fields replaced.
  AgentRequestOptions copyWith({
    int? maxOutputTokens,
    String? reasoningEffort,
    Map<String, Object?>? uiAction,
    AgentAudio? audio,
  }) => AgentRequestOptions(
    maxOutputTokens: maxOutputTokens ?? this.maxOutputTokens,
    reasoningEffort: reasoningEffort ?? this.reasoningEffort,
    uiAction: uiAction ?? this.uiAction,
    audio: audio ?? this.audio,
  );

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AgentRequestOptions &&
          other.maxOutputTokens == maxOutputTokens &&
          other.reasoningEffort == reasoningEffort &&
          _sameJsonValue(other.uiAction, uiAction) &&
          other.audio == audio;

  @override
  int get hashCode => Object.hash(maxOutputTokens, reasoningEffort, _deepJsonHash(uiAction), audio);

  @override
  String toString() =>
      'AgentRequestOptions(maxOutputTokens: $maxOutputTokens, '
      'reasoningEffort: $reasoningEffort, uiAction: $uiAction, audio: $audio)';
}

/// Opens an [AIConversation] directly from an [AgentSession].
extension SessionConversation on AgentSession {
  /// Opens this session's conversation for Stream Chat's AI components, as [aiConversation] does.
  Future<AIConversation<AgentMessage>> toAIConversation({
    AIConversationActions actions = AIConversationActions.rate,
    ChatComposerController? composer,
    Future<bool> Function(String url)? signIn,
    AgentRequestOptions Function(AIConversationRequest<AgentMessage>)? requestBuilder,
    Future<void> Function(AgentMessage reply, AIMessageRating? rating)? onRate,
  }) => aiConversation(
    this,
    actions: actions,
    composer: composer,
    signIn: signIn,
    requestBuilder: requestBuilder,
    onRate: onRate,
  );
}

/// The conversation of [session], for Stream Chat's AI components.
///
/// Its messages as the router keeps them, and what the person asks sent to the session, for
/// `AIConversationView` and `ChatComposer`. It opens the session's channel first, and throws if it
/// can't.
///
/// ```dart
/// final conversation = await aiConversation(session);
///
/// Column(
///   children: [
///     Expanded(child: AIConversationView.conversation(conversation: conversation)),
///     ChatComposer.conversation(conversation: conversation),
///   ],
/// );
/// ```
///
/// [session] is the session the conversation is with; closing it stays yours. [actions] is what
/// the conversation's views offer: rating replies by default, since the router can't write a
/// reply again, or answer an edited message in place of the replies after it. [composer] holds
/// what the person writes; without one, `AIConversation` creates and disposes its own. [signIn]
/// opens a sign-in page for one of the agent's connectors that waits for the person's account,
/// such as in a browser tab, and says whether they connected it; without it, the person is not
/// offered to sign in. Declining it, "Not now", ends the call at the router. [requestBuilder]
/// supplies per-request [AgentRequestOptions] forwarded to [Responses.create]. [onRate] handles
/// ratings given to replies.
///
/// Dispose of the conversation when you are done with it, which lets go of the transport.
Future<AIConversation<AgentMessage>> aiConversation(
  AgentSession session, {
  AIConversationActions actions = AIConversationActions.rate,
  ChatComposerController? composer,
  Future<bool> Function(String url)? signIn,
  AgentRequestOptions Function(AIConversationRequest<AgentMessage> request)? requestBuilder,
  Future<void> Function(AgentMessage reply, AIMessageRating? rating)? onRate,
}) async {
  final transport = await AgentTransport.open(
    session,
    requestBuilder: requestBuilder,
    onRate: onRate,
  );
  final AIToolApprover approver;
  try {
    approver = transport.approver(signIn: signIn);
  } on ConfigurationException {
    transport.disconnect();
    rethrow;
  }
  return AIConversation(
    transport: transport,
    composer: composer,
    approver: approver,
    actions: actions,
  );
}

/// How Stream Chat's `AIConversation` reaches an agent.
///
/// The session that answers, and the Stream Chat channel the router keeps the conversation in.
/// [aiConversation] makes one, and you make one yourself to set the conversation up further:
///
/// ```dart
/// final transport = await AgentTransport.open(session);
/// final conversation = AIConversation(
///   transport: transport,
///   approver: transport.approver(),
///   actions: AIConversationActions.rate,
/// );
/// ```
///
/// The router writes the conversation into the channel: the person's question, then the reply,
/// with its steps (each round of reasoning and each tool call). The transport shows the channel's
/// messages, each reply with the whole of its thinking and, while it is written, the UI the
/// session's socket streamed for it. It asks through the session, since the agent doesn't answer
/// a message sent to the channel, and says what the agent is doing before its reply shows
/// anything. An incognito session keeps no channel: its messages are its turns, as its socket
/// carries them, gone once it closes.
///
/// The photos the person picked go with the question, each shrunk to 1280 pixels on its longest
/// side; any other file is refused. The router can't write a reply in the channel again, so a
/// regenerate or an edit asks the question again, after what is there.
final class AgentTransport with AIConversationTransport<AgentMessage> {
  /// Follows [session] and its [channel], already watched, or its socket alone for an incognito
  /// session, whose [channel] is null.
  ///
  /// `ownsChannel` says whether this transport set the channel up, and so lets go of it once
  /// disconnected; a channel another holder already watched stays theirs. `hasOlderMessages` says
  /// whether the channel holds messages older than those loaded, and
  /// `clientId` is this install's, which [approver] answers as.
  @internal
  AgentTransport(
    this.session,
    this._channel, {
    this._ownsChannel = false,
    this._hasOlderMessages = false,
    this._clientId,
    this._requestBuilder,
    this._onRate,
  }) {
    _follow();
  }

  /// Opens the session's channel, unless it is incognito, and follows it and the session until
  /// [disconnect].
  ///
  /// Throws what Stream Chat throws when the channel can't be opened. The session stays open:
  /// closing it is yours.
  static Future<AgentTransport> open(
    AgentSession session, {
    AgentRequestOptions Function(AIConversationRequest<AgentMessage> request)? requestBuilder,
    Future<void> Function(AgentMessage reply, AIMessageRating? rating)? onRate,
  }) async {
    final clientId = await _installId();
    if (session.session.conversationId.isEmpty) {
      return AgentTransport(
        session,
        null,
        clientId: clientId,
        requestBuilder: requestBuilder,
        onRate: onRate,
      );
    }
    final channel = await session.chat();
    // The client hands back the channel it holds for this conversation: one already watched is
    // somebody else's.
    final owns = channel.state == null;
    try {
      final watched = await channel.watch(
        messagesPagination: const stream.PaginationParams(limit: _pageSize),
      );
      return AgentTransport(
        session,
        channel,
        ownsChannel: owns,
        hasOlderMessages: (watched.messages?.length ?? 0) >= _pageSize,
        clientId: clientId,
        requestBuilder: requestBuilder,
        onRate: onRate,
      );
    } on Object {
      if (owns) channel.dispose();
      rethrow;
    }
  }

  /// How many of the channel's messages load at a time.
  static const _pageSize = 30;

  /// The session the conversation is with. Closing it stays yours.
  final AgentSession session;

  /// The session's channel, or null for an incognito session.
  final stream.Channel? _channel;

  /// Whether this transport set [_channel] up, and so lets go of it.
  final bool _ownsChannel;

  /// This install's id, which an approver answers as, or null when it could not be read.
  final String? _clientId;

  /// Optional per-request options builder forwarded to [Responses.create].
  final AgentRequestOptions Function(AIConversationRequest<AgentMessage> request)? _requestBuilder;

  /// Optional callback invoked when a reply is rated.
  final Future<void> Function(AgentMessage reply, AIMessageRating? rating)? _onRate;

  /// Each reply's thinking in full, from its live updates. A stored step keeps only its opening.
  final _reasoning = LiveReasoning();

  /// Each reply's UI as the session's socket streams it, which shows before the channel catches
  /// up.
  final _liveUI = LiveUI();

  /// Each message as it was last shown, with the streamed UI and reasoning revision it was shown
  /// with.
  final _kept =
      Expando<({AgentMessage message, Map<String, Object?>? live, int reasoningRevision})>();

  /// Memoized incognito turns from the previous publish, keyed by [TurnMessage] value equality.
  var _keptTurns = <TurnMessage, AgentMessage>{};

  final _subscriptions = <StreamSubscription<Object?>>[];
  final _approvers = <AIToolApprover>[];
  AIConversationFeed<AgentMessage>? _feed;
  var _hasOlderMessages = false;
  var _publishScheduled = false;
  var _disconnected = false;
  Completer<void>? _idle;

  /// What the conversation was last told the agent is doing.
  AIAgentActivity? _activity;

  /// Whether the latest question is left unanswered: the model failed, until the next reply
  /// starts.
  var _unanswered = false;

  /// Answers, as the user `setUser` named, the questions of the tools that ask first, and, with
  /// [signIn], the sign-ins the agent's connectors wait for.
  ///
  /// [signIn] opens a sign-in page, such as in a browser tab, and says whether the person
  /// connected their account. "Not now" on a sign-in declines it. Throws a
  /// [ConfigurationException] when no user is set. [disconnect] disposes of the approvers made
  /// here.
  AIToolApprover approver({Future<bool> Function(String url)? signIn}) {
    final user = session.backend.user;
    if (user == null) {
      throw const ConfigurationException(
        'no user is set: setUser names who answers the tools that ask first',
      );
    }
    final approver = AIToolApprover(
      identity: AIClientIdentity(userId: user.id, clientId: _clientId),
      decide: (call, decision) => decide(call, allowed: decision == AIToolApprovalDecision.allowed),
      authorizer: signIn == null
          ? null
          : AIToolAuthorizer(
              connect: (_, url) => signIn('$url'),
              decline: (call) async => session.declineLogin(call.id),
            ),
    );
    _approvers.add(approver);
    return approver;
  }

  @override
  void connect(AIConversationFeed<AgentMessage> feed) {
    _feed = feed;
    _publish();
    feed.updateActivity(_activity);
  }

  /// Stops following the channel and the session, lets go of the channel if it set it up, and
  /// disposes of the approvers [approver] made.
  @override
  void disconnect() {
    _disconnected = true;
    _publishScheduled = false;
    _feed = null;
    _keptTurns.clear();
    final idle = _idle;
    if (idle != null && !idle.isCompleted) {
      _idle = null;
      idle.complete();
    }
    if (_ownsChannel) _channel?.dispose();
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
    for (final approver in _approvers) {
      approver.dispose();
    }
    _approvers.clear();
  }

  /// Asks, with the photos the person picked and any options from `requestBuilder`.
  @override
  Future<void> send(AIConversationRequest<AgentMessage> request) async {
    final images = await AgentTransport.images(request.attachments);
    final options = _requestBuilder?.call(request);
    await session.responses.create(
      request.text,
      images: images,
      audio: options?.audio,
      maxOutputTokens: options?.maxOutputTokens,
      reasoningEffort: options?.reasoningEffort,
      uiAction: options?.uiAction,
    );
  }

  /// Tells the app how the person rated [reply], or that they took their rating back with a
  /// `null` [rating], when an `onRate` callback was provided.
  @override
  Future<void> rate(AgentMessage reply, AIMessageRating? rating) async {
    await _onRate?.call(reply, rating);
  }

  /// Sends an interaction from a reply's generated UI as the person's next message.
  ///
  /// Waits until no reply is currently generating before asking the session. Returns without
  /// sending if [disconnect] is called while waiting.
  Future<void> sendUIAction(AIUIAction action) async {
    await _whenIdle();
    if (_disconnected) return;
    await session.responses.create(action.label, uiAction: action.toJson());
  }

  /// Stops the reply in flight. What was written so far stays.
  ///
  /// Throws the [SocketClosedException] the socket dropped with while it is opened again.
  @override
  Future<void> stop() async {
    session.interrupt();
  }

  /// Loads the channel's messages before the oldest one loaded.
  @override
  Future<void> loadOlderMessages() async {
    final channel = _channel;
    final first = channel?.state?.messages.firstOrNull;
    if (channel == null || first == null) return;
    final page = await channel.query(
      messagesPagination: stream.PaginationParams(lessThan: first.id, limit: _pageSize),
    );
    _hasOlderMessages = (page.messages?.length ?? 0) >= _pageSize;
    _publish();
  }

  /// Answers a tool call's question from the card that shows it.
  ///
  /// A call the router holds itself, such as a connector's that asks first, and a card the
  /// channel kept from before this session's socket opened, name a call the socket was never
  /// asked, so the answer carries what the agent's reply shows of it
  /// ([SessionChat.shownToolCall]). Only the agent's own reply is read: anybody else in the
  /// channel can post a step under a real call's id, with arguments they chose. Throws a
  /// [ConfigurationException] when no reply of the agent's shows the call waiting and the session holds none
  /// by its id, so the card can be answered again.
  Future<void> decide(AIToolCallPart call, {required bool allowed}) async {
    final shown = session.shownToolCall(_channel?.state?.messages ?? const [], call.id);
    if (shown != null) {
      session.decideShown(shown, allowed: allowed);
      return;
    }
    if (!session.approvals.value.any((request) => request.id == call.id)) {
      throw ConfigurationException(
        "no reply of the agent's shows tool call ${call.id} waiting for an answer",
      );
    }
    session.decide(call.id, allowed: allowed);
  }

  /// Each file as an image for the model: a JPEG data URI at most 1280 pixels on its longest
  /// side.
  ///
  /// A phone has nowhere public to put a photo, and one straight off the camera is several
  /// megabytes, more than a model needs to read it. [send] asks with them; an app that asks
  /// itself, such as with options of its own, passes them to `responses.create`. Throws a
  /// [ConfigurationException] for a file that is not an image.
  static Future<List<AgentImage>> images(List<XFile> files) => Photos.sources(files);

  void _follow() {
    // A reply that fails ends with nothing written to the channel; only the socket says so, as an
    // error of the model's. Each handler runs as its event arrives, so none falls behind. A
    // session opened with `watch: false` has no socket, and so no events.
    // ignore: invalid_use_of_internal_member
    if (session.isWatched) {
      _subscriptions
        ..add(session.on(AgentEventKind.error, _read))
        ..add(session.on(AgentEventKind.responding, _read));
    }
    final channel = _channel;
    if (channel != null) {
      _subscriptions
        ..add(
          channel.state!.messagesStream.listen((_) {
            _checkIdle();
            _schedulePublish();
          }),
        )
        // The client's events rather than the channel's list for the thinking: each live update
        // carries its own window of it, and the list can fold several into one.
        ..add(channel.client.on(stream.EventType.messageUpdated).listen(_receive));
    } else {
      _subscriptions
        ..add(session.approvals.stream.listen((_) => _schedulePublish()))
        ..add(
          session.isConnected.stream.listen((_) {
            _checkIdle();
            _schedulePublish();
          }),
        );
    }
    _subscriptions.add(session.conversation.stream.listen(_changed));
  }

  /// Whether any non-deleted reply is currently being generated.
  bool get _isGenerating {
    final channel = _channel;
    if (channel != null) {
      final messages = channel.state?.messages ?? const <stream.Message>[];
      for (var i = messages.length - 1; i >= 0; i--) {
        final message = messages[i];
        if (message.deletedAt != null) continue;
        if (_isAssistantReply(message) && message.extraData['generating'] == true) return true;
      }
      return false;
    }
    return session.turnMessages.any((turn) => turn.isGenerating);
  }

  /// Completes once no reply is currently generating, or once [disconnect] is called.
  Future<void> _whenIdle() {
    if (_disconnected || !_isGenerating) return Future<void>.value();
    return (_idle ??= Completer<void>()).future;
  }

  void _checkIdle() {
    final idle = _idle;
    if (idle != null && !idle.isCompleted && (_disconnected || !_isGenerating)) {
      _idle = null;
      idle.complete();
    }
  }

  /// Coalesces back-to-back stream updates in the same turn into a single [_publish].
  void _schedulePublish() {
    if (_publishScheduled || _feed == null) return;
    _publishScheduled = true;
    scheduleMicrotask(() {
      if (!_publishScheduled) return;
      _publishScheduled = false;
      _publish();
    });
  }

  /// Tells the conversation what it holds: the channel's messages, oldest first, each reply with
  /// the whole of its thinking and, while it is written, the UI the socket streamed for it, and
  /// whether there are older ones. An incognito session's messages are its turns.
  void _publish() {
    _publishScheduled = false;
    final feed = _feed;
    if (feed == null) return;
    final channel = _channel;
    if (channel == null) {
      final nextKept = <TurnMessage, AgentMessage>{};
      final messages = [
        for (final turn in session.turnMessages)
          nextKept[turn] = _keptTurns[turn] ?? AgentMessage.fromTurn(turn),
      ];
      _keptTurns = nextKept;
      feed
        ..updateMessages(messages)
        ..updateHasOlderMessages(false);
      return;
    }
    final shown = [
      for (final message in channel.state?.messages ?? const <stream.Message>[])
        if (message.deletedAt == null) message,
    ];
    final live = _liveUI.overlay(shown);
    feed
      ..updateMessages([for (final message in shown) _shown(message, live[message.id])])
      ..updateHasOlderMessages(_hasOlderMessages);
  }

  /// [message] as it was last shown with [live] and its current reasoning revision, or anew, so
  /// a message that did not change is not read again as every streamed word arrives.
  AgentMessage _shown(stream.Message message, Map<String, Object?>? live) {
    final revision = _reasoning.revisionOf(message.id);
    final shown = _kept[message];
    if (shown != null && identical(shown.live, live) && shown.reasoningRevision == revision) {
      return shown.message;
    }
    final fresh = AgentMessage.fromMessage(
      message,
      _reasoning,
      live: live,
      reasoningRevision: revision,
    );
    _kept[message] = (message: fresh, live: live, reasoningRevision: revision);
    return fresh;
  }

  /// A live update of one of the session channel's messages; other channels' are not this
  /// conversation.
  void _receive(stream.Event event) {
    final message = event.message;
    if (message == null || event.cid != _channel?.cid) return;
    _reasoning.read(message);
    _checkIdle();
    _schedulePublish();
  }

  /// Takes in the UI the socket streamed, and tells the conversation what the agent is doing.
  void _changed(Conversation conversation) {
    if (_channel == null) _checkIdle();
    if (_channel == null || _liveUI.observe(conversation)) _schedulePublish();
    _tell();
  }

  /// Whether the latest question is left unanswered once [event] is in: the model, or the
  /// speech-to-speech model on a call, failing leaves it unanswered, and the next reply starting
  /// means the agent is answering again.
  void _read(AgentEvent event) {
    if (event.kind == AgentEventKind.error && const {'llm', 'sts'}.contains(event['context'])) {
      _unanswered = true;
    } else if (event.kind == AgentEventKind.responding) {
      _unanswered = false;
    } else {
      return;
    }
    _tell();
  }

  /// Tells the conversation what the agent is doing, when that changed.
  ///
  /// The router's reason for a failed reply is the provider's own error, which isn't for people
  /// to read, so the conversation says it in words of its own.
  void _tell() {
    final activity = _unanswered
        ? const AIAgentActivity(state: AIAgentActivityState.error)
        : _activityOf(session.state);
    if (activity == _activity) return;
    _activity = activity;
    _feed?.updateActivity(activity);
  }

  /// What the agent says it is doing while the session works on a reply, before it shows
  /// anything: thinking, or running skills.
  static AIAgentActivity? _activityOf(ConversationState state) => switch (state) {
    Responding() => const AIAgentActivity(state: AIAgentActivityState.thinking),
    Working(:final skills) => AIAgentActivity(
      state: AIAgentActivityState.checkingExternalSources,
      text: skills.isEmpty
          ? null
          : 'Working on ${skills.map((skill) => skill.replaceAll('_', ' ')).join(' and ')}',
    ),
    _ => null,
  };
}

/// Whether the agent wrote [message], matching `AgentMessage`'s role rule.
bool _isAssistantReply(stream.Message message) =>
    message.extraData['ai_generated'] == true ||
    switch (message.extraData['support_runtime']) {
      {'role': 'assistant'} => true,
      _ => false,
    };

/// This install's id, or null when it can't be read, such as where the platform keeps no files.
Future<String?> _installId() async {
  try {
    return await AIClientIdentity.installId();
    // A missing plugin is an Exception, and a platform without a files directory an Error.
  } on Object {
    return null;
  }
}

bool _sameJsonValue(Object? a, Object? b) {
  if (identical(a, b)) return true;
  if (a is Map<Object?, Object?> && b is Map<Object?, Object?>) {
    if (a.length != b.length) return false;
    for (final MapEntry(:key, :value) in a.entries) {
      if (!b.containsKey(key) || !_sameJsonValue(value, b[key])) return false;
    }
    return true;
  }
  if (a is List<Object?> && b is List<Object?>) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (!_sameJsonValue(a[i], b[i])) return false;
    }
    return true;
  }
  return a == b;
}

int _deepJsonHash(Object? value) {
  if (value is Map<Object?, Object?>) {
    return Object.hashAllUnordered([
      for (final MapEntry(:key, :value) in value.entries)
        Object.hash(_deepJsonHash(key), _deepJsonHash(value)),
    ]);
  }
  if (value is List<Object?>) {
    return Object.hashAll([for (final item in value) _deepJsonHash(item)]);
  }
  return value.hashCode;
}
