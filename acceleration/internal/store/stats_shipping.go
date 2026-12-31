package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

const (
	// statsShipEvery is how often this shard's stats of the hour are shipped, and so how old
	// what a stats page reads can be.
	statsShipEvery = time.Minute
	// statsShipTimeout bounds one ship, so a holder whose database stopped answering lets go of
	// the lock rather than keep it while nobody ships. A backfill longer than one ship is
	// carried on by the next.
	statsShipTimeout = 2 * time.Minute
	// statsLockTimeout bounds taking or checking the lock.
	statsLockTimeout = 10 * time.Second
	// statsShipBatch is how many rows one insert of a ship writes into the shared database, so
	// a busy day is several statements well inside the statement limit rather than one.
	statsShipBatch = 1000
)

// StatsShipped reports whether the stats, spend and activity pages read the rollups each shard
// ships to the shared database (ShipStats) rather than this shard: a deployment of named
// shards keeps each one's requests and sessions in it alone.
func (s *Store) StatsShipped() bool { return s.homed }

// StatsShipLock makes one router of this shard the one that ships its stats.
func (s *Store) StatsShipLock() *ShipLock {
	return &ShipLock{db: s.shard, key: AdvisoryLockKey(0, "router.stats.ship")}
}

// shippedTable is a shard's rollup table as its copy in the shared database is written.
type shippedTable struct {
	// name is the copy's: the shard's table's, after shard_.
	name string
	// key is the shard's table's primary key. The copy's adds the shard.
	key    []string
	values []string
}

var requestStatsValues = []string{
	"audio_ms_total", "characters_total", "input_tokens_total", "cached_input_tokens_total", "output_tokens_total",
	"images_total", "cost_micros_total", "request_count", "error_count", "latency_p50_ms", "latency_p95_ms",
}

func shippedStats(granularity Granularity) shippedTable {
	return shippedTable{name: "shard_" + granularity.table(),
		key: []string{"modality", "customer_id", "provider", "model", "bucket"}, values: requestStatsValues}
}

func shippedTagStats(granularity Granularity) shippedTable {
	return shippedTable{name: "shard_" + granularity.tagTable(),
		key: []string{"modality", "customer_id", "tag_key", "tag_value", "bucket"}, values: requestStatsValues}
}

var (
	shippedTurns = shippedTable{name: "shard_turn_stats_hourly",
		key: []string{"customer_id", "agent_id", "bucket"}, values: []string{"turn_count", "interrupted_count", "audio_out_ms_total"}}
	shippedLatency = shippedTable{name: "shard_turn_latency_hourly",
		key: []string{"customer_id", "agent_id", "bucket", "leg", "bin"}, values: []string{"count"}}
)

// statsShipped is the shard-wide floor of how far a shard has shipped its stats.
type statsShipped struct {
	bun.BaseModel `bun:"table:shard_stats_shipped"`

	Shard          string    `bun:"shard,pk"`
	ShippedThrough time.Time `bun:"shipped_through"`
}

// statsTableShipped is how far a shard has shipped one rollup table.
type statsTableShipped struct {
	bun.BaseModel `bun:"table:shard_stats_table_shipped"`

	Shard          string    `bun:"shard,pk"`
	TableName      string    `bun:"table_name,pk"`
	ShippedThrough time.Time `bun:"shipped_through"`
}

type statsShipTarget struct {
	name  string
	daily bool
	ship  func(ctx context.Context, shard string, from, to time.Time) error
}

