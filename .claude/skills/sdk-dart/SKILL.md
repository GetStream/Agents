---
name: sdk-dart
description: How to build and extend the Flutter SDK in sdks/dart. Read this before changing stream_agents_core, stream_agents_ui, stream_agents_voice, the generative-UI host or the A2UI and OpenUI renderers (stream_agents_a2ui, stream_agents_openui), or before adding a Dart client for a new endpoint.
---

# Dart SDK conventions

The per-language half of [sdk](../sdk/SKILL.md). It records the decisions the packages in
[`sdks/dart`](../../../sdks/dart) already follow, so a change lands consistently rather than
re-litigating them. It is a **client-side** SDK: what a phone, a browser or a desktop app does.
Folder sync, dispatch and writing configs are backend work and stay out.

Dart 3.12 and Flutter 3.44 are the floors, because Stream Chat 10.4's are; Stream Video 1.6's
are lower.

## The packages

A Dart pub workspace in `sdks/dart`: five published packages, all at one version, and two
unpublished conformance packages:

```
sdks/dart/stream_agents_core   Pure Dart: generated client, socket, conversation state, tools,
                               guests, sessions, search router (zero Flutter/WebRTC deps)
sdks/dart/stream_agents_ui     Flutter text/chat SDK (re-exports stream_agents_core):
                               lib/src/chat     Stream Chat channel sync, AIMessage, Photos
                               lib/src/flutter  app lifecycle, connectivity, FileGuestStore
                               lib/src/state    AgentSessionController, MessageComposerController,
                                                AIConversationListController
                               lib/src/ui       AgentSessionView, MessageList, MessageComposer,
                                                AgentSessionBuilder, AITheme;
                                                generative_ui/: the host (AIUIHost, AIUIView)
                               (zero WebRTC / voice UI / Stream Video / stream_chat_flutter_ai /
                                stream_core_flutter deps; exposes minimal lib/internal.dart)
sdks/dart/stream_agents_a2ui   A2UI 1.0 renderer (A2UIRenderer), on stream_agents_ui, a2ui_core
                               and Stream's design system (stream_core_flutter)
sdks/dart/stream_agents_openui OpenUI Lang 1.0 renderer (OpenUIRenderer), on stream_agents_ui and
                               Stream's design system (stream_core_flutter, stream_core);
                               its chart components in lib/src/chart (fl_chart)
sdks/dart/stream_agents_a2ui_conformance    unpublished: A2UI's upstream suites @ b3ac429
sdks/dart/stream_agents_openui_conformance  unpublished: OpenUI Lang's spec and generated fixtures
sdks/dart/stream_agents_voice  Flutter voice & camera SDK (re-exports stream_agents_ui):
                               lib/src/rtc      VoiceSession over Stream Video, camera shots,
                                                speaker/presence/caption trackers
                               lib/src/state    VoiceController & AgentSessionVoice (session.voice)
                               lib/src/ui       VoiceView, VoiceIndicator, VoiceControls,
                                                VoiceBuilder, VoiceGlow, VoiceWave,
                                                VoiceCameraPreview, VoiceCaptions,
                                                VoiceToolApprovalCard, VoiceTheme
```

Each area is self-contained: `lib/src/<area>` and `test/<area>` hold all of it, and the only way
in from another area is its barrel. `dart run tool/check_boundaries.dart` (from `sdks/dart`, run by
CI and the release) enforces:

1. `stream_agents_core` has zero Flutter, `dart:io`, or Stream SDK imports.
2. `stream_agents_ui` has zero WebRTC / `stream_video_flutter` / `stream_agents_voice` dependencies
   in `pubspec.yaml`, `lib/`, `test/`, and `example/`. Inside `stream_agents_ui`, `chat` and
   `flutter` reach no sibling areas; `state` reaches `chat` and `flutter`; `ui` reaches `chat`,
   `flutter`, and `state`.
3. `stream_agents_voice` only reaches `stream_agents_ui` and `stream_agents_core` via their public
   barrels or `internal.dart` (never `src/`). Inside `stream_agents_voice`, `rtc` reaches no
   sibling areas; `state` reaches `rtc`; `ui` reaches `rtc` and `state`.
4. Across areas, only through the area's barrel (`package:<pkg>/src/<area>/<area>.dart`); inside
   one, relative imports.
5. Each renderer (and its conformance package) reaches `stream_agents_ui` only through its barrel
   and `internal.dart`, and never imports `stream_chat_flutter_ai*`, `stream_chat`,
   `stream_video_flutter`, `stream_agents_voice` or the other renderer. The renderers, and only
   they, use Stream's design system (`stream_core_flutter`, `stream_core`); `stream_agents_ui` and
   `stream_agents_voice` refuse both. `a2ui_core` and `json_schema_builder` are `stream_agents_a2ui/core`'s; `fl_chart` is
   `stream_agents_openui/chart`'s, an area that imports nothing else from its package, so it can
   move to `stream_agents_ui` later without a breaking change.
6. `stream_chat` is `stream_agents_ui/chat`'s; `connectivity_plus` is `stream_agents_ui/flutter`'s;
   `image` is `stream_agents_ui/chat`'s and `stream_agents_voice/rtc`'s; `stream_video_flutter`
   lives exclusively in `stream_agents_voice`.
