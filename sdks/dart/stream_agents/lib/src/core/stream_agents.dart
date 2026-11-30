import 'package:http/http.dart' as http;

import 'agent_session.dart';
import 'backend.dart';
import 'convert.dart';
import 'errors.dart';
import 'generated/api.dart' as api;
import 'guests.dart';
import 'models.dart';
import 'router.dart';
import 'scheduled_tasks.dart';
import 'sessions.dart';
import 'tools.dart';
import 'wire.dart';

/// The router, as a device sees it.
///
/// Three lines get a conversation going:
///
///     final agents = StreamAgents(apiKey: 'your-stream-key');
///     agents.setUser(const StreamUser(id: 'jlahey'), token: yourBackend.agentToken);
///     final session = await agents.agent('docs').sessions.create();
///
/// Opening a conversation, following it, reading back its turns, going back to one of them,
/// branching off and ending it, a guest to do it as, and looking something up are the whole
/// of what is here, because they are the whole of what the router lets a device do. What an
/// agent is configured as and a token to join a call with are server-side only: they belong
/// to the app's backend, which hands down what the app needs.
///
/// Stream is set up once: the key, and the user and token [setUser] is given, are the one
/// identity for the router, Stream Chat and Stream Video. `session.chat()` and `VoiceSession`
/// build one client of each per user however many sessions ask, or use the app's own, and
/// [disconnect] closes the ones built. The user can change while the app runs: [setUser]
/// again, or [clearUser] to sign out.
///
/// The constructor does no I/O.
final class StreamAgents {
  StreamAgents({Uri? url, String customerId = '', String apiKey = '', http.Client? httpClient})
    : this.withBackend(
        Backend(url: url, customerId: customerId, apiKey: apiKey),
        httpClient: httpClient,
      );

  /// An injected [httpClient] is the caller's and is never closed here.
  StreamAgents.withBackend(this.backend, {http.Client? httpClient})
    : _client = httpClient ?? http.Client(),
      _ownsClient = httpClient == null {
    _operations = api.Operations(HttpWire(backend, _client));
    sessions = Sessions(_operations, backend);
    scheduledTasks = ScheduledTasks(_operations);
    backend.renewGuest = (store, refused) =>
        _guest(const GuestOptions(), store: store, refused: refused);
  }

  final Backend backend;
  final http.Client _client;
  final bool _ownsClient;
  late final api.Operations _operations;

  /// This caller's conversations, whichever agent held them.
  late final Sessions sessions;

  /// What agents said they would do for this user later: reminders, check-ins, reports.
  late final ScheduledTasks scheduledTasks;

  /// One agent, by the name its config was stored under.
  Agent agent(String name) => Agent._(this, name);

  /// Says who this device is acting for, and how to prove it. See [Backend.setUser].
  void setUser(StreamUser user, {required TokenProvider token}) =>
      backend.setUser(user, token: token);

  /// Acts as [guest] from here on. On a router verifying tokens, the guest's own token is the
  /// credential, renewed through the store it came from once the router refuses it. See
  /// [Backend.setGuest].
  void setGuest(Guest guest) => backend.setGuest(guest);

  /// Forgets the user, which is what signing out is.
  void clearUser() => backend.clearUser();

