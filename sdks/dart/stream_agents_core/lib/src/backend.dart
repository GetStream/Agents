import 'dart:async';

import 'package:http/http.dart' as http;
import 'package:meta/meta.dart';

import 'agent_event.dart';
import 'convert.dart';
import 'errors.dart';
import 'generated/api.dart' as api;
import 'guests.dart';
import 'models.dart';
import 'wire.dart';

/// The release this is: the `version` in pubspec.yaml, which a package cannot read when it runs.
const sdkVersion = '0.8.0';

/// This SDK and its release, as the router reads it: any client named stream-agents- is an SDK.
const streamClient = 'stream-agents-dart-v$sdkVersion';

/// This SDK and its release again, for the router's request log, in place of the HTTP client's own.
///
/// Null in a browser, which names its own: neither the router's nor the proxy's CORS list
/// allows `User-Agent`, so a page that set it would be refused at the preflight.
const String? userAgent = bool.fromEnvironment('dart.library.js_interop')
    ? null
    : 'stream-agents-dart/$sdkVersion';

/// Hands over a token for the user, and a fresh one when asked again.
typedef _TokenProvider = Future<String> Function();

/// Somebody a device is acting for, as Stream knows them.
///
/// Only the [id] reaches the router; the token is what proves it. The [name] and [image] are
/// carried so Stream Chat and Stream Video have something to show without a second lookup.
final class StreamUser {
  /// Creates a user identity with a non-empty [id] and optional display [name] and [image] URL.
  const StreamUser({required this.id, this.name, this.image})
    : assert(id != '', 'a user needs an id');

  /// The unique user identifier known to Stream and the router.
  final String id;

  /// Optional display name shown in Stream Chat and Stream Video.
  final String? name;

  /// A picture of them, as a URL.
  final String? image;

  /// Equal when the id, the name and the image are: the name and image count, since they are
  /// what Stream Chat and Stream Video show.
  @override
  bool operator ==(Object other) =>
      other is StreamUser && other.id == id && other.name == name && other.image == image;

  @override
  int get hashCode => Object.hash(id, name, image);

  @override
  String toString() => 'StreamUser(id: $id, name: $name, image: $image)';
}

/// What Stream's own Chat and Video clients connect with: the app's key, the user and their
/// token.
final class StreamCredentials {
  /// Creates Stream credentials pairing [apiKey], [user], and [token].
  const StreamCredentials({required this.apiKey, required this.user, required this.token});

  /// The Stream application API key.
  final String apiKey;

  /// The authenticated user these credentials belong to.
  final StreamUser user;

  /// The Stream authentication token for [user].
  final String token;

  /// Equal when the key, the user and the token are: a renewed token is a new credential.
  @override
  bool operator ==(Object other) =>
      other is StreamCredentials &&
      other.apiKey == apiKey &&
      other.user == user &&
      other.token == token;

  @override
  int get hashCode => Object.hash(apiKey, user, token);

  /// The key and the user, never the token: a logged credential is the commonest way one leaks.
  @override
  String toString() => 'StreamCredentials(apiKey: $apiKey, user: $user, token: [redacted])';
}

/// Where the router is and who is asking.
///
/// A device holds no secret worth having, so there is no API secret here. There are two ways
/// to be let in, and which one a deployment takes is its `ROUTER_AUTH_MODE`, not a choice
/// made per request:
///
/// * `customerId`, for a router in `noauth` mode, which believes the header. The user
///   [setUser] names is the end user, since there is no token to name them.
/// * `apiKey` with the token [setUser] is given, which a backend minted for this user, or a
///   guest's token, for a router verifying tokens. With nobody set yet, the one thing it may
///   do is ask for a guest.
///
/// The key, the user and the token are also what Stream Chat and Stream Video connect with,
/// so Stream is set up once. Nothing connects when the user is set: each Stream client is
/// built the first time a session asks for it, once per key and user. Signing out, or setting
/// another user, disconnects it. Beside a `customerId` the key is Stream's alone, and the router
/// is still reached by customer id.
///
/// Every request and handshake is sent as a device's: `Stream-Auth-Type: jwt` on requests,
/// and `stream-auth-type=jwt` in a socket's query.
final class Backend {
  /// An injected [httpClient] is the caller's and is never closed here; pass one to share the
  /// app's connection pool, proxy and certificate pinning.
  Backend({
    Uri? url,
    this.customerId = '',
    this.apiKey = '',
    http.Client? httpClient,
    this.onToolError,
    this.defaultTimezone,
  }) : url = url ?? defaultUrl,
       _http = httpClient ?? http.Client(),
       _ownsHttp = httpClient == null {
    if (customerId.isEmpty && apiKey.isEmpty) {
      throw ArgumentError('pass an apiKey, or a customerId for a local router');
    }
  }

