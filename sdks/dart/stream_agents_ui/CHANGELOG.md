## Upcoming

🔄 Changed

- Finished tool calls go once the agent writes; a reply keeps its failures.
- A reply's Markdown loads no image unless `imageLoading` allows it: each other one shows as an
  "Image: …" link to its address, or as text when that is not a web address.

✅ Added

- `AIMarkdownImageLoading` (`never`, the default, `hosts`, `custom`; HTTPS only) and an
  `imageLoading` parameter on `AgentSessionView`, `MessageList`, `AssistantMessageItem`,
  `StreamingMessageView` and `AIMarkdownBody`.

## 0.9.0

Released with the repository's `v0.9.0`. Replaces the legacy monolithic `stream_agents` package for
Flutter text and chat apps with zero WebRTC dependencies.

💥 Breaking

- **Standardized package name (`stream_agents_ui`)**: renamed from `stream_agents` to
  `stream_agents_ui` (`package:stream_agents_ui/stream_agents_ui.dart`) to match the three-package
  workspace (`stream_agents_core`, `stream_agents_ui`, `stream_agents_voice`).
- **Self-contained Material 3 UI (zero external AI/Core UI dependencies)**: `stream_agents_ui` no
  longer depends on `stream_chat_flutter_ai` or `stream_core_flutter`. All chat UI widgets,
  message models, streaming markdown/math/code blocks, reasoning panels, tool approval & OAuth
  cards, and theming now live directly in `stream_agents_ui`: `AgentSessionView`, `MessageList`,
  `MessageComposer`, `MessageComposerController`, `AgentSessionBuilder`, `AIMessage`, `AISource`,
  `AIUIDocument`, `AIUIAction`, `ToolApprovalCard`, `ToolAuthorizationCard`, `ToolCallsPanel`,
  `AIToolCallView`, `ShowToolCalls`, `AIMathView`, `SourcesRow`, `SuggestionsView`,
  `SessionErrorState`, `OfflineBanner`, and `AITheme`.
- **WebRTC / Voice split into `stream_agents_voice`**: `stream_agents_ui` no longer depends on
  `stream_video_flutter` or `stream_webrtc_flutter`. `VoiceSession`, `VideoClients` (`useVideo`),
  `VoiceController`, `session.voice` (via `AgentSessionVoice`), `VoiceTheme`, `VoiceView`,
  `VoiceIndicator`, `VoiceControls`, `VoiceBuilder`, `VoiceSnapshot`, `VoiceGlow`, `VoiceWave`,
  `VoiceCameraPreview`, `VoiceCaptions`, and `VoiceToolApprovalCard` now live in
  `package:stream_agents_voice/stream_agents_voice.dart`, which re-exports `stream_agents_ui`.
  Text-only apps depend on `stream_agents_ui` with zero WebRTC native binaries; voice apps depend on
  `stream_agents_voice`.
- `AgentSessionController.preview` no longer accepts a `voice:` parameter; pass
  `VoiceController.preview(...)` directly to `VoiceView(voice: ...)` or access
  `previewSession.voice` from `stream_agents_voice`.
- `VoiceState` and `VoiceSession.state` are removed: `VoiceSession` has `call`, `isMuted`,
  `isCameraEnabled` and `failure`, each a `LiveValue` of its own. `voice.call` was the call and
  is now a `LiveValue`: read `voice.call.value`, and `voice.call.value != null` for `isJoined`.
- `TurnUI` says whether the model is still writing it with `isStreaming`, rather than a
  `status` string: `ui.status == 'streaming'` is now `ui.isStreaming`, and the constructor takes
  `isStreaming:` in place of `status:`. `toWireJson()` is the `customData` getter, the map a
  message's `ai_ui` field holds, as before. `raw` is removed.
- `session.toolCalls` and `session.toolCallsForTurn(turnId)` are removed: a turn's calls are
  `turn.toolCalls`, in order, each as the router last reported it, so
  `session.toolCallsForTurn(turn.id)` is now `turn.toolCalls`. Find one call by its id among the
  turns of `session.conversation`.
- `ToolCallStep` holds the call as the router last reported it: `ToolCallStep(call:, at:)`, with
  `step.call` a `ToolCallState`. `step.name` is now `step.call.tool`, `step.status` is
  `step.call.status`, a `ToolCallStatus`, `step.summary` is `step.call.progress` and
  `step.duration` is `step.call.duration`. `ToolCallStepStatus` is removed: compare with the
  `ToolCallStatus` constants, so `running` is `inProgress` or `waiting` and `completed` is
  `success`. Its status also says when a call waits for a person (`waiting`) or was
  `cancelled`, which `running` and `failed` stood for before. A router from before 2026-11-18,
  which sends no `tool_call.*` frames, shows no tool steps.
