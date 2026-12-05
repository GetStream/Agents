// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:convert';
import 'dart:math';

import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_agents_core/stream_agents_core.dart';

const _kind = 'chat';

/// The furthest offset a window of thinking is read at: past any round a model writes.
const _furthest = 0x7fffffff;

/// The app's own Stream Chat client.
extension ChatClients on StreamAgents {
  /// Hands over the app's own Stream Chat client, so every conversation opens on it.
  ///
  /// It is kept whoever [setUser] names next. Connecting it, as the user [setUser] names, stays
  /// the app's job, and [disconnect] leaves it alone.
  void useChat(stream.StreamChatClient client) => backend.give(_kind, client);
}

/// The Stream Chat channel a conversation is kept in.
extension SessionChat on AgentSession {
  /// The channel this conversation is kept in, not yet watched.
  ///
  /// It opens on the client handed over with `useChat`, or else on one built here and
  /// connected with the agents' key, user and token, which every session then shares. A text
  /// or voice session keeps one unless it is incognito. Asking an incognito one throws a
  /// [ConfigurationException]. So does building a client here with no key or no user set, and a
  /// built client disconnected while it opens, by signing out, another user or
  /// [StreamAgents.disconnect]. A client handed over needs no key, but one connected as somebody
  /// other than the user `setUser` named, or still connected once no user is set, throws it too,
  /// since the conversation is not theirs.
  Future<stream.Channel> chat() async {
    final cid = session.conversationId;
    final colon = cid.indexOf(':');
    if (colon <= 0 || colon == cid.length - 1) {
      throw const ConfigurationException(
        'this session keeps no transcript, so there is no channel to read: an incognito '
        'session never has one',
      );
    }
    final client = await backend.shared<stream.StreamChatClient>(
      _kind,
      open: (credentials) => _connect(backend, credentials),
      disconnect: (client) => client.dispose(),
    );
    if (client.state.currentUser?.id case final connected?) {
      backend.checkConnectedAs('chat', connected, 'conversation');
    }
    return client.channel(cid.substring(0, colon), id: cid.substring(colon + 1));
  }

  /// Tool call [toolCallId] as the newest reply the agent wrote among [messages] shows it
  /// waiting for this person, ready for [AgentSession.decideShown], or null when none does.
  ///
  /// Only a message whose author is the session's agent, [Session.agentId], counts, and only an
  /// `ai_tool_call` step still `awaiting_approval` that asks the user [Backend.user] is, or
  /// nobody in particular. Anybody in the channel can post a message carrying a tool call step,
  /// so the name and arguments an allowed call runs with are read from the agent's own reply,
  /// never from whichever card was tapped. Null too for a step that names no tool, and when
  /// the session names no agent or the backend no user.
  ///
  /// [messages] are the channel's, oldest first, as Stream Chat keeps them.
  ShownToolCall? shownToolCall(List<stream.Message> messages, String toolCallId) {
    final agentId = session.agentId;
    final userId = backend.user?.id;
    if (agentId.isEmpty || userId == null) {
      return null;
    }
    for (final message in messages.reversed) {
      if (message.user?.id != agentId) {
        continue;
      }
      for (final attachment in message.attachments) {
        // Stream Chat lifts a step's `id` out of the attachment's custom data.
        final step = {'id': attachment.id, ...attachment.extraData};
        if (attachment.rawType != 'ai_tool_call' ||
            step['id'] != toolCallId ||
            step['status'] != 'awaiting_approval') {
          continue;
        }
        if (step['target_user_id'] case final String target
            when target.isNotEmpty && target != userId) {
          continue;
        }
        // A step that names no tool is no call to answer.
        final name = step['name'];
        if (name is! String || name.isEmpty) {
          continue;
        }
        final runtime = message.extraData['support_runtime'];
        return ShownToolCall(
          id: toolCallId,
          name: name,
          writtenBy: agentId,
          targetUserId: switch (step['target_user_id']) {
            final String target => target,
            _ => '',
          },
          // Kept as JSON on the step, and left off one too long to show.
          arguments: switch (step['arguments']) {
            final Map<String, Object?> value => jsonEncode(value),
            final List<Object?> value => jsonEncode(value),
            _ => null,
          },
          requestId: switch (runtime) {
            {'command_id': final String id} => id,
            _ => '',
          },
          turnId: switch (runtime) {
            {'turn_id': final String id} => id,
            _ => '',
          },
        );
      }
    }
    return null;
  }
}