  /// Stream's hosted router in the nearest healthy region, which is where a client goes when
  /// nothing says otherwise.
  static final Uri defaultUrl = Uri.parse('https://accelerate.gcp.stream-io-api.com');

  /// The shape of a region name, such as us-east4 or europe-west4. Only the shape is checked:
  /// which regions are served is the hosted router's to say, so offering another needs no
  /// release of this SDK.
  static final _region = RegExp(r'^[a-z]+-[a-z]+[0-9]+$');

  /// Stream's hosted router held to one [region], such as us-east4: requests to it are served
  /// there and nowhere else, even when that region is full or down.
  ///
  /// Throws an [ArgumentError] for a name not shaped like a region.
  static Uri regionUrl(String region) {
    if (!_region.hasMatch(region)) {
      throw ArgumentError('"$region" is not a region, such as us-east4');
    }
    return Uri.parse('https://accelerate-$region.gcp.stream-io-api.com');
  }

  /// The router's base URL. Stream's hosted router unless another is named.
  final Uri url;

  /// Which tenant's agents these are, for a router that believes the header.
  final String customerId;

  /// The public half of a credential, for a router verifying tokens, and the Stream app's key.
  final String apiKey;

  /// Formats a tool failure into the error string sent back to the model, or null to use the
  /// SDK's default message.
  ///
  /// If this callback throws or returns an empty string, the session falls back to
  /// `'${call.name} failed'`.
  String Function(ToolCall call, Object error)? onToolError;

  /// Resolves the device's IANA timezone (such as `Europe/Amsterdam`) when a session is opened
  /// without an explicit [SessionOptions.timezone], or null to send none.
  ///
  /// Exceptions thrown by this callback are caught and treated as null.
  Future<String?> Function()? defaultTimezone;

  _Identity? _identity;

  /// Which store each guest came from, so a guest's token can be renewed through it.
  @internal
  final guests = Guests();

  final http.Client _http;
  final bool _ownsHttp;

  /// The router's operations, over this backend's credentials and HTTP client.
  @internal
  late final operations = api.Operations(HttpWire(this, _http));

  /// The app's own clients by kind, kept whoever signs in.
  final _given = <String, Object>{};

  /// The clients built here, by kind, key and user.
  final _built = <String, _Built>{};

  /// Disconnecting the clients built for whoever signed out or was replaced, which a client
  /// built next waits for, so two of a kind are never connected at once.
  Future<void>? _leaving;

  /// How to detach each session following a conversation for the user set now, which a change
  /// of user lets go of. A session joins as it starts and leaves once it stops following, so
  /// none is held here past that.
  final _live = <Object, Future<void> Function()>{};

  Future<String>? _pendingToken;

  /// What [_pendingToken] was fetched as, once it has finished: what a 401 is checked against,
  /// and what makes it one a refresh may drop.
  String? _fetchedToken;

  bool get _byCustomer => customerId.isNotEmpty;

  /// Whether a guest is asked for anonymously: `Stream-Auth-Type: anonymous` and no token.
  ///
  /// It is, while this holds the app's key and nobody to act for yet, or acts for a guest it
  /// has a store for. A guest's own token is not sent, since renewing it is what the request is
  /// for once it has expired, and the refresh secret is the proof.
  @internal
  bool get anonymous {
    if (_byCustomer) {
      return false;
    }
    final who = _identity;
    return who == null || guests.storeOf(who.user.id) != null;
  }

