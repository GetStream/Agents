import 'dart:math';

import 'package:meta/meta.dart';

import 'agent_session.dart';
import 'audio_notes.dart';
import 'backend.dart';
import 'convert.dart';
import 'errors.dart';
import 'generated/api.dart' as api;
import 'models.dart';
import 'tools.dart';

/// How many items are read per request while unwinding.
const _itemPage = 200;

/// Why a turn with no id has no items to read.
const _unnamedTurn =
    'the turn has no id, so it has no items of its own to read: the router names no turn for '
    'an incognito session, a speech-to-speech session or the retry of a request_id already '
    'taken; follow the answer on AgentSession.events(), or read responses.items() for a '
    'session that records its turns';

/// Conversations: the ones being held and the ones that were.
///
/// [create] opens one and follows it. What is read back are rows rather than live handles,
/// because reading a conversation back is not holding one and most of these are over.
/// [attach] follows one that is still running.
final class Sessions {
  /// Creates a sessions client backed by [_operations] and [_backend].
  @internal
  Sessions(this._operations, this._backend, {this._agent});

  final api.Operations _operations;

  /// Where sessions opened here are followed, and who is asking, which is whose memories a
  /// session reads.
  final Backend _backend;

  /// The agent name every call here is about, or null for all of this caller's.
  final String? _agent;

  /// Opens a conversation and follows it, answering [SessionOptions.tools] on this device.
  ///
  /// Held in writing unless [SessionOptions.startVoice] is set. It returns once the backend is
  /// holding the conversation and the socket is open, so a session that comes back is one
  /// already listening. With [SessionOptions.watch] false no socket is opened and no tool
  /// declared; its turns go through [AgentSession.responses].
  Future<AgentSession> create([SessionOptions options = const SessionOptions()]) =>
      _open(options, voice: options.startVoice);

  /// A page of this caller's conversations, the ones that ended included.
  ///
  /// [filter] narrows it; see [SessionFilter]. On an agent's own [Sessions] the list is that
  /// agent's, whatever agent the top of [filter] names.
  ///
  /// [sort] left out is most recently answered first; see [SessionSort].
  ///
  /// [limit] is up to 200 and 25 when left out. [cursor] is the [ListPage.nextCursor] of the
  /// page before, asked with the same filter and sort, since a cursor only continues the order
  /// it came from.
  ///
  /// Only ever the caller's own: the router owns a session by whoever opened it, and a device
  /// cannot widen that by naming somebody else.
  Future<ListPage<Session>> query({
    SessionFilter? filter,
    List<SessionSort>? sort,
    int? limit,
    String? cursor,
  }) => _query(filter, sort: sort, limit: limit, cursor: cursor);

  /// Finds a conversation by what it was called, best match first, a page at a time.
  ///
  /// It reads the title, the description, the project and the agent name, never what was
  /// said, among the conversations [filter] matches. [filter], [limit] and [cursor] are
  /// [query]'s. There is no sort, because a search is ordered by how well it matched. An empty
  /// [text] is the same as [query], so a search box nobody has typed in yet shows a person
  /// their conversations rather than nothing.
  Future<ListPage<Session>> search(
    String text, {
    SessionFilter? filter,
    int? limit,
    String? cursor,
  }) => _query(filter, text: text, limit: limit, cursor: cursor);

  /// One conversation, whether or not it is still being held.
  ///
  /// Somebody else's is not found rather than refused, so this is no way to learn whose an id
  /// is.
  Future<Session> get(String id) async => sessionOf(await _operations.getSession(id: id));

  /// Renames, relabels, pins or unpins a conversation, running or ended, and returns it as it
  /// now is.
  ///
  /// A field left null is left as it is. [custom] replaces the labels whole, and an empty map
  /// clears them. [pinned] true pins it and false unpins it; pinning does not move it in the
  /// most recently answered order.
  Future<Session> update(
    String id, {
    String? title,
    String? description,
    Map<String, Object?>? custom,
    bool? pinned,
  }) async => sessionOf(
    await _operations.updateSession(
      id: id,
      body: api.UpdateSessionRequest(
        title: title,
        description: description,
        custom: custom,
        pinned: pinned,
      ),
    ),
  );

