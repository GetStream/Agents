//go:build integration

package store

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/uptrace/bun"
)

// requestIn stores a request of app's in the shard of into.
func (s *ShardedStoreSuite) requestIn(into *Store, app string, at time.Time, audioMs int64, tags map[string]string) {
	latency := 100.0
	s.Require().NoError(insertRequest(s.ctx, into, &Request{Modality: "stt", CustomerID: app, Provider: "deepgram",
		Model: "flux-general-en", StartedAt: at, AudioMs: audioMs, LatencyMs: &latency, Success: true, Tags: tags}))
}

// shipped is what the shared database holds of every shard's stats, a row per line in key order.
func (s *ShardedStoreSuite) shipped() string {
	var rows []string
	for _, table := range []shippedTable{shippedStats(Hourly), shippedStats(Daily), shippedTagStats(Hourly),
		shippedTagStats(Daily), shippedTurns, shippedLatency} {
		var found []string
		s.Require().NoError(s.store.global.NewSelect().TableExpr(table.name+" AS t").ColumnExpr("t::text").
			OrderExpr("t::text").Scan(s.ctx, &found))
		rows = append(rows, table.name)
		rows = append(rows, found...)
	}
	return strings.Join(rows, "\n")
}

// Defect: a ship that adds a bucket's values to what the shard shipped before rather than
// replacing them, which counts every request again each minute.
func (s *ShardedStoreSuite) TestShippingTwiceLeavesTheSameStats() {
	project := map[string]string{"project": "support"}
	s.requestIn(s.store, "app", s.base.Add(5*time.Minute), 1000, project)
	s.requestIn(s.other, "app", s.base.Add(6*time.Minute), 2000, project)
	s.Require().NoError(s.store.TurnBuckets.Add(s.ctx, timed("app", s.base, nil, nil, nil, lasted(100))))
	now := s.base.Add(10 * time.Minute)

	s.Require().NoError(s.store.ShipStats(s.ctx, now))
	s.Require().NoError(s.other.ShipStats(s.ctx, now))
	once := s.shipped()
	s.Require().NoError(s.store.ShipStats(s.ctx, now))
	s.Require().NoError(s.other.ShipStats(s.ctx, now))

	s.Equal(once, s.shipped())
	buckets, err := s.store.Buckets.Shipped(s.ctx, "app", BucketFilter{Modality: "stt", Granularity: Hourly, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(buckets, 1)
	s.EqualValues(3000, buckets[0].AudioMsTotal)
	s.EqualValues(2, buckets[0].RequestCount)
	turns, err := s.store.TurnBuckets.Shipped(s.ctx, "app", TurnBucketFilter{Granularity: Hourly, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(turns, 1)
	s.EqualValues(1, turns[0].TurnCount)
}

// Defect: an hour shipped only while it is the current one, so a request or a turn written
// after its hour closed never reaches the stats pages.
func (s *ShardedStoreSuite) TestARequestWrittenAfterItsHourClosedIsShippedTheHourAfter() {
	s.requestIn(s.store, "app", s.base.Add(5*time.Minute), 1000, nil)
	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(59*time.Minute)))
	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(time.Hour+time.Minute)))
	s.requestIn(s.store, "app", s.base.Add(58*time.Minute), 500, nil)
	s.Require().NoError(s.store.TurnBuckets.Add(s.ctx, timed("app", s.base.Add(58*time.Minute), nil, nil, nil, lasted(100))))

	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(time.Hour+2*time.Minute)))

	hour := BucketFilter{Modality: "stt", Granularity: Hourly, From: s.base, To: s.base.Add(time.Hour)}
	buckets, err := s.store.Buckets.Shipped(s.ctx, "app", hour)
	s.Require().NoError(err)
	s.Require().Len(buckets, 1)
	s.EqualValues(1500, buckets[0].AudioMsTotal, "the late request is in its hour")
	day := hour
	day.Granularity = Daily
	days, err := s.store.Buckets.Shipped(s.ctx, "app", day)
	s.Require().NoError(err)
	s.Require().Len(days, 1)
	s.EqualValues(1500, days[0].AudioMsTotal, "and in its day")
	turns, err := s.store.TurnBuckets.Shipped(s.ctx, "app", TurnBucketFilter{Granularity: Hourly, From: s.base, To: s.base.Add(time.Hour)})
	s.Require().NoError(err)
	s.Require().Len(turns, 1)
	s.EqualValues(1, turns[0].TurnCount, "the late turn is in its hour")
}

// Defect: a first ship that sends only the hour it runs in, which leaves every stats page empty
// for the time before the shard started shipping.
func (s *ShardedStoreSuite) TestTheFirstShipSendsEveryHourTheShardHas() {
	long := s.base.Add(-72 * time.Hour)
	s.requestIn(s.store, "app", long, 1000, nil)
	s.Require().NoError(s.store.TurnBuckets.Add(s.ctx, timed("app", long.Add(-time.Hour), nil, nil, nil, lasted(100))))

	s.Require().NoError(s.store.ShipStats(s.ctx, s.base))

	buckets, err := s.store.Buckets.Shipped(s.ctx, "app", BucketFilter{Modality: "stt", Granularity: Daily, From: long, To: s.base})
	s.Require().NoError(err)
	s.Require().Len(buckets, 1)
	s.EqualValues(1000, buckets[0].AudioMsTotal)
	turns, err := s.store.TurnBuckets.Shipped(s.ctx, "app", TurnBucketFilter{Granularity: Daily, From: long.Add(-time.Hour), To: s.base})
	s.Require().NoError(err)
	s.Require().Len(turns, 1, "the turns before the first request are sent too")
}