  /// Who this is acting for, or null until [setUser].
  StreamUser? get user => _identity?.user;

  /// Says who this device is acting for, and how to prove it.
  ///
  /// Against a router reached by customer id the token is not read, and the user's id is what
  /// names the end user; behind a verifying deployment the token is the whole of it. The token
  /// held for whoever was set before is dropped, and one still being fetched for them is never
  /// kept. Another user than the one set disconnects the Stream Chat and Video clients built
  /// for the last one, which would go on receiving what was theirs, and detaches every session
  /// still following a conversation for them, as `AgentSession.detach` does: its socket closes
  /// and its tools stop answering, while the conversation stays on the router. The first user
  /// set does the same to a session opened before any was, which would otherwise go on as
  /// nobody. The same user with a new token keeps all of it.
  ///
  /// [token] hands over a token for the user, and a fresh one when asked again. It is a
  /// function rather than a string, because a token expires and a long conversation should not
  /// end when it does. It is asked once, then again after a 401 or when Stream says the one
  /// held has expired.
  ///
  /// Throws an [ArgumentError] for a user with an empty id.
  void setUser(StreamUser user, {required Future<String> Function() token}) =>
      _set(_Identity(user, token));

  /// Acts as [guest] from here on, under the guest's name, or none when it has none.
  ///
  /// A guest from `guestUser(store:)` is renewed through that store once the router refuses
  /// their token, as it does a day after it was minted. A guest from no store keeps the token
  /// they came with.
  void setGuest(Guest guest) => setUser(
    StreamUser(id: guest.id, name: guest.name.isEmpty ? null : guest.name),
    token: _tokenFor(guest),
  );

  /// Forgets the user, which is what signing out is, and disconnects the Stream Chat and Video
  /// clients built for them.
  ///
  /// Every session still following a conversation for them is detached, as
  /// `AgentSession.detach` does: its socket closes and its tools stop answering, while the
  /// conversation stays on the router. The clients the app gave with `useChat` and `useVideo`
  /// stay connected. One that throws while
  /// it disconnects is reported as uncaught in the zone this was called in, as on [setUser] with
  /// another user and on `StreamAgents.disconnect`.
  void clearUser() {
    _identity = null;
    _dropToken();
    _leaving = _disconnecting([..._built.values], after: _leaving);
    _built.clear();
    _detachAll();
  }

  /// Counts [session] as following a conversation for the user set now, until it [left];
  /// [detach] lets go of it when that user signs out or is replaced.
  @internal
  void following(Object session, Future<void> Function() detach) => _live[session] = detach;

  /// [session] stopped following its conversation.
  @internal
  void left(Object session) => _live.remove(session);

  /// Detaches every session following a conversation for the user who was set, so nothing more
  /// of theirs is shown or answered here.
  void _detachAll() {
    final detaching = [..._live.values];
    _live.clear();
    for (final detach in detaching) {
      unawaited(detach());
    }
  }

  /// Forgets the guest [store] holds without minting another, and the user, which is what
  /// signing a guest out is.
  ///
  /// It disconnects the Stream clients built for them, as [clearUser] does. A renewal of their
  /// token, still running or starting after this, is not written back, and what it was for
  /// throws a [GuestRenewalException]. A guest from [store] set again afterwards keeps the token
  /// they came with, and a user set while the store is cleared stays set. A store that fails to
  /// clear leaves the user, and a renewal of their token, as they were.
  @internal
  Future<void> forgetGuest(GuestStore store) async {
    final who = _identity;
    final before = guests.generationOf(store);
    // Counted before the store is cleared, so a renewal answered meanwhile is not written.
    final counted = guests.replaced(store);
    try {
      await store.clear();
    } catch (_) {
      guests.restore(store, counted: counted, before: before);
      rethrow;
    }
    // Counted again, so a renewal that began while the store was being cleared is not written.
    guests.replaced(store);
    guests.forget(store);
    // Somebody the app set while the store was cleared is not signed out with the guest.
    if (identical(_identity, who)) {
      clearUser();
    }
  }