7. Stream's packages take a caret range from a tested floor (`stream_video_flutter: ^1.6.0`,
   `stream_chat: ^10.4.0`), as Swift's `from:` and JavaScript's `^` do: a published package
   pinned to one version would refuse every app on another patch. Raising a floor is a
   deliberate change: read the changelog, rerun the rtc tests, and check the APIs used (listed
   below) in the new source. The examples pin exact versions, as apps may.
8. `pubspec.lock` is gitignored in `sdks/dart`: a library leaves resolving to the app.

Stream Video's singleton: use `StreamVideo.create`, never the `StreamVideo(...)` factory, which
installs a process-wide instance and collides with a host that has its own.

## Stream is set up once

The key, and the user and token `setUser` is given, are the one identity for the router, Stream
Chat and Stream Video. The client is built without a user, as in Swift and Kotlin:
`setUser(StreamUser(id:, name:, image:), token:)` names one, `setGuest(guest)` acts as a guest
(Dart has no overloading, so not a `setUser` taking a guest), and `clearUser()` (or
`forgetGuest`, which also clears the store) signs out. `StreamUser` is not `User`, which
`stream_chat` and `stream_video` both export. An empty id fails an assert where the `StreamUser`
(or `Guest`, which also needs a token) is made, and `setUser` refuses one with an `ArgumentError`
in a release build, where asserts do not run.

`Backend` follows Kotlin's shape: one `_identity` (user and token provider) replaced whole by
`setUser` and cleared by `clearUser`, a token fetched single-flighted once and reused across router
requests, socket handshakes and Stream clients, refreshing only on an HTTP 401 (with a single retry)
or `streamCredentials(refresh: true)`. Setting or clearing the user drops the token held, and a
fetch started for the previous user is never kept. `Backend.shared(kind, open:, disconnect:)` holds
one built client per `kind:apiKey:user.id`: sessions asking at once share one opening, which starts
at once so it opens as the user it is kept under, and one that failed to open is opened again.
Signing out (`clearUser`, `forgetGuest`) lets every built client go, and `setUser` with another user
id lets the last user's go: each is taken out of `_built` at once and disconnected by one background
future, `_leaving`, after any earlier one, reporting a goodbye that throws as uncaught and
disconnecting the rest all the same. An opening let go while it waited is never opened. An opening
waits for `_leaving` when there is one, so two of a kind are never connected at once; a session
still waiting on a client that was let go gets a `ConfigurationException`, as on `disconnect()`, which lets go
the same way and waits for `_leaving`. The same user with a new token keeps them. As in Swift and
unlike Kotlin, `clearUser` keeps `Backend.guests`, so a guest set again after it is still renewed
through their store. `Backend.forgetGuest` clears the store and forgets its guests, so one set again
after it keeps the token they came with, and a renewal for a guest set before it writes nothing
back. `Backend.give` holds the app's own client by kind, kept whoever signs in, which `disconnect()`
never touches. Beside a `customerId` the key is Stream's alone and the router is reached by customer
id, with an unsigned token (`Backend.unsignedToken`: `kind`, `app_id`, `user_id`) that only a
router in `noauth` mode with `DEVELOPMENT=true` reads.

- `chat`: `agents.useChat(client)` and `session.chat()`, which answers the
  conversation's `Channel`, unwatched. A session with no conversation is a `ConfigurationException`.
- `rtc`: `agents.useVideo(client)` and `VoiceSession.join()`, which joins the
  session's `callType:callId`. Leaving disposes nothing.
- Dart has no overloading, hence `useChat` and `useVideo` rather than Kotlin's `use`. A
  missing key or no user set is a `ConfigurationException` from `Backend.shared` and
  `streamCredentials()`. `Backend.checkConnectedAs` refuses a client handed over that is
  connected as somebody other than the user set, or still connected once no user is set, with a
  `ConfigurationException`; `session.chat()` throws it and `VoiceSession.join()` publishes it in
  `VoiceSession.failure`, rather than at hand-over, since the user can change after it. `join()`
  throws no refusal, since an app calls it unawaited.
- Chat connects `stream.User(id, name, image)` and video `User.regular(userId, name, image)`,
  so both show the user's name and picture.

`shared`, `give`, `headers`, `requestUri`, `disconnectStream`, `anonymous`, `operations`, `guest`
and `guests` are `@internal`, as are the constructors of `AgentSession`, `Sessions`,
`ScheduledTasks` and `SearchRouter`: an app reaches them through `StreamAgents`, `useChat` and
`useVideo`. The token provider is private (in `_identity`): it is passed to `setUser` as `token:`
and never read back. `setUser` takes `Future<String> Function()` rather than a named type:
`stream_video` exports a `TokenProvider` class, and `stream_chat` keeps its typedef unexported.
`socketUri` is `@internal`, and `socket.dart` and `command.dart` are not exported: following a
session is `AgentSession`'s, and `stream_chat` exports a `Command` of its own.

## State

