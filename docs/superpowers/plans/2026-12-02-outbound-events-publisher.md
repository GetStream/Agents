# Outbound events: one Publish interface. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every outbound event of the router goes through `publish.Publisher[E]` (lossy, never waits) or `publish.DurablePublisher[E]` (queued, returns an error), given to the code that publishes, with no behaviour change.

**Architecture:** A new leaf package `internal/publish` holds the two interfaces and `Fanout`. Each existing path gets an adapter or a rename: session events go through two interface fields on `Session` composed by `usePublishers()`; the chat transcript embeds `Publisher[agent.Event]`; connector forwarding and `channelbridge` take `DurablePublisher[eventforward.Event]`. `relay.Bus.Publish` is renamed `Send` so no other `Publish` contradicts the signatures.

**Tech Stack:** Go 1.27 (`acceleration/go.mod`), testify suites.

**Spec:** `docs/superpowers/specs/2026-12-02-outbound-events-publisher-design.md`. Read it first; this plan argues from it.

## Global Constraints

- One PR, one commit per task, in task order. Each commit builds (`go build ./... && go vet ./...` in `acceleration/`) and passes its tests on its own.
- No behaviour change: frame contents and order, cursor numbering, log rows, chat messages, webhook bodies and headers, drop rules. No new goroutines, buffers or queues.
- Code that publishes holds or receives `publish.Publisher[E]` or `publish.DurablePublisher[E]`; `publish.Fanout[E]` is never a parameter or field type.
- Never put a nil pointer into a non-nil publisher interface: assign only from a non-nil value.
- `internal/publish` imports only `context`.
- No SDK, `openapi.yaml` or CHANGELOG change (all names are internal).
- Go rules: `.claude/skills/go/SKILL.md`; tests: `.claude/skills/go-testing/SKILL.md` (testify suites, no mocks, test named as the sentence it proves, waits with a deadline).
- Integration tests (`//go:build integration`) need the local Postgres and Redis from `AGENTS.md` «Local dev»; they skip when not configured. A task is not done until its listed integration suites ran, not skipped.
- Comments say why, not what; no ticket or plan references in comments.

## Review Focus

1. **A deployment without connector secrets or Postgres** (`forwarder == nil` in `cmd/router/main.go:1591`): expect the router to start, forwarding off, no panic. `ConnectorEvents` and `bridgeOptions.Unanswered` stay nil interfaces. Pinned by Task 3's two `NewServer` tests plus reading `main.go`.
2. **Only one of `EventForwarder` / `ConnectorEvents` wired** (a test or a later wiring site): expect `NewServer` to refuse, never silent non-forwarding. Pinned in Task 3.
3. **`cmd/agent` run without Stream credentials** (`chatlog.New` fails): expect the conversation printed and nothing stored, no nil-pointer panic in `report`. Checked in Task 2 by reading the caller and `go run ./cmd/agent -h` building; no test exists for `report`.
4. **A `&Session{...}` literal that publishes**: expect a loud nil-interface panic, never silent drops. Only `logged()` in `logs_test.go` does today; Task 1 runs the whole `internal/session` suite.
5. **Event order and cursors under concurrent publishers** (agent events, receipts, `persistent.Updated` under the conversation lock): expect log row then watchers, cursor taken under `s.mu`, as before. Pinned by the existing `replay_test.go` and socket suites run in Task 1.

---

### Task 1: `internal/publish` and session events

**Files:**
- Create: `acceleration/internal/publish/publish.go`
- Modify: `acceleration/internal/session/session.go` (fields on `Session`, `broadcast` at `:2625` deleted, call sites, `consume` stale-`Left` at `:2193`)
- Modify: `acceleration/internal/session/logs.go` (`recordLog` at `:61` becomes `logPublisher.Publish`)
- Modify: `acceleration/internal/session/manager.go` (`newSession` at `:371` calls `usePublishers`; `created.broadcast` at `:1071`)
- Modify: `acceleration/internal/session/child_agents.go:165`, `acceleration/internal/session/branches.go:387`, `acceleration/internal/session/tool_call_state.go:300`
- Test: `acceleration/internal/session/logs_test.go`, `acceleration/internal/session/replay_test.go:13`

**Interfaces:**
- Produces, in `internal/publish`:
  - `type Publisher[E any] interface{ Publish(E) }`
  - `type DurablePublisher[E any] interface{ Publish(ctx context.Context, event E) error }`
  - `type Fanout[E any] []Publisher[E]` with `func (f Fanout[E]) Publish(e E)` (each in order)
  - Doc comments exactly as in the spec's «Package `internal/publish`».
