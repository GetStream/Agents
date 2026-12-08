// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'message_composer_controller.dart';
import 'offline_error.dart';

typedef _LifecycleHook = ({Future<void> Function()? onBeforeClose, VoidCallback? onDispose});

/// Unified Flutter state holder for a Stream Agents conversation.
///
/// Directly owns the message list, optimistic pending message, turn status, agent activity,
/// pagination, tool-call tracking, tool approvals, connector authorizations, and [composer] —
/// with zero transport-wrapper indirection.
///
/// Supports three connection modes plus zero-network [AgentSessionController.preview]:
///
/// * **Eager** (`lazy: false`, `sessionId: null`): opens immediately on construction (unless
///   `autoOpen: false`).
/// * **Lazy** (`lazy: true`, `sessionId: null`): waits until the user starts drafting in
///   [composer], sends a message, triggers a UI action, or starts voice (`session.voice` from
///   `stream_agents_voice`); deletes an unused session on [close]/[dispose].
/// * **Progressive attach** (`sessionId != null`): attaches with `start: false`, opens the Stream
///   Chat channel immediately so history renders right away, and connects the session socket in
///   parallel.
final class AgentSessionController extends ChangeNotifier {
  /// Creates a session controller backed by [agents].
  ///
  /// When [closeOnDispose] is `true` (the default), [close] and [dispose] end the underlying
  /// session on the router. Pass `closeOnDispose: false` for a persistent conversation the user
  /// can come back to so [close] and [dispose] call [AgentSession.detach] instead (leaving the
  /// session running on the router while still closing and deleting an unused pre-warmed lazy
  /// session).
  AgentSessionController({
    required StreamAgents this._agents,
    this._agent,
    this._sessionId,
    this._options = const SessionOptions(),
    this._lazy = false,
    bool? autoOpen,
    this._closeOnDispose = true,
    MessageComposerController? composer,
    this._onSignIn,
    this._requestBuilder,
    this._onRate,
    this._onSessionStarted,
  }) : _ownsComposer = composer == null,
       _isPreview = false,
       _previewOnSend = null,
       _composer = composer ?? MessageComposerController() {
    final shouldAutoOpen = autoOpen ?? (!_lazy || _sessionId != null);
    _activeSessionId = ValueNotifier<String?>(_sessionId);
    _isOpening = ValueNotifier<bool>(shouldAutoOpen);

    if (_lazy && _sessionId == null) {
      _composer.addListener(_onComposerChanged);
    }

    if (shouldAutoOpen) {
      unawaited(open().then<void>((_) {}, onError: (Object _) {}));
    }
  }

  /// Creates a zero-network session controller pre-populated with preview state for widget
  /// previews, demos, and tests.
  ///
  /// Seeds [messages] synchronously and uses [onSend] (when supplied) to answer user messages
  /// locally without touching any backend, router, or WebSocket.
  AgentSessionController.preview({
    List<AIMessage> messages = const [],
    Future<String> Function(String text)? onSend,
    bool isOpening = false,
    bool isConnected = true,
    bool isReconnecting = false,
    bool isOffline = false,
    AgentsException? error,
    AIAgentActivity? activity,
    AIConversationStatus status = AIConversationStatus.ready,
    List<AIToolCallPart> activeToolCalls = const [],
    List<ToolApprovalRequest> pendingApprovals = const [],
    MessageComposerController? composer,
    this._onSignIn,
    this._onRate,
  }) : _agents = null,
       _agent = null,
       _sessionId = null,
       _options = const SessionOptions(),
       _lazy = false,
       _closeOnDispose = false,
       _requestBuilder = null,
       _onSessionStarted = null,
       _ownsComposer = composer == null,
       _isPreview = true,
       _previewOnSend = onSend,
       _composer = composer ?? MessageComposerController() {
    _previewConnected = isConnected;
    _previewReconnecting = isReconnecting;
    _previewOffline = isOffline;
    _openError = error;
    _previewMessages.addAll(messages);

    _activeSessionId = ValueNotifier<String?>(null);
    _isOpening = ValueNotifier<bool>(isOpening);
    _messages.value = List<AIMessage>.unmodifiable(_previewMessages);
    _status.value = status;
    _activity.value = activity;
    _isConnected.value = isConnected;
    _isReconnecting.value = isReconnecting;
    _error.value = error;
    _isOffline.value = isOffline || isOfflineError(error);
    _pendingApprovals.value = List<ToolApprovalRequest>.unmodifiable(pendingApprovals);
    _activeToolCalls.value = List<AIToolCallPart>.unmodifiable(activeToolCalls);
    for (final call in activeToolCalls) {
      if (call.startedAt case final startedAt?) {
        _startTimesByCallId[call.id] = startedAt;
      }
    }
    _toolCallStartTimes.value = Map<String, DateTime>.unmodifiable(_startTimesByCallId);
    _composer.setGenerating(status.isAnswering);
  }

  final StreamAgents? _agents;
  final String? _agent;
  final String? _sessionId;
  final SessionOptions _options;
  final bool _lazy;
  final bool _closeOnDispose;
  final Future<bool> Function(String url)? _onSignIn;
  final AgentRequestOptions Function(AIRequestContext request)? _requestBuilder;
  final Future<void> Function(AIMessage reply, AIMessageRating? rating)? _onRate;
  final ValueChanged<String>? _onSessionStarted;
  final bool _ownsComposer;
  final bool _isPreview;
  final Future<String> Function(String text)? _previewOnSend;
  final MessageComposerController _composer;

