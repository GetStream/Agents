//go:build integration

package store

import (
	"context"
	"math"
	"time"

	"github.com/uptrace/bun"
)

// invocation records one call of connection's, started at offset past s.base.
func (s *StoreSuite) invocation(connection ConnectorConnection, offset time.Duration, errorType string) ConnectorInvocation {
	row := &ConnectorInvocation{
		CustomerID: connection.CustomerID, ConnectionID: connection.ID, ConnectorID: connection.ConnectorID,
		ConfigID: "config", Binding: "acme", Tool: "search", SessionID: "session",
		StartedAt: s.base.Add(offset), LatencyMs: 12, ErrorType: errorType,
	}
	s.Require().NoError(s.store.ConnectorInvocations.Insert(s.ctx, row))
	return *row
}

func (s *StoreSuite) TestAConnectionsInvocationsAreListedNewestFirstAndPaged() {
	connection := s.connection("acme-app", nil)
	first := s.invocation(connection, time.Second, "")
	second := s.invocation(connection, 2*time.Second, InvocationExternalServer)
	third := s.invocation(connection, 3*time.Second, InvocationDenied)

	page, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID, Limit: 2})
	s.Require().NoError(err)
	s.Require().Len(page, 3, "one more than the limit says there is another page")
	rest, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID, Limit: 2, After: &InvocationPosition{StartedAt: page[1].StartedAt, ID: page[1].ID}})

	s.Require().NoError(err)

	s.Equal([]string{third.ID, second.ID}, []string{page[0].ID, page[1].ID})
	s.Require().Len(rest, 1)
	s.Equal(first.ID, rest[0].ID)
	s.Equal(InvocationDenied, page[0].ErrorType)
	s.Equal(int64(12), page[0].LatencyMs)
}

func (s *StoreSuite) TestAnInvocationIsOnlyItsOwnCustomersAndConnections() {
	connection := s.connection("acme-app", nil)
	other := s.connection("acme-app", nil)
	s.invocation(connection, time.Second, "")

	ofOther, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: other.ID, Limit: 0, After: nil})
	s.Require().NoError(err)
	ofStranger, err := s.store.ConnectorInvocations.Select(s.ctx, "other-app", InvocationFilter{ConnectionID: connection.ID, Limit: 0, After: nil})
	s.Require().NoError(err)

	s.Empty(ofOther)
	s.Empty(ofStranger)
}

func (s *StoreSuite) TestAnInvocationKeepsItsProviderStatusAndErrorMessage() {
	connection := s.connection("acme-app", nil)
	status := 403
	failed := &ConnectorInvocation{
		CustomerID: "acme-app", ConnectionID: connection.ID, ConnectorID: "acme", Tool: "search",
		StartedAt: s.base, ErrorType: InvocationCustomerAuth, ProviderStatus: &status,
		ErrorMessage: "the server refused the request with 403 Forbidden",
	}
	s.Require().NoError(s.store.ConnectorInvocations.Insert(s.ctx, failed))
	answered := s.invocation(connection, time.Second, "")

	rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID, Limit: 0, After: nil})
	s.Require().NoError(err)

	s.Require().Len(rows, 2)
	s.Equal(answered.ID, rows[0].ID)
	s.Nil(rows[0].ProviderStatus)
	s.Empty(rows[0].ErrorMessage)
	s.Equal(failed.ID, rows[1].ID)
	s.Equal(&status, rows[1].ProviderStatus)
	s.Equal("the server refused the request with 403 Forbidden", rows[1].ErrorMessage)
}

// baseInvocation is ConnectorInvocation as the router that predates its provider_status and
// error_message columns has it (11fae4b1), without them.
type baseInvocation struct {
	bun.BaseModel `bun:"table:connector_invocations,alias:ci"`

	ID           string    `bun:"id,pk"`
	CustomerID   string    `bun:"customer_id,notnull"`
	ConnectionID string    `bun:"connection_id,notnull"`
	ConnectorID  string    `bun:"connector_id,notnull"`
	ConfigID     string    `bun:"config_id,notnull"`
	Binding      string    `bun:"binding,notnull"`
	Tool         string    `bun:"tool,notnull"`
	SessionID    string    `bun:"session_id,notnull"`
	StartedAt    time.Time `bun:"started_at,notnull"`
	LatencyMs    int64     `bun:"latency_ms,notnull"`
	ErrorType    string    `bun:"error_type,notnull"`
}