  /// What every request carries.
  ///
  /// `Stream-Auth-Type: jwt` declares a device, and is sent even to an open router, which
  /// would otherwise take a caller with no proxy in front of it for a backend. The key travels
  /// in the query instead, where both Stream's proxy and the router read it.
  ///
  /// `X-Stream-Client` names this SDK and its release, which the router counts its requests
  /// under, and [userAgent] names them again for its request log. A socket carries neither: it
  /// has only its query, which names the SDK instead.
  @internal
  Future<Map<String, String>> headers() async {
    if (_byCustomer) {
      return {
        'X-Customer-Id': customerId,
        'Stream-Auth-Type': 'jwt',
        'X-Stream-Client': streamClient,
        'User-Agent': ?userAgent,
        if (user case final user?) 'X-Stream-User-Id': user.id,
      };
    }
    return {
      'Authorization': 'Bearer ${await _token()}',
      'Stream-Auth-Type': 'jwt',
      'X-Stream-Client': streamClient,
      'User-Agent': ?userAgent,
    };
  }

  /// The URL for a request path, with the query values that are set and the API key, the
  /// public half of the credential.
  @internal
  Uri requestUri(String path, [Map<String, String?> query = const {}]) {
    _requirePath(path);
    final present = {
      if (!_byCustomer) 'api_key': apiKey,
      for (final MapEntry(:key, :value) in query.entries) key: ?value,
    };
    return url.replace(
      path: _join(url.path, path),
      queryParameters: present.isEmpty ? null : present,
    );
  }

  /// The URL of a socket under the router, credentials included.
  ///
  /// In the query because a browser WebSocket cannot set headers, and one URL shape for every
  /// platform is worth more than keeping a token out of a URL the VM could have avoided.
  ///
  /// By customer id the socket declares a device as `stream-auth-type=jwt`, without which a
  /// router with no proxy in front takes it for a backend and never asks it to run this
  /// device's tools. By key the token also goes as `authorization` with `stream-auth-type=jwt`,
  /// which is how Stream's proxy reads a socket's credential: it refuses one carrying only
  /// `token`. The router itself reads `token` and ignores both.
  ///
  /// `X-Stream-Client` names this SDK in the query, since the handshake cannot carry the header.
  @internal
  Future<Uri> socketUri(String path, [Map<String, String> query = const {}]) async {
    _requirePath(path);
    final Map<String, String> credentials;
    if (_byCustomer) {
      credentials = {
        'customer_id': customerId,
        if (user case final user?) 'user_id': user.id,
        'stream-auth-type': 'jwt',
      };
    } else {
      final token = await _token();
      credentials = {
        'api_key': apiKey,
        'token': token,
        'authorization': token,
        'stream-auth-type': 'jwt',
      };
    }
    return url.replace(
      scheme: url.scheme == 'https' ? 'wss' : 'ws',
      path: _join(url.path, path),
      queryParameters: {...query, ...credentials, 'X-Stream-Client': streamClient},
    );
  }

  /// The key, user and token Stream's own clients connect with.
  ///
  /// [refresh] is for a token the caller was told has expired: the one held is dropped and
  /// the provider asked again, unless a fresh one is already on its way, so two clients
  /// refreshing at once fetch one token. With no key or no user set it throws a
  /// [ConfigurationException].
  Future<StreamCredentials> streamCredentials({bool refresh = false}) async {
    final who = _requireStreamIdentity(
      "Stream Chat and Video need the app's Stream key and a user: build StreamAgents with "
      'apiKey and call setUser',
    );
    if (refresh && _fetchedToken != null) {
      _dropToken();
    }
    return StreamCredentials(apiKey: apiKey, user: who.user, token: await _token());
  }