  final _lifecycleHooks = <_LifecycleHook>[];

  late final ValueNotifier<String?> _activeSessionId;
  late final ValueNotifier<bool> _isOpening;
  final _messages = ValueNotifier<List<AIMessage>>(const []);
  final _pendingMessage = ValueNotifier<AIPendingMessage?>(null);
  final _status = ValueNotifier<AIConversationStatus>(AIConversationStatus.ready);
  final _activity = ValueNotifier<AIAgentActivity?>(null);
  final _hasOlderMessages = ValueNotifier<bool>(false);
  final _isLoadingOlderMessages = ValueNotifier<bool>(false);
  final _ratings = ValueNotifier<Map<String, AIMessageRating>>(const {});
  final _toolApprovalStates = ValueNotifier<Map<String, AIToolApprovalState>>(const {});
  final _toolAuthorizationStates = ValueNotifier<Map<String, AIToolAuthorizationState>>(const {});
  final _isConnected = ValueNotifier<bool>(false);
  final _isReconnecting = ValueNotifier<bool>(false);
  final _isOffline = ValueNotifier<bool>(false);
  final _error = ValueNotifier<AgentsException?>(null);
  final _pendingApprovals = ValueNotifier<List<ToolApprovalRequest>>(const []);
  final _activeToolCalls = ValueNotifier<List<AIToolCallPart>>(const []);
  final _toolCallStartTimes = ValueNotifier<Map<String, DateTime>>(const {});

  final _sessionSubscriptions = <StreamSubscription<Object?>>[];
  final _startTimesByCallId = <String, DateTime>{};
  final _previewMessages = <AIMessage>[];

  bool _previewConnected = false;
  bool _previewReconnecting = false;
  bool _previewOffline = false;
  int _nextLocalId = 0;

  AgentSession? _session;
  AIChannelSync? _channelSync;
  Future<AgentSession>? _opening;
  Future<void>? _closing;
  AIRequestContext? _lastFailedRequest;
  int _messageCountAtSubmit = 0;

  AgentsException? _openError;
  AgentsException? _sendError;
  AgentsException? _actionError;
  AgentsException? _sessionFailure;

  bool _used = false;
  bool _announcedSession = false;
  bool _restoringDraft = false;
  bool _awaitingReply = false;
  int _stops = 0;
  bool _closed = false;
  bool _disposed = false;

  /// The composer controller associated with this session.
  MessageComposerController get composer => _composer;

  /// The underlying [AgentSession], once opened, or `null`.
  AgentSession? get session => _session;

  /// Current user id set on `StreamAgents`, if any.
  String? get currentUserId => _agents?.backend.user?.id;

  /// Whether a connector sign-in handler was supplied to this controller.
  bool get hasSignInHandler => _onSignIn != null;

  /// Current conversation messages, oldest first.
  ValueListenable<List<AIMessage>> get messages => _messages;

  /// Optimistic user message currently being submitted, or `null`.
  ValueListenable<AIPendingMessage?> get pendingMessage => _pendingMessage;

  /// High-level conversation status (`ready`, `submitted`, `streaming`, `error`).
  ValueListenable<AIConversationStatus> get status => _status;

  /// Live activity reported by the agent while answering a turn, or `null`.
  ValueListenable<AIAgentActivity?> get activity => _activity;

  /// Whether older messages are available to load via [loadOlderMessages].
  ValueListenable<bool> get hasOlderMessages => _hasOlderMessages;

  /// Whether [loadOlderMessages] is currently fetching a page.
  ValueListenable<bool> get isLoadingOlderMessages => _isLoadingOlderMessages;

  /// Ratings given to replies in this session, keyed by [AIMessage.id].
  ValueListenable<Map<String, AIMessageRating>> get ratings => _ratings;

  /// Submission state of inline tool approval cards, keyed by tool call id.
  ValueListenable<Map<String, AIToolApprovalState>> get toolApprovalStates => _toolApprovalStates;

  /// Submission state of inline tool authorization cards, keyed by tool call id.
  ValueListenable<Map<String, AIToolAuthorizationState>> get toolAuthorizationStates =>
      _toolAuthorizationStates;

  /// Active session id: non-null immediately for an attached session, upon open for an eager new
  /// session, or once a lazy session has been used.
  ValueListenable<String?> get activeSessionId => _activeSessionId;

  /// Whether the controller is initially opening the session or loading channel history.
  ValueListenable<bool> get isOpening => _isOpening;

  /// Whether the underlying session socket is currently connected.
  ValueListenable<bool> get isConnected => _isConnected;

  /// Whether the session socket dropped and is reconnecting.
  ValueListenable<bool> get isReconnecting => _isReconnecting;

  /// Whether the active error indicates an offline or unreachable network.
  ValueListenable<bool> get isOffline => _isOffline;

  /// Unified error covering open, send, photo validation, UI action, and session failures.
  ValueListenable<AgentsException?> get error => _error;

  /// Pending client tool approval requests waiting on the session.
  ValueListenable<List<ToolApprovalRequest>> get pendingApprovals => _pendingApprovals;

  /// Live tool calls in the latest agent turn.
  ValueListenable<List<AIToolCallPart>> get activeToolCalls => _activeToolCalls;

  /// First-seen start timestamps for tool calls observed in this session, keyed by tool call id.
  ValueListenable<Map<String, DateTime>> get toolCallStartTimes => _toolCallStartTimes;

  /// Whether the user can send a message right now.
  bool get canSend =>
      !_closed && (_isPreview ? !_isOpening.value : (_sessionId == null || _session != null));