// TestARouterBeforeTheMigrationStillWritesAndReadsItsRows: the migration only adds columns
// that are nullable or have a default, so the base router's insert, with its column list, and
// its read of the rows the new one wrote both work.
func (s *StoreSuite) TestARouterBeforeTheMigrationStillWritesAndReadsItsRows() {
	connection := s.connection("acme-app", nil)
	old := &baseInvocation{
		ID: newID(), CustomerID: "acme-app", ConnectionID: connection.ID, ConnectorID: "acme", ConfigID: "config",
		Binding: "acme", Tool: "search", StartedAt: s.base, LatencyMs: 7, ErrorType: InvocationDenied,
	}
	_, err := s.store.ShardDB().NewInsert().Model(old).Exec(s.ctx)
	s.Require().NoError(err)
	status := 502
	s.Require().NoError(s.store.ConnectorInvocations.Insert(s.ctx, &ConnectorInvocation{
		CustomerID: "acme-app", ConnectionID: connection.ID, ConnectorID: "acme", Tool: "search",
		StartedAt: s.base.Add(time.Second), ErrorType: InvocationExternalServer, ProviderStatus: &status,
		ErrorMessage: "Bad Gateway",
	}))

	rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID, Limit: 0, After: nil})
	s.Require().NoError(err)
	var read []baseInvocation
	s.Require().NoError(s.store.ShardDB().NewSelect().Model(&read).Where("connection_id = ?", connection.ID).
		Order("started_at").Scan(s.ctx))

	s.Require().Len(rows, 2)
	s.Equal(old.ID, rows[1].ID)
	s.Nil(rows[1].ProviderStatus)
	s.Empty(rows[1].ErrorMessage)
	s.Require().Len(read, 2)
	s.Equal(old.ID, read[0].ID)
	s.Equal(InvocationExternalServer, read[1].ErrorType)
}

func (s *StoreSuite) TestAnInvocationWithAnUnknownErrorTypeIsRefused() {
	connection := s.connection("acme-app", nil)

	err := s.store.ConnectorInvocations.Insert(s.ctx, &ConnectorInvocation{
		CustomerID: "acme-app", ConnectionID: connection.ID, ConnectorID: "acme", Tool: "search",
		StartedAt: s.base, ErrorType: "timeout",
	})

	var invalid *ValidationError
	s.Require().ErrorAs(err, &invalid)
	s.Equal("error_type", invalid.Field)
	rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID})
	s.Require().NoError(err)
	s.Empty(rows, "nothing was stored")
}

func (s *StoreSuite) TestInvocationsInsertedTogetherAreAllStoredOrNone() {
	connection := s.connection("acme-app", nil)
	row := ConnectorInvocation{CustomerID: "acme-app", ConnectionID: connection.ID, Tool: "search", StartedAt: s.base}
	refused := row
	refused.ErrorType = "timeout"

	s.Require().NoError(s.store.ConnectorInvocations.InsertMany(s.ctx, []ConnectorInvocation{row, row, row}))
	err := s.store.ConnectorInvocations.InsertMany(s.ctx, []ConnectorInvocation{row, refused})

	var invalid *ValidationError
	s.Require().ErrorAs(err, &invalid)
	rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID})
	s.Require().NoError(err)
	s.Len(rows, 3, "each row of the first batch has an id of its own, and the refused batch left none")
}

func (s *StoreSuite) TestConnectorInvocationQueryBudgets() {
	connection := s.connection("acme-app", nil)
	for i := range 30 {
		s.invocation(connection, time.Duration(i)*time.Second, "")
	}

	s.Equal(1, s.countQueries(func() { s.invocation(connection, time.Minute, "") }), "Insert")
	s.Equal(1, s.countQueries(func() {
		rows := make([]ConnectorInvocation, 50)
		for i := range rows {
			rows[i] = ConnectorInvocation{CustomerID: "acme-app", ConnectionID: connection.ID, Tool: "search", StartedAt: s.base}
		}
		s.Require().NoError(s.store.ConnectorInvocations.InsertMany(s.ctx, rows))
	}), "InsertMany")
	s.Equal(1, s.countQueries(func() {
		s.Require().NoError(s.store.ConnectorInvocations.Insert(s.ctx, &ConnectorInvocation{CustomerID: "acme-app",
			ConnectionID: connection.ID, Tool: "search", StartedAt: s.base, Arguments: []ArgumentShape{{Name: "q", Type: "string"}}}))
	}), "Insert with arguments")
	s.Equal(len(s.store.holders()), s.countQueries(func() {
		rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID, Limit: 10})
		s.Require().NoError(err)
		s.Len(rows, 11)
	}), "Select: one for each database that may hold them")
}