- `AgentEventKind`, `ToolCallStatus`, `SessionState`, `SessionMode`, `SessionModality`,
  `AgentResponseStatus`, `ResponseItemKind`, `ScheduledTaskState`, `ScheduledTaskCreatedBy`,
  `ScheduledTaskRunTrigger` and `ScheduledTaskRunState` are extension types that implement
  `String` rather than enums: each value is the router's name for it. A value the router added
  after this SDK shipped keeps its name, where it used to read as `unknown` (an event kind as
  null). Everything a Dart enum has is gone: `unknown`, `values` (and so `values.byName`),
  `name`, `index`, a `switch` with no `default` compiling as exhaustive, and passing one where
  an `Enum` is taken (`EnumName`, `Enum.compareByIndex`). `wire` on `AgentEventKind` and
  `ToolCallStatus` is gone too. Compare with the constants
  (`status == AgentResponseStatus.completed`), use the value itself as a `String` where its name
  is wanted (`'${session.state}'` for `session.state.name`), and give a `switch` over one a
  `default` case.
- `ResponseStatus` is now `AgentResponseStatus`, and `ItemKind` is now `ResponseItemKind`, after
  the types they belong to (`AgentResponse.status`, `ResponseItem.kind`).
- `AgentEvent.kind` is never null: an event with no constant has `AgentEventKind(type)`. Where
  `kind == null` picked out events the SDK had no name for, compare `kind` with the kinds handled.
- `ResponseItem.type` is removed: `item.kind` is the same string.
- `AgentResponse.status`, `ResponseItem.kind`, `Session.modality`, `ScheduledTask.state` and
  `createdBy`, and `ScheduledTaskRun.trigger` and `state` are required by their constructors,
  which defaulted them to `unknown`. `Session.mode` defaults to `SessionMode('')`, none reported.
- `StreamAgents.attach` is now `Sessions.attach`: `agents.sessions.attach(id, tools:, start:)`.
- `Sessions.stop(id)` is now `Sessions.close(id)`. It still stops the session, and
  `AgentSession.close()` still closes one held here.
- `AgentSession.fork` returns the new `Session` rather than an unstarted `AgentSession`, and
  no longer waits for a change of tools under way. Follow the fork with
  `agents.sessions.attach(fork.id, tools:)`, passing this session's tools to answer their
  calls.
- `Session.incognito` is now `Session.isIncognito`. `SessionOptions.incognito` and
  `ForkOptions.incognito` keep their names.
- `Backend.forgetGuest` is `@internal`: sign a guest out with `agents.forgetGuest(store)`.
- `Conversation.withoutTurn` and `Conversation.withState` are `@internal`: the SDK keeps
  `session.conversation` up to date, so read it rather than deriving one.
- `Sessions.query` and `search` take a `SessionFilter` rather than a map:
  `filter: SessionFilter.or([SessionFilter.projectId('a'), SessionFilter.projectId('b')])`.
  `SessionFilter` has `projectId`, `projectIdIn`, `agent`, `and` and `or`. Search words with
  `search(text, filter:)`, which sets the text beside the filter: a filter can no longer hold
  `text`.
- `SessionSort` is built from `SessionSort.lastMessageAt({ascending})` and `SessionSort.pinned`
  rather than a field name: `SessionSort(field: 'pinned')` is `SessionSort.pinned`, and
  `SessionSort(field: 'last_message_at', direction: 1)` is
  `SessionSort.lastMessageAt(ascending: true)`. Its `field` and `direction` are `@internal`, and
  a sort the router refuses, such as `review_score` or `relevance`, can no longer be written.
- `TokenProvider` is no longer exported: `setUser(user, token:)` takes a
  `Future<String> Function()`, written as a closure as before. `stream_video` exports a
  `TokenProvider` class, which an app naming the type had to hide.
- `Command` and its cases (`InterruptCommand`, `ToolResultCommand`, `ToolApprovalCommand`,
  `CloseCommand`) and `SessionSocket` are no longer exported, and `Backend.socketUri` is
  `@internal`: follow a session with `AgentSession`, whose `interrupt`, `decide`, `decideShown`,
  `declineLogin` and `close` send them. `stream_chat` exports a `Command` of its own.
- `LiveValueController` is no longer exported: state is read through `LiveValue`, and only the
  SDK writes it.