  /// Current rating for [messageId], or `null` if unrated.
  AIMessageRating? ratingOf(String messageId) => _ratings.value[messageId];

  /// Current approval submission state for [toolCallId].
  AIToolApprovalState approvalStateOf(String toolCallId) =>
      _toolApprovalStates.value[toolCallId] ?? const AIToolApprovalIdle();

  /// Current authorization submission state for [toolCallId].
  AIToolAuthorizationState authorizationStateOf(String toolCallId) =>
      _toolAuthorizationStates.value[toolCallId] ?? const AIToolAuthorizationIdle();

  /// Opens the session and channel synchronizer idempotently (single-flight).
  Future<AgentSession> open() {
    _checkNotClosed();
    if (_isPreview) {
      return Future<AgentSession>.error(const AIConversationCancelledException());
    }
    if (_session case final existing?) return Future<AgentSession>.value(existing);
    if (_opening case final inFlight?) return inFlight;

    late final Future<AgentSession> tracked;
    tracked = _doOpen().whenComplete(() {
      if (identical(_opening, tracked)) {
        _opening = null;
      }
    });
    _opening = tracked;
    return tracked;
  }

  /// Retries opening the session after a failure, publishing any new failure to [error].
  Future<void> retryOpen() async {
    if (_closed || _disposed) return;
    _openError = null;
    if (_isPreview) {
      _sendError = null;
      _actionError = null;
      _sessionFailure = null;
      _previewOffline = false;
      _previewConnected = true;
      _previewReconnecting = false;
      _batchUpdate(() => _set(_isOpening, false));
      _syncDerivedState(forceNotify: true);
      return;
    }
    _syncDerivedState();
    try {
      await open();
    } on Object {
      // Published to [error].
    }
  }

  /// Retries the last failed send, or calls [retryOpen] when no send failed.
  Future<void> retry() async {
    if (_closed || _disposed) return;
    if (_lastFailedRequest case final failed?) {
      _lastFailedRequest = null;
      await send(failed.text, attachments: failed.attachments, chatOption: failed.chatOption);
      return;
    }
    await retryOpen();
  }

  /// Clears any transient send or action error.
  void clearError() {
    if (_disposed) return;
    _sendError = null;
    _actionError = null;
    _lastFailedRequest = null;
    _syncDerivedState();
  }

  /// Sends [text] with optional [attachments] and [chatOption] to the agent.
  Future<void> send(
    String text, {
    List<ComposerAttachment> attachments = const [],
    ChatOption? chatOption,
    bool isRegenerate = false,
  }) async {
    if (_closed || _disposed || !canSend) return;
    final trimmed = text.trim();
    if (trimmed.isEmpty && attachments.isEmpty) return;

    final request = AIRequestContext(
      text: text,
      attachments: List<ComposerAttachment>.unmodifiable(attachments),
      chatOption: chatOption,
      isRegenerate: isRegenerate,
    );

    if (_isPreview) {
      await _performPreviewSend(request);
      return;
    }
    await _performSend(request);
  }

  /// Sends a generated UI [action] once no reply is currently generating.
  Future<void> sendUIAction(AIUIAction action) async {
    if (_closed || _disposed) return;
    _actionError = null;
    _syncDerivedState();
    if (_isPreview) {
      if (action.label.trim().isNotEmpty) {
        await send(action.label);
      }
      return;
    }
    try {
      final session = await open();
      if (_closed || _disposed) return;
      _markUsed(session.id);
      await _channelSync?.whenIdle();
      if (_closed || _disposed) return;
      await session.responses.create(action.label, uiAction: action.toJson());
    } on AIConversationCancelledException {
      return;
    } on Object catch (error) {
      if (_closed || _disposed) return;
      _actionError = AgentsException.reporting(error);
      _syncDerivedState();
      rethrow;
    }
  }

  /// Stops the reply in flight and cancels any pending send still awaiting [open].
  Future<void> stop() async {
    if (_disposed) return;
    _stops += 1;
    _awaitingReply = false;
    _batchUpdate(() {
      var changed = false;
      if (_set(_pendingMessage, null)) changed = true;
      if (_isPreview && _set(_activity, null)) changed = true;
      return changed;
    });
    _syncDerivedState();
    if (_isPreview) return;

    final session = _session;
    if (session == null || !session.isWatched) return;
    try {
      session.interrupt();
    } on SocketClosedException {
      // Reply in flight stopped with the socket.
    } on StateError {
      // Session not started or already closed.
    }
  }

  /// Loads older channel messages if available.
  Future<void> loadOlderMessages() async {
    if (_closed || _disposed || _isPreview) return;
    if (!_hasOlderMessages.value || _isLoadingOlderMessages.value) return;
    final sync = _channelSync;
    if (sync == null) return;
    _batchUpdate(() => _set(_isLoadingOlderMessages, true));
    try {
      await sync.loadOlderMessages();
    } finally {
      if (!_disposed) {
        _batchUpdate(() => _set(_isLoadingOlderMessages, false));
      }
    }
  }

  /// Records a thumbs-up or thumbs-down [rating] for [reply] (or clears it when `null`).
  Future<void> rate(AIMessage reply, AIMessageRating? rating) async {
    if (_disposed) return;
    final next = Map<String, AIMessageRating>.of(_ratings.value);
    if (rating == null) {
      next.remove(reply.id);
    } else {
      next[reply.id] = rating;
    }
    _batchUpdate(() => _setMap(_ratings, Map<String, AIMessageRating>.unmodifiable(next)));
    await _onRate?.call(reply, rating);
  }

