import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_chat_flutter_ai_a2ui/stream_chat_flutter_ai_a2ui.dart';
import 'package:stream_chat_flutter_ai_openui/stream_chat_flutter_ai_openui.dart';

import 'assistant.dart';
import 'device_tools.dart';
import 'trip_components.dart';

/// Where an [AgentChat] gets its session and its transport, and drops a session it did not use.
///
/// The app's own are the router's, through [Assistant].
class AgentSessions {
  /// Creates the app's own.
  const AgentSessions();

  /// Carries on the conversation [sessionId], or starts a session for a new one.
  ///
  /// One carried on comes back before its socket opens, which [AgentSession.start] does: the
  /// router carries an ended conversation on first, which takes seconds, and its channel is
  /// read meanwhile.
  Future<AgentSession> start(String? sessionId) => sessionId != null
      ? Assistant.agents.sessions.attach(sessionId, tools: Assistant.tools, start: false)
      : Assistant.agents
            .agent(Assistant.agentName)
            .chat(SessionOptions(tools: Assistant.tools, returnUrl: Assistant.returnUrl));

  /// The transport of [session]'s conversation, its channel watched and followed.
  Future<AgentTransport> transport(AgentSession session) => AgentTransport.open(session);

  /// The channel [transport] watched for [session].
  Future<stream.Channel> channel(AgentSession session) => session.chat();

  /// Deletes the conversation [sessionId].
  Future<void> delete(String sessionId) => Assistant.sessions.delete(sessionId);
}

/// How Stream's [AIConversation] reaches Juno: the session that answers the conversation, and
/// the channel the router keeps it in.
///
/// The router writes everything here. Asking goes through the session, which records the
/// question in the channel and answers it there: the reply's text, and its steps (each round
/// of reasoning and each tool call) as attachments. The session's socket is what runs this
/// phone's tools and carries the person's answers to the ones that ask first, on a call too.
///
/// A new conversation has no session until it is first written or talked to, which opens one.
/// The router keeps a conversation in Chat and cannot rewind it, so a reply is not written
/// again and a message is not edited: asking for either asks the question again.
class AgentChat with AIConversationTransport<AgentMessage> {
  /// Creates the chat of the conversation [sessionId], or of a new one when it is null.
  ///
  /// A question that could not be asked goes back to [composer], the conversation's own.
  AgentChat(this.sessionId, {this._sessions = const AgentSessions(), this._composer});

  /// The conversation to carry on, or null for a new one.
  final String? sessionId;

  final AgentSessions _sessions;
  final ChatComposerController? _composer;

  /// The session, once the conversation has one.
  AgentSession? get session => _session;
  AgentSession? _session;

  /// Whether a carried-on conversation's messages are still being read.
  ///
  /// The screen waits on it rather than greeting a new conversation. It turns false once the
  /// messages are shown, or once they could not be read.
  ValueListenable<bool> get isReading => _isReading;
  late final _isReading = ValueNotifier(sessionId != null);

  /// The session once something was asked in it or said on its call, which a new conversation
  /// joins the list with. Null until then.
  ValueListenable<String?> get usedSessionId => _usedSessionId;
  final _usedSessionId = ValueNotifier<String?>(null);

  /// Why the session's socket stopped for good, or null: the router refused it back, such as
  /// for a session that is gone, after which the tools and the questions they ask stop until
  /// the conversation is opened again. A socket that only dropped, such as when the phone
  /// changed networks, is opened again by the session, and is not this.
  ///
  /// A reply the agent could not write is the conversation's error instead.
  ValueListenable<String?> get sessionFailure => _sessionFailure;
  final _sessionFailure = ValueNotifier<String?>(null);

  /// Why something could not be asked besides what the conversation says of its own
  /// requests, or null: telling the agent what the person did in a reply's UI failed, or a
  /// photo did not read. Null again once something is next asked.
  ValueListenable<String?> get failure => _failure;
  final _failure = ValueNotifier<String?>(null);

  /// The tables each seat selector shown in this conversation offers, by the reply it is in, in
  /// the order the cards were first shown: the same card shown again is the same offer. A reply
  /// here is never deleted or written again, so neither is its offer.
  final _offers = <String, List<DiningTableItem>>{};

  /// The bookings made from the seat selectors, by the offer each was made from.
  ValueListenable<Map<String, Reservation>> get reservations => _reservations;
  final _reservations = ValueNotifier<Map<String, Reservation>>(const {});