  /// Holds a conversation in writing: no call is joined, nothing is transcribed or spoken.
  /// [Sessions.create] with [SessionOptions.startVoice] false.
  ///
  /// The replies still come from the model with the same instructions, skills and knowledge a
  /// call would have, and arrive as deltas on the socket, which is already open when this
  /// returns.
  Future<AgentSession> chat([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: false);

  /// Puts an agent on the session's own call, `agent:<session id>`, and follows it.
  /// [Sessions.create] with [SessionOptions.startVoice] true.
  ///
  /// The agent joins as soon as this returns. Joining the same call from this device is what
  /// `VoiceSession.join` is for; this only starts the agent and gives you the state.
  Future<AgentSession> voice([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: true);

  /// Follows a session this caller already has, without creating one: after a relaunch, on
  /// another screen, or a fork. It is also how a conversation is carried on.
  ///
  /// A session opened by somebody else is not found, because reading one is reading a
  /// conversation.
  Future<AgentSession> attach(String sessionId, {List<AgentTool> tools = const []}) async {
    final session = AgentSession(
      await sessions.get(sessionId),
      backend: backend,
      sessions: sessions,
      tools: tools,
    );
    await session.start();
    return session;
  }

  /// Looking something up, under a stored router config or none.
  SearchRouter router({String config = '', Map<String, String> tags = const {}}) =>
      SearchRouter(_operations, config: config, tags: tags);

  /// Gets or creates a guest, so somebody can talk to an agent before they sign up.
  ///
  /// Remembered in [store] so coming back is the same guest, with the same conversations,
  /// rather than a second one with an empty history. A remembered guest whose token has
  /// expired comes back with their id and the refresh secret kept beside it, which the router
  /// answers with the same guest and a fresh token. Without the secret, or with one already
  /// spent, the router mints somebody new, since a guest id is no proof of anything; the
  /// [options]' name and custom go along either way, kept by a returning guest and given to a
  /// new one. Whatever comes back replaces what was remembered, its next secret included, and a
  /// secret is spent once however many ask at the same time. [GuestOptions.fresh] mints a new
  /// guest whatever is remembered, for a "not me" button: reusing the remembered one would hand
  /// the person at the keyboard somebody else's conversations.
  ///
  /// Pass it to [setGuest] to act as them. With an api key and no user set, or acting for a
  /// guest from a store, it is asked for anonymously, which a router must admit; one that does
  /// not throws a [StateError], and the guest is minted by your backend instead.
  /// Throws a [RouterException] with status 403 when the app does not admit guests, or with
  /// code `account_suspended` when its organization is suspended. One address minting too many
  /// new guests in an hour is a 429 `rate_limited`: wait [RouterException.retryAfterSeconds]
  /// before asking again. A guest coming back with its refresh secret is not counted.
  Future<Guest> guestUser({GuestOptions options = const GuestOptions(), GuestStore? store}) =>
      _guest(options, store: store);

  /// Forgets the remembered guest without minting another, and the user, which is what
  /// signing a guest out is.
  ///
  /// Somebody who signs in while the store is clearing stays signed in, and a store that fails
  /// to clear leaves the user as they were.
  Future<void> forgetGuest(GuestStore store) async {
    final user = backend.user;
    await store.clear();
    if (backend.user == user) {
      backend.clearUser();
    }
  }

  /// The guest [store] holds, or a new one. [refused] is a token the router refused: a
  /// remembered guest holding it is renewed whatever its expiry says, and one holding another
  /// was renewed since, so it is handed back.
  Future<Guest> _guest(GuestOptions options, {GuestStore? store, String? refused}) async {
    final held = store == null || options.fresh ? null : await readGuest(store);
    final expires = held?.guest.expiresAt;
    if (held != null &&
        held.guest.token != refused &&
        (expires == null || expires.isAfter(DateTime.now().add(_leeway)))) {
      backend.guests.remember(store!, held.guest.id);
      return held.guest;
    }
    // An id with no secret proves nothing and is ignored, so it is only sent with one.
    final secret = held?.refreshSecret;
    Future<api.GuestUser> mint() => _operations.createGuestUser(
      body: api.GuestUserRequest(
        id: secret == null ? null : held?.guest.id,
        refreshSecret: secret,
        name: options.name,
        custom: options.custom,
      ),
    );
    // A secret works once, and spending it again would be answered with somebody new, so the
    // renewal it already went to is waited for, or handed back, instead.
    final answer = secret == null ? await mint() : await backend.guests.renewing(secret, mint);
    final minted = guestOf(answer);
    if (store != null) {
      await writeGuest(store, minted, refreshSecret: answer.refreshSecret);
      backend.guests.remember(store, minted.id);
    }
    return minted;
  }

  /// Disconnects the Stream Chat and Video clients built for sessions, and none the app
  /// handed over. Leaving a call or closing a session disconnects nothing.
  Future<void> disconnect() => backend.disconnectStream();

  /// Closes the HTTP client, if this created it. Sessions close on their own.
  void close() {
    if (_ownsClient) {
      _client.close();
    }
  }
}

/// A token about to expire is as good as expired by the time it reaches the router.
const _leeway = Duration(minutes: 1);

/// One agent: its conversations, and holding a new one.
///
/// The JavaScript SDK's `client.agent("docs")`: every session opened or listed here is this
/// agent's, unless the options name another config.
final class Agent {
  Agent._(StreamAgents agents, this.name)
    : sessions = Sessions(agents._operations, agents.backend, agent: name);

  /// The name its config was stored under.
  final String name;

  /// This agent's conversations. `sessions.create` opens one and follows it.
  final Sessions sessions;

  /// Holds a conversation with this agent in writing.
  Future<AgentSession> chat([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: false);

  /// Puts this agent on the session's own call and follows it.
  Future<AgentSession> voice([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: true);
}