  /// Re-asks the user prompt immediately preceding [reply], if one exists.
  Future<void> regenerate(AIMessage reply) async {
    if (_closed || _disposed || !canSend) return;
    final current = _messages.value;
    final index = current.indexWhere((m) => m.id == reply.id);
    if (index <= 0) return;
    for (var i = index - 1; i >= 0; i--) {
      final candidate = current[i];
      if (candidate.role == MessageRole.user && candidate.text.trim().isNotEmpty) {
        await send(candidate.text, chatOption: _composer.selectedChatOption, isRegenerate: true);
        return;
      }
    }
  }

  /// Approves or declines a pending tool call directly on the session.
  Future<void> decideTool(String toolCallId, {required bool allowed, String summary = ''}) async {
    if (_closed || _disposed) return;
    final decision = allowed ? AIToolApprovalDecision.allowed : AIToolApprovalDecision.declined;

    if (_isPreview) {
      _setToolApprovalState(toolCallId, AIToolApprovalSent(decision));
      final updated = [
        for (final req in _pendingApprovals.value)
          if (req.id != toolCallId) req,
      ];
      _batchUpdate(
        () => _setList(_pendingApprovals, List<ToolApprovalRequest>.unmodifiable(updated)),
      );
      return;
    }

    _setToolApprovalState(toolCallId, AIToolApprovalSending(decision));
    try {
      await open();
      if (_closed || _disposed) return;
      _channelSync!.decideTool(toolCallId, allowed: allowed, summary: summary);
      _setToolApprovalState(toolCallId, AIToolApprovalSent(decision));
    } on Object catch (error) {
      if (_disposed) return;
      _setToolApprovalState(toolCallId, AIToolApprovalFailed(decision, error));
    }
  }

  /// Launches the sign-in flow for a connector tool call via `onSignIn`.
  ///
  /// Opens only the page the newest message that may ask this user ([AIMessage.canAsk]) shows for
  /// the call, and only when it is [call]'s: anybody in a channel can post a step with a page of
  /// their own under a real call's id.
  Future<void> authorizeTool(AIToolCallPart call) async {
    if (_closed || _disposed) return;
    final auth = call.authorization;
    final signIn = _onSignIn;
    if (auth == null || signIn == null) return;
    final page = _shownSignIn(call.id, retry: true)?.launchUrl;
    if (page == null || page != auth.launchUrl) {
      _setToolAuthorizationState(call.id, AIToolAuthorizationFailed(_signInNotShown(call.id)));
      return;
    }

    _setToolAuthorizationState(call.id, const AIToolAuthorizationConnecting());
    try {
      final connected = await signIn('$page');
      if (_disposed) return;
      _setToolAuthorizationState(
        call.id,
        connected ? const AIToolAuthorizationConnected() : const AIToolAuthorizationIdle(),
      );
    } on Object catch (error) {
      if (_disposed) return;
      _setToolAuthorizationState(call.id, AIToolAuthorizationFailed(error));
    }
  }

  /// Declines a connector tool's sign-in prompt ("Not now") at the router, when the newest message
  /// that may ask this user ([AIMessage.canAsk]) shows the call waiting for them to sign in.
  Future<void> declineToolAuthorization(AIToolCallPart call) async {
    if (_closed || _disposed) return;
    if (_shownSignIn(call.id, retry: false) == null) {
      _setToolAuthorizationState(call.id, AIToolAuthorizationFailed(_signInNotShown(call.id)));
      return;
    }
    if (_isPreview) {
      _setToolAuthorizationState(call.id, const AIToolAuthorizationDeclined());
      return;
    }

    _setToolAuthorizationState(call.id, const AIToolAuthorizationDeclining());
    try {
      final session = await open();
      if (_closed || _disposed) return;
      session.declineLogin(call.id);
      _setToolAuthorizationState(call.id, const AIToolAuthorizationDeclined());
    } on Object catch (error) {
      if (_disposed) return;
      _setToolAuthorizationState(call.id, AIToolAuthorizationFailed(error));
    }
  }

  /// Disconnects channel sync and ends or detaches the underlying session according to
  /// `closeOnDispose`, deleting an unused pre-warmed lazy session if one was opened.
  Future<void> close() => _closing ??= _doClose();

  Future<void> _performSend(AIRequestContext request) async {
    _checkNotClosed();
    _actionError = null;
    _sendError = null;
    _lastFailedRequest = null;

    final pendingId = 'pending-${++_nextLocalId}';
    final pending = AIPendingMessage(
      id: pendingId,
      text: request.text,
      attachments: [for (final item in request.attachments) item.toMessageAttachment()],
      createdAt: DateTime.now(),
    );
    _messageCountAtSubmit = _messages.value.length;
    _awaitingReply = true;
    _batchUpdate(() => _set(_pendingMessage, pending));
    _syncDerivedState();

    final stops = _stops;
    try {
      final session = await open();
      _checkNotStopped(stops, request);

      final encoded = await Photos.trySources(request.attachments);
      _checkNotStopped(stops, request);

      if (encoded.failed.isNotEmpty) {
        _awaitingReply = false;
        _batchUpdate(() => _set(_pendingMessage, null));
        _restoreDraft(request, without: encoded.failed);
        final names = encoded.failed
            .map(
              (file) => file.name.isNotEmpty
                  ? file.name
                  : (file.path.isNotEmpty ? file.path : 'attachment'),
            )
            .join(', ');
        _actionError = ConfigurationException(
          'Could not read $names as a photo. Send again without it.',
        );
        _syncDerivedState();
        return;
      }

      _markUsed(session.id);
      final reqOptions = _requestBuilder?.call(request);
      await session.responses.create(
        request.text,
        images: encoded.images,
        audio: reqOptions?.audio,
        maxOutputTokens: reqOptions?.maxOutputTokens,
        reasoningEffort: reqOptions?.reasoningEffort,
        uiAction: reqOptions?.uiAction,
      );
      if (stops != _stops) {
        await stop();
      }
    } on AIConversationCancelledException {
      _awaitingReply = false;
      _batchUpdate(() => _set(_pendingMessage, null));
      _syncDerivedState();
    } on Object catch (error) {
      _awaitingReply = false;
      if (!_closed && !_disposed) {
        _lastFailedRequest = request;
        _sendError = AgentsException.reporting(error);
        _batchUpdate(() => _set(_pendingMessage, null));
        _syncDerivedState();
      }
    }
  }