  /// The changes of the session's `reserve_table`, one at a time, which a question and a card's
  /// action wait for, so the reply they ask for has the tool when there is a table to book.
  Future<void> _tools = Future.value();

  /// Whether the session has `reserve_table`.
  var _reserving = false;

  /// The composer option that asks for more reasoning.
  static const thinkHarder = 'think_harder';

  /// Shows the UI the agent writes for some replies, such as an interactive trip plan, with the
  /// phone's own components, and sends what the person does in it back.
  late final ui = AIUIHost(
    components: TripComponents.all,
    renderers: [
      A2UIRenderer(onError: (error, _) => debugPrint('A2UI: $error')),
      OpenUIRenderer(onError: (error, _) => debugPrint('OpenUI: $error')),
    ],
    send: _answer,
  );

  AIConversationFeed<AgentMessage>? _feed;

  /// What shows the conversation, once its session is open.
  AgentTransport? _transport;

  /// The channel [_transport] follows, which says whether a reply is still being written.
  stream.Channel? _channel;
  final _subscriptions = <StreamSubscription<Object?>>[];
  final _channelSubscriptions = <StreamSubscription<Object?>>[];

  /// The session being opened, so asking while it opens waits for it rather than opening a
  /// second one.
  Future<AgentSession>? _opening;

  /// Whether the latest reply failed, until the next one starts. The session goes on saying
  /// the agent responds, since nothing ends a reply that failed, which would hide the failure.
  var _unanswered = false;

  /// Callers of [_answer] waiting for the reply on its way to end.
  final _idleWaiters = <Completer<void>>[];

  /// How many times [stop] was called, so a question still on its way to the router can tell
  /// it was stopped meanwhile.
  var _stops = 0;

  /// Whether [close] was called, after which nothing opens, is marked used or is asked, and an
  /// answer still on its way changes nothing.
  var _closed = false;

  /// Whether the conversation can be asked something: a new one at once, and one carried on
  /// once its session is open and the conversation was told what was said in it.
  ///
  /// Asked before then, the conversation would take the last reply of what was said for the
  /// answer, and stop waiting for the real one.
  bool get takesQuestions => !_closed && (sessionId == null || _session != null);

  @override
  void connect(AIConversationFeed<AgentMessage> feed) {
    _feed = feed;
    _transport?.connect(feed);
  }

  @override
  void disconnect() {
    _feed = null;
    _transport?.disconnect();
  }

  /// The conversation's session, opened the first time it is asked for: the one it carries on,
  /// or a new one for a new conversation.
  ///
  /// Throws an [AIConversationCancelledException] once the chat is closed.
  Future<AgentSession> open() async {
    _checkNotClosed();
    if (_session case final session?) return session;
    return _opening ??= _start().whenComplete(() => _opening = null);
  }

  /// The session, open and written or talked to.
  ///
  /// Throws an [AIConversationCancelledException] when the chat was closed before it opened:
  /// nobody is told of the session any more, so [close] treats it as one never used.
  Future<AgentSession> use() async {
    final session = await open();
    _checkNotClosed();
    _usedSessionId.value = session.id;
    return session;
  }

  void _checkNotClosed() {
    if (_closed) throw const AIConversationCancelledException();
  }

  /// Carries on the conversation's session, or starts one for a new conversation, and opens
  /// its channel.
  ///
  /// A carried-on conversation shows from its channel while its socket opens. If the socket
  /// cannot open, the messages stay shown, the session is left running, and opening again
  /// attaches again.
  Future<AgentSession> _start() async {
    try {
      final session = await _sessions.start(sessionId);
      // `ignore` keeps a refusal before the channel is read from going uncaught; awaited below.
      final watching = sessionId != null ? (session.start()..ignore()) : null;
      AgentTransport? opened;
      final AgentTransport transport;
      final stream.Channel channel;
      // An open whose socket failed before left its transport following the channel, which this
      // one reads again: let go of it first.
      _transport?.disconnect();
      _transport = null;
      try {
        transport = opened = await _sessions.transport(session);
        channel = await _sessions.channel(session);
      } on Object {
        // A session that opened but whose channel did not is let go of, and a new one deleted,
        // so asking again does not leave another socket open and another conversation listed.
        // Its transport, if it opened, stops following the channel and lets go of it.
        opened?.disconnect();
        unawaited(_discard(session));
        rethrow;
      }
      _transport = transport;
      _channel = channel;
      if (_feed case final feed?) transport.connect(feed);
      _read(channel);
      _isReading.value = false;
      await watching;
      _follow(session);
      _session = session;
      // A card shown while the socket opened brings its tool now.
      _updateTool();
      return session;
    } finally {
      // Also when it could not be opened, so the screen says why rather than waiting.
      _isReading.value = false;
    }
  }