// legacyInvocation is a call a router wrote in the shared database before the table moved to
// the shards'.
func (s *ShardedStoreSuite) legacyInvocation(connection ConnectorConnection, offset time.Duration) ConnectorInvocation {
	row := ConnectorInvocation{
		ID: newID(), CustomerID: connection.CustomerID, ConnectionID: connection.ID, ConnectorID: connection.ConnectorID,
		Tool: "search", StartedAt: s.base.Add(offset),
	}
	_, err := s.store.global.NewInsert().Model(&row).Exec(s.ctx)
	s.Require().NoError(err)
	return row
}

func (s *ShardedStoreSuite) invocationIDs(rows []ConnectorInvocation) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func (s *ShardedStoreSuite) TestAnInvocationIsWrittenInThisShardAndNotTheSharedDatabase() {
	connection := s.connection("acme-app", nil)
	s.invocation(connection, time.Second, "")

	for db, want := range map[bun.IDB]int{s.store.shard: 1, s.store.global: 0, s.other.shard: 0} {
		count, err := db.NewSelect().Model((*ConnectorInvocation)(nil)).Where("connection_id = ?", connection.ID).Count(s.ctx)
		s.Require().NoError(err)
		s.Equal(want, count)
	}
}

// Defect: another shard's invocations are read here, or the shared database's twice or not at all.
func (s *ShardedStoreSuite) TestInvocationsOfTheSharedDatabaseAndThisShardAreListedOnceEachAndPagedAndNoOtherShards() {
	connection := s.connection("acme-app", nil)
	legacy := s.legacyInvocation(connection, time.Second)
	here := s.invocation(connection, 2*time.Second, "")
	there := ConnectorInvocation{CustomerID: "acme-app", ConnectionID: connection.ID, ConnectorID: "acme", Tool: "search", StartedAt: s.base.Add(3 * time.Second)}
	s.Require().NoError(s.other.ConnectorInvocations.Insert(s.ctx, &there))
	// A copy of the legacy row, as the copy to the shards leaves it until the shared table goes.
	_, err := s.store.shard.NewInsert().Model(&legacy).Exec(s.ctx)
	s.Require().NoError(err)

	all, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID})
	s.Require().NoError(err)
	s.Equal([]string{here.ID, legacy.ID}, s.invocationIDs(all), "newest first, each once, from this shard and the shared database")

	var paged []ConnectorInvocation
	filter := InvocationFilter{ConnectionID: connection.ID, Limit: 1}
	for range 5 {
		page, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", filter)
		s.Require().NoError(err)
		s.LessOrEqual(len(page), 2, "one more than the limit, not one more from each database")
		if len(page) == 0 {
			break
		}
		paged = append(paged, page[0])
		filter.After = &InvocationPosition{StartedAt: page[0].StartedAt, ID: page[0].ID}
	}
	s.Equal(s.invocationIDs(all), s.invocationIDs(paged))
}

func (s *ShardedStoreSuite) TestAPeerWithoutTheInvocationTableYetHoldsNoneOfTheInvocations() {
	_, err := s.other.shard.ExecContext(s.ctx, "ALTER TABLE connector_invocations RENAME TO connector_invocations_unmigrated")
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_, err := s.other.shard.ExecContext(context.WithoutCancel(s.ctx), "ALTER TABLE connector_invocations_unmigrated RENAME TO connector_invocations")
		s.NoError(err)
	})
	connection := s.connection("acme-app", userOwned("alice"))
	legacy := s.legacyInvocation(connection, time.Second)
	here := s.invocation(connection, 2*time.Second, "")

	rows, err := s.store.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: connection.ID})
	s.Require().NoError(err)
	s.Equal([]string{here.ID, legacy.ID}, s.invocationIDs(rows))
	_, err = s.store.ConnectorConnections.DeleteUser(s.ctx, "acme-app", "alice")
	s.Require().NoError(err)
}

// describeInvocationTable lists the columns and constraints of connector_invocations in db.
func (s *StoreSuite) describeInvocationTable(db *bun.DB) string {
	var description string
	s.Require().NoError(db.QueryRowContext(s.ctx, `SELECT string_agg(line, E'\n' ORDER BY line) FROM (
SELECT 'column ' || attname || ' ' || format_type(atttypid, atttypmod) || ' ' || attnotnull AS line
FROM pg_attribute WHERE attrelid = 'connector_invocations'::regclass AND attnum > 0 AND NOT attisdropped
UNION ALL
SELECT 'constraint ' || conname || ' ' || pg_get_constraintdef(oid)
FROM pg_constraint WHERE conrelid = 'connector_invocations'::regclass) d`).Scan(&description))
	return description
}