  Future<void> _performPreviewSend(AIRequestContext request) async {
    _actionError = null;
    _sendError = null;
    _lastFailedRequest = null;

    final stops = _stops;
    final userMsg = AIMessage(
      id: _allocatePreviewId('preview-user'),
      role: MessageRole.user,
      text: request.text,
      attachments: [for (final item in request.attachments) item.toMessageAttachment()],
    );
    _previewMessages.add(userMsg);
    _batchUpdate(() => _setList(_messages, List<AIMessage>.unmodifiable(_previewMessages)));

    final respond = _previewOnSend;
    if (respond == null) {
      _awaitingReply = false;
      _batchUpdate(() => _set(_activity, null));
      _syncDerivedState();
      return;
    }

    _awaitingReply = true;
    _batchUpdate(
      () => _set(_activity, const AIAgentActivity(state: AIAgentActivityState.thinking)),
    );
    _syncDerivedState();

    try {
      final replyText = await respond(request.text);
      if (_closed || _disposed || stops != _stops) {
        _awaitingReply = false;
        _batchUpdate(() => _set(_activity, null));
        _syncDerivedState();
        return;
      }
      _previewMessages.add(
        AIMessage(
          id: _allocatePreviewId('preview-assistant'),
          role: MessageRole.assistant,
          text: replyText,
        ),
      );
      _awaitingReply = false;
      _batchUpdate(() {
        var changed = false;
        if (_set(_activity, null)) changed = true;
        if (_setList(_messages, List<AIMessage>.unmodifiable(_previewMessages))) changed = true;
        return changed;
      });
      _syncDerivedState();
    } on Object catch (error) {
      _awaitingReply = false;
      if (!_closed && !_disposed) {
        _lastFailedRequest = request;
        _sendError = AgentsException.reporting(error);
        _batchUpdate(() => _set(_activity, null));
        _syncDerivedState();
      }
    }
  }

  String _allocatePreviewId(String prefix) {
    late String candidate;
    do {
      candidate = '$prefix-${++_nextLocalId}';
    } while (_previewMessages.any((message) => message.id == candidate));
    return candidate;
  }

  Future<AgentSession> _doOpen() async {
    _openError = null;
    _batchUpdate(() {
      var changed = false;
      if (_set(_isOpening, true)) changed = true;
      if (_set(_error, _computeError())) changed = true;
      return changed;
    });

    AgentSession? created;
    final agents = _agents!;
    try {
      final AgentSession session;
      if (_sessionId case final id?) {
        session = await agents.sessions.attach(id, tools: _options.tools, start: false);
      } else if (_agent case final agent?) {
        session = await agents.agent(agent).chat(_options);
      } else {
        session = await agents.chat(_options);
      }
      created = session;

      if (_closed) {
        await _discardSession(session);
        throw const AIConversationCancelledException();
      }

      final Future<void>? watching = _sessionId != null ? (session.start()..ignore()) : null;

      _channelSync?.disconnect();
      _channelSync = null;

      final AIChannelSync sync;
      try {
        sync = await AIChannelSync.open(
          session,
          onMessages: _onSyncMessages,
          onActivity: _onSyncActivity,
        );
      } on Object {
        unawaited(_discardSession(session));
        rethrow;
      }

      if (_closed) {
        sync.disconnect();
        await _discardSession(session);
        throw const AIConversationCancelledException();
      }

      _channelSync = sync;
      _batchUpdate(() => _set(_isOpening, false));

      if (watching != null) {
        await watching;
      }

      if (_closed) {
        sync.disconnect();
        _channelSync = null;
        await _discardSession(session);
        throw const AIConversationCancelledException();
      }

      _session = session;
      _followSession(session);

      if (_sessionId == null && !_lazy) {
        _announceSession(session.id);
      }
      _syncDerivedState(forceNotify: true);
      return session;
    } on AIConversationCancelledException {
      rethrow;
    } on Object catch (error) {
      if (_closed) {
        if (created != null && _session == null) {
          unawaited(_discardSession(created));
        }
        throw const AIConversationCancelledException();
      }
      if (!_disposed) {
        _openError = AgentsException.reporting(error);
        _syncDerivedState();
      }
      rethrow;
    } finally {
      if (!_disposed) {
        _batchUpdate(() => _set(_isOpening, false));
      }
    }
  }