  Future<void> _discard(AgentSession session) async {
    try {
      await session.close();
    } on Object catch (error) {
      debugPrint('Closing the session failed: $error');
    }
    if (sessionId != null) return;
    try {
      await _sessions.delete(session.id);
    } on Object {
      // Left in the list, where the person can delete it.
    }
  }

  /// Follows what arrives in [channel], from the moment it is read: also while the socket
  /// opens, and after it could not. Reading it again, as opening again does, follows it once.
  void _read(stream.Channel channel) {
    for (final subscription in _channelSubscriptions) {
      unawaited(subscription.cancel());
    }
    _channelSubscriptions
      ..clear()
      ..add(channel.state!.messagesStream.listen((_) => _checkIdle()));
  }

  void _follow(AgentSession session) {
    _subscriptions
      ..add(session.conversation.stream.listen((_) => _sessionChanged(session)))
      ..add(session.failure.stream.listen((_) => _sessionChanged(session)))
      // A reply that fails ends with nothing written in the channel: only the socket says so.
      ..add(
        session.events().listen(
          (event) => _report(event, session),
          onError: (Object error) => debugPrint('Reading the session failed: $error'),
        ),
      );
    _sessionChanged(session);
  }

  /// Says why the session's socket stopped, and lets go of what waits for a reply that ended.
  void _sessionChanged(AgentSession session) {
    _sessionFailure.value = session.failure.value?.message;
    _checkIdle();
  }

  /// Whether the latest reply failed, until the next one starts: the model, or the
  /// speech-to-speech model on a call, could not write it.
  void _report(AgentEvent event, AgentSession session) {
    if (event.kind == AgentEventKind.error && const {'llm', 'sts'}.contains(event['context'])) {
      _unanswered = true;
      _checkIdle();
    } else if (event.kind == AgentEventKind.responding) {
      _unanswered = false;
      _sessionChanged(session);
    }
  }

  /// The reasoning effort to ask with for the composer option the person picked, or null.
  static String? reasoningEffortOf(ChatOption? option) => option?.id == thinkHarder ? 'high' : null;

  /// Asks, with the photos the composer holds and, for Think harder, more time to reason.
  ///
  /// Throws when it could not be asked, which the conversation shows with a way to try again.
  /// A question with a photo that does not read, or one stopped before the router had it, is
  /// not asked: it goes back to the composer, without that photo, and the conversation
  /// forgets it.
  @override
  Future<void> send(AIConversationRequest<AgentMessage> request) async {
    _checkNotClosed();
    _failure.value = null;
    final stops = _stops;
    final session = await open();
    _checkNotStopped(stops, request);
    // One at a time, so every photo that does not read goes back out of the question.
    final images = <AgentImage>[];
    final unread = <XFile>[];
    for (final file in request.attachments) {
      try {
        images.addAll(await AgentTransport.images([file]));
      } on ConfigurationException {
        unread.add(file);
      }
    }
    if (unread.isNotEmpty) {
      _checkNotClosed();
      _restore(request, without: unread);
      _failure.value =
          'Could not read ${unread.map((file) => file.name).join(', ')} as a photo. '
          'Send again without it.';
      throw const AIConversationCancelledException();
    }
    // A card's tool still being added is waited for, so the reply can call it.
    await _tools;
    _checkNotStopped(stops, request);
    // Only now, so a new conversation whose first question was never asked is not listed.
    _usedSessionId.value = session.id;
    await session.responses.create(
      request.text,
      images: images,
      reasoningEffort: reasoningEffortOf(request.chatOption),
    );
    // Stopped while the router took the question: its reply starts only now, so stop it.
    if (stops != _stops) await stop();
  }

  /// Gives up on [request] when the chat was closed, or the person stopped it, since it was
  /// sent: stopped, it goes back to the composer.
  void _checkNotStopped(int stops, AIConversationRequest<AgentMessage> request) {
    _checkNotClosed();
    if (stops == _stops) return;
    _restore(request);
    throw const AIConversationCancelledException();
  }

