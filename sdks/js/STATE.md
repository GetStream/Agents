# State: where each read moves

A draft, for review with `src/state-types.ts`. All five stores are built. The README still
reads as before them: this table moves into it, and this file goes, in the last commit.

Every object that holds state will expose one `StateStore` from `@stream-io/state-store` as
`state`: `session.state`, `chat.state`, `voice.state`, `dispatch.state` and `client.state`. A
page reads a slice with a selector, in React through `useSessionState(session, selector)` and
its siblings.

| Today | After |
| --- | --- |
| `session.state.get().kind`, `.skills` | `session.state` → `activity.kind`, `activity.skills` |
| `session.state.get().kind === "ended"` | `session.state` → `connection.kind === "disconnected"` |
| `session.conversation.get().turns` | `session.state` → `turns` |
| A turn's tool step: `name`, `status`, `summary`, `at`, `durationMs` | `session.state` → `toolCalls.get(step.id)` |
| `conversation.failure`, `failureContext`, `failureAt` | `session.state` → `failure.message`, `.context`, `.at` |
| `conversation.approvals`, `session.approvals` | `session.state` → `approvals` |
| `conversation.connected`, `conversation.socketError`, `session.failure` | `session.state` → `connection`, whose `cause` is the error |
| `session.live` | `isLive(session.state.getLatestValue())` |
| `session.toolCalls.get()` | `session.state` → `toolCalls` |
| `session.toolCalls.forTurn(id)`, `session.toolCall(id)` | `useTurnToolCalls`, `useToolCall` |
| `session.connection.get()` | `session.state` → `connection` |
| `session.speech.get()`, `session.speech.awaiting` | `session.state` → `speech`, `isAwaitingSpeech` |
| `session.speech.heard(message, now)` | unchanged |
| `session.created` | `session.state` → `session` |
| `session.voice.started` | `session.state` → `isOnCall`, which follows `session.call_id` |
| `session.update()`, `pin()`, `voice.start()` answers | also `session.state` → `session` |
| `session.events()`, `session.on(kind)`, `session.wait()` | unchanged |
| `chat.state.connection` | the session's own: `chat.subscribeToSession(({ connection }) => ({ connection }), handler)`, which follows it through every session the conversation moves to |
| `chat.state.usedSessionId` | `chat.state` → `isUsed`, with `chat.id` |
| `chat.state.reasoningVersion`, `reasoningMessageId` | `chat.state` → `reasoning`, by message id and step id |
| `chat.reasoning.get(messageId, stepId)` | `chat.reasoningText(messageId, stepId)` |
| `chat.liveUI` | gone: what it laid over the messages is in `chat.state` → `messages` |
| `chat.state.failure`, an `Error` | the same, with `kind`: `open` or `load`. The error itself is its `cause` |
| `AgentChatStore` | `StateStore` from `@stream-io/state-store` |
| `voice.get()`, `voice.subscribe()`, `voice.call` | `voice.state` |
| `voice.get().muted`, `.cameraEnabled` | `voice.state` → `isMuted`, `isCameraEnabled` |
| `dispatch.connection.get()`, `dispatch.active`, `dispatch.workerId` | `dispatch.state` → `connection`, `activeCount`, `workerId` |
| `client.backend.userId` | `client.state` → `user` |
| `useSyncExternalStore(store.subscribe, store.get)` | `useSessionState(session, selector)` |
| `useConnection(session)`, `useToolCalls` | `useSessionState(session, selector)` |
| `useConnection(dispatch)` | `useDispatchState(dispatch, selector)` |
| `useSyncExternalStore(voice.subscribe, voice.get)` | `useVoiceState(voice, selector)` |
| `SocketConnection` | gone: a connection is the `connection` of a state |
| `session.cameraFrames = frames` | `session.provideCameraFrames(frames)`, which returns what lets go |

What a `disconnected` connection can now say: `detached`, when this client let go of a
conversation that goes on for everyone else, and `signed_out`, when the person the session was
opened as signed out or somebody else signed in.

What reads differently, not only elsewhere:

- A tool step of a turn is `{ kind: "tool_call", id }`. Its name, status, summary and timings are
  the call's own record, `toolCalls.get(id)`, in the router's words: `in_progress`, `waiting`,
  `success`, `failed`, `cancelled`.
- `activity` is never `ended`: a session that is over says so in `connection`, and is `idle`.
- The agent leaving the call (`left`) ends nothing. A reply whose tools are still to come stays
  `responding`, and `heard` ends `listening`.
- An event from `events()` or `on()` is told after the state holds what its frame changed.
- After a socket came back, what it missed is published as one value, not a frame at a time.
- On a call, `isMuted` and `isCameraEnabled` are what the call says, also when a control of the
  Video SDK's turned the microphone or the camera on or off.
- A worker's `workerId` is undefined, not the empty string, until the router gave it one.
- `clearUser()`, and `setUser()` naming somebody else, let go of every session the client opened
  as the last person, as `detach` does. Before, such a session kept its socket, and opened its
  channel and call again on the next person's Stream clients. `session.chat()` and `video()` now
  reject for it. The same person with a new token keeps their sessions.