  void _onSyncMessages(List<AIMessage> nextMessages, bool hasOlder) {
    if (_disposed) return;

    // Clear optimistic pending message once the server/channel has echoed a new message.
    var nextPending = _pendingMessage.value;
    if (nextPending != null && nextMessages.length > _messageCountAtSubmit) {
      nextPending = null;
    }

    // Clear awaitingReply once a reply has appeared or settled.
    final last = nextMessages.lastOrNull;
    if (_awaitingReply && last != null && last.role == MessageRole.assistant) {
      if (last.isGenerating || nextMessages.length > _messageCountAtSubmit) {
        _awaitingReply = false;
      }
    }

    _batchUpdate(() {
      var changed = false;
      if (_setList(_messages, nextMessages)) changed = true;
      if (_set(_hasOlderMessages, hasOlder)) changed = true;
      if (_set(_pendingMessage, nextPending)) changed = true;
      if (_applyDerivedState()) changed = true;
      return changed;
    });
  }

  void _onSyncActivity(AIAgentActivity? nextActivity) {
    if (_disposed) return;
    if (nextActivity?.state == AIAgentActivityState.error) {
      _awaitingReply = false;
    }
    _batchUpdate(() {
      var changed = false;
      if (_set(_activity, nextActivity)) changed = true;
      if (_applyDerivedState()) changed = true;
      return changed;
    });
  }

  Future<void> _discardSession(AgentSession session) async {
    if (_sessionId != null) {
      await session.detach().then<void>((_) {}, onError: (Object _) {});
      return;
    }
    await session.close().then<void>((_) {}, onError: (Object _) {});
    await _agents!.sessions.delete(session.id).then<void>((_) {}, onError: (Object _) {});
  }

  void _followSession(AgentSession session) {
    _cancelSessionSubscriptions();
    _sessionSubscriptions
      ..add(session.isConnected.stream.listen((_) => _syncDerivedState()))
      ..add(
        session.failure.stream.listen((failure) {
          _sessionFailure = failure;
          _syncDerivedState();
        }),
      )
      ..add(
        session.conversation.stream.listen((conversation) {
          _syncToolCalls(conversation);
          _syncDerivedState();
        }),
      )
      ..add(
        session.approvals.stream.listen((approvals) {
          _batchUpdate(
            () => _setList(_pendingApprovals, List<ToolApprovalRequest>.unmodifiable(approvals)),
          );
          _syncToolCalls(session.conversation.value, approvals: approvals);
        }),
      );
    _sessionFailure = session.failure.value;
    _batchUpdate(
      () => _setList(
        _pendingApprovals,
        List<ToolApprovalRequest>.unmodifiable(session.approvals.value),
      ),
    );
    _syncToolCalls(session.conversation.value, approvals: session.approvals.value);
  }

  void _syncToolCalls(Conversation conversation, {List<ToolApprovalRequest>? approvals}) {
    if (_disposed || _isPreview) return;
    final turns = conversation.turns;
    var startTimesAdded = false;
    for (final turn in turns) {
      for (final step in turn.steps) {
        if (step is ToolCallStep && !_startTimesByCallId.containsKey(step.id)) {
          _startTimesByCallId[step.id] = step.call.startedAt ?? step.at;
          startTimesAdded = true;
        }
      }
    }

    var startIndex = turns.length;
    while (startIndex > 0 && turns[startIndex - 1].speaker.isAgent) {
      startIndex -= 1;
    }

    var hasToolSteps = false;
    for (var i = startIndex; i < turns.length; i++) {
      for (final step in turns[i].steps) {
        if (step is ToolCallStep) {
          hasToolSteps = true;
          break;
        }
      }
      if (hasToolSteps) break;
    }

    if (!hasToolSteps && _activeToolCalls.value.isEmpty && !startTimesAdded) return;

    final activeApprovals = approvals ?? _session?.approvals.value ?? _pendingApprovals.value;
    final pendingApprovalIds = {for (final request in activeApprovals) request.id};
    final nextCalls = <AIToolCallPart>[];
    if (hasToolSteps) {
      for (var i = startIndex; i < turns.length; i++) {
        for (final step in turns[i].steps) {
          if (step is! ToolCallStep) continue;
          final call = step.call;
          final status = _mapToolCallStatus(call, pendingApprovalIds: pendingApprovalIds);
          final detail = !call.status.isFinished && call.progress.isNotEmpty
              ? call.progress
              : (call.status == ToolCallStatus.failed || call.status == ToolCallStatus.cancelled) &&
                    call.error.isNotEmpty
              ? call.error
              : call.progress.isNotEmpty
              ? call.progress
              : null;
          final durationMs = call.duration > Duration.zero
              ? call.duration.inMilliseconds
              : call.status.isFinished
              ? 0
              : null;
          nextCalls.add(
            AIToolCallPart(
              id: call.id,
              name: call.tool,
              displayTitle: call.displayTitle.isNotEmpty ? call.displayTitle : null,
              status: status,
              summary: detail,
              startedAt: _startTimesByCallId[call.id],
              durationMs: durationMs,
            ),
          );
        }
      }
    }

    _batchUpdate(() {
      var changed = false;
      if (_setList(
        _activeToolCalls,
        nextCalls.isEmpty ? const [] : List<AIToolCallPart>.unmodifiable(nextCalls),
      )) {
        changed = true;
      }
      if (startTimesAdded &&
          _setMap(_toolCallStartTimes, Map<String, DateTime>.unmodifiable(_startTimesByCallId))) {
        changed = true;
      }
      return changed;
    });
  }

  void _cancelSessionSubscriptions() {
    for (final subscription in _sessionSubscriptions) {
      unawaited(subscription.cancel());
    }
    _sessionSubscriptions.clear();
  }

