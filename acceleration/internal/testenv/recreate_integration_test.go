//go:build integration

package testenv

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun/driver/pgdriver"
)

// RecreateSuite runs against the test Postgres the testing environment names.
type RecreateSuite struct {
	suite.Suite
	ctx context.Context
	dsn string
}

func TestRecreateSuite(t *testing.T) {
	suite.Run(t, new(RecreateSuite))
}

func (s *RecreateSuite) SetupSuite() {
	s.ctx = context.Background()
	s.dsn = os.Getenv("ROUTER_POSTGRES_DSN")
	if s.dsn == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN is not set")
	}
}

func (s *RecreateSuite) exec(dsn string, statements ...string) {
	db := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(dsn)))
	defer db.Close()
	for _, statement := range statements {
		_, err := db.ExecContext(s.ctx, statement)
		s.Require().NoError(err, statement)
	}
}

func (s *RecreateSuite) has(dsn, table string) bool {
	db := sql.OpenDB(pgdriver.NewConnector(pgdriver.WithDSN(dsn)))
	defer db.Close()
	var found bool
	s.Require().NoError(db.QueryRowContext(s.ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
	return found
}

func (s *RecreateSuite) TestADatabaseOfTheHistoryBeforeTheSplitIsRecreated() {
	dsn := Database(s.dsn, "recreate_legacy")
	s.exec(dsn, `DROP TABLE IF EXISTS goose_global_version`, `CREATE TABLE IF NOT EXISTS agent_configs (id text)`)

	Database(s.dsn, "recreate_legacy")

	s.False(s.has(dsn, "agent_configs"), "the store refuses this history, so testenv starts it over")
}

func (s *RecreateSuite) TestADatabaseOfTheSplitHistoryIsKept() {
	dsn := Database(s.dsn, "recreate_split")
	s.exec(dsn, `CREATE TABLE IF NOT EXISTS agent_configs (id text)`, `CREATE TABLE IF NOT EXISTS goose_global_version (id int)`)

	Database(s.dsn, "recreate_split")

	s.True(s.has(dsn, "agent_configs"), "a database the store migrates is a suite's to keep")
}