// A shard that ran the migrations from before the split keeps the shared connector_invocations
// of that time: no arguments column, and a foreign key to a connector_connections copy in the
// shard. Defect: the shard migration that creates the table if it is missing leaves that one
// as it is, so every write and list of calls fails, and so does every call of a connection made
// after the split (23503).
func (s *StoreSuite) TestAShardFromBeforeTheSplitRecordsAndListsCallsWithTheirArguments() {
	opened, err := OpenShards(Options{DSN: s.emptyDatabase("presplit_global"), ShardDSN: s.emptyDatabase("presplit_shard")})
	s.Require().NoError(err)
	defer opened.Close()
	s.upToOn(opened.global, globalSet, math.MaxInt64)
	s.upToOn(opened.shard, shardSet, 20270301001710-1)
	// The table as the shared set made it before the split, with its foreign key to the
	// connections the shard held then.
	_, err = opened.shard.ExecContext(s.ctx, `CREATE TABLE IF NOT EXISTS connector_connections (id text PRIMARY KEY);
INSERT INTO connector_connections (id) VALUES ('connection');
CREATE TABLE connector_invocations (
    id text PRIMARY KEY,
    customer_id text NOT NULL,
    connection_id text NOT NULL,
    connector_id text NOT NULL,
    config_id text NOT NULL,
    binding text NOT NULL,
    tool text NOT NULL,
    session_id text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone NOT NULL,
    latency_ms integer NOT NULL,
    error_type text DEFAULT ''::text NOT NULL,
    provider_status integer,
    error_message text DEFAULT ''::text NOT NULL,
    CONSTRAINT connector_invocations_error_type_check CHECK ((error_type = ANY (ARRAY[''::text, 'customer_auth'::text, 'external_server'::text, 'client_timeout'::text, 'outcome_unknown'::text, 'denied'::text]))),
    CONSTRAINT connector_invocations_latency_ms_check CHECK ((latency_ms >= 0))
);
ALTER TABLE ONLY connector_invocations
    ADD CONSTRAINT connector_invocations_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES connector_connections(id) ON DELETE CASCADE;
INSERT INTO connector_invocations (id, customer_id, connection_id, connector_id, config_id, binding, tool, started_at, latency_ms)
VALUES ('before-the-split', 'acme-app', 'connection', 'acme', 'config', 'acme', 'search', '2026-01-01T00:00:00Z', 12)`)
	s.Require().NoError(err)

	s.Require().NoError(opened.Migrate(s.ctx))

	fresh, err := OpenShards(Options{DSN: s.emptyDatabase("presplit_fresh_global"), ShardDSN: s.emptyDatabase("presplit_fresh_shard")})
	s.Require().NoError(err)
	defer fresh.Close()
	s.Require().NoError(fresh.Migrate(s.ctx))
	s.Equal(s.describeInvocationTable(fresh.shard), s.describeInvocationTable(opened.shard), "the shard's table ends as a new shard's")

	length := 5
	recorded := ConnectorInvocation{
		CustomerID: "acme-app", ConnectionID: "connection-made-after-the-split", ConnectorID: "acme", Tool: "search", StartedAt: s.base,
		Arguments: []ArgumentShape{{Name: "query", Type: "string", Length: &length}},
	}
	s.Require().NoError(opened.ConnectorInvocations.Insert(s.ctx, &recorded))
	listed, err := opened.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: "connection-made-after-the-split"})
	s.Require().NoError(err)
	s.Require().Len(listed, 1)
	s.Equal(recorded.ID, listed[0].ID)
	s.Equal(recorded.Arguments, listed[0].Arguments)

	old, err := opened.ConnectorInvocations.Select(s.ctx, "acme-app", InvocationFilter{ConnectionID: "connection"})
	s.Require().NoError(err)
	s.Require().Len(old, 1)
	s.Equal("before-the-split", old[0].ID)
	s.Nil(old[0].Arguments, "a call recorded before the column was added has no arguments")
}

// With one database the table is the shared set's, and its foreign key to the connections stays.
// Defect: the shard migration drops that key without asking which database it runs in.
func (s *StoreSuite) TestADatabaseOfOneKeepsTheInvocationsForeignKeyToItsConnections() {
	s.Contains(s.describeInvocationTable(s.store.global), "constraint connector_invocations_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES connector_connections(id) ON DELETE CASCADE")
}