// Defect: a first ship that starts at the first request or turn, which leaves out the sessions
// and calls of a shard whose agents only chatted before.
func (s *ShardedStoreSuite) TestTheFirstShipSendsTheSessionsBeforeAnyRequest() {
	long := s.base.Add(-72 * time.Hour)
	s.opened("chat", "app", long, nil)
	s.Require().NoError(s.store.Calls.Start(s.ctx, &Call{ID: "called", CustomerID: "app", CallID: "c", StartedAt: long}))
	s.Require().NoError(s.store.Calls.Finish(s.ctx, "app", "called", long.Add(time.Minute)))

	s.Require().NoError(s.store.ShipStats(s.ctx, s.base))

	activity, err := s.store.CustomerActivity(s.ctx, "app", ActivityDaily, long, s.base)
	s.Require().NoError(err)
	s.Require().Len(activity, 1)
	s.EqualValues(1, activity[0].Sessions)
	s.EqualValues(1, activity[0].Calls)
}

// Defect: a shard that stopped shipping for a while carries on from the hour before now, and
// the hours it was away stay as they were when it stopped.
func (s *ShardedStoreSuite) TestAShardThatStoppedShippingSendsTheHoursSince() {
	s.Require().NoError(s.store.ShipStats(s.ctx, s.base))
	s.requestIn(s.store, "app", s.base.Add(2*time.Hour), 1000, nil)

	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(5*time.Hour)))

	buckets, err := s.store.Buckets.Shipped(s.ctx, "app", BucketFilter{Modality: "stt", Granularity: Hourly, From: s.base, To: s.base.Add(5 * time.Hour)})
	s.Require().NoError(err)
	s.Require().Len(buckets, 1)
	s.EqualValues(1000, buckets[0].AudioMsTotal)
}

