import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart' as genui_ai;
import 'package:stream_chat_flutter_ai_a2ui/stream_chat_flutter_ai_a2ui.dart';
import 'package:stream_chat_flutter_ai_openui/stream_chat_flutter_ai_openui.dart';

import 'assistant.dart';
import 'device_tools.dart';
import 'sign_in.dart';
import 'trip_components.dart';

/// Juno's conversation state: wraps [AgentSessionController] with Juno's [TripComponents] UI host,
/// `Think harder` reasoning option, connector sign-in, and dynamic `reserve_table` seat-selector
/// tool lifecycle.
class AgentChat {
  /// Creates Juno's conversation wrapper for [sessionId], or a lazy new conversation when null.
  AgentChat(
    String? sessionId, {
    StreamAgents? agents,
    String? agent = Assistant.agentName,
    SessionOptions? options,
    MessageComposerController? composer,
    Future<bool> Function(String url)? onSignIn,
    ValueChanged<String>? onSessionStarted,
    bool? autoOpen,
  }) {
    controller = AgentSessionController(
      agents: agents ?? Assistant.agents,
      agent: agent,
      sessionId: sessionId,
      options: options ?? SessionOptions(tools: Assistant.tools, returnUrl: Assistant.returnUrl),
      lazy: sessionId == null,
      autoOpen: autoOpen,
      composer: composer,
      onSignIn: onSignIn ?? _signIn,
      requestBuilder: requestOptionsFor,
      onSessionStarted: onSessionStarted,
    );
    controller.addListener(_onControllerChanged);
    _boundSession = controller.session;
  }

  /// The composer option that asks for more reasoning.
  static const thinkHarder = 'think_harder';

  /// The reasoning effort to ask with for the composer option the person picked, or null.
  static String? reasoningEffortOf(ChatOption? option) => option?.id == thinkHarder ? 'high' : null;

  /// Per-request options forwarded to [AgentSessionController] from the composer's selected option.
  static AgentRequestOptions requestOptionsFor(AIRequestContext request) =>
      AgentRequestOptions(reasoningEffort: reasoningEffortOf(request.chatOption));

  static Future<bool> _signIn(String url) => SignIn.open(Uri.parse(url));

  /// The SDK session controller managing messages, composer, tool approvals, and voice handoff.
  late final AgentSessionController controller;

  genui_ai.AIUIHost? _ui;

  /// Shows the UI the agent writes for some replies, such as an interactive trip plan, with the
  /// phone's own components, and sends what the person does in it back.
  genui_ai.AIUIHost get ui => _ui ??= genui_ai.AIUIHost(
    components: TripComponents.all,
    renderers: [
      A2UIRenderer(onError: (error, _) => debugPrint('A2UI: $error')),
      OpenUIRenderer(onError: (error, _) => debugPrint('OpenUI: $error')),
    ],
    send: _sendGenUIAction,
  );

  /// Format-agnostic [AIUIBuilder] bridging [AIUIDocument]s from `stream_agents_ui` into the
  /// OpenUI/A2UI [ui] host without symbol collisions.
  Widget? buildUI(
    BuildContext context,
    AIUIDocument document,
    String messageId,
    Future<void> Function(AIUIAction action) _,
  ) {
    final adapted = genui_ai.AIUIDocument.fromCustomData({
      'ai_ui': {
        'v': 1,
        'format': document.format,
        if (document.version != null) 'version': document.version,
        'status': document.isStreaming ? 'streaming' : 'complete',
        'content': document.content,
      },
    });
    if (adapted == null) return null;
    ui.receive([_GenUIBridgeMessage(id: messageId, uiDocument: adapted)]);
    return genui_ai.AIUIView(host: ui, document: adapted, messageId: messageId);
  }

  /// Convenience accessors delegating to [controller].
  ValueListenable<List<AIMessage>> get messages => controller.messages;
  MessageComposerController get composer => controller.composer;
  VoiceController get voice => controller.voice;
  AgentSession? get session => controller.session;

  /// The tables each seat selector shown in this conversation offers, by the reply it is in.
  final _offers = <String, List<DiningTableItem>>{};