  /// Puts a question that was not asked back in the composer, which emptied as it was sent,
  /// [without] the photos that did not read, unless something new was written there since.
  void _restore(AIConversationRequest<AgentMessage> request, {List<XFile> without = const []}) {
    final composer = _composer;
    if (composer == null || composer.hasContent) return;
    // Asking again for a reply has nothing of the person's to put back.
    if (request.kind != AIConversationRequestKind.message) return;
    composer.textEditingController.text = request.text;
    composer.addAttachments(request.attachments.where((photo) => !without.contains(photo)));
    if (request.chatOption case final option?) composer.selectChatOption(option);
  }

  /// Tells the agent what the person did in the UI of a reply, such as tapping a place on its
  /// map: their message says it in words, and carries the action for the agent.
  ///
  /// The router takes one response at a time, so an action taken while a reply is still
  /// being written waits for it to end rather than failing.
  Future<void> _answer(AIUIAction action) async {
    await _whenIdle();
    if (_closed) return;
    _failure.value = null;
    try {
      final session = await use();
      await _tools;
      if (_closed) return;
      await session.responses.create(action.label, uiAction: action.toJson());
    } on Object catch (error) {
      if (_closed) return;
      _failure.value = '$error';
      rethrow;
    }
  }

  /// Whether a reply is on its way, from the first thought to the last word.
  bool get _isAnswering {
    final state = _session?.state;
    if (!_unanswered && (state is Responding || state is Working)) return true;
    final messages = _channel?.state?.messages ?? const <stream.Message>[];
    final reply = messages.lastWhereOrNull((m) => m.extraData['ai_generated'] == true);
    return reply?.extraData['generating'] == true;
  }

  /// Completes once no reply is on its way, or this chat is closed.
  Future<void> _whenIdle() {
    if (!_isAnswering || _closed) return Future.value();
    final idle = Completer<void>();
    _idleWaiters.add(idle);
    return idle.future;
  }

  void _checkIdle() {
    if (_isAnswering && !_closed) return;
    for (final waiter in _idleWaiters) {
      waiter.complete();
    }
    _idleWaiters.clear();
  }

  /// Stops the reply in flight, and a question still on its way to the router, which is then
  /// not asked. What was written so far is kept.
  @override
  Future<void> stop() async {
    _stops++;
    try {
      _session?.interrupt();
    } on SocketClosedException {
      // Nothing is answering: the reply in flight stopped with the socket.
    }
  }

  /// Answers a tool call's question from the card that shows it.
  ///
  /// A call the router holds for the person, such as a connector's under `require_approval` or
  /// one of Juno's scheduling tools, never reaches the session's socket, and nor does one a card
  /// restored from the channel shows after the conversation was carried on or the app
  /// restarted. So the answer carries what the reply shows of the call, and the request and
  /// turn the reply was written for. Only a call the agent's own reply shows still waiting for
  /// this person is answered: one answered elsewhere is not run here, and a card another member
  /// posted never supplies the arguments.
  ///
  /// Throws a [ConfigurationException] when no loaded reply shows the call waiting and the session holds
  /// none by its id, so the card can be answered again.
  Future<void> decide(AIToolCallPart call, {required bool allowed}) async {
    await open();
    await _transport!.decide(call, allowed: allowed);
  }

  /// Offers [tables] from the seat selector of reply [offer], or its newer version, which the
  /// agent can book with `reserve_table` while a table a card offers is free and not booked.
  ///
  /// A card also offers its tables again when one is tapped, which adds the tool again if adding
  /// it failed.
  void offer(String offer, List<DiningTableItem> tables) {
    if (_closed) return;
    _offers[offer] = tables;
    _updateTool();
  }

