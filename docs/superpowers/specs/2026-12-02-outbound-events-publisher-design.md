# Outbound events: one Publish interface

Date: 2026-12-02. Scope: `acceleration/` (the router) and `acceleration/cmd/agent`. Go 1.27.

## Why

The router sends events out along several paths: to the sockets that watch a session, to
the agent's log, to Stream Chat, and to customers' webhook URLs. Each path has its own
method name and shape (`broadcast`, `recordLog`, `Record`, `Forward`). A reader cannot
find every place that sends an event out, or tell at a glance that a call sends one.

The goal is readability and search: outbound events go through one small interface,
with one method name, so "find implementations" of the two interfaces lists every path
and `grep 'Publish('` finds every call. The signature also tells the reader whether the
event can be lost.

Swapping transports is **not** a goal. Nothing planned needs it. If it comes, the
interface keeps the change in one place, but no part of this design is justified by it.

## Goals

- One package, `internal/publish`, with the interfaces outbound event paths implement.
- One method name, `Publish`, at every call site that sends an event out, and no other
  method named `Publish` whose signature would contradict them (see "Name clashes").
- The signature says the guarantee: no `error` means "may be dropped, never waits on I/O
  or a slow consumer"; `ctx` and `error` mean "queued before it returns, or you get the
  error".
- Code that publishes depends on the interface, never on a concrete publisher: it holds or
  receives a `publish.Publisher[E]` or a `publish.DurablePublisher[E]`, given to it by
  whoever builds it. So a later change can hand it a different or an extra publisher
  (dependency injection) without touching the code that publishes. `publish.Fanout[E]` is
  how a builder combines several publishers into one; it is never a parameter or field type.
- Behaviour, wire formats, public APIs, ordering, buffering and drop rules stay exactly as
  they are.

## Non-goals

- A message bus, a router of events by name, or a registry of destinations.
- Changing any transport: Redis relay, Stream Chat REST, the Postgres forward queue, SSE.
- The paths listed in "What stays outside, and why".
- Outbound webhooks for session events. The design must leave room for one (see
  "Later"), not build it.
- Building the `Deps` getter for events of HTTP operations: no controller emits yet. The
  design fixes its shape (see "Events of HTTP operations: through `Deps`").
- Wiring session or chat events through `internal/api` `Deps`.
- Merging the two `ai_indicator` senders (`chatlog`, `conversation.sendIndicator`).
  Separate task.

## Anti-goals (failure even if it compiles)

- A slow or failing publisher holds up the conversation, or another publisher.
- A generic `Event{Type string; Payload any}` that replaces typed events with strings.
- A lossy path and a durable path behind the same signature, so a reader cannot tell them
  apart and errors get ignored by habit.
- Any change visible to a client: frame contents, frame order, cursor numbering, log rows,
  chat messages, webhook bodies or headers.
- A `*Session` that silently stops delivering events because it was built some other way
  than `Manager.newSession` (tests build `&Session{...}` literals in at least 10 files). A
  session without publishers must fail loudly (a nil interface panics on its first
  publish), never drop events quietly.

## How it works today

### Session events

`Session.consume` (`internal/session/session.go:2160`) reads each `agent.Event` from the
agent and, in order:

1. `persisted.Observe(event)`: conversation state the session reads back. Not an
   outbound event.
2. `transcript.Record(event)` when `!typed`: hands it to `chatlog.Log`
   (`internal/chatlog/chatlog.go:344`), which turns it into Stream Chat message writes and
   `ai_indicator.*` events through its own bounded queue (drops when full). The
   transcript is per agent run: `consume` receives it as a parameter, it may be nil, and
   a voice swap gives the next run a new one (`session.go:1768`, `go s.consume` at
   `:1775`).
3. `s.broadcast(event)` (`session.go:2625`), except a `Left` from an agent that is no
   longer current, which only goes to `s.recordLog(event)` (`:2193`).