  /// Pins a conversation, and returns it with [Session.pinnedAt] set. Sorting by `pinned`
  /// lists the pinned ones first.
  Future<Session> pin(String id) => update(id, pinned: true);

  /// Unpins a conversation, and returns it with no [Session.pinnedAt].
  Future<Session> unpin(String id) => update(id, pinned: false);

  /// Stops a conversation, which is how the agent leaves. What it recorded and remembered is
  /// kept; [delete] takes it away.
  Future<void> close(String id) => _operations.stopSession(id: id);

  /// Puts the agent on the session's own call, `agent:<session id>`, and returns the session
  /// as it now is.
  Future<Session> startVoice(String id) async =>
      sessionOf(await _operations.startSessionVoice(id: id));

  /// Takes the agent off the session's call. The conversation goes on in writing.
  Future<Session> stopVoice(String id) async =>
      sessionOf(await _operations.stopSessionVoice(id: id));

  /// Deletes a conversation, running or ended: it is stopped, and its turns and what it
  /// taught memory are deleted with it.
  Future<void> delete(String id) => _operations.deleteSession(id: id);

  /// Continues a conversation as a new one, leaving the parent as it was.
  ///
  /// Forking an incognito session is refused, since nothing was recorded to fork from.
  Future<Session> fork(String id, [ForkOptions options = const ForkOptions()]) async =>
      sessionOf(await _operations.forkSession(id: id, body: forkRequestOf(options)));

  /// A conversation's turns, whether or not this process is holding it.
  Responses responses(String id) => Responses._(_operations, id);

  /// Follows a session this caller already has, without creating one: after a relaunch, on
  /// another screen, or a fork. It is also how a conversation is carried on.
  ///
  /// A session opened by somebody else is not found, because reading one is reading a
  /// conversation. If the socket cannot open, this throws and the session is left running.
  ///
  /// If [start] is false, this returns before the socket opens, which can take seconds for an
  /// ended conversation, so a screen can show the conversation's channel meanwhile. Call
  /// [AgentSession.start] to open it; that throws if the socket cannot open.
  ///
  /// [tools] answer the tools the session was opened with: the router hands this device the
  /// calls of its side's tools, and offers the model nothing new. A tool the session never had
  /// is given to it with [AgentSession.addTools].
  Future<AgentSession> attach(
    String id, {
    List<AgentTool> tools = const [],
    bool start = true,
  }) async {
    final session = AgentSession(await get(id), backend: _backend, sessions: this, tools: tools);
    if (!start) return session;
    await session.start();
    return session;
  }

  Future<AgentSession> _open(SessionOptions options, {required bool voice, bool? watch}) async {
    final watched = watch ?? options.watch;
    // Taken before the request, so what is declared is what is answered here.
    final tools = watched ? List.of(options.tools) : const <AgentTool>[];
    var timezone = options.timezone;
    if (timezone == null) {
      if (_backend.defaultTimezone case final resolveTimezone?) {
        try {
          timezone = await resolveTimezone();
        } catch (_) {
          timezone = null;
        }
      }
    }
    final request = createRequestOf(
      options,
      startVoice: voice,
      agent: _agent,
      watch: watched,
      timezone: timezone,
    );
    final session = AgentSession(
      sessionOf(await _operations.createSession(body: request)),
      backend: _backend,
      sessions: this,
      tools: tools,
      watch: watched,
    );
    if (!watched) {
      return session;
    }
    try {
      await session.start();
    } on Object {
      // The agent is in the conversation whether or not anybody here can follow it, so it is
      // stopped rather than left holding a call nobody is listening to, whatever kept the
      // socket from opening: the router refusing it, or the app's token provider throwing.
      try {
        await close(session.id);
      } on Object {
        // Reporting why the socket did not open matters more than this.
      }
      rethrow;
    }
    return session;
  }