- `AgentSession.say` is removed. The router refuses `say` from a user's, a guest's or an
  anonymous device: it speaks nothing and sends an `error` event. Have your backend make the
  agent say something (`POST /v1/agents/sessions/{id}/say`); `interrupt()` still stops what the
  agent is saying.
- `mergeOpenUIStatements` is private: `Turn.ui` holds a reply's OpenUI program with its
  patches already merged.
- Every `failure` the SDK publishes is an `AgentsException`. `Conversation.failure` is an
  `AgentsException?` holding a `ReportedException`, rather than the `error` frame's text: read
  `failure.message` for a person, and branch on its `code` (`prompt_injection`, `invalid_image`)
  and `context` (`stt`, `llm`, `tts`, `edge`). `VoiceSession.failure` is an `AgentsException?`
  rather than an `Object?`: what Stream Video, the microphone or the camera threw is a
  `TransportException` with it as `cause`.
- `CallFailure` is now `CallFailedException`, an `AgentsException`: a call Stream Video would not
  join or change, with what it said as `message`.
- `AgentsException` has three more cases, `ReportedException`, `CallFailedException` and
  `ConfigurationException`, and an abstract `message`, so a `switch` over it with no `default`
  needs the new cases and a class implementing it needs `message`.
- `RouterErrorType` is removed, and `RouterException.type` is the `String?` the router wrote, so
  a kind it adds later still reads: compare strings, `e.type == 'rate_limited'` where it was
  `e.type == RouterErrorType.rateLimited`, and `'not_found'`, `'invalid_request'` and so on.
- `RouterException.docUrl` is the `String?` the router wrote rather than a parsed `Uri?`: call
  `Uri.parse(docUrl)` where a `Uri` is needed.
- `SocketClosedException.code` is an `int` rather than an `int?`: 1006 when the socket ended
  without a close code, where it was null.
- `ConfigurationException` replaces `StateError` and `ArgumentError` where a correct app can meet
  the refusal at runtime: `session.chat()` on a session that keeps no transcript, on a client
  connected as somebody else or on a client still connected once no user is set;
  `session.chat()` and `streamCredentials()` with no Stream key or no user; a Stream client let
  go while it opens; `guestUser` on a router
  that admits no anonymous callers; `decideShown`'s refusals, for a call the agent did not write,
  one waiting for another user or a session with no agent; an empty, `.` or `..` id; and
  `responses.items(responseId: '')`, `unwind(responseId: '')` and `rewind('')`. Catch
  `ConfigurationException` (or `AgentsException`) there instead.
- `VoiceSession.join` no longer throws its refusals: no user set, no Stream key and no client
  handed over, a video client connected as somebody else or one let go while it opens, and a
  join after `leave` or `end` or once the session ended each set `VoiceSession.failure` to a
  `ConfigurationException`. `join` threw a `StateError` or an `ArgumentError` for the first
  ones, and published a `StateError` for the last.
- `AgentSession.connection` is removed, and with it `Connection`, `NotStarted`, `Connected` and
  `Disconnected`. `isConnected` is a `LiveValue<bool>` and `failure` a
  `LiveValue<AgentsException?>`: read `.value`, or listen to `.stream` where code listened to
  `connection.stream`. A session is over once `conversation.state` is `ConversationState.ended`;
  wait for that where code waited for `Disconnected`.
- `LiveUI.overlay` returns the custom data of each reply that shows the socket's UI, by message
  id (`Map<String, Map<String, Object?>>`), rather than the messages with `ai_ui` copied in. A
  message missing from it shows its own. Show each message as
  `message.copyWith(extraData: live[message.id] ?? message.extraData)`, where
  `live = liveUI.overlay(messages)`. While neither a message nor its turn's UI changes, its
  custom data is the same map, so what you built from a reply can be kept while its map is
  identical.

🔄 Changed

- Requests and sockets follow the router's new auth contract. A request sends its token as
  `Authorization: Bearer`, and a socket sends it as the `stream-auth.<token>` subprotocol beside
  `stream-agents.v1`, so `Backend.socketUri` no longer puts any credential in the URL. With a
  `customerId`, the SDK sends an unsigned token naming the app and the user, which a router reads
  only in `noauth` mode with `DEVELOPMENT=true`; a `proxy`-mode router now refuses it.
- A session's socket that drops is opened again by itself, carrying on after the last event it
  read: a connection lost, a close with any code but 1000, three of the router's healthcheck
  intervals with nothing read, the device losing or changing its network, or 10 seconds with the
  app in the background. It is tried until it opens, with growing waits up to 25 seconds and
  none while the device is offline or the app in the background, unless a call keeps it running.
  `isConnected` is false meanwhile, `failure` stays null, readers of `events()` read on and are
  sent a `resumed` event, and tool results are sent again on the socket that opens. `failure` is
  set, and the conversation ends, only when the router refuses it for good, or a call's socket
  is closed as the router goes down. It used to end the conversation on any drop.