`broadcast` is called 14 times in `internal/session` (non-test), including
`r.parent.broadcast` (`child_agents.go:165`) and `created.broadcast` (`manager.go:1071`,
called under the conversation's lock), and once in a test (`replay_test.go:13`):

```go
func (s *Session) broadcast(event Event) {
	s.recordLog(event)
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor, numbered := s.sequence(event)
	for id, attached := range s.watchers {
		if !attached.send(attached.form(event, cursor, numbered)) {
			s.logger.Debug("dropped an event for a watcher that is behind", "session", s.id, "watcher", id)
		}
	}
}
```

- `recordLog` (`internal/session/logs.go:61`) maps the event to a `store.AgentLog` row
  and enqueues it on the manager-wide `logRecorder` (buffer 1024, drops and counts
  `LogDrops` when full). It does nothing when `s.logs` is nil. Two tests call it directly
  (`logs_test.go:21`, `:52`). `/v1/agents/logs/stream` (SSE) only reads the rows back.
- Watchers get the event through a non-blocking channel send; one that is behind misses
  it. The socket handler (`internal/api/sessionws.go`) is a watcher. So is the relay
  proxy (`internal/api/relayws.go:510`), which renders frames with `frameOf` and sends
  them on Redis for a socket held by another node. No producer knows Redis exists.

Two other paths write to watchers without `broadcast`: `askTool` (`session.go:2675`) and
`watch` (`session.go:650-725`). See "What stays outside".

### Connector event forwarding

`eventforward.Forwarder.Forward(ctx, Event) error` (`internal/eventforward/forwarder.go:316`)
is called once in production, from the connector events handler
(`internal/api/connector_events.go:391`), and about 15 times in
`internal/eventforward/*_test.go`. It writes one row per matching destination into a
Postgres queue and returns the error if it could not; the handler then answers the
provider with a failure. It returns nil and queues nothing when the customer is empty or
no destination matches (`forwarder.go:333-350`). A worker on every node sends, signs
(Standard Webhooks) and retries. `ForwardUnanswered` queues the same delivery for a subset
of destinations; `channelbridge` receives it as a `func` value through
`channelbridge.Options.Unanswered` (`cmd/router/main.go:1623`).

### Other callers

`chatlog.Log.Record` is also called by the local agent CLI, `cmd/agent/main.go:447`, and
about 40 times in `internal/chatlog` tests. Three test doubles implement `Record`:
`internal/session/left_test.go:42`, `internal/session/session_test.go:414`,
`internal/api/thread_access_test.go:634`.

Event types: `agent.Event` is a closed interface (`isAgentEvent()`); `session.Event` is
`any` (`session.go:103`); `eventforward.Event` is raw provider bytes, headers and ids.

## Approaches considered

1. **The original sketch: `Event`, `Route`, `Publisher`, `Transport`, `Router`.** A
   string-keyed table maps destinations to transports, and events carry `Payload any`.
   Rejected: it throws away the typed `switch event.(type)` that `frameOf`, `recordLog`
   and `chatlog.Record` rely on; addresses are already fixed when a publisher is built
   (one per session, one per channel), so a per-call `Route` adds nothing; the relay is
   already hidden behind a watcher, so a router has nothing to hide.
2. **One signature for all: `Publish(ctx, E) error`.** Rejected: on lossy paths the
   error is always nil and `ctx` means nothing, so callers learn to ignore the error,
   including on the one path where it matters.
3. **Chosen: one package, one method name, two signatures.** `Publisher[E]` for
   lossy, non-blocking paths; `DurablePublisher[E]` for queued ones. Typed by generics;
   no routing layer; composition where the publisher is built.

## Design

### Package `internal/publish`

```go
// Package publish names the interfaces the router's outbound events are sent through, so
// that each such call reads the same and can be found by one name.
package publish

import "context"

// Publisher sends events on without waiting on I/O or a slow consumer: it may take a short
// lock, never a network call. Publish never fails the caller and is safe for concurrent
// use. A publisher that can fall behind keeps its own bounded queue and drops what it
// cannot send.
type Publisher[E any] interface {
	Publish(E)
}

// DurablePublisher queues an event durably before it returns. Nil means it was queued for
// every destination that takes it, possibly none; an error means it was not queued.
type DurablePublisher[E any] interface {
	Publish(ctx context.Context, event E) error
}

// Fanout publishes to each publisher in order.
type Fanout[E any] []Publisher[E]

func (f Fanout[E]) Publish(e E) {
	for _, p := range f {
		p.Publish(e)
	}
}
```

The package imports only `context`. It has no state, starts no goroutine and owns no
queue.

The package is named `publish`, not `event` as an earlier draft said: `event` and
`events` are declared about 350 times as locals and parameters in `internal/session`,
`internal/api`, `internal/chatlog` and `internal/eventforward`, and would shadow the
package (inside `consume`, `event.Fanout` would not compile). `publish` is used as an
identifier nowhere in those packages.

### Session events: two injected `publish.Publisher[session.Event]` fields

`Session` gets two fields, both typed by the interface:

```go
type Session struct {
	// ...
	// events takes every event the session sends out; logOnly takes the ones only the
	// agent log keeps (a Left from an agent the session no longer uses).
	events  publish.Publisher[Event]
	logOnly publish.Publisher[Event]
}
```

The second field is `logOnly`, not `log`: `Session` already has `logs` (the
`*logRecorder`) and `logger`.

`Manager.newSession` (`internal/session/manager.go:371`) is where they are given to the
session, because the watcher publisher needs the session's own lock, cursor and watcher
map. The composition is one unexported method, called by `newSession` and by the test
helper, so a test checks the same composition the router runs:

```go
// usePublishers gives the session its publishers: its log row first, then its watchers.
func (s *Session) usePublishers() {
	s.logOnly = logPublisher{s}
	s.events = publish.Fanout[Event]{s.logOnly, watcherPublisher{s}}
}
```

`newSession` calls `created.usePublishers()`.

This is the injection point: a later extra publisher (an outbound webhook) is appended
here, from a manager option, and no code that publishes changes. That option is not added
now (see "Later").

Two unexported adapters in `internal/session`, whose bodies are today's code moved, not
changed:

```go
// logPublisher writes a session's events to the agent log; it does nothing when the
// manager has no log store.
type logPublisher struct{ s *Session }

func (l logPublisher) Publish(event Event) { /* recordLog's body, including the s.logs nil check */ }

// watcherPublisher sends a session's events to everyone watching it: the cursor and the
// drop-when-behind rule are as before.
type watcherPublisher struct{ s *Session }

func (w watcherPublisher) Publish(event Event) {
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor, numbered := s.sequence(event)
	for id, attached := range s.watchers {
		if !attached.send(attached.form(event, cursor, numbered)) {
			s.logger.Debug("dropped an event for a watcher that is behind", "session", s.id, "watcher", id)
		}
	}
}
```

Call sites:

- The 14 production `x.broadcast(e)` calls and the one in `replay_test.go` become
  `x.events.Publish(e)`, and `broadcast` is deleted.
- In `consume`, the stale `Left` that calls `s.recordLog(event)` calls
  `s.logOnly.Publish(event)`. `recordLog` is deleted; the two tests in `logs_test.go` call
  `logPublisher{sess}.Publish(...)` (they test that adapter itself).
- `events.Publish` is called without `s.mu` held, as `broadcast` is today;
  `watcherPublisher` takes the lock itself. `created.broadcast` in `manager.go:1071` runs
  under the conversation's lock today and keeps doing so.
- `childRunner` publishes through `r.parent.events.Publish` (`child_agents.go:165`). It
  reaches the publisher through the `*Session` it runs under, whose publishers were given
  to it; accepted, since the child's events are the parent session's events.
- A session built as a `&Session{...}` literal has nil `events` and `logOnly` and panics
  on its first publish. Only `internal/session` can build one (the fields are
  unexported). The reviewer ran the full `internal/session` suite (606 tests) with
  publishing on a literal session made to panic: only the seven `Report` tests in
  `logs_test.go`, whose sessions come from `logged()` (`logs_test.go:40-46`), reach it.
  `logged()` calls `usePublishers()`.

An earlier draft built the fanout in a method, `events()`, so literal sessions worked with
no setup. It was dropped because a method builds its publishers itself and cannot be
given different ones, which is what this design must allow.

### Chat transcript: `publish.Publisher[agent.Event]`

`session.Transcript` (`internal/session/manager.go:68`) embeds the publisher instead of
declaring `Record`:

```go
type Transcript interface {
	publish.Publisher[agent.Event]
	Start(ctx context.Context) error
	// Reply stores something the agent wrote rather than said. (existing comment kept)
	Reply(text string)
	Close()
}
```

`chatlog.Log.Record` is renamed `Publish`; its body does not change. In `consume`:

```go
// before
if transcript != nil && !typed {
	transcript.Record(event)
}
// after
if transcript != nil && !typed {
	transcript.Publish(event)
}
```

`consume` already receives the transcript as the `Transcript` interface, which now embeds
`publish.Publisher[agent.Event]`, so it needs no other change.

`cmd/agent` (`main.go:444`) has `report(events <-chan agent.Event, transcript *chatlog.Log, stderr io.Writer)`.
Its parameter becomes `transcript publish.Publisher[agent.Event]`. The caller
(`main.go:301-318`) keeps `*chatlog.Log` for `Start` and `Close`, and passes a nil
interface when `chatlog.New` failed, never the nil `*chatlog.Log`: a nil pointer in a
non-nil interface would pass `report`'s `transcript != nil` check and panic in `Publish`.

```go
var published publish.Publisher[agent.Event]
if transcript != nil {
	published = transcript
}
go report(voiceAgent.Events(), published, os.Stderr)
```

The ~40 `internal/chatlog` test calls and the three test doubles are renamed with it. Comments that name `Record` (`manager.go:70-72`, `chatlog.go:438`)
are updated.

The transcript stays a per-run parameter of `consume`, nil-able, as today. It is not
added to `s.events`: it takes `agent.Event`, not `session.Event`, it is replaced on a
voice swap, and the `!typed` rule is the session's to apply.

### Connector event forwarding: `publish.DurablePublisher[eventforward.Event]`

`Forwarder.Forward` is renamed `Publish`; its signature and body do not change. A
compile-time assertion in `internal/eventforward` documents it:

```go
var _ publish.DurablePublisher[Event] = (*Forwarder)(nil)
```

The connector events handler gets the publisher as an interface:

- `api.Options` gains `ConnectorEvents publish.DurablePublisher[eventforward.Event]`, and
  `api.Server` a field `connectorEvents` of that type.
- `cmd/router/main.go:1601` sets it next to `EventForwarder`, inside the same
  `if connectorSecrets != nil && pgStore != nil` block, so it stays a nil interface when
  there is no forwarder (never a nil `*Forwarder` in a non-nil interface).
- `internal/api/connector_events.go:365` tests `s.connectorEvents != nil`, and `:391`
  calls `s.connectorEvents.Publish(r.Context(), forward)`.
- `api.NewServer` (`server.go:565`) refuses options where exactly one of
  `EventForwarder` and `ConnectorEvents` is set, so a wiring site that sets only one fails
  at startup instead of quietly not forwarding.
- Two test sites set only the forwarder today and must set both:
  `internal/api/router_suite_test.go:917` (else every forwarding test in that suite runs
  with forwarding off), and `internal/api/connector_event_metrics_test.go:154-156`, which
  swaps in a broken forwarder and must now swap `s.router.connectorEvents`.
- `api.Server` keeps `eventForwarder *eventforward.Forwarder` for `CheckURL` and
  `NewSecret` (`connector_event_destinations.go`), which manage destinations and publish
  nothing.

The ~15 `internal/eventforward` test calls are renamed. Comments naming `Forward`
(`connector_events.go:314`, `channelbridge/bridge.go:247`, `forwarder.go:324-327`) are
updated.

`ForwardUnanswered` queues the same delivery again for the destinations that take
unhandled events, after a failed write into a thread channel. `channelbridge` receives it
today as a `func` field, `Options.Unanswered func(ctx, eventforward.Event) error`
(`internal/channelbridge/bridge.go:249`). Under the rule that publishing code depends on
the interface, that field becomes `Unanswered publish.DurablePublisher[eventforward.Event]`:

```go
// Unanswered is the forwarder's publisher of deliveries the router did not handle.
func (f *Forwarder) Unanswered() publish.DurablePublisher[Event] { return unanswered{f} }

type unanswered struct{ f *Forwarder }

// Publish queues the delivery for the destinations of unhandled events only (the body of
// today's ForwardUnanswered).
func (u unanswered) Publish(ctx context.Context, event Event) error { ... }
```

`ForwardUnanswered` is deleted; its body moves into `unanswered.Publish`.
`cmd/router/main.go:1622-1624` sets `bridgeOptions.Unanswered = forwarder.Unanswered()`
inside the existing `if forwarder != nil`, so the field stays a nil interface without a
forwarder. `channelbridge` keeps its nil check (`inbound.go:338`, "Nil without
Options.Unanswered") and calls `b.unanswered.Publish(ctx, event)`.

The private field `Bridge.unanswered` (`bridge.go:282`, set at `:359`) takes the same
interface type, and its call at `inbound.go:350` becomes `.Publish(ctx, event)`. In
`internal/channelbridge/inbound_test.go`: the four `forwarder.ForwardUnanswered` arguments
(`:415`, `:474`, `:519`, `:634`) become `forwarder.Unanswered()`; the field copy at
`:1099` follows the type; the closure at `:445-450`, which fails its first call and then
forwards, becomes a small test type whose `Publish` fails once and then calls
`forwarder.Unanswered().Publish`.

### Events of HTTP operations: through `Deps`

The controller layer already has the declaration side of events: `internal/api/events`
(`events.Type`, and `events.Event`, an interface with `Type() Type`), and
`endpoint.Spec.Events []events.Type`, the types an operation can emit, which nothing reads
yet (`internal/api/AGENTS.md`). Controllers get everything they use from a `Deps`
interface (#2867): `sessions/controller.Deps`, implemented by `sessions.Deps`, which
embeds `deps.Container`. The requester decided that events of HTTP operations come in the
same way, and only those. Session and chat events are wired through `session.Manager`
(above), not through `Deps`: they are made inside `session.Session` (`consume`, receipts,
tool state), not by a controller's `Handle`, so a controller never has them to publish.

No controller emits an event today, so nothing below is built in this design (the repo
rules forbid unused code). It is the shape the first controller that emits must follow:

1. The controller declares each type it emits in `Spec.Events`. Each event is a struct
   that implements `events.Event`; no `Payload any`.
2. Its `controller.Deps` interface gets a getter typed by the interface, named for the
   events it gives, for example:

   ```go
   type Deps interface {
   	// ...
   	// Events is where this resource's lossy events go.
   	Events() publish.Publisher[events.Event]
   	// or, for events that must not be lost:
   	DurableEvents() publish.DurablePublisher[events.Event]
   }
   ```

   The controller calls `c.Deps.Events().Publish(ev)`, and never reaches a concrete
   publisher.
3. The getter lives on the feature's `<feature>.Deps` struct (a field plus a getter, as
   `sessions.Deps.AudioFloor` is), set in the server's builder of that struct (as
   `Server.sessionDeps()`, `openapi.go:437`, builds `sessions.Deps`) from a publisher built
   in `cmd/router/main.go` and passed in through `api.Options`. It moves to
   `deps.Container` only when it is a process-wide layer that more than one resource uses,
   typed only by `publish` and `events` (`deps/AGENTS.md`: core process-wide components
   only), never as a concrete feature publisher. Moving it there adds `internal/publish`
   and `internal/api/events` to the allowlist in `TestContainerImportsOnlyCorePackages`
   (`deps/deps_test.go:62`), and nothing else.
4. Not wired: a publisher is a layer some deployments lack (today's forwarder exists only
   when `connectorSecrets != nil && pgStore != nil`, `cmd/router/main.go:1591-1602`), so
   the getter returns nil, as `Sessions()`, `Store()`, `Stream()` and `AudioFloor()` do
   (`internal/api/AGENTS.md`, "Dependencies"). A route that cannot run without it is
   guarded in `routes.go` with `humabind.Require(d.X != nil, <a notConfigured error>)`; a
   route where emitting is optional handles nil. Only a publisher that every deployment
   wires may panic when unwired, as `Logger()` does. The field is assigned only from a
   non-nil publisher, so it is never a nil pointer inside a non-nil interface.
5. The first emitter's tests run over HTTP in `RouterSuite` with the real publisher and
   read what landed in its real store or queue (`internal/api/AGENTS.md`, "Testing": no
   stub of `Deps` or of a layer). Checking that a controller emits only the types its
   `Spec.Events` lists is left for when `Spec.Events` gets a reader; it is not part of
   this design.

The connector events handler is not a controller: it is a hand-written route
(`internal/api/handwritten.go:552`, `:576`) in `package api`, so its publisher comes
through `api.Options.ConnectorEvents` (above). If that route becomes a controller in a
`connectors` resource, the publisher moves into `connectors.Deps`; `deps.Container` stays
for core layers only (`internal/api/deps/AGENTS.md`).

### Name clashes

Two existing methods are also called `Publish`:

- `relay.Bus.Publish(ctx, channel string, message any) error` (`internal/relay/bus.go:185`).
  It has the `DurablePublisher` shape but is a Redis PUBLISH: nothing is stored and a
  node not subscribed at that moment misses it. Left as is, it would contradict "the
  signature says the guarantee". It is renamed `Send`, with its 22 call lines
  (`internal/api/relayws.go` 9, `internal/node/workers.go` 6, `internal/api/relayws_test.go` 6,
  `internal/api/teams_test.go` 1). `relay.Bus` is only used as the concrete `*relay.Bus`,
  with no interface in between, so this is a plain rename. Behaviour unchanged.
- `conversation.Conversation.Publish(ctx, sandbox.File)` (`internal/conversation/files.go:24`),
  one of a family (`PublishPhotos`, `PublishVoiceNote`, `PublishDocument`) that stores a
  file and returns an attachment. It is not an event and is kept: renaming one member of
  the family would make the family inconsistent. Production code never calls it by name;
  it is used once as a method value, `return conv.Publish` (`internal/session/manager.go:2905`),
  of type `sandbox.Publisher` (`internal/sandbox/sandbox.go:93`). Its `grep` hits are all in
  `internal/conversation` tests.

Remaining `grep 'Publish('` false positives, accepted: file publishing in
`internal/conversation` tests, and the rueidis command builder's `.Publish()`
(`internal/relay/bus.go:193`, inside `Send`; `internal/phone/siptrunk/takeover.go:816`).
A second type named `Publisher` also exists, `sandbox.Publisher` (a func type, used as the
`Publish` field in `agent/agent.go:212` and `harness/harness.go:82`); it does not clash
at compile time, but a search for "Publisher" finds it too. "Find implementations" of
`publish.Publisher` and `publish.DurablePublisher` has no false positives.

### What stays outside, and why

| Path | Why it is not a publisher |
|---|---|
| `persisted.Observe` | state the session reads back, not sent out |
| `Session.askTool` (`session.go:2675`) | a request a watcher must answer, not a notification: it addresses each watcher by seat (`Run`), writes no log row, and fails the caller when nobody received it. Neither signature fits, and its fan-out loop stays where it is |
| `Session.watch` replay (`session.go:650-725`) | sends to one watcher at attach (resume, missed events, pending asks); part of attaching, not publishing |
| `Transcript.Reply` | writes the agent's written answer as a chat message; a message, not an event, as its existing comment says |
| `conversation.sendWith` and `conversation.sendIndicator` | synchronous, ordered with the message edits they belong to; they sync a message's state |
| `relayws.publishSessionEvents` | transport behind `watcherPublisher`; producers never see it |
| `internal/emit` | in-process channel from a provider to its owner |
| Inbound webhooks | inbound |

## Delivery semantics (unchanged)

- Ordering per event: transcript, log row, watchers, as today. Cursor numbers are still
  taken under `s.mu` inside `watcherPublisher`.
- Lossy paths drop exactly where they drop today (watcher buffer, `logRecorder` queue,
  `chatlog` queue). No new buffers, no new goroutines.
- `Fanout` does not isolate a blocking publisher; the contract on `Publisher` does. All
  three adapters are non-blocking today (short locks only). A goroutine per publisher was
  rejected: it would change event order and drop rules, and add goroutines per session.
- The durable path returns its error to the handler as today.

## Testing

Existing tests for the socket, the relay, logs, replay, `chatlog`, `eventforward` and
`cmd/agent` must pass unchanged except for the renames. One new test:

- With a log store, one session event published through a session given its publishers
  by `usePublishers()` reaches both the agent log and an attached watcher (defect: the
  composition drops `logPublisher` or `watcherPublisher`). `newSession` calls the same
  method, so the test checks the composition the router runs. The
  case without a store is already covered: `SessionSuite` builds its manager with no
  `Store` (`session_test.go:635-646`). The test needs no Postgres: build
  `&Session{logs: &logRecorder{queue: q, store: &store.Store{}}, watchers: map[uint64]*watcher{}, ...}`
  as `logs_test.go:42` already does, in state `Live`, attach a watcher with `Watch()`,
  publish one event the log maps to a row (for example `agent.Joined`; an event the log
  ignores leaves `q` empty), and check both `q` and the watcher's channel. Give the session a
  logger, as `logs_test.go:42` does: `watcherPublisher` logs when it drops an event.

No test for `Fanout` itself: it is a three-line loop, and the test above covers it in use.

## Migration

One PR, one commit per step, in this order. Each commit builds and passes its tests on
its own, with no behaviour change:

1. Add `internal/publish`; move session events onto the `events` and `logOnly` fields
   (adapters, `usePublishers` called from `newSession` and `logged()`, the 15 call sites, delete
   `broadcast` and `recordLog`, the new test).
2. `Transcript` embeds `publish.Publisher[agent.Event]`; rename `chatlog.Log.Record` and
   every caller (`internal/session`, tests, comments); `cmd/agent`'s `report` takes the
   interface.
3. Rename `Forwarder.Forward` to `Publish`, add the assertion, add
   `api.Options.ConnectorEvents` and switch the handler to it with the `NewServer` check
   and the two test sites; turn `ForwardUnanswered` into `Forwarder.Unanswered()` and
   `channelbridge.Options.Unanswered` (and `Bridge.unanswered`, `inbound_test.go`) into a
   `DurablePublisher`; rename test calls and comments.
4. Rename `relay.Bus.Publish` to `Send`.

Commit 4 is independent of 1 to 3. No SDK, OpenAPI or CHANGELOG change: all touched names
are internal.

## Later (not built here)

- An outbound webhook for session events would be one more `Publisher[session.Event]`
  appended to the fanout in `newSession`, from a new package that keeps its own bounded queue and writes to a durable
  store from its own worker. It needs the same JSON the socket sends, so `frameOf`
  (`internal/api/sessionws.go:707`) would move to a package both import. Per-session
  extra publishers would come in through a manager option; that option is not added now.

## Follow-up in the same PR: money notices

Added after the first four commits, approved by the requester. Two more outbound paths in
`internal/policy` go behind the interfaces. Same rules as above: no behaviour change, code
that publishes holds the interface.

### Balance notices: `publish.DurablePublisher[notice]`

Today `money.notify` (`internal/policy/notices.go:96`) does, per warning due:
`warning.row().Notice()`, then `db.Notices.InsertQueued(ctx, &row, warning.delivery(),
warning.body)`, which in one transaction writes the notice row (once per organization,
kind and amount granted, however many routers saw it) and queues one delivery per stream
destination, returning `(sent, queued, err)`. On success the caller records
`acct.noticed[kind] = granted`; when `sent` it logs "warned an organization that its
credit is running out"; when `queued > 0` it calls `settings.Notified()` so the forwarder
looks at once.

The log line and the wake are part of sending, not of the money pass, so they move into
an adapter and the caller needs only the error:

```go
// balanceNotices stores a warning and queues it for the organization's stream
// destinations: the body of today's notify loop from row() to Notified().
type balanceNotices struct {
	db       *store.Store
	notified func() // Settings.Notified; nil leaves the forwarder to its next look
	logger   *slog.Logger
}

func (b balanceNotices) Publish(ctx context.Context, warning notice) error
```

- `money` gets a field `notices publish.DurablePublisher[notice]`, set in `money.start`
  from `e.config`, `e.settings.Notified` and `e.logger`, only when `e.config != nil`
  (never a nil `*store.Store` inside a non-nil interface). `notify` returns early when
  `m.notices == nil`, as it returns today when `db == nil`.
- `notify` keeps: the timeout, the loop, `failedRead` on an error (one message for both
  the conversion and the insert, as today), the `ctx.Err()` early return, and the
  `acct.noticed` update on success.
- Composition first stayed inside `policy`; the next section moves it to `cmd/router`.
- `store.Notices.InsertQueued` is unchanged.

### Limit hits: `publish.Publisher[LimitHit]`

`policy.Settings.LimitHit func(LimitHit)` (`internal/policy/policy.go:118`) is told of
every refusal at a money limit "on the admission's goroutine: it must not block", which
is the `Publisher` contract in function form. Its only production receiver is
`limitnotice.Notifier.Hit` (`internal/limitnotice/limitnotice.go:78`), which posts to the
operator's Slack and drops when its queue is full.

- `Settings.LimitHit` becomes `publish.Publisher[LimitHit]` (field name kept); the call
  in `limitHit` (`internal/policy/money.go:703`) becomes `e.settings.LimitHit.Publish(...)`,
  nil check kept.
- `Notifier.Hit` is renamed `Publish`, body unchanged.
- `cmd/router/limits.go:78` assigns it only inside the existing `if notices != nil`.
- Tests: `internal/policy/limit_hits_test.go` (`hits.take` becomes a `Publish` method on
  `*limitHits`, assigned as `&hits`), `internal/metered/sandbox_admission_integration_test.go:279`
  (the func becomes a small test type), `internal/limitnotice/limitnotice_test.go`
  (`.Hit(` becomes `.Publish(`).

### Testing

- Existing `internal/policy/notices_test.go` (integration) checks rows and queued
  deliveries and must pass unchanged.
- New, in `PolicySuite`: a warning queued for a destination calls the adapter's
  `notified` once (defect: the adapter drops the wake, so a warning waits a whole forwarder lease).
- `LimitHit` is covered by the existing hit tests through the renamed method.

## Wiring in one place: `cmd/router/publishers.go`

Added last, approved by the requester. Every receiver the router can inject is now wired in
one file, so the composition root answers "where do events go" in one place. Senders do not
change.

| Receiver | Function in `publishers.go` | Given to |
|---|---|---|
| connector events, all deliveries | `connectorEventPublishers(forwarder)` (first value) | `api.Options.ConnectorEvents` |
| connector events, unanswered | `connectorEventPublishers(forwarder)` (second value) | `channelbridge.Options.Unanswered` |
| balance notices | `balanceNoticePublisher(db, notified, logger)` | `policy.Settings.BalanceNotices` |
| limit hits | `limitHitPublisher(notices)` | `policy.Settings.LimitHit` |
| voice transcript | `transcriptFor(timings)` (a factory, one transcript per agent run; moved from `sessions.go`) | `session.Options.Transcript` |
| agent log | `agentLogFor(db, logger)` builds and starts the process's `*session.AgentLog` (closed by `main` after `sessions.Shutdown`); `agentLogPublisher(agentLog)` gives its `For` | `session.ManagerOptions.AgentLog`, a `func(*Session) publish.Publisher[Event]` |

- Each function returns a nil interface when the deployment lacks the receiver (no
  forwarder, no store, no Slack notifier), so the nil check lives in one place.
- The agent log moves out of the manager: `session.NewAgentLog(db, logger)` owns the
  process's bounded queue (1024 rows); `AgentLog.Start` runs its writer (no goroutine starts in
  the constructor, per the repo's Go rules); `AgentLog.For(s)` is one session's publisher;
  `AgentLog.Close` drains it. `agentLogFor` builds and starts it whenever Postgres is set, even
  on a router that builds no session manager (no LLM): an idle writer, closed at exit. The manager no longer builds a recorder from
  `ManagerOptions.Store`; `Session.usePublishers(agentLog)` sets `logOnly` from the option,
  or a no-op `noLog` when it is nil (as before, when there was no store), and
  `events = Fanout{logOnly, watchers}`. Test managers that read agent-log rows
  (`internal/api` RouterSuite, phone tests) wire it with `RouterSuite.agentLog`, as the router
  does.
- Only the session's watchers stay inside `internal/session`: sockets and the relay join
  them through `Session.Watch`, with the session's lock, cursor and replay. A later receiver
  of all session events (a webhook) would come in through a manager option that
  `usePublishers` appends.
- To inject balance notices from outside, `policy` exports what the publisher carries:
  `notice` becomes `BalanceWarning` (fields stay unexported) and
  `NewBalanceNotices(db *store.Store, notified func(), logger *slog.Logger)
  publish.DurablePublisher[BalanceWarning]` builds the adapter.
  `Settings.Notified` is replaced by `Settings.BalanceNotices`: the wake is now the
  adapter's, given to its constructor. `money.start` sets `m.notices =
  e.settings.BalanceNotices`.
- Behaviour change for other callers of `policy.New`: an enforcer with a store but no
  `BalanceNotices` now sends no balance warning (as one with no `LimitHit` posts no limit
  hit). The router wires it; no other caller relied on the warnings (tests in `metered`,
  `tts/voices`, `api`, `routing`, `session`, and `cmd/router/storage.go` with limits off).
  The policy test helper `newEnforcer` wires it as the router does.

## Left to the builder

- Exact doc comments, and which file `logPublisher` and `watcherPublisher` live in.
- Test name and which existing file the new test joins.