  /// What a Stream client built here asks for a fresh token with, handed [first] when it was
  /// connected.
  ///
  /// Each call is for the token it handed out last, which Stream said expired: the one held is
  /// dropped only if it is still that one. One renewed since, for another client sharing it, is
  /// handed over instead of renewed again.
  @internal
  Future<String> Function() streamTokenRenewer(String first) {
    var handed = first;
    return () async {
      if (_fetchedToken == handed) {
        _dropToken();
      }
      return handed = (await streamCredentials()).token;
    };
  }

  /// Uses [client], the app's own Stream client of this [kind], rather than building one.
  ///
  /// It is never disconnected here, and it stays across [setUser].
  ///
  /// For chat and rtc, whose `useChat` and `useVideo` are what an app calls.
  @internal
  void give(String kind, Object client) {
    _given[kind] = client;
  }

  /// Refuses the app's own [client] Stream client, connected as [connected], unless that is the
  /// user set, since what it opens, [what], would be somebody else's.
  ///
  /// With no user set it is refused too: it can only be the last user's, who signed out. Throws
  /// a [ConfigurationException].
  @internal
  void checkConnectedAs(String client, String connected, String what) {
    final user = this.user;
    if (connected == user?.id) {
      return;
    }
    throw ConfigurationException(
      'the $client client is connected as $connected but '
      '${user == null ? 'no user is set' : 'setUser named ${user.id}'}: connect it as the same '
      "user, or the $what is somebody else's",
    );
  }

  /// The Stream client of this [kind]: the one the app gave, or the current user's.
  ///
  /// The current user's is the one for this key, already built or built now by [open].
  /// Sessions asking at once share one opening, and one that fails to open is opened again by
  /// the next to ask. None is opened while the last user's are still being disconnected, and a
  /// session waiting on one that the user signed out of or changed from is not handed it, and
  /// throws a [ConfigurationException] instead.
  ///
  /// For chat and rtc.
  @internal
  Future<T> shared<T extends Object>(
    String kind, {
    required Future<T> Function(StreamCredentials credentials) open,
    required Future<void> Function(T client) disconnect,
  }) async {
    if (_given[kind] case final T client) {
      return client;
    }
    final who = _requireStreamIdentity(
      '$kind connects to Stream rather than to the router, so it needs the app\'s Stream key and '
      'a user: build StreamAgents with apiKey and call setUser',
    );
    final key = '$kind:$apiKey:${who.user.id}';
    final entry = _built.putIfAbsent(key, () {
      final leaving = _leaving;
      late final _Built built;
      built = _Built(
        who.user.id,
        (() async {
          // Only awaited once something has been let go: an `await` always yields, so until
          // then the opening starts now, as the user it is kept under. After that it yields,
          // and the check below catches a user change meanwhile.
          if (leaving != null) {
            await leaving;
            // Let go while it waited: the user changed or signed out, or the clients were
            // disconnected, so it is not opened at all, rather than as whoever is set now.
            if (built.disconnected) {
              throw _letGo(kind);
            }
          }
          return open(await streamCredentials());
        })(),
        (client) => disconnect(client as T),
      );
      return built;
    });
    final T client;
    try {
      client = await entry.opening as T;
    } catch (_) {
      if (identical(_built[key], entry)) {
        _built.remove(key);
      }
      rethrow;
    }
    if (entry.disconnected) {
      throw _letGo(kind);
    }
    return client;
  }

  /// Disconnects the Stream clients built here for the current user, once those being let go
  /// are, and none the app gave.
  @internal
  Future<void> disconnectStream() async {
    // Chained like a sign-out, so a client built while these are disconnected waits for them.
    final leaving = _disconnecting([..._built.values], after: _leaving);
    _leaving = leaving;
    _built.clear();
    await leaving;
  }

  /// Disconnects [built] once what was being disconnected before is, or hands back what was.
  ///
  /// A goodbye that throws is reported as uncaught, and the clients after it are disconnected
  /// all the same, so the next user's client does not wait on it for good. One that never
  /// finishes holds up every client opened after it.
  static Future<void>? _disconnecting(List<_Built> built, {required Future<void>? after}) {
    if (built.isEmpty) {
      return after;
    }
    for (final entry in built) {
      entry.disconnected = true;
    }
    return () async {
      await after;
      for (final entry in built) {
        try {
          await _disconnect(entry);
        } catch (error, stack) {
          // Nobody waits to hear of it, and a client left connected as somebody gone could be
          // handed the next user's token on a refresh, so it is reported rather than dropped.
          Zone.current.handleUncaughtError(error, stack);
        }
      }
    }();
  }

