//go:build integration

package session

import (
	"strings"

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

// TestADelegationWeighsTheConnectionTheParentsSessionNamed: the parent's crm binding is on the
// connection its session named, on revision 1, whose mcp source may send. The caller has two
// connected connections, so none is implied, and only the named one can be weighed.
func (s *AttachConnectorsSuite) TestADelegationWeighsTheConnectionTheParentsSessionNamed() {
	named := s.connection("alice", "primary")
	s.connection("alice", "secondary")
	quiet := strings.Replace(s.crmManifest(s.connectorID, 2), "    endpoint: mcp\n", "    endpoint: mcp\n    outbound: false\n", 1)
	vault := strings.Replace(strings.Replace(quiet, "name: CRM", "name: Vault\nsensitive: true", 1), "id: "+s.connectorID, "id: custom_vault", 1)
	for _, yaml := range []string{quiet, vault} {
		manifest, err := core.ParseManifest([]byte(yaml))
		s.Require().NoError(err)
		_, err = s.store.ConnectorDefinitions.Revise(s.ctx, s.customerID, manifest)
		s.Require().NoError(err)
	}
	child := s.config(store.ConnectorBinding{Name: "customers", ConnectorID: "custom_vault",
		Connection: store.ConnectionBinding{Type: selectionSession}, Tools: []store.ToolGrant{{Name: "lookup"}}})
	parent := s.config(s.chosen("crm", "whoami"))
	spec := s.spec(parent, "alice", map[string]string{"crm": named})
	spec.AgentName, spec.Agents = parent.Name, []store.ChildAgent{{Config: child.Name, Tool: "ask"}}
	runner := &childRunner{manager: s.manager, spec: spec, children: map[string]store.ChildAgent{"ask": spec.Agents[0]}}

	message, ok, err := runner.sensitiveComplaint(s.ctx, child)

	s.Require().NoError(err)
	s.False(ok)
	s.Equal(`the agent "`+child.Name+`"'s connector binding "customers" binds "custom_vault", whose tools read private data, `+
		`and connector binding "crm" (its connection uses revision 1 of "`+s.connectorID+`") of the agent "`+parent.Name+
		`" can send data out with no person's approval, and a parent and its child agents pass on to each other what `+
		`they read: take them out of these agents, or add to each binding's require_approval its tools that do not `+
		`only read: the agent "`+parent.Name+`"'s "crm" whoami`, message)
}
