## Upcoming

🔄 Changed

- A reply that ends with tools or work still to come stays open, and `state` stays `Responding`
  while its calls run or wait for the person, where it went `Idle` at once. It is done once the
  turn that carries it on begins, or once a call of it was stopped and none is still running or
  waiting. A call the person declined keeps it open, since the model answers that.
- Voice stopping, here or on another device, ends every reply still owed its work, except one
  whose call is still running or waiting: on a call each reply is owed while it is spoken, and
  nothing carries it on once the call ends.
- The model failing while it writes (an `error` with `context` `llm`) ends every reply still
  open, and the agent rests, unless somebody is talking. The reply stayed open and `Responding`.
  An error from another part, such as the transcriber or the voice, still ends nothing.
- `Conversation.failure` lasts until the person asks again or a reply begins. A line heard, or
  UI being written, no longer clears it.
- A `responding` for a turn an early tool call already began no longer adds a second turn with
  the same id.
- `AgentSession.isOnCall` follows `conversation`: it starts from whether the session was opened
  on its call, then each `joined` that says so, where it only read `session.callId`, which a
  change made on another device leaves as it was.

✅ Added

- `Conversation.isOnCall` - whether the agent is on the session's call: voice started here or on
  another device, and not stopped since. It follows each `joined` that says so, and an answer to
  `startVoice()`, `stopVoice()` or `update()` sent before such a `joined` does not undo it. A
  socket that comes back having lost some of the frames it missed reads the session again for
  it.

## 0.9.0

Released with the repository's `v0.9.0`. Re-introduced as a standalone pure-Dart package with zero
Flutter or WebRTC dependencies (re-exported by `stream_agents_ui` and `stream_agents_voice`).

💥 Breaking

- Requests and WebSockets follow the router's unified JWT auth contract: HTTP requests send
  `Authorization: Bearer <token>` and sockets send `stream-auth.<token>` beside `stream-agents.v1`
  in `Sec-WebSocket-Protocol` (no credentials in the URL). With a `customerId`, the SDK sends an
  unsigned token accepted only by a router in `noauth` mode with `DEVELOPMENT=true`.
- `AgentEventKind`, `ToolCallStatus`, `SessionState`, `SessionMode`, `SessionModality`,
  `AgentResponseStatus`, `ResponseItemKind`, `ScheduledTaskState`, `ScheduledTaskCreatedBy`,
  `ScheduledTaskRunTrigger`, and `ScheduledTaskRunState` are now open `String` extension types
  rather than Dart enums, preserving values added later by the router. `ResponseStatus` is now
  `AgentResponseStatus` and `ItemKind` is now `ResponseItemKind`.
- Every published `failure` is an `AgentsException`. Added `AgentsException.message`,
  `ReportedException`, `CallFailedException`, and `ConfigurationException`; removed
  `RouterErrorType` (`RouterException.type` and `docUrl` are now `String?`, and the router's raw
  text moved to `RouterException.reason`). `SocketClosedException.code` is now a non-nullable `int`
  (`1006` when closed without a code).
- Removed `AgentSession.connection` (`Connection`, `NotStarted`, `Connected`, `Disconnected`) in
  favor of `isConnected` (`LiveValue<bool>`) and `failure` (`LiveValue<AgentsException?>`).
- Moved `StreamAgents.attach` to `Sessions.attach` and renamed `Sessions.stop` to `Sessions.close`.
  `AgentSession.fork` now returns `Session` (attach with `agents.sessions.attach(fork.id)`).
  Renamed `Session.incognito` to `Session.isIncognito`.
- Replaced raw filter/sort maps with typed `SessionFilter` and `SessionSort`
  (`SessionSort.pinned`, `SessionSort.lastMessageAt`).
- Removed `session.toolCalls` and `session.toolCallsForTurn(turnId)` in favor of `turn.toolCalls`
  and `ToolCallStep(call:, at:)`; removed `ToolCallStepStatus` in favor of `ToolCallStatus`.
- `TurnUI` now uses `isStreaming` and `customData` (replacing `status`, `toWireJson()`, and `raw`).
- Removed `AgentSession.say` (server-side only on the router) and stopped exporting internal types
  (`TokenProvider`, `Command`, `SessionSocket`, `LiveValueController`).

🔄 Changed

- Dropped session sockets now reconnect automatically with exponential backoff and cursor resume,
  replaying missed frames and resending unsettled tool results.
- `clearUser()`, `forgetGuest()`, and switching users via `setUser()` detach active sessions
  opened under the previous user.
- Spoken `said` lines (such as call greetings) are recorded as completed agent turns in
  `Conversation`.
- Frames over 16 MiB end the conversation with `UnreadableException` instead of
  `SocketClosedException`.
- `guestUser(store:)` reuses the stored guest until its token expires and renews on 401.

✅ Added

- `StreamAgents` convenience constructor parameters (`user`, `token`, `onToolError`,
  `defaultTimezone`) and `agents.dispose()`.
- `AgentTool.isCancelled` and `AgentTool.cancelled` for cooperative tool cancellation on timeout,
  interruption, or disconnect.
- `Turn.toolCalls`, `TurnUI.openUI`, `session.turnMessagesLive`, and `AgentResponseStatus.refused`.
- `AgentEventKind` constants for `said`, `speaking`, `speechStarted`, `speechStopped`, `modelCall`,
  `toolApprovalIgnored`, `toolResultIgnored`, `connectorUnavailable`, `resumed`, and `healthcheck`.

🐞 Fixed

- `responses.create` rolls back the optimistic user turn if guest token renewal fails with
  `GuestRenewalException`.
- Tool exceptions now report clean error messages (truncated to 1,024 chars) to the model instead
  of raw `toString()` prefixes.
- Deduplicated typed questions echoed back over a voice call in `Conversation`.

## 0.1.0

Initial pure-Dart release of `stream_agents_core`.