  /// The bookings made from the seat selectors, by the offer each was made from.
  ValueListenable<Map<String, Reservation>> get reservations => _reservations;
  final _reservations = ValueNotifier<Map<String, Reservation>>(const {});

  /// Why adding or removing the dynamic `reserve_table` tool failed, or null.
  ValueListenable<String?> get toolFailure => _toolFailure;
  final _toolFailure = ValueNotifier<String?>(null);

  /// Serializes `reserve_table` tool changes so card actions wait until the tool is registered.
  Future<void> _tools = Future.value();
  AgentSession? _boundSession;
  var _reserving = false;
  var _closed = false;

  void _onControllerChanged() {
    if (_closed) return;
    final current = controller.session;
    if (identical(current, _boundSession)) return;
    _boundSession = current;
    _reserving = false;
    if (current != null) _updateTool();
  }

  Future<void> _sendGenUIAction(genui_ai.AIUIAction action) => sendUIAction(
    AIUIAction(
      messageId: action.messageId,
      format: AIUIFormat(action.format),
      name: action.name,
      label: action.label,
      payload: action.payload,
    ),
  );

  /// Sends a generated UI [action] once any pending `reserve_table` tool registration settles.
  Future<void> sendUIAction(AIUIAction action) async {
    await _tools;
    if (_closed) return;
    await controller.sendUIAction(action);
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
  /// not booked, and takes the tool back once no table is left to book.
  ///
  /// Throws a [ToolFailure] naming the free tables when no card offers it.
  Reservation reserve(String tableId, String zone, String when) {
    if (_closed) throw const ToolFailure('The conversation has closed.');
    final booked = _reservations.value;
    bool matches(DiningTableItem table) =>
        table.id == tableId && table.zone.trim().toLowerCase() == zone.trim().toLowerCase();
    // Newest reply first: a card is not offered in the order its reply was written, as an
    // opened conversation builds its newest replies first.
    final written = [for (final message in controller.messages.value) message.id];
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

  bool get _bookable => _offers.entries.any(
    (offer) =>
        !_reservations.value.containsKey(offer.key) && offer.value.any((table) => table.available),
  );

  void _updateTool() => _tools = _tools.then((_) => _syncTool());

  Future<void> _syncTool() async {
    final session = controller.session;
    final wanted = _bookable;
    if (session == null || _closed || wanted == _reserving) return;
    _toolFailure.value = null;
    try {
      if (wanted) {
        await session.addTools([SeatSelectorComponent.reserveTable(reserve)]);
      } else {
        await session.removeTool(SeatSelectorComponent.reserveTableTool);
      }
      _reserving = wanted;
    } on Object catch (error) {
      // Tried again the next time a card offers its tables, such as when a table is tapped.
      if (!_closed) _toolFailure.value = '$error';
    }
  }

  static String _confirmationCode() {
    final random = math.Random.secure();
    return [for (var i = 0; i < 6; i++) '0123456789ABCDEF'[random.nextInt(16)]].join();
  }

  /// Closes the underlying [AgentSessionController] (deleting an unused lazy session if needed).
  Future<void> close() async {
    _closed = true;
    await controller.close();
  }

  /// Releases all resources held by this conversation wrapper.
  void dispose() {
    _closed = true;
    controller.removeListener(_onControllerChanged);
    controller.dispose();
    _ui?.dispose();
    _reservations.dispose();
    _toolFailure.dispose();
  }
}

class _GenUIBridgeMessage with genui_ai.AIMessage {
  _GenUIBridgeMessage({required this.id, required this.uiDocument});

  @override
  final String id;

  @override
  final genui_ai.AIUIDocument uiDocument;

  @override
  genui_ai.AIMessageRole get role => genui_ai.AIMessageRole.assistant;

  @override
  String get text => '';

  @override
  bool get isGenerating => uiDocument.isStreaming;

  @override
  List<genui_ai.AIMessagePart> get parts => const [];

  @override
  List<genui_ai.AIMessageAttachment> get attachments => const [];

  @override
  String? reasoningText(genui_ai.AIReasoningPart step) => null;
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