- `interrupt` and `decide` while the socket is opened again throw the
  `SocketClosedException` it dropped with.
- A question the router stopped answering while it restarted is asked once more, if it was asked
  in the last five minutes; a conversation kept in Stream Chat shows the person's message twice.
- `close()` while the socket is opened again stops the session with a request, once an opening
  under way is over. A socket that drops while `close()` waits for the router to hang up no
  longer sets `failure`, and the session is stopped with a request, since the close may not
  have arrived.
- `clearUser()`, `forgetGuest()` and `setUser()` with another user detach every session opened
  as the last one, as `detach()` does: its socket closes and its tools stop answering, while the
  conversation stays on the router. The first user set detaches a session opened before any
  was. The same user with a new token keeps them. They used to go on following the
  conversation with the last user's token.
- A frame over 16 MiB ends the conversation with an `UnreadableException` rather than a
  `SocketClosedException`.
- The package depends on `connectivity_plus` (`^7.0.0`), which Stream Video already brought, to
  hear the device lose its network. On Android it needs `ACCESS_NETWORK_STATE`, which the
  README already lists.
- `VoiceSession.leave` and `end` keep `isMuted` as it was. In 0.8.0 they set it to false.
- A `VoiceSession` join that works clears `failure`. In 0.8.0 it set it to the session's failure.
- A `VoiceSession` mute or camera change that works leaves `failure` as it is. In 0.8.0 it set it
  to the session's failure.
- A line the agent says as written, a call's greeting above all, is its turn in `conversation`,
  finished. It was left out, so a call's transcript began with the person's answer. One cut off
  before any of it was heard, as when the voice refused it, is taken back out.
- A `TurnMessage` keeps a tool call's step as the router keeps it in Stream Chat: the tool's
  `display_title`, its progress as `summary` while it runs, `cancelled` for a call that was
  stopped or declined, with the reason it was declined as `summary`, and `duration_ms` once it
  ended.
- `scheduledTasks.list` sends whatever state `ScheduledTaskQuery.state` names, one with no
  constant included, and leaves an empty one out. It used to throw an `ArgumentError` for
  `ScheduledTaskState.unknown`. A router that does not know the state refuses it with a
  `RouterException`.
- `RouterException.message` is a sentence for a person, "the router answered 404: no such
  session (request …)": read `reason` for the router's own words, which `message` was.
- `TransportException` reads "could not get through: …" with the cause's own words, rather than
  "could not reach the router: …" with its type name and URL, since on a voice session it also
  holds what Stream Video or the device failed with.
- Refusal texts read as they do across the SDKs: "connect it as the same user", "Stream Chat and
  Video need the app's Stream key and a user: build StreamAgents with apiKey and call setUser",
  "an api key needs a user token to go with it; call setUser first", and an id that names
  another path says so.
- `guestUser(store:)` hands back the remembered guest until their token expires, rather than
  renewing it in its last minute. A request whose token expires on the way is answered 401 and
  sent again with a renewed one, as before.

✅ Added

- `AgentSessionController` (with `closeOnDispose`, eager/lazy open, progressive attach, and
  `.preview`), `AIConversationListController`, and `MessageComposerController` - unified Flutter
  state holders with direct Stream Chat channel sync and zero external UI kit dependencies.
- `StreamAgentsFlutter.ensureInitialized()` and `FileGuestStore` - automatic Flutter app-lifecycle
  and network-connectivity reconnection, plus atomic file-backed guest persistence on `dart:io`.
- `AITheme` (`.light()`, `.dark()`, `.brand(primary:)`, `.toThemeData()`) - unified Material 3
  theming for Stream Agents chat widgets.
- `VoiceSession.agentState` - what the agent is doing on the call, for `VoiceGlow` and
  `VoiceWave` (in `stream_agents_voice`).
- `TurnUI.openUI` - the format OpenUI Lang is written in, the one whose patches are merged.
- `Turn.toolCalls` - the tools the agent called in a turn, in order, each as the router last
  reported it: the ones to show under that turn's message.
- `VoiceSession.of(session)` - joins the call of a chat moved onto it with `startVoice()`, on the
  chat's own session: no second socket, so its tools and approvals stay on one session. `leave`
  leaves the call only and the session goes on being followed; `end` closes it. A session held
  in writing has no call to join, and `of` throws a `ConfigurationException`.