- Produces, in `internal/session`:
  - fields `events publish.Publisher[Event]` and `logOnly publish.Publisher[Event]` on `Session`
  - `func (s *Session) usePublishers()`: `s.logOnly = logPublisher{s}; s.events = publish.Fanout[Event]{s.logOnly, watcherPublisher{s}}`
  - `type logPublisher struct{ s *Session }`, `Publish(Event)` = today's `recordLog` body including the `s.logs == nil` return
  - `type watcherPublisher struct{ s *Session }`, `Publish(Event)` = today's `broadcast` body minus the `recordLog` call

- [ ] **Step 1: Write the failing test** in `logs_test.go` (`SessionSuite`):

```go
// A session given its publishers as newSession gives them writes each event to the agent
// log and sends it to its watchers.
func (s *SessionSuite) TestASessionEventReachesTheAgentLogAndItsWatchers() {
	sess, queue := s.logged()
	sess.state = Live
	sess.watchers = map[uint64]*watcher{}
	events, detach := sess.Watch()
	defer detach()

	sess.events.Publish(agent.Joined{At: time.Now()})

	select {
	case row := <-queue:
		s.Equal("joined", row.EventType)
	case <-time.After(time.Second):
		s.Fail("no agent log row")
	}
	select {
	case got := <-events:
		s.IsType(agent.Joined{}, got)
	case <-time.After(time.Second):
		s.Fail("the watcher got nothing")
	}
}
```

Change `logged()` to call `usePublishers()` on the session it returns. In `joinedRowFor` and `TestAFailedTaskRowSaysOnlyThatTheToolFailed`, replace `sess.recordLog(x)` with `logPublisher{sess}.Publish(x)`.

- [ ] **Step 2: Run it and see it fail**

Run: `cd acceleration && go test ./internal/session/ -run 'TestSessionSuite/TestASessionEventReachesTheAgentLogAndItsWatchers'`
Expected: build failure, `usePublishers`, `logPublisher` and `sess.events` undefined.

- [ ] **Step 3: Add `internal/publish/publish.go`** with the three types above.

- [ ] **Step 4: Move session events onto the fields**
  - Add the two fields, `usePublishers`, `logPublisher`, `watcherPublisher` (adapters next to the code they came from: `logPublisher` in `logs.go`, `watcherPublisher` in `session.go`).
  - `newSession` calls `created.usePublishers()` right after building `created`.
  - Every `x.broadcast(e)` becomes `x.events.Publish(e)` (14 production sites: `grep -rn '\.broadcast(' internal/session`), and `replay_test.go:13` likewise. Delete `broadcast`.
  - `consume`'s `s.recordLog(event)` becomes `s.logOnly.Publish(event)`. Delete `recordLog`.

- [ ] **Step 5: Run the session suite and the new test**

Run: `cd acceleration && go test -race ./internal/session/`
Expected: PASS (the reviewer counted 606 tests; none may panic on a nil `events`).

- [ ] **Step 6: Mutation check** (go-testing «Before you push»): in a scratch edit, drop `watcherPublisher{s}` from `usePublishers`, run Step 2's command, see the new test fail; then drop `s.logOnly`, see it fail; restore.

- [ ] **Step 7: Run the callers' suites**

Run: `cd acceleration && go build ./... && go vet ./... && go test -race ./internal/api/... ./internal/relay/...` and, with Postgres and Redis up, `go test -race -tags integration ./internal/api/ -run 'Relay|Session'`
Expected: PASS, nothing skipped for want of a database.

- [ ] **Step 8: Commit**

```bash
git add acceleration/internal/publish acceleration/internal/session
git commit -m "refactor(session): publish session events through publish.Publisher"
```

### Task 2: the chat transcript as `publish.Publisher[agent.Event]`

**Files:**
- Modify: `acceleration/internal/session/manager.go:68-78` (`Transcript`), `acceleration/internal/session/session.go:2179` (`consume`)
- Modify: `acceleration/internal/chatlog/chatlog.go:344` (`Record` → `Publish`), comment at `:438`
- Modify: `acceleration/cmd/agent/main.go:301-318` (caller), `:444-447` (`report`)
- Test: `acceleration/internal/chatlog/*_test.go` (~40 `.Record(` calls), `acceleration/internal/session/left_test.go:42`, `acceleration/internal/session/session_test.go:414`, `acceleration/internal/api/thread_access_test.go:634`