  void _onComposerChanged() {
    if (_closed || _disposed || _restoringDraft) return;
    if (_session != null || _opening != null) return;
    if (!_composer.hasContent) return;
    unawaited(open().then<void>((_) {}, onError: (Object _) {}));
  }

  void _markUsed(String id) {
    _used = true;
    _announceSession(id);
  }

  void _announceSession(String id) {
    final shouldNotifyCallback = !_announcedSession;
    _announcedSession = true;
    _batchUpdate(() => _set(_activeSessionId, id));
    if (shouldNotifyCallback) {
      _onSessionStarted?.call(id);
    }
  }

  void _checkNotClosed() {
    if (_closed) throw const AIConversationCancelledException();
  }

  void _checkNotStopped(int stops, AIRequestContext request) {
    _checkNotClosed();
    if (stops == _stops) return;
    _restoreDraft(request);
    throw const AIConversationCancelledException();
  }

  void _restoreDraft(AIRequestContext request, {List<ComposerAttachment> without = const []}) {
    if (_disposed || _composer.hasContent) return;
    if (request.isRegenerate) return;
    _restoringDraft = true;
    try {
      _composer.textEditingController.text = request.text;
      _composer.addAttachments(request.attachments.where((photo) => !without.contains(photo)));
      if (request.chatOption case final option?) {
        _composer.selectChatOption(option);
      }
    } finally {
      _restoringDraft = false;
    }
  }

  void _setToolApprovalState(String toolCallId, AIToolApprovalState state) {
    if (_disposed) return;
    final next = Map<String, AIToolApprovalState>.of(_toolApprovalStates.value)
      ..[toolCallId] = state;
    _batchUpdate(
      () => _setMap(_toolApprovalStates, Map<String, AIToolApprovalState>.unmodifiable(next)),
    );
  }

  void _setToolAuthorizationState(String toolCallId, AIToolAuthorizationState state) {
    if (_disposed) return;
    final next = Map<String, AIToolAuthorizationState>.of(_toolAuthorizationStates.value)
      ..[toolCallId] = state;
    _batchUpdate(
      () => _setMap(
        _toolAuthorizationStates,
        Map<String, AIToolAuthorizationState>.unmodifiable(next),
      ),
    );
  }

  /// The sign-in tool call [id] waits on, as the newest message that may ask this user shows it:
  /// waiting for them, or, with [retry], offering to sign in again. `null` when none does.
  AIToolAuthorization? _shownSignIn(String id, {required bool retry}) {
    final userId = currentUserId;
    for (final message in _messages.value.reversed) {
      if (!message.canAsk) continue;
      for (final part in message.parts) {
        final call = part.toolCall;
        if (call == null || call.id != id) continue;
        if (call.isAwaitingAuthorization(userId: userId) ||
            (retry && call.canRetryAuthorization(userId: userId))) {
          return call.authorization;
        }
      }
    }
    return null;
  }

  static ConfigurationException _signInNotShown(String id) => ConfigurationException(
    "no reply of the agent's shows tool call $id waiting for you to sign in",
  );

  AgentsException? _computeError() => _actionError ?? _sendError ?? _openError ?? _sessionFailure;

  AIConversationStatus _computeStatus() {
    final current = _messages.value;
    for (var i = current.length - 1; i >= 0; i--) {
      final m = current[i];
      if (m.role == MessageRole.assistant && m.isGenerating) {
        return AIConversationStatus.streaming;
      }
    }
    final act = _activity.value;
    if (act?.state == AIAgentActivityState.error || _sendError != null) {
      return AIConversationStatus.error;
    }
    if (_pendingMessage.value != null ||
        _awaitingReply ||
        act?.state == AIAgentActivityState.thinking ||
        act?.state == AIAgentActivityState.checkingExternalSources) {
      return AIConversationStatus.submitted;
    }
    return AIConversationStatus.ready;
  }

  bool _applyDerivedState() {
    final mergedError = _computeError();
    final nextStatus = _computeStatus();
    final bool connected;
    final bool reconnecting;
    final bool offline;
    if (_isPreview) {
      connected = !_closed && _previewConnected;
      reconnecting = !_closed && _previewReconnecting;
      offline = _previewOffline || isOfflineError(mergedError);
    } else {
      final session = _session;
      connected = !_closed && (session?.isConnected.value ?? false);
      final ended = session != null && (session.hasStopped || session.state is Ended);
      reconnecting =
          !_closed &&
          session != null &&
          session.isWatched &&
          !connected &&
          _sessionFailure == null &&
          !ended;
      offline = isOfflineError(mergedError);
    }
    _composer.setGenerating(nextStatus.isAnswering);
    var changed = false;
    if (_set(_status, nextStatus)) changed = true;
    if (_set(_isConnected, connected)) changed = true;
    if (_set(_isReconnecting, reconnecting)) changed = true;
    if (_set(_error, mergedError)) changed = true;
    if (_set(_isOffline, offline)) changed = true;
    return changed;
  }

  void _syncDerivedState({bool forceNotify = false}) {
    if (_disposed) return;
    _batchUpdate(() => _applyDerivedState() || forceNotify);
  }