- `AgentEventKind.said`, `speaking`, `modelCall`, `toolApprovalIgnored`, `toolResultIgnored`,
  `connectorUnavailable`, `resumed` and `healthcheck` - name frames the router already sends,
  which `kind` used to read as null.
- `AgentResponseStatus.refused` - a turn the prompt injection screen refused, which used to read
  as `unknown`.
- `AgentEventKind.speechStarted` and `speechStopped` - a participant started or stopped
  speaking, with the `line_id` their `hearing` and `heard` carry.
- `AgentEventKind(name)` and the other open types' constructors - name a value with no constant,
  such as `chat.on(const AgentEventKind('added_later'), handler)`.
- `AgentsException.message` - what went wrong, for a person to read, on every case: show it
  rather than `toString()`, which names the type.
- `RouterException.reason` - the router's own words, which `message` used to be.
- `ReportedException` - what the agent reported going wrong in the conversation, with the `code`
  a program branches on, the `context` that failed and a `message` that is never empty.
- `CallFailedException` - a call Stream Video would not join or change.
- `ConfigurationException` - what was asked for cannot be done as things stand, such as a
  session that ended, a client connected as somebody else or an empty id.
- `AgentTool.isCancelled` and `AgentTool.cancelled` - whether the call a tool's `run` is running
  for was cancelled, and a future that completes when it is, to pass to what the tool waits on
  (`http.AbortableRequest(abortTrigger: AgentTool.cancelled)`). A call is cancelled when the
  router stops waiting for it, its timeout passed or the person interrupted it, and when its
  session closes, detaches, is deleted or loses its socket. Before, the tool ran to the end and
  its result was thrown away.

🐞 Fixed

- Tool approval and authorization cards are only rendered on messages authored by the session's
  agent (`Session.agentId`), matching `shownToolCall` / `decideShown` trust checks.
- `responses.create` - a question whose guest token could not be renewed, so that it throws a
  `GuestRenewalException`, is taken back out of the conversation, as a token the app's provider
  could not give already was. It stayed before.
- A tool that threw told the model the error's `toString()`, so a `StateError('the order service
  is down')` reached it as "Bad state: the order service is down". The model is now told the
  error's message alone, cut to 1,024 characters with an ellipsis.
- A tool that threw an `AgentsException`, such as a `RouterException` from a call it made, told
  the model its `toString()`, "RouterException: the router answered 503: …". The model is now told
  its `message`, "the router answered 503: …".
- `LiveUI.overlay` showed a turn's UI that had no content, such as one whose `ui_completed`
  carried none, blanking the card of a reply still being written. A reply now keeps its own
  text and UI until its turn's UI has content.
- `Conversation` - a question typed on a call showed twice when the reply to it, or to an earlier
  one, began before the router heard it back, and the same words typed twice showed three times.
  Each now shows once. A question that carries what the person did in a card is still the one
  they typed, and one answered in writing is not taken for the same words said later on a call.

## 0.8.0

Released with the repository's v0.8.0.

💥 Breaking

- The user is set on the client rather than built into it. `StreamAgents(...)` and `Backend(...)`
  take no `userId` or `token`: build the client once, then `setUser(StreamUser(id:, name:,
  image:), token:)` names the user, `setGuest(guest)` acts as a guest and `clearUser()` signs
  out. `withUser` and `withGuest` are removed. `StreamCredentials.userId` is now `user.id`, and
  `Backend.userId` is `backend.user?.id`. A request, a chat or a call with no user set, or on a
  Stream client connected as somebody else, is a `StateError` rather than an `ArgumentError`.
- The HTTP client is the `Backend`'s: `Backend(httpClient:)` takes it, `StreamAgents(httpClient:)`
  hands it on, and `StreamAgents.withBackend(backend)` no longer takes one. `close()` closes it
  when the SDK made it.
- `GuestUser` is now `Guest`, and `guestUser` takes its name, custom and `fresh` as a
  `GuestOptions` value: `guestUser(options: GuestOptions(name: 'Ada'), store: store)`.
- `AgentImage.detail` is an `ImageDetail` (`auto`, `low`, `high`) rather than a string:
  `detail: 'high'` is now `detail: ImageDetail.high`.
- `AgentSession.rewind` is removed: call `session.responses.rewind`.
- `AgentSession.interim` is removed, with nothing in its place: no session asks for
  `hearing` events while somebody is part way through saying something.
- `ResponseItem.sessionId` is removed: read items through `session.responses`, whose
  `sessionId` names the session.