// Defect: the stats read another shard rather than what it shipped; or they read only this
// shard's rows of the shared database.
func (s *ShardedStoreSuite) TestShippedStatsAreEveryShardsSumWhereTheLocalOnesAreThisShardsAlone() {
	project := map[string]string{"project": "support"}
	s.requestIn(s.store, "app", s.base.Add(5*time.Minute), 1000, project)
	s.requestIn(s.other, "app", s.base.Add(6*time.Minute), 2000, project)
	s.Require().NoError(s.store.TurnBuckets.Add(s.ctx, timed("app", s.base, nil, nil, nil, lasted(1000))))
	s.Require().NoError(s.other.TurnBuckets.Add(s.ctx, timed("app", s.base, nil, nil, nil, lasted(100))))
	s.Require().NoError(s.other.TurnBuckets.Add(s.ctx, timed("app", s.base, nil, nil, nil, lasted(100))))
	now := s.base.Add(10 * time.Minute)
	s.Require().NoError(s.store.ShipStats(s.ctx, now))
	s.Require().NoError(s.other.ShipStats(s.ctx, now))
	local, err := s.store.Buckets.Select(s.ctx, "app", BucketFilter{Modality: "stt", Granularity: Hourly, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(local, 1)
	s.EqualValues(1000, local[0].AudioMsTotal, "the other shard's requests are not read")

	buckets, err := s.store.Buckets.Shipped(s.ctx, "app", BucketFilter{Modality: "stt", Granularity: Daily, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(buckets, 1)
	s.EqualValues(3000, buckets[0].AudioMsTotal)
	s.EqualValues(2, buckets[0].RequestCount)
	s.Require().NotNil(buckets[0].Uptime)
	s.InDelta(1, *buckets[0].Uptime, 0.001)
	tags, err := s.store.TagBuckets.Shipped(s.ctx, "app", TagBucketFilter{Modality: "stt", Key: "project", Granularity: Hourly, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(tags, 1)
	s.Equal("support", tags[0].TagValue)
	s.EqualValues(3000, tags[0].AudioMsTotal)
	turns, err := s.store.TurnBuckets.Shipped(s.ctx, "app", TurnBucketFilter{Granularity: Hourly, From: s.base, To: now})
	s.Require().NoError(err)
	s.Require().Len(turns, 1)
	s.EqualValues(3, turns[0].TurnCount)
	s.Require().NotNil(turns[0].RoundtripP95Ms)
	s.InEpsilon(1000, *turns[0].RoundtripP95Ms, 0.05)
	legs, err := s.store.TurnBuckets.ShippedLatency(s.ctx, []string{"app"}, s.base)
	s.Require().NoError(err)
	s.EqualValues(3, legs[3].Turns)
}

// Defect: a call list reads another shard, or lists a call twice, or without the shard it lives
// in.
func (s *ShardedStoreSuite) TestACallListReadsAnotherShardsCallsFromTheIndex() {
	s.Require().NoError(s.store.Calls.Start(s.ctx, &Call{ID: "here", CustomerID: "app", StartedAt: s.base}))
	s.Require().NoError(s.other.Calls.Start(s.ctx, &Call{ID: "there", CustomerID: "app", StartedAt: s.base.Add(time.Minute)}))
	s.Require().NoError(s.store.ShipIndex(s.ctx, s.base))
	s.Require().NoError(s.other.ShipIndex(s.ctx, s.base))

	calls, err := s.store.Calls.Select(s.ctx, "app", CallFilter{})
	s.Require().NoError(err)
	regions := map[string]string{}
	for _, call := range calls {
		regions[call.ID] = call.Region
	}
	s.Equal(map[string]string{"here": "here", "there": "there"}, regions)
	s.Len(calls, 2)
}

// Defect: a session list reads this shard alone, or misses a pin another shard shipped, or a
// pin here it has not shipped yet, or lists a session twice.
func (s *ShardedStoreSuite) TestASessionListReadsEveryShardsSessionsWithTheirPins() {
	s.Require().NoError(s.store.Sessions.Upsert(s.ctx, &AgentSession{ID: "mine", CustomerID: "app"}))
	s.Require().NoError(s.other.Sessions.Upsert(s.ctx, &AgentSession{ID: "theirs", CustomerID: "app"}))
	s.Require().NoError(s.store.ShipIndex(s.ctx, s.base))
	s.Require().NoError(s.other.ShipIndex(s.ctx, s.base))
	_, err := s.other.Sessions.Pin(s.ctx, "app", "theirs", true, s.base)
	s.Require().NoError(err)
	s.Require().NoError(s.other.ShipIndex(s.ctx, s.base))
	_, err = s.store.Sessions.Pin(s.ctx, "app", "mine", true, s.base)
	s.Require().NoError(err)

	listed, err := s.store.Sessions.Select(s.ctx, "app", SessionFilter{})
	s.Require().NoError(err)
	regions := map[string]string{}
	for _, session := range listed {
		regions[session.ID] = session.Region
		s.NotNil(session.PinnedAt, session.ID)
	}
	s.Equal(map[string]string{"mine": "here", "theirs": "there"}, regions)
	s.Len(listed, 2)
}

// workedIn is one session of app's in into, opened at at and closed ten minutes later, with
// two turns, a call of tool in the second, a phone call of five minutes and a request costing
// cost.
func (s *ShardedStoreSuite) workedIn(into *Store, id, user, tool string, failed bool, at time.Time, cost int64) {
	s.Require().NoError(into.Sessions.Upsert(s.ctx, &AgentSession{ID: id, CustomerID: "app", AgentName: "docs",
		ConfigID: "cfg-docs", UserID: user, CallerKind: "user", CreatedAt: at}))
	s.Require().NoError(into.Sessions.Close(s.ctx, "app", id, at, at.Add(10*time.Minute), "hangup"))
	s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{ID: id + "-1", SessionID: id, CustomerID: "app",
		CreatedAt: at.Add(time.Minute)}))
	s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{ID: id + "-2", SessionID: id, CustomerID: "app",
		ParentResponseID: id + "-1", CreatedAt: at.Add(2 * time.Minute)}))
	result := map[string]any{"call_id": id}
	if failed {
		result["error"] = "not found"
	}
	s.Require().NoError(into.ResponseItems.InsertMany(s.ctx, []AgentResponseItem{
		{ResponseID: id + "-2", Ordinal: 0, SessionID: id, Kind: ItemToolCall, ToolName: tool,
			Payload: map[string]any{"call_id": id}, At: at.Add(2 * time.Minute)},
		{ResponseID: id + "-2", Ordinal: 1, SessionID: id, Kind: ItemToolResult, ToolName: tool,
			Text: "done", Payload: result, At: at.Add(2*time.Minute + time.Second)},
	}))
	s.Require().NoError(into.Calls.Start(s.ctx, &Call{ID: id + "-call", SessionID: id, CustomerID: "app",
		CallType: "default", CallID: id, StartedAt: at}))
	s.Require().NoError(into.Calls.Finish(s.ctx, "app", id+"-call", at.Add(5*time.Minute)))
	s.Require().NoError(insertRequest(s.ctx, into, &Request{Modality: "llm", CustomerID: "app", Provider: "openai",
		Model: "gpt", StartedAt: at.Add(time.Minute), InputTokens: cost, CostMicros: cost, Success: true}))
}

// statsOf is every stats and spend page of app's over the two hours from s.base, as read.
func (s *ShardedStoreSuite) statsOf(read *Store) map[string]any {
	from, to := s.base, s.base.Add(2*time.Hour)
	meters, err := read.Spend.Meters(s.ctx, []string{"app"}, from)
	s.Require().NoError(err)
	activity, err := read.CustomerActivity(s.ctx, "app", ActivityDaily, from, to)
	s.Require().NoError(err)
	for i := range activity {
		activity[i].Bucket = activity[i].Bucket.UTC()
	}
	turns, err := read.CustomerTurns(s.ctx, "app", "", from, to)
	s.Require().NoError(err)
	overall, tools, err := read.CustomerToolUsage(s.ctx, "app", "", from, to)
	s.Require().NoError(err)
	peak, err := read.CustomerConcurrencyPeak(s.ctx, "app", from, to)
	s.Require().NoError(err)
	s.Require().NotNil(peak.At)
	return map[string]any{"meters": meters, "activity": activity, "turns": turns,
		"overall tool use": overall, "tools": tools, "peak": peak.Sessions, "peak at": peak.At.UTC()}
}

// Defect: a rollup that ships one shard's rows over another's, a reader that reads this shard's
// rollup alone, or a sum of shards that counts a session, a person or a minute's sessions other
// than one database of them all would.
func (s *ShardedStoreSuite) TestTwoShardsRollupsAgreeWithOneDatabaseOfThemAll() {
	local, err := OpenShards(Options{DSN: s.emptyDatabase("store_local")})
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(local.Close()) })
	s.Require().NoError(local.Migrate(s.ctx))
	// a, b and c are open at once from the fifth minute; d in the next hour. jlahey is seen
	// in both shards.
	work := []struct {
		id, user, tool string
		failed         bool
		at             time.Duration
		cost           int64
		there          bool
	}{
		{"a", "jlahey", "lookup_order", false, 0, 100, false},
		{"b", "randy", "lookup_order", true, 3 * time.Minute, 200, false},
		{"c", "jlahey", "refund", false, 5 * time.Minute, 400, true},
		{"d", "bubbles", "lookup_order", false, 70 * time.Minute, 800, true},
	}
	for _, w := range work {
		s.workedIn(local, w.id, w.user, w.tool, w.failed, s.base.Add(w.at), w.cost)
		shard := s.store
		if w.there {
			shard = s.other
		}
		s.workedIn(shard, w.id, w.user, w.tool, w.failed, s.base.Add(w.at), w.cost)
	}
	now := s.base.Add(2 * time.Hour)
	s.Require().NoError(s.store.ShipStats(s.ctx, now))
	s.Require().NoError(s.other.ShipStats(s.ctx, now))

	want := s.statsOf(local)
	meters := want["meters"].([]MeterUse)
	s.Require().Len(meters, 1)
	s.Require().EqualValues(1500, meters[0].CostMicros, "the local answer is the whole workload's")
	s.Require().EqualValues(int64(3), want["peak"])
	s.Equal(want, s.statsOf(s.store))
	s.Equal(want, s.statsOf(s.other), "every shard reads the same copy")
}