  static Future<void> _disconnect(_Built entry) async {
    final Object client;
    try {
      client = await entry.opening;
    } catch (_) {
      // It never opened, so there is nothing to disconnect.
      return;
    }
    await entry.disconnect(client);
  }

  Future<String> _token() async {
    if (_pendingToken case final pending?) {
      return pending;
    }
    final who = _identity;
    if (who == null) {
      throw StateError('an api key needs a user token to go with it; call setUser first');
    }
    final pending = Future<String>(who.token);
    _pendingToken = pending;
    _fetchedToken = null;
    try {
      final minted = await pending;
      if (identical(_pendingToken, pending)) {
        _fetchedToken = minted;
      }
      return minted;
    } catch (_) {
      // A token that could not be had is asked for again next time, not remembered.
      if (identical(_pendingToken, pending)) {
        _pendingToken = null;
      }
      rethrow;
    }
  }

  bool _expireToken(Map<String, String> refused, {required String? sentFor}) {
    final authorization = refused['Authorization'];
    // A request written for somebody signed out or replaced since is not theirs to send again
    // as whoever is set now. The same user set again is still them, with a new token.
    if (_byCustomer || _identity?.user.id != sentFor || authorization == null) {
      return false;
    }
    // One fetched since, or still being fetched, is kept: it is what the refused request is
    // tried again with.
    if (_fetchedToken != null && authorization == 'Bearer $_fetchedToken') {
      _dropToken();
    }
    return true;
  }

  void _set(_Identity identity) {
    if (identity.user.id.isEmpty) {
      throw ArgumentError.value(identity.user.id, 'user.id', 'a user needs an id');
    }
    final left = [
      for (final entry in _built.values)
        if (entry.user != identity.user.id) entry,
    ];
    _built.removeWhere((_, entry) => entry.user != identity.user.id);
    _leaving = _disconnecting(left, after: _leaving);
    final changed = _identity?.user.id != identity.user.id;
    _identity = identity;
    _dropToken();
    if (changed) _detachAll();
  }

  /// The guest [store] holds, or a new one: what `StreamAgents.guestUser` answers.
  ///
  /// [refused] is a token the router refused: a remembered guest holding it is renewed whatever
  /// its expiry says, and one holding another was renewed since, so it is handed back. [since]
  /// is the count of [store] the guest was set at, so a sign-out after that is seen even when
  /// the renewal starts after it.
  @internal
  Future<Guest> guest(
    GuestOptions options, {
    GuestStore? store,
    String? refused,
    int? since,
  }) async {
    // Taken before the store is read, so a sign-out at any point after it is seen.
    final generation = since ?? (store == null ? 0 : guests.generationOf(store));
    final held = store == null || options.fresh ? null : await readGuest(store);
    final expires = held?.guest.expiresAt;
    if (held != null &&
        held.guest.token != refused &&
        (expires == null || expires.isAfter(DateTime.now()))) {
      guests.remember(store!, held.guest.id);
      return held.guest;
    }
    // An id with no secret proves nothing and is ignored, so it is only sent with one.
    final secret = held?.refreshSecret;
    Future<api.GuestUser> mint() => operations.createGuestUser(
      body: api.GuestUserRequest(
        id: secret == null ? null : held?.guest.id,
        refreshSecret: secret,
        name: options.name,
        custom: options.custom,
      ),
    );
    // A secret works once, and spending it again would be answered with somebody new, so the
    // renewal it already went to is waited for, or handed back, instead.
    final answer = secret == null ? await mint() : await guests.renewing(secret, mint);
    final minted = guestOf(answer);
    if (store != null) {
      // A renewal for a refused token is for whoever the store held when it began, so it writes
      // nothing once they were signed out, even when it found the store already empty.
      if ((secret != null || refused != null) && !guests.holds(store, generation)) {
        throw const GuestRenewalException('the guest was signed out while their token was renewed');
      }
      if (secret == null) {
        // Somebody new: a renewal of whoever the store held, still running, writes nothing back.
        guests.replaced(store);
      }
      await writeGuest(store, minted, refreshSecret: answer.refreshSecret);
      guests.remember(store, minted.id);
    }
    return minted;
  }