func (s *Store) statsShipTargets() []statsShipTarget {
	targets := make([]statsShipTarget, 0, 6+len(replacedRollups))
	for _, granularity := range []Granularity{Hourly, Daily} {
		statsTable := shippedStats(granularity)
		statsQuery := rollupSelect(granularity)
		tagTable := shippedTagStats(granularity)
		tagQuery := tagRollupSelect(granularity)
		daily := granularity == Daily
		targets = append(targets,
			statsShipTarget{
				name:  statsTable.name,
				daily: daily,
				ship: func(ctx context.Context, shard string, from, to time.Time) error {
					return s.shipRows(ctx, shard, statsTable, statsQuery, from, to)
				},
			},
			statsShipTarget{
				name:  tagTable.name,
				daily: daily,
				ship: func(ctx context.Context, shard string, from, to time.Time) error {
					return s.shipRows(ctx, shard, tagTable, tagQuery, from, to)
				},
			},
		)
	}
	for _, spec := range []struct {
		source string
		copied shippedTable
	}{
		{source: "turn_stats_hourly", copied: shippedTurns},
		{source: "turn_latency_hourly", copied: shippedLatency},
	} {
		copied := spec.copied
		query := fmt.Sprintf("SELECT %s FROM %s WHERE %s",
			strings.Join(slices.Concat(copied.key, copied.values), ", "), spec.source, wholeBuckets(Hourly, "bucket"))
		targets = append(targets, statsShipTarget{
			name: copied.name,
			ship: func(ctx context.Context, shard string, from, to time.Time) error {
				return s.shipRows(ctx, shard, copied, query, from, to)
			},
		})
	}
	for _, table := range replacedRollups {
		table := table
		targets = append(targets, statsShipTarget{
			name: table.name,
			ship: func(ctx context.Context, shard string, from, to time.Time) error {
				return s.replaceRows(ctx, shard, table, from, to)
			},
		})
	}
	return targets
}

// ShipStats writes this shard's stats into the shared database, where the stats pages read
// every shard's: the hour now is in and the one before, and the UTC days they are in. The hour
// before is shipped again once it has closed, for the requests and turns written after it
// ended: a request is recorded as it finishes. A shard that has never shipped ships every hour
// it has first, and one that stopped shipping for a while every hour since.
//
// Each hourly rollup is read and written one UTC hour at a time (and each daily request rollup
// one UTC day at a time) with its own progress row in shard_stats_table_shipped, so a backlog
// never balloons into a multi-hour query and a failing table cannot stall the rest.
// shard_stats_shipped tracks the shard-wide minimum across all tables for compatibility and
// monitoring; deleting it resets every table to backfill from the shard's earliest row.
//
// The request stats are aggregated from the requests rather than read from the shard's rollup
// tables, which only an operator's rollup writes and whose keys read no window of time.
func (s *Store) ShipStats(ctx context.Context, now time.Time) error {
	shard := s.shardName
	current := now.UTC().Truncate(time.Hour)
	recent := current.Add(-time.Hour)
	end := current.Add(time.Hour)

	var shardMark statsShipped
	err := s.global.NewSelect().Model(&shardMark).Where("shard = ?", shard).Scan(ctx)
	shardMarkMissing := errors.Is(err, sql.ErrNoRows)
	if err != nil && !shardMarkMissing {
		return stack.Wrap(fmt.Errorf("store: ship stats: %w", err))
	}

	var baseFrom time.Time
	tableMarks := map[string]time.Time{}
	if shardMarkMissing {
		if _, err := s.global.NewDelete().Model((*statsTableShipped)(nil)).Where("shard = ?", shard).Exec(ctx); err != nil {
			return stack.Wrap(fmt.Errorf("store: ship stats: reset table marks: %w", err))
		}
		earliest, err := s.earliestStats(ctx)
		if err != nil {
			return err
		}
		baseFrom = recent
		if earliest.Valid && earliest.Time.Before(baseFrom) {
			baseFrom = earliest.Time.UTC().Truncate(time.Hour)
		}
	} else {
		var rows []statsTableShipped
		if err := s.global.NewSelect().Model(&rows).Where("shard = ?", shard).Scan(ctx); err != nil {
			return stack.Wrap(fmt.Errorf("store: ship stats: table marks: %w", err))
		}
		for _, row := range rows {
			tableMarks[row.TableName] = row.ShippedThrough.UTC().Truncate(time.Hour)
		}
		baseFrom = shardMark.ShippedThrough.UTC().Truncate(time.Hour)
	}

	targets := s.statsShipTargets()
	type targetState struct {
		target   statsShipTarget
		start    time.Time
		progress time.Time
		active   bool
	}
	states := make([]targetState, len(targets))
	for i, target := range targets {
		effectiveMark := baseFrom
		if !shardMarkMissing {
			if tm, ok := tableMarks[target.name]; ok && tm.After(effectiveMark) {
				effectiveMark = tm
			}
		}
		from := effectiveMark
		if recent.Before(from) {
			from = recent
		}
		states[i] = targetState{
			target:   target,
			start:    from,
			progress: effectiveMark,
			active:   from.Before(end),
		}
	}

	var errs []error
	seededFloor := !shardMarkMissing
	madeProgress := false

	// Ship round-robin across targets (one UTC hour per pass for hourly rollups, one UTC day for
	// daily rollups) so a slow-but-succeeding table catching up from a backlog cannot consume
	// the entire statsShipTimeout and starve downstream tables of current-hour updates.
	for {
		anyActive := false
		for i := range states {
			st := &states[i]
			if !st.active {
				continue
			}
			if ctx.Err() != nil {
				if len(errs) == 0 {
					errs = append(errs, stack.Wrap(fmt.Errorf("store: ship stats: %w", ctx.Err())))
				}
				anyActive = false
				break
			}
			until := st.start.Add(time.Hour)
			if st.target.daily {
				until = Daily.next(st.start)
			}
			if until.After(end) {
				until = end
			}
			if err := st.target.ship(ctx, shard, st.start, until); err != nil {
				errs = append(errs, err)
				st.active = false
				continue
			}
			through := until
			if through.After(current) {
				through = current
			}
			if !seededFloor {
				if _, err := s.global.NewInsert().Model(&statsShipped{Shard: shard, ShippedThrough: baseFrom}).
					On("CONFLICT (shard) DO NOTHING").
					Exec(ctx); err != nil {
					return errors.Join(append(errs, stack.Wrap(fmt.Errorf("store: ship stats: seed mark: %w", err)))...)
				}
				seededFloor = true
			}
			if _, err := s.global.NewInsert().Model(&statsTableShipped{
				Shard:          shard,
				TableName:      st.target.name,
				ShippedThrough: through,
			}).
				On("CONFLICT (shard, table_name) DO UPDATE").
				Set("shipped_through = GREATEST(?TableAlias.shipped_through, EXCLUDED.shipped_through)").
				Set("shipped_at = now()").
				Exec(ctx); err != nil {
				return errors.Join(append(errs, stack.Wrap(fmt.Errorf("store: ship %s: mark: %w", st.target.name, err)))...)
			}
			if through.After(st.progress) {
				st.progress = through
			}
			madeProgress = true
			st.start = until
			st.active = st.start.Before(end)
			if st.active {
				anyActive = true
			}
		}
		if !anyActive {
			break
		}
	}

	if ctx.Err() == nil && len(states) > 0 {
		minThrough := states[0].progress
		for _, st := range states[1:] {
			if st.progress.Before(minThrough) {
				minThrough = st.progress
			}
		}
		if madeProgress || (!shardMarkMissing && minThrough.After(baseFrom)) {
			_, err := s.global.NewInsert().Model(&statsShipped{Shard: shard, ShippedThrough: minThrough}).
				On("CONFLICT (shard) DO UPDATE").
				Set("shipped_through = GREATEST(?TableAlias.shipped_through, EXCLUDED.shipped_through)").
				Set("shipped_at = now()").
				Exec(ctx)
			if err != nil {
				errs = append(errs, stack.Wrap(fmt.Errorf("store: ship stats: mark: %w", err)))
			}
		}
	}
	return errors.Join(errs...)
}