// Defect: every router of a shard ships at once, or one router holds the lock of every shard,
// leaving the other shards' stats unshipped.
func (s *ShardedStoreSuite) TestOneRouterOfEachShardShips() {
	second, err := s.openRouter()
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(second.Close()) })
	ctx, cancel := context.WithCancel(s.ctx)
	var running sync.WaitGroup
	shippers := []*Shipper{}
	for _, router := range []*Store{s.store, second, s.other} {
		shipper := router.StatsShipper(slog.New(slog.DiscardHandler), 10*time.Millisecond)
		shippers = append(shippers, shipper)
		running.Go(func() { shipper.Run(ctx) })
	}
	defer func() {
		cancel()
		running.Wait()
	}()

	s.Eventually(func() bool {
		return (shippers[0].Holding() || shippers[1].Holding()) && shippers[2].Holding()
	}, 10*time.Second, 10*time.Millisecond, "a router of each shard ships")
	s.Never(func() bool { return shippers[0].Holding() && shippers[1].Holding() },
		200*time.Millisecond, 10*time.Millisecond, "two routers of one shard ship")
}

// Defect: splitting shippedTools and shippedToolSessions or replacing the lateral tool_call
// lookup with a window match disagrees with CustomerToolUsage on parallel calls, repeated
// tools without call_id, orphaned results, cross-hour calls, or rewound turns.
func (s *ShardedStoreSuite) TestToolUsageShippingMatchesLocalAcrossEdgeCases() {
	local, err := OpenShards(Options{DSN: s.emptyDatabase("store_local_tool_edges")})
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(local.Close()) })
	s.Require().NoError(local.Migrate(s.ctx))

	seed := func(into *Store) {
		// Session 1: parallel calls with distinct call_ids, repeated same-tool calls with empty
		// call_id (second call lacks definition_tokens, which must not inherit from the first),
		// an orphaned tool_result before any call, and a cross-hour tool call.
		s.Require().NoError(into.Sessions.Upsert(s.ctx, &AgentSession{
			ID: "s1", CustomerID: "app", AgentName: "docs", ConfigID: "cfg-a",
			UserID: "u1", CallerKind: "user", CreatedAt: s.base,
		}))
		s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{
			ID: "s1-r1", SessionID: "s1", CustomerID: "app", CreatedAt: s.base.Add(time.Minute),
		}))
		s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{
			ID: "s1-r2", SessionID: "s1", CustomerID: "app", ParentResponseID: "s1-r1",
			CreatedAt: s.base.Add(59 * time.Minute),
		}))
		s.Require().NoError(into.ResponseItems.InsertMany(s.ctx, []AgentResponseItem{
			// Orphaned tool_result with no preceding tool_call.
			{ResponseID: "s1-r1", Ordinal: 0, SessionID: "s1", Kind: ItemToolResult, ToolName: "orphan",
				Text: "lonely", Payload: map[string]any{"call_id": "missing"}, At: s.base.Add(2 * time.Minute)},
			// Parallel calls with out-of-order results matched by call_id.
			{ResponseID: "s1-r1", Ordinal: 1, SessionID: "s1", Kind: ItemToolCall, ToolName: "shell",
				Payload: map[string]any{"call_id": "c1", "loading": ToolLoadingFull, "definition_tokens": 400},
				At:      s.base.Add(3 * time.Minute)},
			{ResponseID: "s1-r1", Ordinal: 2, SessionID: "s1", Kind: ItemToolCall, ToolName: "shell",
				Payload: map[string]any{"call_id": "c2", "loading": ToolLoadingSummary, "definition_tokens": 420, "summary_tokens": 80},
				At:      s.base.Add(3*time.Minute + 2*time.Second)},
			{ResponseID: "s1-r1", Ordinal: 3, SessionID: "s1", Kind: ItemToolResult, ToolName: "shell",
				Text: "ok2", Payload: map[string]any{"call_id": "c2", "tokens": 50},
				At: s.base.Add(3*time.Minute + 5*time.Second)},
			{ResponseID: "s1-r1", Ordinal: 4, SessionID: "s1", Kind: ItemToolResult, ToolName: "shell",
				Text: "err1", Payload: map[string]any{"call_id": "c1", "error": "boom", "arguments": "ls"},
				At: s.base.Add(3*time.Minute + 6*time.Second)},
			// Back-to-back calls of the same tool without call_id: result must bind to ordinal 6,
			// whose definition_tokens is nil (must not leak ordinal 5's definition_tokens).
			{ResponseID: "s1-r1", Ordinal: 5, SessionID: "s1", Kind: ItemToolCall, ToolName: "bare",
				Payload: map[string]any{"loading": ToolLoadingFull, "definition_tokens": 999},
				At:      s.base.Add(4 * time.Minute)},
			{ResponseID: "s1-r1", Ordinal: 6, SessionID: "s1", Kind: ItemToolCall, ToolName: "bare",
				Payload: map[string]any{},
				At:      s.base.Add(4*time.Minute + time.Second)},
			{ResponseID: "s1-r1", Ordinal: 7, SessionID: "s1", Kind: ItemToolResult, ToolName: "bare",
				Text: "done", Payload: map[string]any{},
				At: s.base.Add(4*time.Minute + 3*time.Second)},
			// Cross-hour tool call: tool_call in hour 0, tool_result in hour 1.
			{ResponseID: "s1-r2", Ordinal: 0, SessionID: "s1", Kind: ItemToolCall, ToolName: "slow",
				Payload: map[string]any{"call_id": "cross", "loading": ToolLoadingFull, "definition_tokens": 300},
				At:      s.base.Add(59*time.Minute + 50*time.Second)},
			{ResponseID: "s1-r2", Ordinal: 1, SessionID: "s1", Kind: ItemToolResult, ToolName: "slow",
				Text: "finished", Payload: map[string]any{"call_id": "cross"},
				At: s.base.Add(time.Hour + 10*time.Second)},
		}))

		// Session 2: a rewound turn that used a tool, plus a later non-rewound turn in the same
		// hour, and a rewound-only tool whose first_before must stay nil.
		rewoundAt := s.base.Add(15 * time.Minute)
		s.Require().NoError(into.Sessions.Upsert(s.ctx, &AgentSession{
			ID: "s2", CustomerID: "app", AgentName: "docs", ConfigID: "cfg-a",
			UserID: "u2", CallerKind: "user", CreatedAt: s.base,
		}))
		s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{
			ID: "s2-r0", SessionID: "s2", CustomerID: "app", CreatedAt: s.base.Add(time.Minute),
		}))
		s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{
			ID: "s2-r1-rewound", SessionID: "s2", CustomerID: "app",
			CreatedAt: s.base.Add(2 * time.Minute), RewoundAt: &rewoundAt,
		}))
		s.Require().NoError(into.Responses.Insert(s.ctx, &AgentResponse{
			ID: "s2-r2", SessionID: "s2", CustomerID: "app", CreatedAt: s.base.Add(5 * time.Minute),
		}))
		s.Require().NoError(into.ResponseItems.InsertMany(s.ctx, []AgentResponseItem{
			{ResponseID: "s2-r1-rewound", Ordinal: 0, SessionID: "s2", Kind: ItemToolCall, ToolName: "shell",
				Payload: map[string]any{"call_id": "rw1"}, At: s.base.Add(2 * time.Minute)},
			{ResponseID: "s2-r1-rewound", Ordinal: 1, SessionID: "s2", Kind: ItemToolResult, ToolName: "shell",
				Text: "rw", Payload: map[string]any{"call_id": "rw1"}, At: s.base.Add(2*time.Minute + time.Second)},
			{ResponseID: "s2-r1-rewound", Ordinal: 2, SessionID: "s2", Kind: ItemToolCall, ToolName: "rewound_only",
				Payload: map[string]any{"call_id": "rw2"}, At: s.base.Add(2*time.Minute + 2*time.Second)},
			{ResponseID: "s2-r1-rewound", Ordinal: 3, SessionID: "s2", Kind: ItemToolResult, ToolName: "rewound_only",
				Text: "rw2", Payload: map[string]any{"call_id": "rw2"}, At: s.base.Add(2*time.Minute + 3*time.Second)},
			{ResponseID: "s2-r2", Ordinal: 0, SessionID: "s2", Kind: ItemToolCall, ToolName: "shell",
				Payload: map[string]any{"call_id": "live1"}, At: s.base.Add(5 * time.Minute)},
			{ResponseID: "s2-r2", Ordinal: 1, SessionID: "s2", Kind: ItemToolResult, ToolName: "shell",
				Text: "ok", Payload: map[string]any{"call_id": "live1"}, At: s.base.Add(5*time.Minute + time.Second)},
		}))
	}

	seed(local)
	seed(s.store)
	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(2*time.Hour)))

	// Within each individual hour, shipped rollups match unsharded CustomerToolUsage exactly
	// (including p99_ms).
	for h := range 2 {
		hFrom := s.base.Add(time.Duration(h) * time.Hour)
		hTo := hFrom.Add(time.Hour)
		wantH, wantToolsH, err := local.CustomerToolUsage(s.ctx, "app", "", hFrom, hTo)
		s.Require().NoError(err)
		gotH, gotToolsH, err := s.store.CustomerToolUsage(s.ctx, "app", "", hFrom, hTo)
		s.Require().NoError(err)
		s.Equal(wantH, gotH, "hour %d overall", h)
		s.Equal(wantToolsH, gotToolsH, "hour %d tools", h)
	}

	// Across both hours, shipped overall p99_ms is the call-weighted average of hourly p99s,
	// while every other aggregate and per-tool row matches unsharded CustomerToolUsage.
	from, to := s.base, s.base.Add(2*time.Hour)
	wantOverall, wantTools, err := local.CustomerToolUsage(s.ctx, "app", "", from, to)
	s.Require().NoError(err)
	gotOverall, gotTools, err := s.store.CustomerToolUsage(s.ctx, "app", "", from, to)
	s.Require().NoError(err)

	s.Require().NotNil(gotOverall.P99Ms)
	wantOverall.P99Ms, gotOverall.P99Ms = nil, nil
	s.Equal(wantOverall, gotOverall)
	s.Equal(wantTools, gotTools)
	byName := map[string]ToolUsage{}
	for _, t := range gotTools {
		byName[t.Tool] = t
	}
	s.Require().Contains(byName, "bare")
	s.Nil(byName["bare"].DefinitionTokens, "second bare call had no definition_tokens and must not inherit the first")
	s.Require().Contains(byName, "slow")
	s.Require().NotNil(byName["slow"].AvgMs)
	s.InDelta(20_000, *byName["slow"].AvgMs, 1, "cross-hour tool call matched its tool_call from the previous hour")
	s.Require().Contains(byName, "orphan")
	s.Nil(byName["orphan"].AvgMs, "orphaned tool_result has no latency")
	s.Require().Contains(byName, "rewound_only")
	s.Nil(byName["rewound_only"].AvgTurnsBeforeUse, "rewound-only tool has no turn before use")
}