`LiveValue<T>`: a `value` and a `stream` that emits the current value first, then each change.
`LiveValueController`, which writes one, is not exported: only the SDK sets state. It skips
equal values and conflates while a listener is paused. No
dependency on provider, riverpod, bloc or rxdart — a host adapts it in a line, such as a
`StreamBuilder` over `stream` with `initialData: value`, without which its first frame has no data.

The state machine is an **immutable value**, `Conversation`, with `apply(event)` returning the
next value (or `this` when nothing changed, so equality skips a rebuild). That is what makes it
testable without a network, and it is where new event handling goes.

A `responded` with `pending_work` leaves its reply open (`Turn.isDone` false, a private `_owed`)
and `state` `Responding`, until the turn that carries it on begins (a `responding` for a turn an
early frame began adds no second turn, but still carries it on), or once a call of it was
stopped (cancelled without `rejected_at`) and none is still running or waiting, before or after
the `responded`. The last skill it waited on settling with nothing to tell ends it too, unless a
call of it was not stopped, since Dart alone knows that no reply follows then. An `error` in `llm` ends every open reply as an
interrupted one; any other context, or none (the router refusing a frame it could not read),
ends nothing. `failure` clears only on a question or a `responding`. `left` still ends the
conversation: the router drops the `left` of an agent a switch of voice moved off
(`acceleration/internal/session/session.go`, `consume`). A `joined` with `on_call` false, after
one that said true, ends every owed reply with no call running or waiting: on a call each
`responded` is owed while it is spoken, and nothing carries it on once the call ends.
`VoiceController` stops voice on leaving only while `isOnCall`, as Swift's and Kotlin's voice
state do. `Conversation.isOnCall` (read as
`AgentSession.isOnCall`) starts from `session.callId` and follows `joined`'s `on_call`; an answer
to `startVoice`, `stopVoice` or `update` sent before a `joined` read since does not undo it
(`onCallReports`, `onCallAnswering`). A reconnected socket's `resumed` with `complete` false
ends the open replies, owed ones too, and reads the session again for whether the agent is on
the call (`_readOnCall`), since the `joined` saying so may be among the frames lost.

`AgentSession.events()` hands each caller its own bounded stream (256), and ends a listener
that falls that far behind with `FellBehindException`, after the events it holds, rather than
buffering without bound or finishing as though the session had. `on()` is not bounded: its
subscriber is sent only its kind, and its handler runs as each event arrives. Never one shared
broadcast stream property. Answering a tool call does not depend on anybody listening: it
happens inside `AgentSession`'s own read loop.

## The socket

`package:web_socket`, one read loop per connection.