// earliestStats is the start of the first request, turn, session or call this shard counted,
// not valid for a shard that counted none.
func (s *Store) earliestStats(ctx context.Context) (sql.NullTime, error) {
	var earliest sql.NullTime
	err := s.shard.NewSelect().
		ColumnExpr("LEAST((?), (?), (?), (?))",
			s.shard.NewSelect().TableExpr("requests").ColumnExpr("min(started_at)"),
			s.shard.NewSelect().TableExpr("turn_stats_hourly").ColumnExpr("min(bucket)"),
			s.shard.NewSelect().TableExpr("agent_sessions").ColumnExpr("min(created_at)"),
			s.shard.NewSelect().TableExpr("calls").ColumnExpr("min(started_at)")).
		Scan(ctx, &earliest)
	if err != nil {
		return earliest, stack.Wrap(fmt.Errorf("store: ship stats: earliest: %w", err))
	}
	return earliest, nil
}

// shipRows writes the rows query reads from this shard, given from and to, into table of the
// shared database as the shard's, each replacing the one the shard shipped under its key. The
// rows cross between the two databases as JSON, which keeps every column's type as Postgres
// has it.
func (s *Store) shipRows(ctx context.Context, shard string, table shippedTable, query string, from, to time.Time) error {
	var encoded []byte
	err := s.shard.NewSelect().
		ColumnExpr("COALESCE(json_agg(shipped), '[]')").
		TableExpr("("+query+") AS shipped", from, to).
		Scan(ctx, &encoded)
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: ship %s: read: %w", table.name, err))
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(encoded, &rows); err != nil {
		return stack.Wrap(fmt.Errorf("store: ship %s: decode: %w", table.name, err))
	}

	columns := strings.Join(slices.Concat(table.key, table.values), ", ")
	set := make([]string, 0, len(table.values))
	for _, column := range table.values {
		set = append(set, column+" = EXCLUDED."+column)
	}
	// INSERT ... SELECT from the JSON, which the builders do not write.
	insert := fmt.Sprintf(`INSERT INTO %[1]s (shard, %[2]s)
SELECT ?, %[2]s FROM jsonb_populate_recordset(NULL::%[1]s, ?::jsonb)
ON CONFLICT (shard, %[3]s) DO UPDATE SET %[4]s`, table.name, columns, strings.Join(table.key, ", "), strings.Join(set, ", "))
	for batch := range slices.Chunk(rows, statsShipBatch) {
		encoded, err := json.Marshal(batch)
		if err != nil {
			return stack.Wrap(fmt.Errorf("store: ship %s: encode: %w", table.name, err))
		}
		if _, err := s.global.ExecContext(ctx, insert, shard, string(encoded)); err != nil {
			return stack.Wrap(fmt.Errorf("store: ship %s: %w", table.name, err))
		}
	}
	return nil
}