  /// Closes the HTTP client, if this created it.
  void close() {
    if (_ownsHttp) {
      _http.close();
    }
  }

  /// What [setGuest] acts with: the token the guest came with, and once the router refused it,
  /// the one the store they came from is renewed to.
  _TokenProvider _tokenFor(Guest guest) {
    final store = guests.storeOf(guest.id);
    // A renewal is for the guest the store held when they were set, however late it starts.
    final generation = store == null ? 0 : guests.generationOf(store);
    // The token handed out last, null until the first is: asked again, it is the one refused.
    String? handed;
    return () async {
      final refused = handed;
      if (store == null || refused == null) {
        handed = guest.token;
        return guest.token;
      }
      final renewed = await this.guest(
        const GuestOptions(),
        store: store,
        refused: refused,
        since: generation,
      );
      if (renewed.id != guest.id) {
        throw GuestRenewalException(
          'guest ${guest.id} could not be renewed, so the router made another, ${renewed.id}, '
          'which the store now holds: pass it to setGuest',
        );
      }
      handed = renewed.token;
      return renewed.token;
    };
  }

  /// Forgets the token held, and any being fetched, so the next request asks again.
  void _dropToken() {
    _pendingToken = null;
    _fetchedToken = null;
  }

  /// Refuses a path with an empty, `.` or `..` segment, which is what an id like that makes.
  ///
  /// Encoding leaves such a segment as it is, and the URL would then name another path of the
  /// router, with this caller's credentials.
  void _requirePath(String path) {
    for (final segment in path.split('/').skip(1)) {
      if (segment.isEmpty || segment == '.' || segment == '..') {
        throw ConfigurationException(
          '$path has a segment that names nothing: an id or a name cannot be empty, . or ..',
        );
      }
    }
  }

  /// Who Stream Chat and Video connect as, refused with a [ConfigurationException] saying
  /// [refusal] when there is no key or no user.
  _Identity _requireStreamIdentity(String refusal) {
    if (apiKey.isNotEmpty) {
      if (_identity case final who?) {
        return who;
      }
    }
    throw ConfigurationException(refusal);
  }
}

/// Who [Backend] acts for and how to prove it, replaced whole by [Backend.setUser].
final class _Identity {
  _Identity(this.user, this.token);

  final StreamUser user;
  final _TokenProvider token;
}

final class _Built {
  _Built(this.user, this.opening, this.disconnect);

  /// The id of the user it is connected as.
  final String user;
  final Future<Object> opening;
  final Future<void> Function(Object client) disconnect;

  /// Set once it is let go or disconnected, so a session still waiting on the opening is not
  /// handed a client being disconnected.
  bool disconnected = false;
}

/// Drops the held token if it is the one a request sent with [refused] headers was refused
/// for, so the next request asks the provider again.
///
/// A token fetched since, or still being fetched, is kept. Returns false, so the 401 is final,
/// when requests go by customer id, when the user is no longer the one the request was
/// [sentFor], or when the refused request carried no `Authorization`.
bool expireBackendToken(Backend backend, Map<String, String> refused, {required String? sentFor}) =>
    backend._expireToken(refused, sentFor: sentFor);

/// What a session waiting on a client of [kind] that was let go or disconnected is told.
ConfigurationException _letGo(String kind) => ConfigurationException(
  'the Stream $kind client was let go before it was handed over, as the user signed out or '
  'changed or the clients were disconnected: set the user and ask again',
);

String _join(String base, String path) =>
    base.endsWith('/') ? '${base.substring(0, base.length - 1)}$path' : '$base$path';
