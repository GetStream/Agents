import 'package:http/http.dart' as http;

import 'agent_session.dart';
import 'backend.dart';
import 'errors.dart';
import 'generated/api.dart' as api;
import 'guests.dart';
import 'models.dart';
import 'router.dart';
import 'scheduled_tasks.dart';
import 'sessions.dart';
import 'tools.dart';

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
/// again, or [clearUser] to sign out, which disconnects the ones built for the last user.
///
/// The constructor does no I/O.
final class StreamAgents {
  /// An injected [httpClient] is the caller's and is never closed here.
  ///
  /// See [Backend].
  StreamAgents({Uri? url, String customerId = '', String apiKey = '', http.Client? httpClient})
    : this.withBackend(
        Backend(url: url, customerId: customerId, apiKey: apiKey, httpClient: httpClient),
      );

  StreamAgents.withBackend(this.backend) {
    // ignore: invalid_use_of_internal_member
    _operations = backend.operations;
    sessions = Sessions(_operations, backend);
    scheduledTasks = ScheduledTasks(_operations);
  }

  final Backend backend;
  late final api.Operations _operations;

  /// This caller's conversations, whichever agent held them.
  late final Sessions sessions;

  /// What agents said they would do for this user later: reminders, check-ins, reports.
  late final ScheduledTasks scheduledTasks;

  /// One agent, by the name its config was stored under.
  Agent agent(String name) => Agent._(this, name);

  /// Says who this device is acting for, and how to prove it.
  ///
  /// See [Backend.setUser]: another user than the one set disconnects the Stream clients built
  /// for the last one.
  void setUser(StreamUser user, {required TokenProvider token}) =>
      backend.setUser(user, token: token);

  /// Acts as [guest] from here on.
  ///
  /// On a router verifying tokens, the guest's own token is the credential, renewed through the
  /// store it came from once the router refuses it. See [Backend.setGuest].
  void setGuest(Guest guest) => backend.setGuest(guest);

  /// Forgets the user, which is what signing out is, and disconnects the Stream Chat and Video
  /// clients built for them.
  ///
  /// The ones the app gave with `useChat` and `useVideo` stay connected. One that throws while
  /// it disconnects is reported as uncaught in the zone this was called in, which ends a plain
  /// Dart program when that is the root zone, and the rest are disconnected all the same.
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
  ///
  /// [Sessions.create] with [SessionOptions.startVoice] and [SessionOptions.watch] true,
  /// whatever [options] say.
  ///
  /// The agent joins as soon as this returns. Joining the same call from this device is what
  /// `VoiceSession.join` is for; this only starts the agent and gives you the state.
  Future<AgentSession> voice([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: true);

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
    String sessionId, {
    List<AgentTool> tools = const [],
    bool start = true,
  }) async {
    final session = AgentSession(
      await sessions.get(sessionId),
      backend: backend,
      sessions: sessions,
      tools: tools,
    );
    if (!start) return session;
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
  /// the person at the keyboard somebody else's conversations. A renewal that [forgetGuest] or
  /// a fresh guest overtook throws a [GuestRenewalException] and leaves the store as they left
  /// it.
  ///
  /// Pass it to [setGuest] to act as them. With an api key and no user set, or acting for a
  /// guest from a store, it is asked for anonymously, which a router must admit; one that does
  /// not throws a [ConfigurationException], and the guest is minted by your backend instead.
  /// Throws a [RouterException] with status 403 when the app does not admit guests, or with
  /// code `account_suspended` when its organization is suspended. One address minting too many
  /// new guests in an hour is a 429 `rate_limited`: wait [RouterException.retryAfterSeconds]
  /// before asking again. A guest coming back with its refresh secret is not counted.
  Future<Guest> guestUser({GuestOptions options = const GuestOptions(), GuestStore? store}) =>
      // ignore: invalid_use_of_internal_member
      backend.guest(options, store: store);

  /// Forgets the remembered guest without minting another, and the user, which is what
  /// signing a guest out is.
  ///
  /// It disconnects the Stream clients built for them, as [clearUser] does. A renewal of their
  /// token, still running or starting after this, is not written back, and what it was for
  /// throws a [GuestRenewalException]. A guest from [store] set again afterwards keeps the token
  /// they came with, and a user set while the store is cleared stays set. A store that fails to
  /// clear leaves the user, and a renewal of their token, as they were.
  Future<void> forgetGuest(GuestStore store) => backend.forgetGuest(store);

  /// Disconnects the Stream Chat and Video clients built for sessions, once those a sign-out or
  /// another user let go are, and none the app handed over.
  ///
  /// One that throws while it disconnects does not fail the returned future: it is reported as
  /// uncaught in the zone this was called in, which ends a plain Dart program when that is the
  /// root zone, and the rest are disconnected all the same. Leaving a call or closing a session
  /// disconnects nothing.
  Future<void> disconnect() => backend.disconnectStream();

  /// Closes the HTTP client, if this created it. Sessions close on their own.
  void close() => backend.close();
}

/// One agent: its conversations, and holding a new one.
///
/// Every session opened or listed here is this agent's, unless the options name another config.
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

  /// Puts this agent on the session's own call and follows it, whatever
  /// [SessionOptions.watch] says.
  Future<AgentSession> voice([SessionOptions options = const SessionOptions()]) =>
      openSession(sessions, options, voice: true);
}