- The constructors of `AgentSession`, `Sessions`, `ScheduledTasks` and `SearchRouter`, and
  `Backend`'s `headers`, `requestUri`, `give`, `shared`, `disconnectStream` and `anonymous`,
  are `@internal`. Open sessions with `sessions.create`, `chat`, `voice` and `attach`, and hand
  Stream clients over with `useChat` and `useVideo`.
- `Backend.token` is private: the token provider is still passed as `token:`, and
  `streamCredentials()` hands over a fetched token.
- `Sessions.agent` is private: it is the name passed to `agents.agent(name)`.
- `VoiceCallView` and `AgentVideoView` are removed: the package ships no widgets. Draw the
  call's controls over `voice.state` with `setMuted`, `setCameraEnabled` and `end`, and call
  `voice.join()` yourself. Render the call's video from `VoiceState.call` with
  `stream_video_flutter`, added to the app's own dependencies.
- `AgentsException` has a fifth case, `GuestRenewalException`: a guest's token not renewed for
  them, because they were signed out or replaced meanwhile, or the router answered with somebody
  new. A `switch` over every case needs one more.
- `VoiceState.isJoining` and `isEnded` are removed. A join is under way until `voice.join()`
  returns; after `leave` or `end`, `join` joins nothing and sets `VoiceState.failure` to a
  `StateError` saying why.
- `VoiceSession.setMuted` before the call is joined is kept, and `join` turns the microphone on
  only if not muted. It was dropped before, and `join` always turned the microphone on.
- `VoiceSession.setMuted` while the call is being joined reaches the call as soon as it is joined.
  It was dropped before.
- A `VoiceSession` whose session ends while the call is joined, closed from another screen or
  ended by the router, leaves the call, and `VoiceState.failure` is a `StateError` saying so.
- `VoiceSession.join` once its session has ended joins nothing, and sets `VoiceState.failure` to
  a `StateError` saying so. It joined the call before.
- A `VoiceSession` whose session socket dropped while the call is joined keeps the call, since
  the agent may still be on it, and `VoiceState.failure` is the session's failure. A join, mute
  or camera change that works keeps it.
- `sessions.create` opens the session and follows it, as `chat` and `voice` do: it returns an
  `AgentSession` once the socket is open, and answers the device's tools. It returned a `Session`
  row before; read that as `session.session`. `chat` and `voice` are now `sessions.create` with
  `startVoice` false and true.
- `responses.create` takes the question back out of `conversation` only when the router refused
  it (a `RouterException` with a 4xx) or it never left the device: the token provider failed,
  also when asked again after a 401, or no connection could be opened. After a 5xx, or a
  connection lost once the question was on its way, the question stays, since the turn may
  have started and its answer may still arrive. In a browser, or with an `httpClient` that
  reads the question before connecting or sends a copy of it, every network failure of the
  question's own request keeps it. It was taken back on any failure before.
- A line heard on a call that repeats the one before it is shown, so "yes" said twice shows
  twice. Only the echo of a question typed here is skipped.
- `Conversation.said` clears `failure`, as the next reply and the next line heard already did.
- Any `Exception` the HTTP client throws, a failed TLS handshake or an app-supplied client's own
  included, is a `TransportException` with it as `cause`, except a `FormatException` for a
  request it would not build, such as a header value with a newline. Only a `ClientException`
  or a timeout was before; the rest reached the caller as they were. An `Error` an
  app-supplied client throws still does, and takes the question back.
- A request that got no answer within 30 seconds, and that the HTTP client had not started
  sending, is never sent later, and its question is taken back.
- `voice` follows the session and declares its tools whatever `SessionOptions.watch` says.
- `session.close()` no longer throws when the router is out of reach or refuses: it lets go of
  everything here, then tells the router as a best effort. A session whose socket did not carry
  the close, one the router ended or that did not hang up within 5 seconds included, is stopped
  with a request once an opening under way is over. It waits at most 15 seconds for the opening
  and 30 for the request, a token provider that never answers included. Closing a deleted
  session sends nothing.
- `sessions.create`, `chat` and `voice` stop the session when its socket cannot open for any
  reason, such as the token provider throwing, not only when the router refuses it.
- `RouterException.isServerSideOnly` is true only for a 403 with code `server_side_only`; a
  suspended account or an app that admits no guests is a 403 that is not.
- A socket the router closes with no code ends the session normally: `failure` stays null, as
  for 1000.
- An empty, `.` or `..` id throws an `ArgumentError` before anything is sent.
- A tool call's `duration` is zero when `duration_ms` is no number a `Duration` holds, rather
  than throwing; `LiveReasoning` ignores a window at an offset no thinking could reach.