  Future<void> _doClose({List<_LifecycleHook> extraHooks = const []}) async {
    _closed = true;
    _awaitingReply = false;
    if (_isPreview) {
      _previewConnected = false;
      _previewReconnecting = false;
    } else {
      _syncDerivedState(forceNotify: true);
    }

    final hooks = <_LifecycleHook>[...extraHooks, ..._lifecycleHooks];
    for (final hook in hooks) {
      final beforeClose = hook.onBeforeClose;
      if (beforeClose != null) {
        await beforeClose().then<void>((_) {}, onError: (Object _) {});
      }
    }

    AgentSession? session;
    if (!_isPreview) {
      if (_opening case final opening?) {
        await opening.then<void>((_) {}, onError: (Object _) {});
      }
      _cancelSessionSubscriptions();
      _channelSync?.disconnect();
      _channelSync = null;
      session = _session;
      _session = null;
    }

    if (!_disposed) {
      _composer.setGenerating(false);
      _batchUpdate(() {
        var changed = false;
        if (_set(_isOpening, false)) changed = true;
        if (_set(_isConnected, false)) changed = true;
        if (_set(_isReconnecting, false)) changed = true;
        if (_set(_pendingMessage, null)) changed = true;
        if (_set(_status, AIConversationStatus.ready)) changed = true;
        if (_setList(_pendingApprovals, const <ToolApprovalRequest>[])) changed = true;
        if (_setList(_activeToolCalls, const <AIToolCallPart>[])) changed = true;
        return changed;
      });
    }

    if (session == null) return;
    final deleteUnusedLazy = _sessionId == null && _lazy && !_used;
    if (_closeOnDispose || deleteUnusedLazy) {
      await session.close().then<void>((_) {}, onError: (Object _) {});
      if (deleteUnusedLazy) {
        await _agents!.sessions.delete(session.id).then<void>((_) {}, onError: (Object _) {});
      }
    } else {
      await session.detach().then<void>((_) {}, onError: (Object _) {});
    }
  }

  bool _set<T>(ValueNotifier<T> notifier, T next) {
    if (_disposed || notifier.value == next) return false;
    notifier.value = next;
    return true;
  }

  bool _setList<T>(ValueNotifier<List<T>> notifier, List<T> next) {
    if (_disposed || listEquals(notifier.value, next)) return false;
    notifier.value = next;
    return true;
  }

  bool _setMap<K, V>(ValueNotifier<Map<K, V>> notifier, Map<K, V> next) {
    if (_disposed || mapEquals(notifier.value, next)) return false;
    notifier.value = next;
    return true;
  }

  void _batchUpdate(bool Function() mutate) {
    if (_disposed) return;
    if (mutate() && !_disposed) {
      notifyListeners();
    }
  }

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    if (_lazy && _sessionId == null) {
      _composer.removeListener(_onComposerChanged);
    }
    if (_ownsComposer) {
      _composer.dispose();
    }
    final hooks = List<_LifecycleHook>.of(_lifecycleHooks);
    _lifecycleHooks.clear();
    for (final hook in hooks) {
      hook.onDispose?.call();
    }
    _activeSessionId.dispose();
    _isOpening.dispose();
    _messages.dispose();
    _pendingMessage.dispose();
    _status.dispose();
    _activity.dispose();
    _hasOlderMessages.dispose();
    _isLoadingOlderMessages.dispose();
    _ratings.dispose();
    _toolApprovalStates.dispose();
    _toolAuthorizationStates.dispose();
    _isConnected.dispose();
    _isReconnecting.dispose();
    _isOffline.dispose();
    _error.dispose();
    _pendingApprovals.dispose();
    _activeToolCalls.dispose();
    _toolCallStartTimes.dispose();
    if (!_closed) {
      unawaited(_closing ??= _doClose(extraHooks: hooks));
    }
    super.dispose();
  }
}

/// Internal lifecycle and preview hooks for sibling packages such as `stream_agents_voice`.
@internal
extension AgentSessionControllerInternal on AgentSessionController {
  /// Whether this session controller was created via [AgentSessionController.preview].
  bool get isPreview => _isPreview;

  /// Whether [AgentSessionController.dispose] has already been called.
  bool get isDisposed => _disposed;

  /// Opens the session, verifies it has not been closed, and marks a lazy session as used.
  Future<AgentSession> openAndMarkUsed() async {
    final session = await open();
    _checkNotClosed();
    _markUsed(session.id);
    return session;
  }

  /// Registers optional [onBeforeClose] and [onDispose] hooks on this session controller.
  VoidCallback attachLifecycleHooks({
    Future<void> Function()? onBeforeClose,
    VoidCallback? onDispose,
  }) {
    final hook = (onBeforeClose: onBeforeClose, onDispose: onDispose);
    _lifecycleHooks.add(hook);
    return () => _lifecycleHooks.remove(hook);
  }
}

AIToolCallStatus _mapToolCallStatus(ToolCallState call, {required Set<String> pendingApprovalIds}) {
  if (!call.status.isFinished && pendingApprovalIds.contains(call.id)) {
    return AIToolCallStatus.awaitingApproval;
  }
  return switch (call.status) {
    ToolCallStatus.inProgress => AIToolCallStatus.running,
    ToolCallStatus.waiting => AIToolCallStatus.awaitingApproval,
    ToolCallStatus.success => AIToolCallStatus.completed,
    ToolCallStatus.failed => AIToolCallStatus.failed,
    ToolCallStatus.cancelled => AIToolCallStatus.cancelled,
    final raw when raw == 'awaiting_approval' => AIToolCallStatus.awaitingApproval,
    final raw when raw == 'awaiting_authorization' || raw == 'awaiting_auth' =>
      AIToolCallStatus.awaitingAuthorization,
    final raw when raw == 'awaiting_client' => AIToolCallStatus.awaitingClient,
    _ => AIToolCallStatus.running,
  };
}