**Interfaces:**
- Consumes: `publish.Publisher[E]` (Task 1).
- Produces: `session.Transcript` = `publish.Publisher[agent.Event]` + `Start(ctx) error`, `Reply(text string)`, `Close()`; `func (l *Log) Publish(event agent.Event)`; `func report(events <-chan agent.Event, transcript publish.Publisher[agent.Event], stderr io.Writer)`.

No new test: this is a rename, and the existing chatlog and session suites test `Publish` through their renamed calls.

- [ ] **Step 1: Rename**
  - `Transcript` embeds `publish.Publisher[agent.Event]` instead of declaring `Record`; keep the comments on `Reply` and `Close`, and fix the one at `manager.go:70-72` that names `Record`.
  - `chatlog.Log.Record` → `Publish`, body unchanged; update the comment at `chatlog.go:438`.
  - `consume`: `transcript.Record(event)` → `transcript.Publish(event)`.
  - Rename `Record` in the three test doubles and every `internal/chatlog` test call (`grep -rn '\.Record(' internal/chatlog`).
  - `cmd/agent`: `report`'s parameter becomes `publish.Publisher[agent.Event]`; the caller passes a nil interface when `chatlog.New` failed, as in the spec's snippet (`var published publish.Publisher[agent.Event]; if transcript != nil { published = transcript }`).

- [ ] **Step 2: Build, vet and test**

Run: `cd acceleration && go build ./... && go vet ./... && go test -race ./internal/chatlog/ ./internal/session/ ./cmd/agent/` and, with Postgres and Redis up, `go test -race -tags integration ./internal/chatlog/ ./internal/api/ -run 'Thread|Chat'`
Expected: PASS. `grep -rn '\.Record(event' internal cmd` finds only `invocations.Record`/`turnStore.Record` (not transcript).

- [ ] **Step 3: Commit**

```bash
git add acceleration/internal/session acceleration/internal/chatlog acceleration/internal/api/thread_access_test.go acceleration/cmd/agent
git commit -m "refactor(chatlog): the transcript is a publish.Publisher of agent events"
```

### Task 3: connector forwarding as `publish.DurablePublisher[eventforward.Event]`

**Files:**
- Modify: `acceleration/internal/eventforward/forwarder.go:316-331` (`Forward` → `Publish`, `ForwardUnanswered` → `Unanswered()` adapter, assertion, comments at `:324-327`)
- Modify: `acceleration/internal/api/server.go` (`Options.ConnectorEvents` near `:327`, field near `:453`, `NewServer` check at `:565`)
- Modify: `acceleration/internal/api/connector_events.go:314` (comment), `:365`, `:391`
- Modify: `acceleration/internal/channelbridge/bridge.go:246-249` (`Options.Unanswered`), `:282` (`Bridge.unanswered`), `acceleration/internal/channelbridge/inbound.go:334-350`
- Modify: `acceleration/cmd/router/main.go:1601` (set `ConnectorEvents`), `:1622-1624` (`Unanswered`)
- Test: `acceleration/internal/api/server_options_test.go` (new), `acceleration/internal/api/router_suite_test.go:917`, `acceleration/internal/api/connector_event_metrics_test.go:154-156`, `acceleration/internal/channelbridge/inbound_test.go` (`:415`, `:445-450`, `:474`, `:519`, `:634`, `:1099`), `acceleration/internal/eventforward/*_test.go` (~15 `.Forward(` calls)