- The session socket's URL carries `X-Stream-Client`, so the router counts it under the SDK.
- `AgentsException` has a sixth case, `FellBehindException`, so a `switch` over it with no
  `default` needs it. A listener of `session.events()` that falls 256 events behind reads the
  ones it holds, in order, and then gets a `FellBehindException` (`events` says how many) where
  its stream used to end as though the conversation had. The session goes on, and `events()`
  again reads what comes next.
- `responses.items(responseId: '')` and `unwind(responseId: '')` throw an `ArgumentError`
  before anything is sent. An empty id is a turn the router named none for (an incognito or
  speech-to-speech session, or the retry of a request id already taken), and it used to read
  every turn in the session as that one's. Read `items()` with no id for the whole session, or
  follow `session.events()`.

🔄 Changed

- `session.start()` - a socket the router refused leaves the session as it was: the conversation
  does not end, `connection` stays not started with no `failure`, `events()` listeners stay, and
  calling `start()` again tries again. `say`, `interrupt` and the other commands throw a
  `StateError` meanwhile, as before `start()`, where they threw a `SocketClosedException`.
  Before, it ended the conversation and every later `start()` threw the same error. A refused
  socket is dialled once more with a fresh token before `start()` throws, since an expired token
  is the likeliest reason for it.
- `session.on(kind, handler)` calls its handler for every event of its kind, however far a
  paused subscription fell behind, where it used to stop once 256 events of any kind waited.
- `forgetGuest` also clears the user, so signing a guest out is one call, and `Backend.forgetGuest`
  does the same. It also disconnects the Stream Chat and Video clients the SDK connected for them.
  A guest from the store set again afterwards keeps the token they came with.
- `StreamCredentials` and `Guest` never print their token: `toString()` shows who they are and
  `[redacted]`.
- `Guest` equality also compares `name`, `custom` and `expiresAt`, not only `id` and `token`.
- `StreamUser` with an empty id, and `Guest` with an empty id or token, fail an assert where
  they are made. A stored guest with either empty is unreadable, so a new one is minted.
- `StreamCredentials` are equal when the key, the user and the token are, so a renewed token is
  a new credential. They were equal only to themselves.
- `useChat` and `useVideo` keep the app's client whoever `setUser` names next. A client connected
  as somebody other than the user set, or still connected once no user is set, is refused by
  `session.chat()` and `VoiceSession.join()` rather than when it is handed over.

✅ Added

- `FellBehindException` - what a listener of `session.events()` that fell 256 events behind
  gets after the events it held.
- `StreamUser` - the user's id, name and image. Stream Chat and Stream Video show the name and
  picture.
- `setUser`, `setGuest` and `clearUser` - change who one `StreamAgents` (or `Backend`) acts for
  while the app runs, such as on sign-in and sign-out. `Backend.user` is who it acts for.
  Signing out with `clearUser`, or `setUser` with another user, disconnects the Stream Chat and
  Video clients the SDK connected for the last user, and `session.chat()` or `voice.join()` still
  waiting on one throws a `StateError`; a new token for the same user keeps them.
- `GuestOptions` - a new guest's name and custom data, and `fresh` to mint one whatever is
  remembered.
- `Backend(httpClient:)` - the HTTP client the router is asked over; one passed in is the app's
  and is never closed.
- `Backend.close()` - closes the HTTP client, if the `Backend` made it.
- `StreamUser` equality - equal when the id, the name and the image are.
- `ToolCall.run` - whether this device is the one to run a tool call; every watcher of a session
  is sent every call.
- `ImageDetail` - how closely the model looks at an `AgentImage`: `auto`, `low` or `high`.
- `agents.attach(sessionId, start: false)` - returns before the socket opens, so a screen can
  show the conversation's channel meanwhile; `session.start()` then opens it.
- `SessionOptions.watch` - false opens a session with no socket and no tools declared; turns go
  through `responses.create`, and `say`, `interrupt`, `events` and `addTools` throw a
  `StateError` saying so.
- `session.detach()` - closes this device's socket and leaves the session running, for a
  screen following a conversation something else holds.
- `StreamAgents.scheduledTasks` - list, change, pause, resume and delete the user's scheduled tasks.
- `session.interrupt(requestId:)` - stops only the reply answering that request.
- `session.say(text, interrupt: true)` - stops what the agent is saying first.
- `session.addTools` and `session.removeTool` - change a running session's tools.
- `AgentTool.typed` - a tool whose arguments its `fromJson` reads into a class of yours.
- `ToolCallState.displayTitle` and `title` - what a call is doing: its latest progress update
  while it runs, such as "Comparing 40 flights", otherwise its display title, such as "Checking
  the weather", falling back to the tool's name.