// Shipper ships what this shard keeps that the shared database answers for every shard: its
// stats every minute (Store.ShipStats), and its sessions' homes and list rows every few seconds
// (Store.ShipIndex). Every router of a deployment with shards runs one of each, and the one
// holding the shard's lock for it ships; the others try the lock again at the next tick.
type Shipper struct {
	lock    *ShipLock
	logger  *slog.Logger
	every   time.Duration
	timeout time.Duration
	what    string
	run     func(context.Context, time.Time) error
	// holding is whether the last tick held the lock and shipped.
	holding atomic.Bool
}

// StatsShipper returns a shipper of this shard's stats, shipping every interval, or every
// minute for none; Run starts it.
func (s *Store) StatsShipper(logger *slog.Logger, every time.Duration) *Shipper {
	return &Shipper{lock: s.StatsShipLock(), logger: logger, every: cmp.Or(every, statsShipEvery),
		timeout: statsShipTimeout, what: "stats", run: s.ShipStats}
}

// IndexShipper returns a shipper of this shard's session homes and list rows, shipping every
// interval, or every indexShipEvery for none; Run starts it.
func (s *Store) IndexShipper(logger *slog.Logger, every time.Duration) *Shipper {
	return &Shipper{lock: &ShipLock{db: s.shard, key: AdvisoryLockKey(0, "router.index.ship")}, logger: logger,
		every: cmp.Or(every, indexShipEvery), timeout: statsShipTimeout, what: "index", run: s.ShipIndex}
}

// Run ships at once and then every interval until ctx is done, and then gives the lock back.
func (p *Shipper) Run(ctx context.Context) {
	defer p.lock.Release()
	ticker := time.NewTicker(p.every)
	defer ticker.Stop()
	for {
		if err := p.ship(ctx); err != nil && ctx.Err() == nil {
			p.logger.Error("could not ship this shard's "+p.what+", trying again", "in", p.every, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Holding reports whether this shipper held its shard's lock and shipped at its last tick.
func (p *Shipper) Holding() bool { return p.holding.Load() }

// ship ships when this router holds the lock. A holder whose ship fails lets the lock go, so
// that a router that can ship takes it at its next tick.
func (p *Shipper) ship(ctx context.Context) error {
	locking, cancel := context.WithTimeout(ctx, statsLockTimeout)
	held, err := p.lock.Hold(locking)
	cancel()
	p.holding.Store(held)
	if err != nil || !held {
		return err
	}
	shipping, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	if err := p.run(shipping, time.Now()); err != nil {
		p.lock.Release()
		p.holding.Store(false)
		return err
	}
	return nil
}