- A close with 1000 (the router's "the session ended"), one naming no code (1005) or one we
  asked for finishes the stream; anything else, a connection lost with no close (1006)
  included, ends it with `SocketClosedException` with the code. A frame over 16 MiB ends it
  with `UnreadableException`, which is not opened again for.
- A frame that cannot be decoded is skipped, not fatal.
- Closing is idempotent and sends 1000, a socket let go of here too: `package:web_socket` takes
  no other code below 3000 from a client, as a browser does, and the router reads 1000 and 1001
  from a client alike.
- A handshake carries none of the SDK's headers, neither `X-Stream-Client` nor `User-Agent`
  (off the web, dart:io sends its own `Dart/<version>`): `package:web_socket` takes no headers.
  The token goes as the `stream-auth.<token>` subprotocol beside `stream-agents.v1`
  (`Backend.socketProtocols`), never in the URL; `api_key` and `X-Stream-Client` are in the
  query. No `Authorization` header, as JS sends one only from a backend holding the secret.
- **A dropped socket is opened again.** Every socket asks for `resumable=true` and
  `healthcheck=true`; `AgentSession` keeps the last frame's `cursor` and reopens with it and the
  `request_id` of the last question asked through `responses`, so the router replays what was
  missed. A reconnected `resumed` is handed on; the first socket's is not. Its cursor is taken
  only when `complete` is false. `complete: false` clears `approvals` and the kept results,
  finishes a reply still being written unless its receipt says it is running, and asks an
  `interrupted` question once more under a new id if it was asked in the last 5 minutes.
- What drops it: any close but 1000/1005, three router healthcheck intervals with nothing read
  (watched from the first healthcheck of each socket, interval held to 1 s–5 min), the device
  losing or changing its network, and 10 s in the background. A call's socket closed with
  1012 stops for good, and a call is looked up (`GET /v1/agents/sessions/{id}`) before each
  attempt: ended, it stops with no failure.
- Attempts: the first at once, then 1 s doubling to 25 s, each at a random point in its second
  half, carried from one drop to the next and started over only after a socket stayed open 10 s.
  None while offline or in the background unless on a call; either coming back cuts the wait.
  No time limit. A refused reopen is dialled once more with a fresh token, then the session is
  looked up, since a refusal has no status to read: a 4xx but 429 stops with it, `ended` stops
  with none, anything else is tried again.
- Meanwhile `isConnected` is false and `failure` null; `events()` readers keep reading;
  `interrupt` and `decide` throw the drop's `SocketClosedException`. Tool results are kept
  per call until `tool_call.finished`, `tool_ran` or `tool_cancel`, and sent again on the socket
  that opens. `close()` stops over HTTP, once a reopening under way and a question being asked
  again are over; `detach()` tells the router nothing.
- `isConnected` and `failure` are `LiveValue`s, as Swift and Kotlin publish them. A session is
  over when `conversation.state` is `ended` (a `left` also says so).
- A socket that never opened is not a stopped one: a refused upgrade, or a router that cannot be
  reached, leaves the session as it was (not connected, the conversation and `events()`
  listeners kept) and `start()` tries again. A refused upgrade is dialled once more
  first, with the token it sent dropped, unless the session was closed meanwhile: with no
  status to read (see Errors), every refusal is taken for an expired token, as Kotlin takes a
  401. A socket by customer id, whose unsigned token a fresh one would not change, is dialled
  once.
- A tool result echoes `request_id` and `turn_id` only when the call carried a `request_id`; a
  bare `turn_id` routes to a path that fails for a persisted session.
- `Sessions.attach` returns once the socket is open, and throws if it cannot;
  `attach(id, start: false)` returns before, since watching an ended conversation waits seconds
  while the router carries it on, and a screen shows the conversation's channel meanwhile
  (`flutter_assistant`'s `AgentChat`). `start()` then opens it, and throws why it could not.

Frames in tests are quoted verbatim from `frameOf` in
[`sessionws.go`](../../../acceleration/internal/api/sessionws.go).

## The generated client

`tool/generate.dart` reads the spec and writes `lib/src/core/generated/api.dart`: one model
class per schema reached by an allowlisted operation, and an `Operations` class with a method
per operation. Committed, formatted, never hand-edited, **never exported**. Every public type is
hand-written in `models.dart` and mapped in `convert.dart`, so a spec field is invisible until
it is wrapped and the SDK's semver is not the schema's.

- The allowlist (`operations`, `sockets`) fails generation if an id is missing or not marked
  `x-client-accessible`. Adding an endpoint means adding its id and rerunning.
- `--check` regenerates in memory and fails if the committed file differs. Run it in CI.
- Enums are strings in generated code. A value the router sends from a set (a state, a status, an
  event kind) is an `extension type const X(String _) implements String`, as in Stream Chat's
  Flutter SDKs, with a `static const` per value the spec documents: one the router adds later keeps
  its name and equals none of them, so a `switch` over it needs a `default`. What the app sends
  (`ToolExecutor`, `ImageDetail`) stays a Dart enum.
- Dates go through `parseRouterDate`: Go writes up to nine fractional digits, Dart reads six.
- Generated `toJson` omits nulls. **Null means omit** and let the config or the router decide,
  never a copy of the server's default.
- A wrong type in an answer throws `UnreadableException` naming the field, not a `TypeError`.

## Errors

`sealed class AgentsException implements Exception`, and callers `switch` over it exhaustively.
Never classify one by parsing its message.

| Case | What it is |
|---|---|
| `RouterException` | the router answered and refused: status, `reason` (the router's words), operation; `isServerSideOnly` on a 403 `server_side_only` |
| `TransportException` | could not get through: no answer at all, and on a voice session what Stream Video, the microphone or the camera threw, as `cause` |
| `UnreadableException` | an answer that is not what the spec says |
| `SocketClosedException` | the session socket ended before the session did: `code` (1006 for a connection that ended with no close frame, 0 when the SDK raised it itself: no open socket to send on, or a frame over the size limit) and `reason` |
| `GuestRenewalException` | a guest's token not renewed for them: signed out or replaced meanwhile, or answered as somebody new |
| `FellBehindException` | a listener of `events()` fell 256 behind; its stream ended, the session goes on |
| `ReportedException` | the agent's `error` frame: `code` to branch on, `context` (`stt`, `llm`, `tts`, `edge`), `message` never empty; compared by value, since `Conversation` is |
| `CallFailedException` | Stream Video answered a join, mute or camera change with a failure rather than throwing |
| `ConfigurationException` | what was asked for cannot be done as things stand: a session that ended or keeps no transcript, a voice session that left its call, a Stream client connected as somebody else or let go while it opens, anonymous guests refused, a shown tool call that is not the agent's or not this user's, an empty id |

Every case has `message`, for a person, worded as Swift's `errorDescription` and Kotlin's
`message` are: "the router answered 404: no such session (request …)", "could not get through:
…" (the cause's words, without its type name), "could not read the router's answer: …", "the
session socket closed (code): reason". A `ConfigurationException`'s text matches the reference's
for the same refusal. `toString()` names the type for a log.

Which to throw (agreed 2026-12-01):

- An `AgentsException` for anything a correct app can hit at runtime: a router answer, session
  data, another client's state, timing.
- An `ArgumentError` for a value the caller wrote that is never valid (a constructor with no key,
  a region name, a filter only a backend may send), thrown before any I/O.
- A `StateError` for a call order that is always wrong: a router request before `setUser`, a
  command before `start()` or on an unwatched session. Stream Chat and Video with no key or no
  user are a `ConfigurationException` instead, as in Swift and Kotlin.
- Every published `failure` (`AgentSession`, `Conversation`, `VoiceSession`) is an
  `AgentsException?`. `AgentsException.reporting(error)` (`@internal`) is the one mapping: an
  `AgentsException` as it is, anything else a `TransportException` holding it.

Swift and Kotlin throw `configuration`/`Configuration` for every refusal, the argument and order
mistakes included; Dart keeps `ArgumentError` and `StateError` for those, and keeps
`GuestRenewalException` where they use `Configuration`. Kotlin's `ChatFailed` has no Dart case:
Dart's chat connect throws rather than answering a `Result`.

`RouterException` also carries the envelope `{"error": {"message", "type", "code", "doc_url"}}`
as `type` (the router's string, such as `rate_limited`, so a kind added later still reads), `code` (an open string
to branch on), `docUrl` (the router's string, null when the body was not the router's) and `requestId` (the `X-Request-Id` header, what a 500 is quoted by),
and `retryAfterSeconds`, the `Retry-After` header as whole seconds (null for a date).
`_refusalOf` in `wire.dart` reads it by hand, since the generator only reaches request and
success schemas; any other body keeps its trimmed text (at most 1000 characters) or the
status phrase as the message, with the request id and the wait and nothing else. A refused socket
handshake stays a `TransportException`: `package:web_socket` gives a message only, no status,
headers or body. Its `cause` is a `RefusedUpgrade`, hidden from the barrel, which is how
`AgentSession` tells a refusal from a router it could not reach (off the web, the platform's
own exception, also wrapped in a `TransportException`).

## Public API

```dart
final agents = StreamAgents(url: url, customerId: 'acme');
agents.setUser(const StreamUser(id: 'ada', name: 'Ada'), token: tokenProvider);
final session = await agents.agent('support').sessions.create();
```

The constructor does no I/O and takes no user: one client lives as long as the app, and the
user changes on it, never by building a copy. Advanced forms take an options value (`SessionOptions`,
`ForkOptions`, `ScheduledTaskQuery`), not thirty named parameters.

Names chosen to not collide with what a Flutter app imports: `StreamUser` (not `User`), `SearchRouter` (not `Router`),
`AgentImage` (not `ImageSource`), `SessionFilter` (not `Filter`). The socket's commands are
internal, since Stream Chat exports a `Command`.

Guests: `guestUser(options: GuestOptions(...), store:)` reuses what the `GuestStore` holds
until its token expires, as Swift, Kotlin and JS do, then asks again with its id and the `refresh_secret` stored
beside it (`readGuest` and `writeGuest` keep it off the public `Guest`). A secret works once, so
whatever comes back replaces what was stored; one lost or spent gets a new guest, and two
renewals at once share one request (`Backend.guests`, by secret). The store is the host's
(shared preferences, secure storage); `MemoryGuestStore` is for tests and CLIs. There is no
file store, since core does not import `dart:io`.

A guest's token lasts a day (`guestTokenValidity`, `acceleration/internal/api/guests.go:31`), and
the router refuses an expired one in auth, before the guest handler reads the refresh secret. So
`setGuest` acts with a provider that hands out the guest's token and, asked again after the router
refused it, renews it through the store the guest came from (`Backend.guests` remembers which),
throwing a `GuestRenewalException` when the renewal answers with somebody new. While acting for a
guest from a store, a guest mint goes anonymously (`Backend.anonymous`): the secret is the proof. A
guest from no store keeps its token. `Backend` owns the HTTP client (`Backend(httpClient:)`, closed
by `close()` when the SDK made it) and mints guests itself (`Backend.guest`), which
`StreamAgents.guestUser` delegates to.

## Views

`stream_agents_ui` and `stream_agents_voice` ship self-contained Material 3 Flutter widgets and
headless builders (`AgentSessionBuilder`, `VoiceBuilder`) with zero dependency on
`stream_chat_flutter_ai` or `stream_core_flutter`. `AgentSessionController` syncs directly with the
session's Stream Chat channel (or incognito turns) via internal `AIChannelSync`, exposing reactive
`ValueListenable`s for `AIMessage`s, composer state, tool calls, and approvals:

- A text session's reply is a message marked `ai_generated`, with `generating` true until done.
- Its steps are `ai_reasoning` and `ai_tool_call` attachments, in order: `MessagePart.parseAll`
  over `(type: attachment.rawType, payload: {'id': attachment.id, ...attachment.extraData})`.
- A reasoning step stores only its opening. The whole of it comes a window at a time on the
  `message.updated` events; `LiveReasoning` in `chat` puts it back together, and
  `AIMessage.reasoningText` reads it.
- A tool that asks first is answered directly via `AgentSessionController.decideTool`, which asks
  `session.shownToolCall(messages, id)` for the reply showing the call `awaiting_approval` and
  calls `session.decideShown` with it, or `session.decide` for a call only the session holds.
  `shownToolCall` (in `chat`) reads only a reply whose author is `Session.agentId`, and a step
  whose `target_user_id` is empty or `backend.user`'s id: anybody in the channel can post a card.
  `decideShown` checks the same on the `ShownToolCall` it is handed (`writtenBy`,
  `targetUserId`) and throws a `ConfigurationException` before sending anything, as it does when
  `Session.agentId` is empty. "This user" is
  `backend.user?.id`, never `Session.userId`: the router fills that with the name the agent joined
  the call as (`vision-agent` by default), for a text session too; on a call, by an
  `VoiceToolApprovalCard` / `ToolApprovalCard` over `session.approvals`. A call the
  router holds itself (a connector's under `require_approval`, the agent's scheduling tools for a repeating task, #2533) never
  reaches `approvals`, so only `decideShown` answers it.
- An incognito session has no channel, and `chat()` throws. `Conversation` folds
  `reasoning_delta` and each call's `tool_call.*` state (never `tool_started`, `tool_updated` or
  `tool_ran`, which the router sends beside it) into `Turn.steps` and `Turn.isDone`, as Swift's and
  Kotlin's do: a call's state lives only in its turn (`ToolCallStep.call`, `Turn.toolCalls`), with
  no session-wide map. `session.turnMessages` gives the channel's message shape (`display_title`,
  progress as `summary` only while it runs, `duration_ms` once finished), and a waiting call asks
  `backend.user?.id`, not `Session.userId` (the agent's name on the call). `AIChannelSync` reads
  it directly into `AIMessage.fromTurn`.
- `said` (a line the agent says as written, a call's greeting) is a finished agent turn; an
  `interrupted` for it with no `synthesis_id` before any `speaking` is taken back out.
- `AgentSessionView` / `MessageList` lay the channel out in turns, `MessageComposer` asks and stops,
  and `VoiceView` / `VoiceGlow` / `VoiceWave` show the agent on a call.

## Generative UI

An agent's reply can carry a card in A2UI or OpenUI (see the `generative-ui` skill for how it gets
there). `AgentSessionView(ui: host)`, and `MessageList`, `AssistantMessageItem` and `VoiceView`,
draw it with an `AIUIHost`; `uiBuilder` stays and is asked first, then the host, then markdown.

```dart
final host = AIUIHost(
  renderers: [A2UIRenderer(), OpenUIRenderer()],
  components: TripComponents.all,
  send: controller.sendUIAction,   // waits until the turn is idle
);
AgentSessionView(controller: controller, ui: host);
```

The host lives in `stream_agents_ui/lib/src/ui/generative_ui/`, exported from the `ui` barrel, as
Swift keeps it in `StreamAgentsUI` and Kotlin in `:ui`. `AIUIDocument`, `AIUIAction` and
`AIUIFormat` are `chat`'s. Its members and behaviour are Swift's and Kotlin's; the wire JSON
(`capabilities`, actions, component and tool definitions) is identical:

| Dart | Kotlin | Swift |
|---|---|---|
| `abstract interface class AIUIHosting`, `final class AIUIHost implements AIUIHosting` | `AIUIHost` | `AIUIHosting`, `AIUIHost` |
| `AIUIRenderer.createEngine(host)` | `makeEngine` | `makeEngine` |
| `AIUIEngine.view(document, messageId)` (`null` shows the text), `dispose()` | `content` | `view(for:messageID:)` |
| `send: Future<void> Function(AIUIAction)`, sent in order | `(AIUIAction) -> Unit` | `async throws` |
| `runTool(name, {arguments, userInitiated})`, throws `AIUIToolException` | same | same |
| `canOpen(Uri)`, `open(Uri)`; `linkSchemes` (web and email by default) | same | no `linkSchemes` |
| `AIUIComponent<T>`: `readArguments`, `build(context, T, AIUIComponentContext)` | `Content` | `body(arguments:context:)` |
| `AIUIComponentContext.openUrl(Uri)` | same | none |
| `AIUIToolDefinition(name, description, inputSchema, isReadOnly)` | same | same |
| `AIUIView(host:, document:, messageId:)`, `AIUIEntrance` | `AIUIContent`, `AIUIEntrance` | `AIUIView`, `aiUIEntrance()` |

Dart adds `dispose()` on the engine and the host, since Flutter frees no controller, focus node or
player by leaving the tree. `lib/internal.dart` shares `AINetworkImage` and `isOpenableLink` with
the renderers, as Kotlin's `ui.internal` does; nothing else of `src/` is theirs to reach.

**The renderers** are file-for-file copies of Stream Chat's `stream_chat_flutter_ai_a2ui` and
`stream_chat_flutter_ai_openui` 0.3.0 (`GetStream/stream-chat-flutter-ai` at `01fa8b1f`), copied with
`cp -R`, with their public names unchanged. Each package's `DEVELOPMENT.md`
names the source commit and lists every file that differs from it and why (host rewiring, the
link rule, the brand bridge, the charts); a change to a copied file adds it there. The components
are drawn with Stream's design system (`stream_core_flutter`: `StreamButton`, `StreamTextInput`,
`StreamCheckbox`, `StreamSheetRoute`, `StreamNetworkImage`, `context.streamIcons`, ...), as in the
source, so an app's `StreamComponentFactory` builders apply; OpenUI's `@Sort` uses `stream_core`'s
`normalizeStringForSort`. The two renderers share nothing with each other. Golden tests were
removed on purpose.

**Theme.** `AITheme` is the only theme an app sets; nothing of `stream_core_flutter` is public.
Each renderer builds the `StreamTheme` its controls need (`a2uiStreamThemeOf` /
`openUIStreamThemeOf` in its `*_stream_theme.dart`): the design system's default for the app's
brightness, with the `AITheme`'s colours over it, installed around the card's subtree only, in
place of any `StreamTheme` the app has. Accent and on-accent are `primaryColor` /
`onPrimaryColor`; a card is `surfaceSubtleColor` and what is set into it `surfaceColor`; text,
border, error, success and warning are the `AITheme` colours of the same name; text styles, radii
and spacing are the design system's defaults. An `A2UITheme` / `OpenUITheme` (or the renderer's
`theme:`) overrides any value. Dark mode follows. (GetStream/Agents#3277 is the
alternative without the design system: Material 3 control kits and `fromAITheme`.)

**Conformance.** `stream_agents_a2ui_conformance` (A2UI's upstream suites at `b3ac429`) and
`stream_agents_openui_conformance` (the OpenUI Lang spec and 3.4 MB of generated fixtures) are
packages of their own, unlike Kotlin's, because pub ships `test/` in the published archive. Their
fixtures are used unchanged; a case that does not run is skipped with its reason in the package's
skip list. Run them with `flutter test --tags conformance`.

## rtc

The Stream Video 1.6 surface used: `StreamVideo.create(apiKey, user: User.regular(...),
userToken:, tokenLoader:)`, `makeCall(callType:, id:)`, `call.join(connectOptions:
CallConnectOptions(microphone:, camera:, cameraFacingMode: FacingMode.environment,
speakerDefaultOn: true))` (which creates the call too), `setMicrophoneEnabled`,
`setCameraEnabled(constraints: CameraConstraints(...))`, `call.leave()`, `dispose()`,
`call.state.value`, `call.getTrack(...).captureScreenshot()`.
Results are `Result<T>`; a `Failure` becomes a `CallFailedException` in `VoiceSession.failure`,
and what Stream Video throws a `TransportException` there.

- A token provider, not a token: `tokenLoader` asks the agents' token function again when the
  token expires an hour in.
- The camera starts on the back lens as a join setting, so no front-facing frame is published.
- The agent looks through the camera with the router's `get_video_frames` tool call, answered by
  `AgentSession` through `camera` and never offered to the app's tools. `camera` is a
  `CameraHandler`, `(at, limit)` to a list of `CameraPicture` records (both hidden from core's
  exports), and is public only because `rtc` is a separate area. It is `@internal` (`package:meta`), so the analyzer warns an
  app that touches it and its signature is `rtc`'s to change; `rtc`'s uses carry an `ignore`. With `camera` null the call is
  left alone (a backend video worker may own it); with `run: false` it is left alone too, as JS
  does; a `tool_cancel` drops the answer, as for the app's tools. Core reads `at_ms` and `limit`
  (1 to 8), sends the pictures oldest first as `camera-n`, and answers an empty list or a throw
  with the nothing-recent words.
- `VoiceSession` holds its session one of three ways: `start` owns it (`leave` closes it),
  `attach` watches it (`leave` detaches), and `of(session)` is handed a chat moved onto its call
  with `startVoice()` (`leave` leaves the call only, and the session stays followed). `end`
  closes it in every case. A router before #2845 sends the `left` of the agent voice moves off,
  which ends `conversation.state` but not the socket, so `VoiceSession` keeps the call.
- `VoiceSession` sets `camera` while its camera is on, and `stop`s and clears it on camera off
  (before Stream Video turns it off, so a look under way cannot finish on the pictures it took),
  `leave` and `end`. Stream Video 1.6 has no Dart hook on outgoing frames, so `CameraShots` takes
  a screenshot of the call's own track when the agent asks: `limit` pictures asked for 0.5 s apart, each
  the camera's next frame at full size (a JPEG on Android, a PNG on iOS), scaled to 1024 px and
  made JPEG q70 in `compute` (`package:image`, its JPEG and PNG decoders only, from 4.12.0, the first whose
  decoders do not throw on short data). Nothing is taken while idle and nothing kept, so
  `at` is not looked back to: the pictures come from just after the question, where iOS and
  Android send the ones from just before it. Matching them needs a native frame processor in
  `rtc` (`ProcessorProvider` and `setVideoEffects`); `camera` already carries `at` and each
  `capturedAt`, so that changes nothing public.
- A screenshot cannot be called off: its sink stays on the track until a frame comes. So a track
  that still owes a picture shares it rather than being asked again, even across the camera
  turned off and on. `stop` makes a look under way come back empty at once, even one waiting on
  a stalled track, since what a camera turned off showed is not for the agent. `captureFrame`
  writes every picture to the one `captureFrame.png` in the temp directory, so an app taking its
  own `takeScreenshot` at the same moment can swap pictures with it. Several full-size pictures pass the router's 5 MiB socket
  frame limit, which closes the socket; hence the scaling. A socket that names its `tools` must
  name `get_video_frames` too, or the router sends the call with `run: false` and drops the
  answer.
- Permissions are the host app's: `RECORD_AUDIO`, `MODIFY_AUDIO_SETTINGS`, `CAMERA`,
  `BLUETOOTH_CONNECT`, `INTERNET`, `ACCESS_NETWORK_STATE`; `NSMicrophoneUsageDescription`,
  `NSCameraUsageDescription`. Emulators do not test echo cancellation or audio routing.

## Tests

`package:test` in core and the channel's tests, `flutter_test` in rtc and the transport's, all run by `flutter test`. Never mock; assert on state and outputs,
never on a call happening.

1. **The state machine**, on real frames, with no network.
2. **The client** against a real HTTP and WebSocket server on loopback (`test/support/router.dart`
   in core; rtc has its own small one), recording what arrived.
3. **Live tests**, tagged `live` and skipped unless `VISION_AGENTS_URL` is set: real sessions, a
   real model answer, a real tool call, rewind and fork, guests, search.
4. **The posture**: `posture_test.dart` drives every public operation against the loopback
   router and checks each request against `x-client-accessible` in the spec;
   `keyed_router_posture_test.dart` (tagged `live`, skipped without `INTEGRATION_ROUTER_KEY`)
   checks a real `api_key` router answers a device 403 `server_side_only`.
   `stream_clients_test.dart` covers the shared clients.

Wait on a condition with a deadline (`_until`), never a fixed sleep.

CI is [`client-sdks.yml`](../../../.github/workflows/client-sdks.yml), on any change under
`sdks/dart`, `flutter_demo`, `flutter_assistant` or the spec: one Flutter job with the checks and
tests below, then `flutter analyze` and `flutter test` in both examples against the package as
it is in the checkout.

Flutter 3.50 deprecates `package:flutter/material.dart`. Each import of it carries
`// ignore: deprecated_member_use` rather than a global ignore, so any other deprecation still
fails the analyzer.

Docker only, pub's cache in the named volume `va-dart-pub`, with `CI=true`:

```bash
docker run --rm -e CI=true -v "$PWD":/repo -v va-dart-pub:/pub-cache -e PUB_CACHE=/pub-cache \
  -w /repo/sdks/dart ghcr.io/cirruslabs/flutter:3.44.0 \
  sh -c 'flutter pub get && dart run tool/check_boundaries.dart && (cd stream_agents_core && dart format --set-exit-if-changed . && dart analyze && dart run tool/generate.dart --check && dart test) && for p in stream_agents_ui stream_agents_a2ui stream_agents_openui stream_agents_voice; do (cd $p && dart format --set-exit-if-changed . && flutter analyze && flutter test) || exit 1; done && for p in stream_agents_a2ui_conformance stream_agents_openui_conformance; do (cd $p && flutter analyze && flutter test --tags conformance) || exit 1; done'
# live, against a router on the host
docker run --rm -v "$PWD":/repo -v va-dart-pub:/pub-cache -e PUB_CACHE=/pub-cache \
  -e VISION_AGENTS_URL=http://host.docker.internal:8080 -e VISION_AGENTS_CUSTOMER_ID=examples \
  -e VISION_AGENTS_AGENT=simple_voice_ai -w /repo/sdks/dart/stream_agents_core ghcr.io/cirruslabs/flutter:3.44.0 dart test -t live
```

## Releasing

`.github/workflows/release-sdk-dart.yml` publishes `stream_agents_core`, `stream_agents_ui`,
`stream_agents_a2ui`, `stream_agents_openui` and `stream_agents_voice`, in that order, at the one
version their `pubspec.yaml` files name, by hand or with every other SDK (see the `release-sdks`
skill); by hand it is `dart pub publish` from `sdks/dart/stream_agents_core` followed by
`flutter pub publish` from each of the others, in the same order, after the CI dry runs pass. The
conformance packages are `publish_to: none`. The first version of `stream_agents_a2ui` and
`stream_agents_openui` is published by hand, then automated publishing is enabled on their pub.dev
admin pages, as for the other three. A release sets `sdkVersion` in
`sdks/dart/stream_agents_core/lib/src/backend.dart` with the `version` in all five `pubspec.yaml`
files (and the renderers' `stream_agents_ui` constraint), since a package cannot read its own pubspec when it runs: it is the release
`X-Stream-Client` and `User-Agent` name, and a test fails until the two match. A browser sends no
`User-Agent` of the SDK's (`userAgent` is null there), since neither CORS list allows it. On
pub.dev, mark the legacy `stream_agents` package as Discontinued pointing to `stream_agents_ui`
(same manual admin page step used for the old 0.1.0 `stream_agents_chat` and `stream_agents_rtc`
packages).

## Reviewing a change

Reject it if it:

- imports `dart:io` or a Stream package into `lib/src/core`, Flutter anywhere in it but the
  device watch, or crosses areas other than through `core`'s barrel;
- exports generated code, or hand-edits it;
- adds a method for an operation the spec does not mark `x-client-accessible`;
- sends a default the caller did not choose;
- resends a command on a reopened socket, but a tool result the router has not settled, or asks
  a question again beyond the one `interrupted` re-ask;
- treats an unknown frame as fatal;
- uses the `StreamVideo` singleton factory;
- imports `stream_chat_flutter_ai`, `stream_core_flutter`, `stream_core`, or WebRTC into
  `stream_agents_ui` (or `stream_chat_flutter_ai` / `stream_core_flutter` into `stream_agents_voice`,
  or `stream_chat_flutter_ai` into a renderer);
- changes a renderer's copied file without listing it in that package's `DEVELOPMENT.md`, or
  shares code between the two renderers;
- mocks, or asserts that a method was called.