- `session.toolCallsForTurn(turnId)` - the calls one agent turn made, to show under its message.
- `session.shownToolCall(messages, toolCallId)` - the tool call the agent's own reply in the
  channel shows waiting for this user, for `decideShown`. A card another member posted, or one
  asking somebody else, is never read, so its arguments never reach a tool on this device.
- `ShownToolCall.writtenBy` and `targetUserId` - who wrote the message showing the call, and
  whom its step waits for. `writtenBy` is required. `decideShown` throws an `ArgumentError`, and
  sends and runs nothing, for a call written by anybody but `Session.agentId` or waiting for
  another user than `backend.user`, and a `StateError` on a session whose `agentId` is empty.
- `ConnectorScopeRequired.authorizationUrl` - what an app opens to finish a connector step-up, in
  a session opened with a `returnUrl` in the app's own scheme.

🐞 Fixed

- `session.start()` - off the web, a router that cannot be reached throws a `TransportException`
  and can be started again. It threw the platform's own exception, the session never started,
  and `chat` and `voice` left the session they had opened running on the router; they now stop
  it, as for a refused socket.
- A guest from `guestUser(store:)` kept working only a day: once the router refused their token,
  every request failed until the app restarted, and asking for the guest again sent the expired
  token. `setGuest` now renews the token through the store when the router refuses it, a guest
  from a store asks for guests anonymously with the refresh secret, and two renewals at once
  spend the secret once.
- A guest signed out with `forgetGuest`, or replaced by a fresh guest, while their token was
  being renewed was written back to the store, so the next launch signed them in again. The
  renewal now leaves the store as it is, and the request or `guestUser` call it was for throws a
  `GuestRenewalException`, which `VoiceSession.join` reports in `VoiceState.failure`.
- Once the token expired, the Stream Chat and Video clients the SDK built each renewed it, the
  second throwing away the token the first had just been handed. The second now takes it, so an
  expiry costs one renewal (for a guest, one refresh secret) rather than two.

## 0.7.0

First release of `stream_agents`, the Flutter client for Stream Agents, versioned with the
repository's 0.7.0 release. It holds what were
`stream_agents_core`, `stream_agents_chat` and `stream_agents_rtc`, with the same API, behind one
import: `package:stream_agents/stream_agents.dart`.

🔄 Changed

- It is a Flutter package, so a CLI or a server-side Dart process, which could use
  `stream_agents_core` and `stream_agents_chat`, cannot use it.
- An app gets `stream_chat` and `stream_video_flutter` with it whether it writes or talks, so
  both must resolve beside the app's own dependencies.

✅ Added

- `StreamAgents` - the client for one user: opens a written or spoken conversation with an agent
  (`agent(name).chat()`, `agent(name).voice()`), finds past conversations (`sessions`) and signs
  in guests (`guestUser`).
- `AgentSession` - one conversation: send a message with `responses.create`, follow it with
  `conversation`, and `rewind`, `fork`, `update`, `close` or `delete` it.
- `Conversation` - the transcript and what the agent is doing, as a `LiveValue` that a
  `StreamBuilder` renders.
- `AgentTool` - tools that run on the device; the agent sees only what they return.
  `AgentTool.withPictures` returns pictures as well as text.
- Tool approvals with `session.decide`, and connector sign-ins with `SessionOptions.returnUrl`
  and `session.declineLogin`.
- `SessionOptions` - memory of the user across sessions, the time zone, incognito sessions and
  the other settings of a session.
- `session.chat()` - the Stream Chat `Channel` a text or voice session is kept in, to render with
  `stream_chat_flutter_ai` or read with `stream_chat`.
- `agents.useChat(client)` - opens the channels on the app's own `StreamChatClient`. Without it,
  the SDK connects one for the user and reuses it for that user's sessions, and
  `agents.disconnect()` closes it.
- `LiveReasoning` - puts an agent's reasoning back together, step by step, from the live
  message updates.
- `VoiceSession` - starts a spoken conversation (`VoiceSession.start`) or attaches to one already
  running (`VoiceSession.attach`), and joins this device to the agent's call: `join`, `setMuted`,
  `setCameraEnabled`, `leave` and `end`.
- `VoiceCallView` - the call's controls: mute, camera and hang up.
- `AgentVideoView` - the device camera with the agent's video inset beside it.
- The agent can look through the camera: with the camera on, the session answers the agent's
  vision skill with pictures of the call's video, taken when it asks.
- `agents.useVideo(client)` - joins the calls on the app's own `StreamVideo`. Without it, the SDK
  connects one for the user and reuses it for that user's calls, and `agents.disconnect()` closes
  it.