  Future<ListPage<Session>> _query(
    SessionFilter? filter, {
    String text = '',
    List<SessionSort>? sort,
    int? limit,
    String? cursor,
  }) async {
    // The text and the agent go on the top level beside the caller's condition rather than
    // around it in a new $and, since text is only read at the top.
    final sent = {
      ...?filter?.toJson(),
      'agent': ?_named(_agent),
      if (text.isNotEmpty) 'text': {r'$q': text},
    };
    final page = await _operations.querySessions(
      body: api.SessionQuery(
        filter: sent.isEmpty ? null : api.SessionFilter.fromJson(sent),
        sort: sort == null || sort.isEmpty ? null : [for (final key in sort) _sortOf(key)],
        limit: limit,
        cursor: _named(cursor),
      ),
    );
    return ListPage(
      [for (final session in page.items) sessionOf(session)],
      hasMore: page.hasMore,
      nextCursor: _named(page.nextCursor),
    );
  }
}

api.SessionSort _sortOf(SessionSort sort) =>
    api.SessionSort(field: sort.field, direction: sort.direction);

/// Asks a question once more, as it was asked, under a fresh request id: the id, and the
/// request on its way.
typedef AskAgain = ({String requestId, Future<void> sent}) Function();

/// Takes in a question as it is asked: its words, its request id and how to ask it once more.
/// What it returns takes the question back, for one that started no turn.
typedef Asking = void Function() Function(String text, String requestId, AskAgain again);

/// The turns of a session being held here, which show each question in [asking] as it is
/// asked.
Responses heldResponses(Sessions sessions, String id, {required Asking asking}) =>
    Responses._(sessions._operations, id, asking: asking);

/// A conversation's turns, and what each was made of.
final class Responses {
  Responses._(this._operations, this.sessionId, {this._asking});

  final api.Operations _operations;

  /// The identifier of the session whose responses are accessed here.
  final String sessionId;
  final Asking? _asking;

  /// Asks the agent something and names the turn that answers it.
  ///
  /// It returns as soon as the turn has started, not when it has finished, so what comes back
  /// is a handle: [items] with its id reads what has been written down so far, and the
  /// session's events are what watch it arrive. The question carries a request id of its own,
  /// so the request sent again after a refused token starts no second turn; calling this again
  /// asks again. A conversation kept in Stream Chat takes [images] as data URIs only, and
  /// uploads them to its channel.
  ///
  /// [audio] is a voice note to answer, such as one encoded with [AudioNotes.fromBytes]. The
  /// router transcribes it and answers what was said, after [text] when both are sent; [text]
  /// may then be empty.
  ///
  /// [maxOutputTokens] caps this answer, reasoning included, and [reasoningEffort] is how long
  /// the model may think first, one of the efforts the session's model accepts. Both cover the
  /// replies that finish it after its tools; left null, the session's own apply.
  ///
  /// [uiAction] is what the person did in the UI an earlier reply showed, which [text] says in
  /// their words, such as Stream Chat AI's `AIUIAction.toJson()`: the reply (`message_id`), the
  /// UI's format and the action (`name`), with what it carries (`payload`), at most 8 KB as
  /// JSON. Their message carries it, and the model is told it after the text. An empty one is
  /// not sent.
  ///
  /// A session held here shows the question in its conversation at once. If this throws a
  /// [RouterException] with a 4xx, or fails before the question left the device (the app's
  /// token provider failing, also when asked again after a 401, or no connection to be had),
  /// the question is taken back out. A 5xx, or a connection lost once the question was on its
  /// way, may come after the turn started, so then it stays for its answer. In a browser, or
  /// with an `httpClient` that reads the question before connecting or sends a copy of it,
  /// every network failure of the question's own request keeps it.
  Future<AgentResponse> create(
    String text, {
    List<AgentImage> images = const [],
    AgentAudio? audio,
    int? maxOutputTokens,
    String? reasoningEffort,
    Map<String, Object?>? uiAction,
  }) async {
    api.CreateResponseRequest asked(String requestId) => api.CreateResponseRequest(
      text: text,
      images: imagesOf(images),
      audio: audioOf(audio),
      maxOutputTokens: maxOutputTokens,
      reasoningEffort: reasoningEffort,
      requestId: requestId,
      uiAction: uiAction == null || uiAction.isEmpty ? null : uiAction,
    );
    final requestId = _requestId();
    final takeBack = _asking?.call(text, requestId, () {
      final again = _requestId();
      return (
        requestId: again,
        sent: _operations.createResponse(id: sessionId, body: asked(again)),
      );
    });
    try {
      return responseOf(await _operations.createResponse(id: sessionId, body: asked(requestId)));
    } on Object catch (error) {
      if (_startedNothing(error)) takeBack?.call();
      rethrow;
    }
  }