**Interfaces:**
- Consumes: `publish.DurablePublisher[E]` (Task 1).
- Produces:
  - `func (f *Forwarder) Publish(ctx context.Context, event Event) error` (today's `Forward`), and `var _ publish.DurablePublisher[Event] = (*Forwarder)(nil)`
  - `func (f *Forwarder) Unanswered() publish.DurablePublisher[Event]`, returning unexported `unanswered{f}` whose `Publish` is today's `ForwardUnanswered` body; `ForwardUnanswered` deleted
  - `api.Options.ConnectorEvents publish.DurablePublisher[eventforward.Event]`; `Server.connectorEvents` of the same type
  - `channelbridge.Options.Unanswered publish.DurablePublisher[eventforward.Event]`; `Bridge.unanswered` of the same type

- [ ] **Step 1: Write the failing tests** in new `internal/api/server_options_test.go` (unit, no build tag), as a `ServerOptionsSuite`:

```go
// A forwarder the events route cannot reach would accept destinations and never forward.
func (s *ServerOptionsSuite) TestAServerWithAForwarderButNoConnectorEventsPublisherIsRefused() {
	_, err := NewServer(Options{
		Routers:        map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		EventForwarder: &eventforward.Forwarder{},
	})
	s.Require().Error(err)
}

func (s *ServerOptionsSuite) TestAServerWithAConnectorEventsPublisherButNoForwarderIsRefused() {
	_, err := NewServer(Options{
		Routers:         map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		ConnectorEvents: &eventforward.Forwarder{},
	})
	s.Require().Error(err)
}

func (s *ServerOptionsSuite) TestAServerWithBothOrNeitherForwarderStarts() {
	forwarder := &eventforward.Forwarder{}
	_, err := NewServer(Options{Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		EventForwarder: forwarder, ConnectorEvents: forwarder})
	s.Require().NoError(err)
	_, err = NewServer(Options{Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}}})
	s.Require().NoError(err)
}
```

The refusal's text follows `.claude/skills/go/errors.md` (an `errors.New` from `api:` like the routers check at `server.go:569`).

- [ ] **Step 2: Run them and see them fail**

Run: `cd acceleration && go test ./internal/api/ -run TestServerOptionsSuite`
Expected: build failure, `ConnectorEvents` unknown field.

- [ ] **Step 3: Implement**
  - `eventforward`: rename, adapter, assertion, comments.
  - `api`: the option, the field, the `NewServer` refusal when exactly one of `EventForwarder` and `ConnectorEvents` is non-nil; `connector_events.go:365` tests `s.connectorEvents != nil`, `:391` calls `s.connectorEvents.Publish(r.Context(), forward)`. `eventForwarder` stays for `CheckURL` and `NewSecret`.
  - `channelbridge`: field types, the call at `inbound.go:350` becomes `b.unanswered.Publish(ctx, event)`, nil check kept, comment at `bridge.go:246-248` names `Forwarder.Unanswered`.
  - `cmd/router/main.go`: `options.ConnectorEvents = forwarder` beside `:1601`, `bridgeOptions.Unanswered = forwarder.Unanswered()` at `:1623`, both inside the existing non-nil checks.
  - Tests: `router_suite_test.go:917` sets both options to `s.forwarder`; `connector_event_metrics_test.go:154-156` swaps `s.router.connectorEvents` (and keeps `eventForwarder` in step); in `inbound_test.go` pass `forwarder.Unanswered()`, follow the type at `:1099`, and replace the closure at `:445-450` with a small test type whose `Publish` fails its first call and then calls `forwarder.Unanswered().Publish`; rename `.Forward(` in `internal/eventforward` tests.

- [ ] **Step 4: Run the unit tests**

Run: `cd acceleration && go build ./... && go vet ./... && go vet -tags integration ./internal/... ./cmd/... && go test -race ./internal/api/ -run TestServerOptionsSuite`
Expected: PASS.

- [ ] **Step 5: Run the integration suites**

Run (Postgres and Redis up): `cd acceleration && go test -race -tags integration ./internal/eventforward/ ./internal/channelbridge/ && go test -race -tags integration ./internal/api/ -run 'Connector|EventDestination|Forward'`
Expected: PASS, none skipped. A forwarding test that now sees no forward means a wiring site sets only one option.

- [ ] **Step 6: Commit**

```bash
git add acceleration/internal/eventforward acceleration/internal/api acceleration/internal/channelbridge acceleration/cmd/router
git commit -m "refactor(eventforward): connector events go through publish.DurablePublisher"
```

### Task 4: rename `relay.Bus.Publish` to `Send`

**Files:**
- Modify: `acceleration/internal/relay/bus.go:185` (and its doc comment)
- Modify: `acceleration/internal/api/relayws.go` (9 calls), `acceleration/internal/node/workers.go` (6 calls)
- Test: `acceleration/internal/api/relayws_test.go` (6), `acceleration/internal/api/teams_test.go:885` (1)

**Interfaces:**
- Produces: `func (b *Bus) Send(ctx context.Context, channel string, message any) error`, body unchanged (it still calls rueidis `B().Publish()`).

- [ ] **Step 1: Rename** the method and its 22 call lines (`grep -rn 'bus\.Publish(' internal`).

- [ ] **Step 2: Build, vet and test**

Run: `cd acceleration && go build ./... && go vet ./... && go vet -tags integration ./internal/... ./cmd/... && go test -race ./internal/relay/ ./internal/node/` and, with Redis up, `go test -race -tags integration ./internal/api/ -run 'Relay|Teams'`
Expected: PASS. `grep -rn 'Publish(' internal cmd --include='*.go' | grep -v _test` lists only the `publish` interfaces' implementations and calls, `conversation.Conversation.Publish*`, and the rueidis builder calls the spec accepts.

- [ ] **Step 3: Commit**

```bash
git add acceleration/internal/relay acceleration/internal/api acceleration/internal/node
git commit -m "refactor(relay): Bus.Send, so Publish means an outbound event"
```

### Task 6: balance notices and limit hits behind the interfaces

**Spec section:** «Follow-up in the same PR: money notices».

**Files:**
- Modify: `acceleration/internal/policy/notices.go` (adapter `balanceNotices`, `notify`), `acceleration/internal/policy/money.go` (field `notices`, set in `start`; `limitHit` call at ~703), `acceleration/internal/policy/policy.go` (`Settings.LimitHit` type at ~118, its comment)
- Modify: `acceleration/internal/limitnotice/limitnotice.go:78` (`Hit` -> `Publish`, comment at :52), `acceleration/cmd/router/limits.go:78`
- Test: `acceleration/internal/policy/notices_test.go` (new test), `acceleration/internal/policy/limit_hits_test.go`, `acceleration/internal/metered/sandbox_admission_integration_test.go:279`, `acceleration/internal/limitnotice/limitnotice_test.go`

**Interfaces:**
- Consumes: `publish.Publisher[E]`, `publish.DurablePublisher[E]` (Task 1).
- Produces: `type balanceNotices struct{ db *store.Store; notified func(); logger *slog.Logger }` with `Publish(ctx context.Context, warning notice) error`; `money.notices publish.DurablePublisher[notice]`; `policy.Settings.LimitHit publish.Publisher[LimitHit]`; `func (n *Notifier) Publish(hit policy.LimitHit)`.

- [ ] **Step 1: Write the test** in `notices_test.go` (`PolicySuite`, integration): `TestAQueuedWarningWakesWhatSendsIt`. Build an enforcer the way `TestCrossingLowSendsOneEventAcrossTwoRouters` does, with a stream destination and `Settings.Notified` set to a func that counts calls (atomic); cross low; assert the warning is queued (as that test does) and the count is exactly 1, waiting with a deadline. It passes on today's code (it pins today's behaviour); its RED is the mutation in Step 5.

