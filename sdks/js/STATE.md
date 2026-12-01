# State: where each read moves

A draft, for review with `src/state-types.ts`. Nothing here is built yet: the package still
reads as the README says. Once it is, this table moves into the README and this file goes.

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
| `conversation.connected`, `conversation.socketError`, `session.failure`, `session.live` | `session.state` → `connection` |
| `session.toolCalls.get()` | `session.state` → `toolCalls` |
| `session.toolCalls.forTurn(id)`, `session.toolCall(id)` | `useTurnToolCalls`, `useToolCall` |
| `session.connection.get()` | `session.state` → `connection` |
| `session.speech.get()`, `session.speech.awaiting` | `session.state` → `speech`, `isAwaitingSpeech` |
| `session.speech.heard(message, now)` | unchanged |
| `session.created` | `session.state` → `session` |
| `session.voice.started` | `session.state` → `isOnCall` |
| `session.events()`, `session.on(kind)`, `session.wait()` | unchanged |
| `chat.state.connection` | the session's own: `chat.state` → `session`, then `session.state` → `connection` |
| `chat.state.usedSessionId` | `chat.state` → `isUsed`, with `chat.id` |
| `chat.state.reasoningVersion`, `reasoningMessageId`, `chat.reasoning.get(...)` | `chat.state` → `reasoning` |
| `voice.get()`, `voice.subscribe()` | `voice.state` |
| `voice.get().muted`, `.cameraEnabled` | `voice.state` → `isMuted`, `isCameraEnabled` |
| `dispatch.connection.get()`, `dispatch.active`, `dispatch.workerId` | `dispatch.state` → `connection`, `activeCount`, `workerId` |
| `client.backend.userId` | `client.state` → `user` |
| `useSyncExternalStore(store.subscribe, store.get)` | `useSessionState(session, selector)` |
| `useConnection`, `useToolCalls` | `useSessionState`, `useDispatchState` |

What a `disconnected` connection can now say: `detached`, when this client let go of a
conversation that goes on for everyone else, and `signed_out`, when the person the session was
opened as signed out.