  /// A page of the turns so far, oldest first. Ask again with the page's
  /// [ListPage.nextCursor] for the next one.
  ///
  /// A session that records nothing has none, and one rewound has none after the response
  /// it went back to.
  Future<ListPage<AgentResponse>> list({int? limit, String? cursor}) async {
    final page = await _operations.listResponses(
      id: sessionId,
      limit: limit,
      cursor: _named(cursor),
    );
    return ListPage(
      [for (final response in page.items) responseOf(response)],
      hasMore: page.hasMore,
      nextCursor: _named(page.nextCursor),
    );
  }

  /// One page of what happened, oldest first, across every turn or within [responseId].
  ///
  /// An empty [responseId], the id of a turn the router named none for, throws a
  /// [ConfigurationException] before anything is sent, rather than reading every turn as that
  /// one's.
  Future<ListPage<ResponseItem>> items({String? responseId, int? limit, String? cursor}) async {
    if (responseId?.isEmpty == true) {
      throw const ConfigurationException(_unnamedTurn);
    }
    final page = await _operations.listResponseItems(
      id: sessionId,
      responseId: responseId,
      limit: limit,
      cursor: _named(cursor),
    );
    return ListPage(
      [for (final item in page.items) itemOf(item)],
      hasMore: page.hasMore,
      nextCursor: _named(page.nextCursor),
    );
  }

  /// Every item, oldest first, a page at a time.
  ///
  /// Paging is inside rather than outside because a conversation's length is not something
  /// the caller chose. An empty [responseId] fails the stream with a [ConfigurationException],
  /// as [items] does.
  Stream<ResponseItem> unwind({String? responseId, int pageSize = _itemPage}) async* {
    String? cursor;
    while (true) {
      final page = await items(responseId: responseId, limit: pageSize, cursor: cursor);
      yield* Stream.fromIterable(page.items);
      if (!page.hasMore || page.nextCursor == null) {
        return;
      }
      cursor = page.nextCursor;
    }
  }

  /// Goes back to a response and carries on from there, as though nothing after it was said.
  ///
  /// The model forgets the later turns and they drop out of [list] and [items]. A transcript
  /// an [AgentSession] is showing still has them, so read it back after this. A conversation
  /// kept in Stream Chat is rewound there too: the later turns are hidden in the channel and
  /// kept as a branch that can be brought back. An empty [responseId] throws a
  /// [ConfigurationException] before anything is sent.
  Future<void> rewind(String responseId) {
    if (responseId.isEmpty) {
      throw const ConfigurationException('a response that was never recorded cannot be rewound to');
    }
    return _operations.rewindSession(
      id: sessionId,
      body: api.RewindSessionRequest(responseId: responseId),
    );
  }

  /// Answers the question of [responseId] again as a new response beside it, in a conversation
  /// kept in Stream Chat. The previous reply and everything after it are hidden and kept as a
  /// branch that [siblings], [branch], and [activate] read and bring back.
  Future<AgentResponse> regenerate(
    String responseId, {
    int? maxOutputTokens,
    String? reasoningEffort,
  }) => _replace(
    responseId,
    text: '',
    maxOutputTokens: maxOutputTokens,
    reasoningEffort: reasoningEffort,
    action: 'regenerated',
  );

  /// Asks [text] in place of the question of [responseId] as a new branch beside it. The original
  /// question, its reply, and everything after them are hidden and kept as a branch.
  Future<AgentResponse> edit(
    String responseId,
    String text, {
    int? maxOutputTokens,
    String? reasoningEffort,
  }) {
    if (text.isEmpty) {
      throw const ConfigurationException(
        'an edit asks text in place of the question: regenerate answers it again as it was',
      );
    }
    return _replace(
      responseId,
      text: text,
      maxOutputTokens: maxOutputTokens,
      reasoningEffort: reasoningEffort,
      action: 'edited',
    );
  }