/// A reply's thinking, put back together from its live updates.
///
/// The router stores only the opening of each round of reasoning, as its step's `preview`.
/// The whole of it reaches people watching the reply live: each update carries the next
/// window of the round being streamed, in the message's `reasoning` field. [read] every update
/// into one of these, from the client's `message.updated` events rather than the channel's
/// message list, which can fold several updates into one, and show a step by its reply and its
/// id, as `reasoning[(message: message.id, step: step.id)]`: every reply numbers its steps
/// from `r1`.
final class LiveReasoning {
  final _steps = <({String message, String step}), ({StringBuffer buffer, int end})>{};
  final _revisions = <String, int>{};

  /// The thinking of reasoning step `step` of reply `message` so far, or null before any of it
  /// arrived.
  String? operator [](({String message, String step}) key) => _steps[key]?.buffer.toString();

  /// How many times new thinking has been appended to any step of [messageId].
  ///
  /// Starts at 0 and increases whenever [read] appends fresh text to [messageId], so caches and
  /// equality checks can tell when a reply's live reasoning grew even if its channel message did
  /// not change.
  int revisionOf(String messageId) => _revisions[messageId] ?? 0;

  /// Reads the window a live update carries, if it carries one.
  ///
  /// Any member of the channel can write their own message's extra data, so a window at an
  /// offset no thinking could reach, one that is not a whole number from 0 up, is ignored.
  void read(stream.Message message) {
    if (message.extraData['reasoning'] case {
      'id': final String id,
      'offset': final num offset,
      'text': final String text,
    } when offset.isFinite && offset == offset.truncate() && offset >= 0 && offset <= _furthest) {
      _add(text, offset.toInt(), (message: message.id, step: id));
    }
  }

  /// Adds what [text], which starts [offset] code points into the thinking of the step [key]
  /// names, has that is not held yet. A window that repeats recent thinking, for somebody who
  /// joined midway, overlaps what is held; one that starts past it means updates were missed,
  /// and is kept after a paragraph break rather than run on.
  void _add(String text, int offset, ({String message, String step}) key) {
    final held = _steps[key];
    final heldEnd = held?.end ?? 0;
    final length = text.length;
    // Every rune is at least one UTF-16 code unit, so an empty window or one that cannot reach
    // past [heldEnd] carries nothing new.
    if (length == 0 || offset + length <= heldEnd) {
      return;
    }
    final heldRunes = max(0, heldEnd - offset);
    var runes = 0;
    var fresh = length;
    for (var i = 0; i < length; runes++) {
      if (runes == heldRunes) {
        fresh = i;
      }
      final cu = text.codeUnitAt(i);
      if ((cu & 0xFC00) == 0xD800 &&
          i + 1 < length &&
          (text.codeUnitAt(i + 1) & 0xFC00) == 0xDC00) {
        i += 2;
      } else {
        i += 1;
      }
    }
    final end = offset + runes;
    if (fresh >= length || end <= heldEnd) {
      return;
    }
    final buffer = held?.buffer ?? StringBuffer();
    if (offset > heldEnd && buffer.isNotEmpty) {
      buffer.write('\n\n');
    }
    buffer.write(fresh == 0 ? text : text.substring(fresh));
    _steps[key] = (buffer: buffer, end: end);
    _revisions[key.message] = (_revisions[key.message] ?? 0) + 1;
  }
}

/// A reply's interactive UI, shown as the session's socket streams it rather than as its message
/// in Stream Chat catches up.
///
/// The router sends a turn's UI on the session's socket the moment the model writes it
/// (`ui_delta`, then `ui_completed`), and writes it on the reply's message, as `ai_ui`, on a
/// slower tick of its own. Fold the session's conversation in with [observe] as it changes, and
/// read each reply's custom data through [overlay]: a reply Chat is still writing, whose own
/// `ai_ui` is not complete yet, shows the socket's, until the message settles and takes over.
final class LiveUI {
  final _byTurn = <String, TurnUI>{};
  TurnUI? _latest;
  final _cache = Expando<({TurnUI ui, Map<String, Object?> custom})>();

  /// The UI the socket streamed for agent turn [turnId], or null.
  TurnUI? operator [](String turnId) => _byTurn[turnId];

  /// The UI of the turn the agent is on: the conversation's newest turn's, when it is the
  /// agent's.
  ///
  /// Null once the person asks again, and while the agent's new turn has no UI yet, so a new
  /// reply never shows the card of the one before it.
  TurnUI? get latest => _latest;

