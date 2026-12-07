// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'offline_error.dart';
import 'tool_call_state.dart';

typedef _LifecycleHook = ({Future<void> Function()? onBeforeClose, VoidCallback? onDispose});

/// Unified Flutter state holder for a Stream Agents conversation.
///
/// Creates [conversation] and [composer] synchronously so widgets can render on frame 1 without
/// awaiting a `Future<AIConversation>`, then transparently opens and binds the underlying
/// [AgentSession] and [AgentTransport] in one of three modes:
///
/// * **Eager** (`lazy: false`, `sessionId: null`): opens immediately on construction (unless
///   `autoOpen: false`).
/// * **Lazy** (`lazy: true`, `sessionId: null`): waits until the user starts drafting in
///   [composer], sends a message, triggers a UI action, or starts voice (`session.voice` from
///   `stream_agents_voice`); deletes an unused session on [close]/[dispose] so empty chats never
///   pollute history.
/// * **Progressive attach** (`sessionId != null`): attaches with `start: false`, opens the Stream
///   Chat channel transport immediately so history renders right away, and connects the session
///   socket in parallel.
final class AISessionController extends ChangeNotifier {
  /// Creates a session controller backed by [agents].
  AISessionController({
    required StreamAgents this._agents,
    this._agent,
    this._sessionId,
    this._options = const SessionOptions(),
    this._lazy = false,
    bool? autoOpen,
    AIConversationActions actions = AIConversationActions.rate,
    ChatComposerController? composer,
    this._onSignIn,
    this._requestBuilder,
    this._onRate,
    this._uiHost,
    this._onSessionStarted,
  }) : _ownsComposer = composer == null,
       _isPreview = false,
       _composer = composer ?? ChatComposerController() {
    final shouldAutoOpen = autoOpen ?? (!_lazy || _sessionId != null);
    _activeSessionId = ValueNotifier<String?>(_sessionId);
    _isOpening = ValueNotifier<bool>(shouldAutoOpen);

    _approver = _createApprover();
    _deferredTransport = _DeferredAgentTransport(this);
    _previewTransport = null;
    _conversation = AIConversation<AgentMessage>(
      transport: _deferredTransport!,
      composer: _composer,
      approver: _approver,
      actions: actions,
    );
    _conversation.addListener(_onConversationChanged);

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
  /// Seeds [messages] synchronously into [conversation] and uses [onSend] (when supplied) to
  /// answer user messages locally without touching any backend, router, or WebSocket.
  AISessionController.preview({
    List<AgentMessage> messages = const [],
    Future<String> Function(String text)? onSend,
    bool isOpening = false,
    bool isConnected = true,
    bool isReconnecting = false,
    bool isOffline = false,
    AgentsException? error,
    List<AgentToolCallUIState> activeToolCalls = const [],
    List<ToolApprovalRequest> pendingApprovals = const [],
    ChatComposerController? composer,
    this._uiHost,
    AIConversationActions actions = AIConversationActions.rate,
  }) : _agents = null,
       _agent = null,
       _sessionId = null,
       _options = const SessionOptions(),
       _lazy = false,
       _onSignIn = null,
       _requestBuilder = null,
       _onRate = null,
       _onSessionStarted = null,
       _ownsComposer = composer == null,
       _isPreview = true,
       _composer = composer ?? ChatComposerController() {
    _previewConnected = isConnected;
    _previewReconnecting = isReconnecting;
    _previewOffline = isOffline;
    _openError = error;

    _activeSessionId = ValueNotifier<String?>(null);
    _isOpening = ValueNotifier<bool>(isOpening);
    _isConnected.value = isConnected;
    _isReconnecting.value = isReconnecting;
    _error.value = error;
    _isOffline.value = isOffline || isOfflineError(error);
    _pendingApprovals.value = List<ToolApprovalRequest>.unmodifiable(pendingApprovals);
    _activeToolCalls.value = List<AgentToolCallUIState>.unmodifiable(activeToolCalls);
    for (final call in activeToolCalls) {
      if (call.startedAt case final startedAt?) {
        _startTimesByCallId[call.id] = startedAt;
      }
    }
    _toolCallStartTimes.value = Map<String, DateTime>.unmodifiable(_startTimesByCallId);

    _approver = null;
    _deferredTransport = null;
    _previewTransport = _PreviewAgentTransport(this, messages: messages, onSend: onSend);
    _conversation = AIConversation<AgentMessage>(
      transport: _previewTransport!,
      composer: _composer,
      actions: actions,
      replyTimeout: null,
    );
    _conversation.addListener(_onConversationChanged);
  }

  final StreamAgents? _agents;
  final String? _agent;
  final String? _sessionId;
  final SessionOptions _options;
  final bool _lazy;
  final Future<bool> Function(String url)? _onSignIn;
  final AgentRequestOptions Function(AIConversationRequest<AgentMessage> request)? _requestBuilder;
  final Future<void> Function(AgentMessage reply, AIMessageRating? rating)? _onRate;
  final AIUIHost? _uiHost;
  final ValueChanged<String>? _onSessionStarted;
  final bool _ownsComposer;
  final bool _isPreview;
  final ChatComposerController _composer;

  late final AIToolApprover? _approver;
  late final _DeferredAgentTransport? _deferredTransport;
  late final _PreviewAgentTransport? _previewTransport;
  late final AIConversation<AgentMessage> _conversation;

  final _lifecycleHooks = <_LifecycleHook>[];

  late final ValueNotifier<String?> _activeSessionId;
  late final ValueNotifier<bool> _isOpening;
  final _isConnected = ValueNotifier<bool>(false);
  final _isReconnecting = ValueNotifier<bool>(false);
  final _isOffline = ValueNotifier<bool>(false);
  final _error = ValueNotifier<AgentsException?>(null);
  final _pendingApprovals = ValueNotifier<List<ToolApprovalRequest>>(const []);
  final _activeToolCalls = ValueNotifier<List<AgentToolCallUIState>>(const []);
  final _toolCallStartTimes = ValueNotifier<Map<String, DateTime>>(const {});

  final _sessionSubscriptions = <StreamSubscription<Object?>>[];
  final _startTimesByCallId = <String, DateTime>{};

  bool _previewConnected = false;
  bool _previewReconnecting = false;
  bool _previewOffline = false;

  AgentSession? _session;
  AgentTransport? _transport;
  Future<AgentSession>? _opening;
  Future<void>? _closing;
  Completer<void>? _pendingSendWaiter;

  AgentsException? _openError;
  AgentsException? _sendError;
  AgentsException? _actionError;
  AgentsException? _sessionFailure;

  bool _used = false;
  bool _announcedSession = false;
  bool _restoringDraft = false;
  int _stops = 0;
  bool _closed = false;
  bool _disposed = false;

  /// The synchronous [AIConversation] driving Stream Chat AI conversation views.
  AIConversation<AgentMessage> get conversation => _conversation;

  /// The composer controller shared with [conversation].
  ChatComposerController get composer => _composer;

  /// Optional generated UI host associated with this session.
  AIUIHost? get uiHost => _uiHost;

  /// The underlying [AgentSession], once opened, or null.
  AgentSession? get session => _session;

  /// Active session id: non-null immediately for an attached session, upon open for an eager new
  /// session, or once a lazy session has been used (message sent, UI action sent, or voice
  /// started).
  ValueListenable<String?> get activeSessionId => _activeSessionId;

  /// Whether the controller is initially opening the session or loading an existing session's
  /// channel messages.
  ValueListenable<bool> get isOpening => _isOpening;

  /// Whether the underlying session socket is currently connected.
  ValueListenable<bool> get isConnected => _isConnected;

  /// Whether the session socket dropped and is reconnecting.
  ValueListenable<bool> get isReconnecting => _isReconnecting;

  /// Whether the active error indicates an offline or unreachable network (or explicitly flagged
  /// in preview mode).
  ValueListenable<bool> get isOffline => _isOffline;

  /// Unified error covering open, send, photo validation, UI action, and session failures.
  ValueListenable<AgentsException?> get error => _error;

  /// Pending client tool approval requests waiting on the session.
  ValueListenable<List<ToolApprovalRequest>> get pendingApprovals => _pendingApprovals;

  /// Live UI states for tool calls in the latest agent turn.
  ValueListenable<List<AgentToolCallUIState>> get activeToolCalls => _activeToolCalls;

  /// First-seen start timestamps for tool calls observed in this session, keyed by tool call id.
  ValueListenable<Map<String, DateTime>> get toolCallStartTimes => _toolCallStartTimes;

  /// Whether the user can send a message right now.
  ///
  /// False once closed or while an existing session is still loading initial messages.
  bool get canSend => !_closed && (_isPreview || _sessionId == null || _session != null);

  /// Opens the session and transport idempotently (single-flight).
  ///
  /// Throws [AIConversationCancelledException] if the controller has already been closed or was
  /// created in preview mode via [AISessionController.preview].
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
      // Failure has already been published to [error].
    }
  }

  /// Sends [text] (with optional [attachments] and [chatOption]) through [conversation].
  Future<void> send(
    String text, {
    List<XFile> attachments = const [],
    ChatOption? chatOption,
  }) async {
    if (_closed || _disposed || !canSend) return;
    if (text.trim().isEmpty && attachments.isEmpty) return;
    _completePendingSendWaiter();
    final waiter = Completer<void>();
    _pendingSendWaiter = waiter;
    _conversation.send(text, attachments: attachments, chatOption: chatOption);
    await waiter.future;
  }

  void _completePendingSendWaiter() {
    final waiter = _pendingSendWaiter;
    _pendingSendWaiter = null;
    if (waiter != null && !waiter.isCompleted) {
      waiter.complete();
    }
  }

  /// Sends a generated UI [action] once no reply is generating.
  ///
  /// Opens the session if lazy, marks it used, and publishes any error to [error].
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
      await _transport!.sendUIAction(action);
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
    if (_conversation.status.isAnswering) {
      _conversation.stop();
      return;
    }
    if (_isPreview) {
      await _previewTransport!.stop();
      return;
    }
    await _deferredTransport!.stop();
  }

  /// Closes the transport and underlying session, deleting an unused lazy session if one was
  /// pre-opened.
  Future<void> close() => _closing ??= _doClose();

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

      // For an existing session, start the socket in parallel while opening the chat channel.
      final Future<void>? watching = _sessionId != null ? (session.start()..ignore()) : null;

      // Release any transport left over from a prior progressive attach whose socket failed.
      _transport?.disconnect();
      _transport = null;

      final AgentTransport transport;
      try {
        transport = await AgentTransport.open(
          session,
          requestBuilder: _requestBuilder,
          onRate: _onRate,
        );
      } on Object {
        unawaited(_discardSession(session));
        rethrow;
      }

      if (_closed) {
        transport.disconnect();
        await _discardSession(session);
        throw const AIConversationCancelledException();
      }

      _transport = transport;
      _deferredTransport!.attach(transport);
      // Channel messages are now available for progressive attach.
      _batchUpdate(() => _set(_isOpening, false));

      if (watching != null) {
        await watching;
      }

      if (_closed) {
        transport.disconnect();
        _transport = null;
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
    for (final turn in turns) {
      for (final step in turn.steps) {
        if (step is ToolCallStep) {
          _startTimesByCallId.putIfAbsent(step.id, () => step.call.startedAt ?? step.at);
        }
      }
    }

    var startIndex = turns.length;
    while (startIndex > 0 && turns[startIndex - 1].speaker.isAgent) {
      startIndex -= 1;
    }

    final activeApprovals = approvals ?? _session?.approvals.value ?? _pendingApprovals.value;
    final pendingApprovalIds = {for (final request in activeApprovals) request.id};
    final nextCalls = <AgentToolCallUIState>[];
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
        final duration = call.duration > Duration.zero
            ? call.duration
            : call.status.isFinished
            ? Duration.zero
            : null;
        nextCalls.add(
          AgentToolCallUIState(
            id: call.id,
            name: call.tool,
            title: call.displayTitle.isNotEmpty ? call.displayTitle : null,
            status: status,
            detail: detail,
            startedAt: _startTimesByCallId[call.id],
            duration: duration,
          ),
        );
      }
    }

    final nextStartTimes = Map<String, DateTime>.unmodifiable(_startTimesByCallId);
    _batchUpdate(() {
      var changed = false;
      if (_setList(_activeToolCalls, List<AgentToolCallUIState>.unmodifiable(nextCalls))) {
        changed = true;
      }
      if (_setMap(_toolCallStartTimes, nextStartTimes)) {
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

  void _onConversationChanged() {
    if (_disposed) return;
    if (_conversation.error == null && _sendError != null) {
      _sendError = null;
      _syncDerivedState();
    }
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

  void _checkNotStopped(int stops, AIConversationRequest<AgentMessage> request) {
    _checkNotClosed();
    if (stops == _stops) return;
    _restoreDraft(request);
    throw const AIConversationCancelledException();
  }

  void _restoreDraft(
    AIConversationRequest<AgentMessage> request, {
    List<XFile> without = const [],
  }) {
    if (_disposed || _composer.hasContent) return;
    if (request.kind != AIConversationRequestKind.message) return;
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

  Future<({List<AgentImage> images, List<XFile> failed})> _encodePhotos(List<XFile> files) async {
    if (files.isEmpty) {
      return (images: const <AgentImage>[], failed: const <XFile>[]);
    }
    final encoded = List<AgentImage?>.filled(files.length, null);
    var next = 0;
    const concurrency = 3;
    Future<void> worker() async {
      while (next < files.length) {
        final index = next++;
        try {
          final single = await AgentTransport.images([files[index]]);
          if (single.isNotEmpty) {
            encoded[index] = single.first;
          }
        } on ConfigurationException {
          // Collected in `failed` below in original order.
        }
      }
    }

    await Future.wait([for (var i = 0; i < min(concurrency, files.length); i++) worker()]);
    final images = <AgentImage>[];
    final failed = <XFile>[];
    for (var i = 0; i < files.length; i++) {
      final image = encoded[i];
      if (image != null) {
        images.add(image);
      } else {
        failed.add(files[i]);
      }
    }
    return (images: images, failed: failed);
  }

  AIToolApprover? _createApprover() {
    final userId = _agents?.backend.user?.id;
    if (userId == null || userId.isEmpty) return null;
    final signIn = _onSignIn;
    return AIToolApprover(
      identity: AIClientIdentity(userId: userId),
      decide: (call, decision) async {
        await open();
        await _transport!.decide(call, allowed: decision == AIToolApprovalDecision.allowed);
      },
      authorizer: signIn == null
          ? null
          : AIToolAuthorizer(
              connect: (_, url) => signIn('$url'),
              decline: (call) async => (await open()).declineLogin(call.id),
            ),
    );
  }

  AgentsException? _computeError() => _actionError ?? _sendError ?? _openError ?? _sessionFailure;

  void _syncDerivedState({bool forceNotify = false}) {
    if (_disposed) return;
    final mergedError = _computeError();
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
    _batchUpdate(() {
      var changed = forceNotify;
      if (_set(_isConnected, connected)) changed = true;
      if (_set(_isReconnecting, reconnecting)) changed = true;
      if (_set(_error, mergedError)) changed = true;
      if (_set(_isOffline, offline)) changed = true;
      return changed;
    });
  }

  Future<void> _doClose({List<_LifecycleHook> extraHooks = const []}) async {
    _closed = true;
    _completePendingSendWaiter();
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
      _transport?.disconnect();
      _transport = null;
      session = _session;
      _session = null;
    }

    if (!_disposed) {
      _batchUpdate(() {
        var changed = false;
        if (_set(_isOpening, false)) changed = true;
        if (_set(_isConnected, false)) changed = true;
        if (_set(_isReconnecting, false)) changed = true;
        if (_setList(_pendingApprovals, const <ToolApprovalRequest>[])) changed = true;
        if (_setList(_activeToolCalls, const <AgentToolCallUIState>[])) changed = true;
        return changed;
      });
    }

    if (session == null) return;
    await session.close().then<void>((_) {}, onError: (Object _) {});
    if (_sessionId == null && _lazy && !_used) {
      await _agents!.sessions.delete(session.id).then<void>((_) {}, onError: (Object _) {});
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
    _completePendingSendWaiter();
    if (_lazy && _sessionId == null) {
      _composer.removeListener(_onComposerChanged);
    }
    _conversation.removeListener(_onConversationChanged);
    _conversation.dispose();
    if (_ownsComposer) {
      _composer.dispose();
    }
    _approver?.dispose();
    final hooks = List<_LifecycleHook>.of(_lifecycleHooks);
    _lifecycleHooks.clear();
    for (final hook in hooks) {
      hook.onDispose?.call();
    }
    _activeSessionId.dispose();
    _isOpening.dispose();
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
extension AISessionControllerInternal on AISessionController {
  /// Whether this session controller was created via [AISessionController.preview].
  bool get isPreview => _isPreview;

  /// Whether [AISessionController.dispose] has already been called.
  bool get isDisposed => _disposed;

  /// Opens the session, verifies it has not been closed, and marks a lazy session as used.
  Future<AgentSession> openAndMarkUsed() async {
    final session = await open();
    _checkNotClosed();
    _markUsed(session.id);
    return session;
  }

  /// Registers optional [onBeforeClose] and [onDispose] hooks on this session controller.
  ///
  /// Returns an idempotent callback that unregisters the hooks.
  VoidCallback attachLifecycleHooks({
    Future<void> Function()? onBeforeClose,
    VoidCallback? onDispose,
  }) {
    final hook = (onBeforeClose: onBeforeClose, onDispose: onDispose);
    _lifecycleHooks.add(hook);
    return () => _lifecycleHooks.remove(hook);
  }
}

final class _DeferredAgentTransport with AIConversationTransport<AgentMessage> {
  _DeferredAgentTransport(this._controller);

  final AISessionController _controller;
  AIConversationFeed<AgentMessage>? _feed;
  AgentTransport? _delegate;

  void attach(AgentTransport transport) {
    _delegate?.disconnect();
    _delegate = transport;
    if (_feed case final feed?) {
      transport.connect(feed);
    }
  }

  @override
  void connect(AIConversationFeed<AgentMessage> feed) {
    _feed = feed;
    _delegate?.connect(feed);
  }

  @override
  void disconnect() {
    _feed = null;
    _delegate?.disconnect();
    _delegate = null;
  }

  @override
  Future<void> send(AIConversationRequest<AgentMessage> request) {
    final waiter = _controller._pendingSendWaiter;
    _controller._pendingSendWaiter = null;
    return _performSend(request).whenComplete(() {
      if (waiter != null && !waiter.isCompleted) waiter.complete();
    });
  }

  Future<void> _performSend(AIConversationRequest<AgentMessage> request) async {
    _controller._checkNotClosed();
    _controller
      .._actionError = null
      .._sendError = null
      .._syncDerivedState();
    final stops = _controller._stops;
    try {
      final session = await _controller.open();
      _controller._checkNotStopped(stops, request);

      final encoded = await _controller._encodePhotos(request.attachments);
      _controller._checkNotStopped(stops, request);

      if (encoded.failed.isNotEmpty) {
        _controller._restoreDraft(request, without: encoded.failed);
        final names = encoded.failed
            .map(
              (file) => file.name.isNotEmpty
                  ? file.name
                  : (file.path.isNotEmpty ? file.path : 'attachment'),
            )
            .join(', ');
        _controller
          .._actionError = ConfigurationException(
            'Could not read $names as a photo. Send again without it.',
          )
          .._syncDerivedState();
        throw const AIConversationCancelledException();
      }

      _controller._markUsed(session.id);
      final reqOptions = _controller._requestBuilder?.call(request);
      await session.responses.create(
        request.text,
        images: encoded.images,
        audio: reqOptions?.audio,
        maxOutputTokens: reqOptions?.maxOutputTokens,
        reasoningEffort: reqOptions?.reasoningEffort,
        uiAction: reqOptions?.uiAction,
      );
      if (stops != _controller._stops) {
        await stop();
      }
    } on AIConversationCancelledException {
      rethrow;
    } on Object catch (error) {
      if (!_controller._closed && !_controller._disposed) {
        _controller
          .._sendError = AgentsException.reporting(error)
          .._syncDerivedState();
      }
      rethrow;
    }
  }

  @override
  Future<void> stop() async {
    _controller._stops += 1;
    final session = _controller._session;
    if (session == null || !session.isWatched) return;
    try {
      session.interrupt();
    } on SocketClosedException {
      // Nothing is answering: the reply in flight stopped with the socket.
    } on StateError {
      // Session not started or already closed.
    }
  }

  @override
  Future<void> loadOlderMessages() async => _delegate?.loadOlderMessages();

  @override
  Future<void> rate(AgentMessage reply, AIMessageRating? rating) async {
    if (_delegate case final delegate?) {
      await delegate.rate(reply, rating);
      return;
    }
    await _controller._onRate?.call(reply, rating);
  }
}

final class _PreviewAgentTransport with AIConversationTransport<AgentMessage> {
  _PreviewAgentTransport(
    this._controller, {
    required List<AgentMessage> messages,
    required this._onSend,
  }) : _messages = List<AgentMessage>.of(messages);

  final AISessionController _controller;
  final List<AgentMessage> _messages;
  final Future<String> Function(String text)? _onSend;
  AIConversationFeed<AgentMessage>? _feed;
  int _nextId = 0;

  @override
  void connect(AIConversationFeed<AgentMessage> feed) {
    _feed = feed;
    feed
      ..updateMessages(List<AgentMessage>.unmodifiable(_messages))
      ..updateHasOlderMessages(false);
  }

  @override
  void disconnect() {
    _feed = null;
  }

  @override
  Future<void> send(AIConversationRequest<AgentMessage> request) {
    final waiter = _controller._pendingSendWaiter;
    _controller._pendingSendWaiter = null;
    return _performSend(request).whenComplete(() {
      if (waiter != null && !waiter.isCompleted) waiter.complete();
    });
  }

  Future<void> _performSend(AIConversationRequest<AgentMessage> request) async {
    _controller._checkNotClosed();
    _controller
      .._actionError = null
      .._sendError = null
      .._syncDerivedState();
    final stops = _controller._stops;
    final userId = request.messageId.isNotEmpty ? request.messageId : _allocateId('preview-user');
    if (!_messages.any((message) => message.id == userId)) {
      _messages.add(_buildPreviewMessage(id: userId, isAgent: false, text: request.text));
    }
    _feed?.updateMessages(List<AgentMessage>.unmodifiable(_messages));

    final respond = _onSend;
    if (respond == null) {
      _feed?.updateActivity(null);
      throw const AIConversationCancelledException();
    }

    _feed?.updateActivity(const AIAgentActivity(state: AIAgentActivityState.thinking));
    try {
      final replyText = await respond(request.text);
      if (_controller._closed || _controller._disposed || stops != _controller._stops) {
        _feed?.updateActivity(null);
        throw const AIConversationCancelledException();
      }
      _messages.add(
        _buildPreviewMessage(id: _allocateId('preview-assistant'), isAgent: true, text: replyText),
      );
      _feed
        ?..updateActivity(null)
        ..updateMessages(List<AgentMessage>.unmodifiable(_messages));
    } on AIConversationCancelledException {
      rethrow;
    } on Object catch (error) {
      _feed?.updateActivity(null);
      if (!_controller._closed && !_controller._disposed) {
        _controller
          .._sendError = AgentsException.reporting(error)
          .._syncDerivedState();
      }
      rethrow;
    }
  }

  @override
  Future<void> stop() async {
    _controller._stops += 1;
    _feed?.updateActivity(null);
  }

  String _allocateId(String prefix) {
    late String candidate;
    do {
      candidate = '$prefix-${++_nextId}';
    } while (_messages.any((message) => message.id == candidate));
    return candidate;
  }
}

AgentMessage _buildPreviewMessage({
  required String id,
  required bool isAgent,
  required String text,
}) {
  final turn = Turn(
    id: id,
    speaker: isAgent ? Speaker.agent : const ParticipantSpeaker(),
    text: text,
    at: DateTime.now(),
    isDone: true,
  );
  final turnMessage = TurnMessage.messages(
    Conversation(turns: [turn]),
    userId: '',
    isConnected: false,
  ).single;
  return AgentMessage.fromTurn(turnMessage);
}

AgentToolCallUIStatus _mapToolCallStatus(
  ToolCallState call, {
  required Set<String> pendingApprovalIds,
}) {
  if (!call.status.isFinished && pendingApprovalIds.contains(call.id)) {
    return AgentToolCallUIStatus.awaitingApproval;
  }
  return switch (call.status) {
    ToolCallStatus.inProgress => AgentToolCallUIStatus.running,
    ToolCallStatus.waiting => AgentToolCallUIStatus.awaitingApproval,
    ToolCallStatus.success => AgentToolCallUIStatus.completed,
    ToolCallStatus.failed => AgentToolCallUIStatus.failed,
    ToolCallStatus.cancelled => AgentToolCallUIStatus.cancelled,
    final raw when raw == 'awaiting_approval' => AgentToolCallUIStatus.awaitingApproval,
    final raw when raw == 'awaiting_authorization' || raw == 'awaiting_auth' =>
      AgentToolCallUIStatus.awaitingAuthorization,
    _ => AgentToolCallUIStatus.running,
  };
}
