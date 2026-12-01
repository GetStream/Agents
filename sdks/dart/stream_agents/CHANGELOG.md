## Upcoming

💥 Breaking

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

✅ Added

- `agents.attach(sessionId, start: false)` - returns before the socket opens, so a screen can
  show the conversation's channel meanwhile; `session.start()` then opens it.
- `SessionOptions.watch` - false opens a session with no socket and no tools declared; turns go
  through `responses.create`, and `say`, `interrupt`, `events` and `addTools` throw a
  `StateError` saying so.

- `StreamAgents.scheduledTasks` - list, change, pause, resume and delete the user's scheduled tasks.
- `session.interrupt(requestId:)` - stops only the reply answering that request.
- `session.say(text, interrupt: true)` - stops what the agent is saying first.
- `session.addTools` and `session.removeTool` - change a running session's tools.
- `AgentTool.typed` - a tool whose arguments its `fromJson` reads into a class of yours.
- `ToolCallState.displayTitle` and `title` - what a call is doing: its latest progress update
  while it runs, such as "Comparing 40 flights", otherwise its display title, such as "Checking
  the weather", falling back to the tool's name.
- `session.toolCallsForTurn(turnId)` - the calls one agent turn made, to show under its message.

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