  /// Folds [conversation]'s turns in and reports whether what it overlays changed.
  ///
  /// The person's question and the agent's new turn clear [latest], so a new reply never shows
  /// the card of the one before it. A turn whose UI went, as a refused reply's does or a patch's
  /// with no card to merge onto, shows none any more.
  bool observe(Conversation conversation) {
    var changed = false;
    for (final turn in conversation.turns) {
      if (!turn.speaker.isAgent) continue;
      final next = turn.ui;
      if (next == null) {
        if (_byTurn.remove(turn.id) != null) changed = true;
        continue;
      }
      if (_byTurn[turn.id] != next) {
        _byTurn[turn.id] = next;
        changed = true;
      }
    }
    final newest = conversation.turns.lastOrNull;
    final latest = newest != null && newest.speaker.isAgent ? newest.ui : null;
    if (latest != _latest) {
      _latest = latest;
      changed = true;
    }
    return changed;
  }

  /// The custom data of each agent reply in [messages] that shows the socket's UI, by message id:
  /// its own `extraData`, with `ai_ui` replaced.
  ///
  /// A message missing from it shows its own custom data. A reply Chat is still writing
  /// (`generating`), whose own `ai_ui` is not complete, shows its turn's UI, matched by the
  /// `turn_id` the router writes on it. Before its turn id is in Chat, the newest reply being
  /// written shows [latest]. Once Chat says a reply is written, what Chat stored shows. A UI with
  /// no statement finished yet, or with no content at all, leaves the reply its text.
  ///
  /// While neither a message nor its turn's UI changes, its custom data is the same unmodifiable
  /// map as the last time, so a caller can keep what it built from it.
  Map<String, Map<String, Object?>> overlay(List<stream.Message> messages) {
    if (_byTurn.isEmpty) return {};
    final latestGenerating = _findLatestGenerating(messages);
    final overlaid = <String, Map<String, Object?>>{};
    for (var i = 0; i < messages.length; i++) {
      final message = messages[i];
      if (!_isAssistant(message) || !_showsLiveUI(message)) continue;
      final turnId = _turnIdOf(message);
      final ui = turnId != null ? _byTurn[turnId] : (i == latestGenerating ? latest : null);
      if (ui == null || ui.content.isEmpty) continue;
      overlaid[message.id] = _customWith(message, ui);
    }
    return overlaid;
  }

  Map<String, Object?> _customWith(stream.Message message, TurnUI ui) {
    final cached = _cache[message];
    if (cached != null && cached.ui == ui) return cached.custom;
    final custom = Map<String, Object?>.unmodifiable({
      ...message.extraData,
      'ai_ui': ui.customData,
    });
    _cache[message] = (ui: ui, custom: custom);
    return custom;
  }

  static int _findLatestGenerating(List<stream.Message> messages) {
    for (var i = messages.length - 1; i >= 0; i--) {
      final m = messages[i];
      if (_isAssistant(m) && m.extraData['generating'] == true) return i;
    }
    return -1;
  }

  static bool _isAssistant(stream.Message message) {
    if (message.extraData['ai_generated'] == true) return true;
    if (message.extraData['support_runtime'] case {'role': 'assistant'}) return true;
    return false;
  }

  /// Whether a reply shows the socket's UI rather than what Chat stored: while Chat says it is
  /// being written and its UI isn't complete there.
  static bool _showsLiveUI(stream.Message message) {
    final stored = message.extraData['ai_ui'];
    return message.extraData['generating'] == true &&
        !(stored is Map<Object?, Object?> && stored['status'] == 'complete');
  }

  static String? _turnIdOf(stream.Message message) {
    if (message.extraData['turn_id'] case final String turnId when turnId.isNotEmpty) {
      return turnId;
    }
    if (message.extraData['support_runtime'] case {
      'turn_id': final String turnId,
    } when turnId.isNotEmpty) {
      return turnId;
    }
    return null;
  }
}

/// A client connected as the agents' user, asking them for a fresh token when Stream says
/// the last one expired.
Future<stream.StreamChatClient> _connect(Backend backend, StreamCredentials credentials) async {
  final client = stream.StreamChatClient(credentials.apiKey);
  String? unused = credentials.token;
  final renew = backend.streamTokenRenewer(credentials.token);
  try {
    final user = credentials.user;
    await client.connectUserWithProvider(
      stream.User(id: user.id, name: user.name, image: user.image),
      (_) async {
        final token = unused ?? await renew();
        unused = null;
        return token;
      },
    );
  } catch (_) {
    await client.dispose();
    rethrow;
  }
  return client;
}