// Defect: a single failing stats table stalls every other stats table behind it, and
// recovering the failing table leaves a gap or fails to advance the shard floor.
func (s *ShardedStoreSuite) TestShipStatsIsolatesAFailingTableAndCatchesUp() {
	for h := range 3 {
		at := s.base.Add(time.Duration(h)*time.Hour + 5*time.Minute)
		s.workedIn(s.store, "sess-"+string(rune('a'+h)), "u1", "lookup", false, at, 100)
	}

	// Block shard_tool_hourly writes for hour 0 on the shared database to simulate a persistent
	// failure on one rollup table while every other table stays healthy.
	_, err := s.store.global.ExecContext(s.ctx, `
CREATE OR REPLACE FUNCTION fail_tool_hourly_hour0() RETURNS trigger AS $$
BEGIN
    IF NEW.bucket = '`+s.base.UTC().Format(time.RFC3339)+`' THEN
        RAISE EXCEPTION 'simulated shard_tool_hourly timeout';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER fail_tool_hourly_hour0_trg
    BEFORE INSERT ON shard_tool_hourly
    FOR EACH ROW EXECUTE FUNCTION fail_tool_hourly_hour0();`)
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_, _ = s.store.global.ExecContext(s.ctx, "DROP TRIGGER IF EXISTS fail_tool_hourly_hour0_trg ON shard_tool_hourly; DROP FUNCTION IF EXISTS fail_tool_hourly_hour0();")
	})

	now := s.base.Add(2*time.Hour + 10*time.Minute)
	err = s.store.ShipStats(s.ctx, now)
	s.Require().Error(err)
	s.Contains(err.Error(), "shard_tool_hourly")

	// Other tables must have shipped all 3 hours despite shard_tool_hourly failing on hour 0.
	meters, err := s.store.Spend.Meters(s.ctx, []string{"app"}, s.base)
	s.Require().NoError(err)
	s.Require().Len(meters, 1)
	s.EqualValues(300, meters[0].CostMicros, "spend still shipped while shard_tool_hourly failed")

	// Per-table progress advanced for healthy tables while shard_stats_shipped stayed at the floor.
	var floorMark statsShipped
	var toolTableMark statsTableShipped
	s.Require().NoError(s.store.global.NewSelect().Model(&floorMark).Where("shard = ?", s.store.shardName).Scan(s.ctx))
	s.True(floorMark.ShippedThrough.Equal(s.base), "shard floor stayed at failing hour, got %v", floorMark.ShippedThrough)

	var spendTableMark statsTableShipped
	s.Require().NoError(s.store.global.NewSelect().Model(&spendTableMark).
		Where("shard = ? AND table_name = ?", s.store.shardName, "shard_spend_hourly").Scan(s.ctx))
	s.True(spendTableMark.ShippedThrough.Equal(s.base.Add(2*time.Hour)), "healthy table advanced to current hour")

	countToolMark, err := s.store.global.NewSelect().Model(&toolTableMark).
		Where("shard = ? AND table_name = ?", s.store.shardName, "shard_tool_hourly").Count(s.ctx)
	s.Require().NoError(err)
	s.Zero(countToolMark, "failing table did not advance past hour 0")

	// Advance another hour with the failure still active: healthy tables ship hour 3 too.
	s.workedIn(s.store, "sess-d", "u1", "lookup", false, s.base.Add(3*time.Hour+5*time.Minute), 100)
	later := s.base.Add(3*time.Hour + 10*time.Minute)
	err = s.store.ShipStats(s.ctx, later)
	s.Require().Error(err)
	meters, err = s.store.Spend.Meters(s.ctx, []string{"app"}, s.base)
	s.Require().NoError(err)
	s.Require().Len(meters, 1)
	s.EqualValues(400, meters[0].CostMicros, "healthy tables kept shipping hour 3 while shard_tool_hourly was wedged")

	// Clear the failure: shard_tool_hourly catches up all 4 hours and the shard floor advances.
	_, err = s.store.global.ExecContext(s.ctx, "DROP TRIGGER fail_tool_hourly_hour0_trg ON shard_tool_hourly; DROP FUNCTION fail_tool_hourly_hour0();")
	s.Require().NoError(err)
	s.Require().NoError(s.store.ShipStats(s.ctx, later))

	s.Require().NoError(s.store.global.NewSelect().Model(&floorMark).Where("shard = ?", s.store.shardName).Scan(s.ctx))
	s.True(floorMark.ShippedThrough.Equal(s.base.Add(3*time.Hour)), "shard floor caught up after recovery, got %v", floorMark.ShippedThrough)

	overall, _, err := s.store.CustomerToolUsage(s.ctx, "app", "", s.base, s.base.Add(4*time.Hour))
	s.Require().NoError(err)
	s.EqualValues(4, overall.Calls, "all 4 hours of tool usage caught up")
}