- [ ] **Step 2: Run it**: `cd acceleration && go test -race -p 1 -tags integration ./internal/policy/ -run 'TestPolicySuite/TestAQueuedWarningWakesWhatSendsIt'` (integration env exported). Expected: PASS.

- [ ] **Step 3: Balance notices**: add `balanceNotices` with the body moved from `notify` (row(), Notice(), InsertQueued, the `sent` log line with its fields, the `queued > 0` wake); `money.notices` set in `money.start` only when the store is non-nil; `notify` calls `m.notices.Publish(ctx, warning)` and keeps timeout, `failedRead`, `ctx.Err()` return and the `acct.noticed` update. Keep existing comments.

- [ ] **Step 4: Limit hits**: `Settings.LimitHit` becomes `publish.Publisher[LimitHit]` (adjust its comment only where it describes a func), the call in `limitHit`, `Notifier.Hit` -> `Publish`, `cmd/router/limits.go`, and the three test sites.

- [ ] **Step 5: Verify**: `go build ./... && go vet ./... && go vet -tags integration ./internal/... ./cmd/...`; `go test -race ./internal/policy/ ./internal/limitnotice/... ./cmd/router/`; with the integration env, `go test -race -p 1 -tags integration ./internal/policy/ ./internal/limitnotice/... ./internal/metered/` (must run, not skip); mutation: delete the wake from `balanceNotices.Publish`, see `TestAQueuedWarningWakesWhatSendsIt` fail, restore. `grep -rn '\.Hit(' internal cmd --include='*.go'` shows no caller of the old name.

- [ ] **Step 6: Commit** (explicit paths): `refactor(policy): balance notices and limit hits go through publish`

### Task 5: the whole branch

- [ ] **Step 1:** From `acceleration/`: `go build ./... && go vet ./... && go vet -tags integration ./internal/... ./cmd/... && go test -race ./...`, then the integration suites of Tasks 1-4 on a merge with current `origin/main`. Expected: PASS.
- [ ] **Step 2:** `go run ./cmd/openapi` leaves `api/openapi.yaml` unchanged (`git diff --exit-code api/openapi.yaml`).
- [ ] **Step 3:** Commit the design doc and this plan with the PR (`docs/superpowers/specs/2026-12-02-outbound-events-publisher-design.md`, this file), in the first commit or a last docs commit.