  /// Books table [tableId] in [zone] for [when], from the newest card that offers it free and is
  /// not booked, and takes the tool back once no table is left to book. The tool's answer does
  /// not wait for that, since the router takes the tool back only once the call that booked has
  /// finished.
  ///
  /// Throws a [ToolFailure] naming the free tables when no card offers it.
  Reservation reserve(String tableId, String zone, String when) {
    if (_closed) throw const ToolFailure('The conversation has closed.');
    final booked = _reservations.value;
    bool matches(DiningTableItem table) =>
        table.id == tableId && table.zone.trim().toLowerCase() == zone.trim().toLowerCase();
    // Newest reply first: a card is not offered in the order its reply was written, as an
    // opened conversation builds its newest replies first.
    final written = [
      for (final message in _channel?.state?.messages ?? const <stream.Message>[]) message.id,
    ];
    final offered = _offers.keys.toList();
    int newer(String a, String b) {
      final byReply = written.indexOf(b).compareTo(written.indexOf(a));
      return byReply != 0 ? byReply : offered.indexOf(b).compareTo(offered.indexOf(a));
    }

    final newestFirst = _offers.entries.toList()..sort((a, b) => newer(a.key, b.key));
    for (final MapEntry(key: offer, value: tables) in newestFirst) {
      if (booked.containsKey(offer)) continue;
      final table = tables.where((table) => matches(table) && table.available).firstOrNull;
      if (table == null) continue;
      final reservation = (table: table, when: when, code: _confirmationCode());
      _reservations.value = {...booked, offer: reservation};
      _updateTool();
      return reservation;
    }
    final free = [
      for (final MapEntry(key: offer, value: tables) in _offers.entries)
        if (!booked.containsKey(offer))
          for (final table in tables)
            if (table.available) '${table.id} (${table.zone})',
    ];
    throw ToolFailure(
      free.isEmpty
          ? '$tableId in $zone is not a free table on a seat selector, and none is free.'
          : '$tableId in $zone is not a free table on a seat selector. The free ones are '
                '${free.join(', ')}.',
    );
  }

  /// Whether a card offers a table that is free and not booked.
  bool get _bookable => _offers.entries.any(
    (offer) =>
        !_reservations.value.containsKey(offer.key) && offer.value.any((table) => table.available),
  );

  /// Gives the session `reserve_table` while a table is left to book, and takes it back once
  /// none is, after the changes before it.
  void _updateTool() => _tools = _tools.then((_) => _syncTool());

  Future<void> _syncTool() async {
    final session = _session;
    final wanted = _bookable;
    if (session == null || _closed || wanted == _reserving) return;
    try {
      if (wanted) {
        await session.addTools([SeatSelectorComponent.reserveTable(reserve)]);
      } else {
        await session.removeTool(SeatSelectorComponent.reserveTableTool);
      }
      _reserving = wanted;
    } on Object catch (error) {
      // Tried again the next time a card offers its tables, such as when a table is tapped.
      if (!_closed) _failure.value = '$error';
    }
  }

  static String _confirmationCode() {
    final random = math.Random.secure();
    return [for (var i = 0; i < 6; i++) '0123456789ABCDEF'[random.nextInt(16)]].join();
  }

  /// Loads the messages before the oldest one loaded.
  @override
  Future<void> loadOlderMessages() async => _transport?.loadOlderMessages();

  /// Stops following the channel and closes the session, which ends it on the router. A new
  /// conversation's that was opened while its first message was written, and never used, is
  /// deleted, so it is not left in the list.
  ///
  /// Call [dispose] once it completes.
  Future<void> close() async {
    _closed = true;
    _checkIdle();
    if (_opening case final opening?) {
      try {
        await opening;
      } on Object {
        // Let go of already.
      }
    }
    for (final subscription in [..._subscriptions, ..._channelSubscriptions]) {
      unawaited(subscription.cancel());
    }
    // Let go of before the session closes, which can take seconds: the client keeps a watched
    // channel until it is disposed, and hands that one to the next chat on this conversation.
    _transport?.disconnect();
    _channel = null;
    final session = _session;
    if (session == null) return;
    try {
      await session.close();
    } on Object catch (error) {
      debugPrint('Closing the conversation failed: $error');
    }
    if (sessionId != null || _usedSessionId.value != null) return;
    // Tried whether or not the close went through.
    try {
      await _sessions.delete(session.id);
    } on Object {
      // Left in the list, where the person can delete it.
    }
  }

  /// Releases what the chat holds, once [close] has completed.
  void dispose() {
    ui.dispose();
    _reservations.dispose();
    _usedSessionId.dispose();
    _isReading.dispose();
    _sessionFailure.dispose();
    _failure.dispose();
  }
}

/// Makes [chat] the conversation the cards below it are shown in, which a card that brings its
/// own tool, such as the seat selector, gives it to.
class AgentChatScope extends InheritedWidget {
  const AgentChatScope({super.key, required this.chat, required super.child});

  final AgentChat chat;

  /// The conversation above [context], or null where a card is shown outside one.
  static AgentChat? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<AgentChatScope>()?.chat;

  @override
  bool updateShouldNotify(AgentChatScope oldWidget) => oldWidget.chat != chat;
}

extension on List<stream.Message> {
  stream.Message? lastWhereOrNull(bool Function(stream.Message) test) {
    for (var i = length - 1; i >= 0; i--) {
      if (test(this[i])) return this[i];
    }
    return null;
  }
}
