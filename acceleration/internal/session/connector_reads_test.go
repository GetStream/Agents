//go:build integration

package session

import (
	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TestTheSensitiveCheckReadsTheConnectionEachBindingOpens: the check is given the connection
// openBinding would open. The parent's own session binding uses the connection the session
// named, a child's the caller's only connected one, as the child's own session implies it.
func (s *AttachConnectorsSuite) TestTheSensitiveCheckReadsTheConnectionEachBindingOpens() {
	only, named := s.connection("alice", "primary"), s.connection("alice", "secondary")
	s.setState(named, func(state *core.CredentialState) { state.Status = store.ConnectionPending })
	bobs, app := s.connection("bob", "primary"), s.connection("", "primary")
	parent := s.config(s.chosen("crm", "whoami"))
	child := store.AgentConfig{ID: uuid.NewString(), Connectors: []store.ConnectorBinding{s.chosen("crm", "whoami")}}
	spec := s.spec(parent, "alice", map[string]string{"crm": named})
	shared := spec
	shared.Thread = true
	unverified := spec
	unverified.Caller.UserID = ""

	for name, c := range map[string]struct {
		spec    Spec
		config  store.AgentConfig
		binding store.ConnectorBinding
		want    string
	}{
		"the parent's named connection":        {spec, parent, s.chosen("crm"), named},
		"a child's implied connection":         {spec, child, s.chosen("crm"), only},
		"the parent's implied connection":      {s.spec(parent, "alice", nil), parent, s.chosen("crm"), only},
		"a fixed binding's connection":         {spec, parent, s.fixed("crm", app), app},
		"a fixed binding's missing connection": {spec, parent, s.fixed("crm", uuid.NewString()), ""},
		"another user's connection, named":     {s.spec(parent, "alice", map[string]string{"crm": bobs}), parent, s.chosen("crm"), ""},
		"a shared conversation":                {shared, parent, s.chosen("crm"), ""},
		"an unverified caller":                 {unverified, parent, s.chosen("crm"), ""},
	} {
		s.Run(name, func() {
			selected, _, err := selections(c.spec)
			s.Require().NoError(err)
			reads := s.manager.connectorReads(c.spec, s.store.ConnectorDefinitions, nil, selected)

			connection, found, err := reads.BindingConnection(s.ctx, s.customerID, c.config, c.binding)

			s.Require().NoError(err)
			s.Equal(c.want != "", found)
			if found {
				s.Equal(c.want, connection.ID)
			}
		})
	}
}
