//go:build integration

package policy

import (
	"github.com/google/uuid"
)

func (s *PolicySuite) TestJoinWarmsInMemoryWithoutWritingDatabaseRows() {
	enforcer := s.newEnforcer(s.store, nil)
	app := "app-" + uuid.NewString()
	org := "org-" + uuid.NewString()

	enforcer.Join(s.ctx, app, org)

	var exists bool
	s.Require().NoError(s.store.GlobalDB().QueryRowContext(s.ctx,
		"SELECT EXISTS (SELECT 1 FROM apps WHERE id = ?)", app).Scan(&exists))
	s.False(exists, "Join warms caches only; apps are created via the management API")
}
