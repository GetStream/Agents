//go:build integration

package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store/storetest"
)

// PruneSuite runs the async worker's hourly prune against a database of its own.
type PruneSuite struct {
	storetest.Suite
}

func TestPruneSuite(t *testing.T) {
	storetest.RunParallel(t, "router_prune", 1, func() *PruneSuite { return new(PruneSuite) })
}

// The hourly prune deletes the consents that expired, with the grant one may hold for its user to confirm, and
// keeps the consents that have not.
func (s *PruneSuite) TestTheHourlyPruneDeletesExpiredConsents() {
	db := s.Store.GlobalDB()
	_, err := db.ExecContext(s.Ctx, `INSERT INTO connector_connections (id, customer_id, connector_id, definition_revision, owner_type, auth_scheme)
		VALUES ('connection-prune', 'app-prune', 'custom_prune', 1, 'app', 'oauth2_code')`)
	s.Require().NoError(err)
	_, err = db.ExecContext(s.Ctx, `INSERT INTO connector_authorization_attempts
		(id, customer_id, connection_id, kind, state_hash, attempt_sealed, kek_version, expires_at, consumed_at) VALUES
		('attempt-expired', 'app-prune', 'connection-prune', 'consent', 'hash-expired', '\x01', 1, now() - interval '1 second', now()),
		('attempt-live', 'app-prune', 'connection-prune', 'consent', 'hash-live', '\x01', 1, now() + interval '10 minutes', now())`)
	s.Require().NoError(err)

	s.Require().NoError(pruneDataChangesOnce(s.Ctx, s.Store, 7*24*time.Hour, slog.New(slog.DiscardHandler)))

	var left []string
	s.Require().NoError(db.NewSelect().Table("connector_authorization_attempts").Column("id").Scan(s.Ctx, &left))
	s.Equal([]string{"attempt-live"}, left)
}