// queryWindowCapture records the [from, to) timestamps of shard_tool_hourly reads.
type queryWindowCapture struct {
	mu      sync.Mutex
	windows [][2]time.Time
}

var toolQueryTimestampRe = regexp.MustCompile(`'([0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2}\+00:00)'`)

func (*queryWindowCapture) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (c *queryWindowCapture) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if !strings.Contains(event.Query, "call_grp") {
		return
	}
	matches := toolQueryTimestampRe.FindAllStringSubmatch(event.Query, -1)
	if len(matches) < 2 {
		return
	}
	from, err1 := time.Parse("2006-01-02 15:04:05-07:00", matches[0][1])
	to, err2 := time.Parse("2006-01-02 15:04:05-07:00", matches[1][1])
	if err1 != nil || err2 != nil {
		return
	}
	c.mu.Lock()
	c.windows = append(c.windows, [2]time.Time{from, to})
	c.mu.Unlock()
}

// Defect: catching up across multiple hours inside one UTC day runs a multi-hour (up to 24h)
// query on hourly rollup tables instead of shipping one hour at a time; upgrading from a
// deployment with only shard_stats_shipped re-backfills from scratch instead of resuming; or
// deleting shard_stats_shipped fails to clear per-table marks for a full backfill.
func (s *ShardedStoreSuite) TestShipStatsShipsOneHourAtATimeAndHonorsFloorUpgrade() {
	router, err := OpenShards(Options{DSN: s.dsn, ShardDSN: s.shardDSN, Shard: s.store.shardName})
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(router.Close()) })

	s.requestIn(router, "app", s.base.Add(5*time.Minute), 1000, nil)
	s.Require().NoError(router.ShipStats(s.ctx, s.base.Add(10*time.Minute)))

	capture := &queryWindowCapture{}
	router.shard.AddQueryHook(capture)

	// Catch up across a 6-hour gap inside the same UTC day: every shard_tool_hourly read must
	// span exactly 1 hour.
	s.Require().NoError(router.ShipStats(s.ctx, s.base.Add(6*time.Hour+10*time.Minute)))
	s.Require().Len(capture.windows, 7, "6 closed hours + 1 current hour")
	for _, w := range capture.windows {
		s.Equal(time.Hour, w[1].Sub(w[0]), "each hourly rollup read must span exactly 1 hour, got [%v, %v)", w[0], w[1])
	}

	// Simulate an upgrade from an older binary that populated shard_stats_shipped but has no
	// rows in shard_stats_table_shipped: ShipStats must resume from shard_stats_shipped rather
	// than backfilling from hour 0.
	_, err = router.global.NewDelete().Model((*statsTableShipped)(nil)).Where("shard = ?", router.shardName).Exec(s.ctx)
	s.Require().NoError(err)
	capture.mu.Lock()
	capture.windows = nil
	capture.mu.Unlock()

	s.Require().NoError(router.ShipStats(s.ctx, s.base.Add(6*time.Hour+20*time.Minute)))
	s.Require().Len(capture.windows, 2, "upgrade resumes from shard_stats_shipped (only previous + current hour)")
	s.True(capture.windows[0][0].Equal(s.base.Add(5 * time.Hour)))
	s.True(capture.windows[1][0].Equal(s.base.Add(6 * time.Hour)))

	// Deleting shard_stats_shipped must clear per-table marks and backfill from the shard's
	// earliest row (hour 0 through hour 6).
	_, err = router.global.ExecContext(s.ctx, "DELETE FROM shard_stats_shipped WHERE shard = ?", router.shardName)
	s.Require().NoError(err)
	capture.mu.Lock()
	capture.windows = nil
	capture.mu.Unlock()

	s.Require().NoError(router.ShipStats(s.ctx, s.base.Add(6*time.Hour+25*time.Minute)))
	s.Require().Len(capture.windows, 7, "deleting shard_stats_shipped triggers a full hourly backfill")
	s.True(capture.windows[0][0].Equal(s.base))
	s.True(capture.windows[6][0].Equal(s.base.Add(6 * time.Hour)))
}