  /// A page of the alternatives to [responseId], oldest first, itself among them.
  ///
  /// With [of] set to [ResponseBranchOf.reply] (the router default), lists regenerations of the
  /// reply; with [ResponseBranchOf.question], lists edits of the question.
  Future<ListPage<ResponseSibling>> siblings(
    String responseId, {
    ResponseBranchOf? of,
    int? limit,
    String? cursor,
  }) async {
    _requireRecorded(responseId, 'listed the siblings of');
    final page = await _operations.listResponseSiblings(
      id: sessionId,
      responseId: responseId,
      of: of,
      limit: limit,
      cursor: _named(cursor),
    );
    return ListPage(
      [for (final sibling in page.items) siblingOf(sibling)],
      hasMore: page.hasMore,
      nextCursor: _named(page.nextCursor),
    );
  }

  /// A page of the messages a hidden branch shows, oldest first, from where it leaves the
  /// conversation down to the newest response under [responseId].
  Future<BranchMessagePage> branch(String responseId, {int? limit, String? cursor}) async {
    _requireRecorded(responseId, 'read the branch of');
    return branchMessagePageOf(
      await _operations.getResponseBranch(
        id: sessionId,
        responseId: responseId,
        limit: limit,
        cursor: _named(cursor),
      ),
    );
  }

  /// Makes the hidden branch of [responseId] the active conversation again. Call before asking
  /// anything while viewing a hidden branch.
  Future<ActivatedBranch> activate(String responseId) async {
    _requireRecorded(responseId, 'activated');
    return activatedBranchOf(
      await _operations.activateResponse(id: sessionId, responseId: responseId),
    );
  }

  Future<AgentResponse> _replace(
    String responseId, {
    required String text,
    int? maxOutputTokens,
    String? reasoningEffort,
    required String action,
  }) async {
    _requireRecorded(responseId, action);
    return responseOf(
      await _operations.createResponse(
        id: sessionId,
        body: api.CreateResponseRequest(
          text: text,
          replaces: responseId,
          maxOutputTokens: maxOutputTokens,
          reasoningEffort: reasoningEffort,
          requestId: _requestId(),
        ),
      ),
    );
  }

  void _requireRecorded(String responseId, String action) {
    if (responseId.isEmpty) {
      throw ConfigurationException(
        'a response that was never recorded cannot be $action: a session that records nothing hands back no id',
      );
    }
  }
}

/// Opens a conversation on its call or in writing, whatever [options] say, as
/// [Sessions.create] does.
///
/// One on its call is always followed, whatever [SessionOptions.watch] says: the transcript and
/// the agent's requests for the camera come over its socket.
Future<AgentSession> openSession(
  Sessions sessions,
  SessionOptions options, {
  required bool voice,
}) => sessions._open(options, voice: voice, watch: voice ? true : null);

/// Gives a running session more of its caller's tools, declared as when it opened.
Future<void> addSessionTools(Sessions sessions, String id, List<AgentTool> tools) =>
    sessions._operations.addSessionTools(
      id: id,
      body: api.AddSessionToolsRequest(tools: [for (final tool in tools) sessionToolOf(tool)]),
    );

/// Withdraws one of its caller's tools from a running session.
Future<void> removeSessionTool(Sessions sessions, String id, String name) =>
    sessions._operations.removeSessionTool(id: id, name: name);

/// A name left empty, which means the same as leaving it out.
String? _named(String? name) => name == null || name.isEmpty ? null : name;

/// Whether a question that failed certainly started no turn.
///
/// A 5xx can come from a gateway after the turn started, a connection lost once the question
/// was on its way may have delivered it, and an answer that could not be read came from a turn
/// that started.
bool _startedNothing(Object error) => switch (error) {
  // One for another operation came from the app's token provider: this one never left.
  RouterException(:final status, :final operation) =>
    operation != 'createResponse' || status >= 400 && status < 500,
  TransportException(:final sent) || UnreadableException(:final sent) => !sent,
  // Refused here, or its token's renewal refused, before the question was sent.
  ConfigurationException() || GuestRenewalException() => true,
  AgentsException() => false,
  // The app's token provider, or an argument refused before anything was sent.
  _ => true,
};

/// A fresh request id: 32 hex digits, within what the router accepts.
String _requestId() =>
    [for (var i = 0; i < 16; i++) _random.nextInt(256).toRadixString(16).padLeft(2, '0')].join();

final _random = Random.secure();