// cancelAfterFirstHour cancels ctx once shard_tool_hourly finishes its first hourly read,
// simulating a statsShipTimeout mid-backfill.
type cancelAfterFirstHour struct {
	once   sync.Once
	cancel context.CancelFunc
}

func (*cancelAfterFirstHour) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (c *cancelAfterFirstHour) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if strings.Contains(event.Query, "call_grp") {
		c.once.Do(c.cancel)
	}
}

// Defect: canceling mid-backfill loses completed hourly progress or moves shard_stats_shipped
// backwards.
func (s *ShardedStoreSuite) TestShipStatsPreservesProgressOnContextCancellation() {
	router, err := OpenShards(Options{DSN: s.dsn, ShardDSN: s.shardDSN, Shard: s.store.shardName})
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(router.Close()) })

	s.requestIn(router, "app", s.base.Add(5*time.Minute), 1000, nil)
	s.Require().NoError(router.ShipStats(s.ctx, s.base.Add(10*time.Minute)))

	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	router.shard.AddQueryHook(&cancelAfterFirstHour{cancel: cancel})

	err = router.ShipStats(ctx, s.base.Add(5*time.Hour+10*time.Minute))
	s.Require().ErrorIs(err, context.Canceled)

	// Tables that finished pass 1 before cancellation kept their persisted progress in
	// shard_stats_table_shipped, while shard_stats_shipped stayed at the floor without regressing.
	var spendMark statsTableShipped
	s.Require().NoError(router.global.NewSelect().Model(&spendMark).
		Where("shard = ? AND table_name = ?", router.shardName, "shard_spend_hourly").Scan(s.ctx))
	s.True(spendMark.ShippedThrough.Equal(s.base.Add(time.Hour)), "completed pass 1 persisted progress, got %v", spendMark.ShippedThrough)

	var floorMark statsShipped
	s.Require().NoError(router.global.NewSelect().Model(&floorMark).Where("shard = ?", router.shardName).Scan(s.ctx))
	s.True(floorMark.ShippedThrough.Equal(s.base), "floor stayed intact on mid-backfill cancel, got %v", floorMark.ShippedThrough)

	// Next tick with a live context finishes catching up cleanly.
	s.Require().NoError(s.store.ShipStats(s.ctx, s.base.Add(5*time.Hour+10*time.Minute)))
	s.Require().NoError(router.global.NewSelect().Model(&floorMark).Where("shard = ?", router.shardName).Scan(s.ctx))
	s.True(floorMark.ShippedThrough.Equal(s.base.Add(5 * time.Hour)))
}
