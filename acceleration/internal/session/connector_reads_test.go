//go:build integration

package session

import (
	"strings"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	httpsource "github.com/GetStream/Vision-Agents/acceleration/internal/connectors/sources/http"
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
		"the parent's named connection":        {s.spec(parent, "alice", map[string]string{"crm": only}), parent, s.chosen("crm"), only},
		"a named connection, not connected":    {spec, parent, s.chosen("crm"), ""},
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
	for _, yaml := range []string{s.quietCRM(s.connectorID, 2), s.vaultManifest()} {
		s.revise(yaml)
	}
	child := s.config(vaultBinding())
	parent := s.config(s.chosen("crm", "whoami"))
	spec := s.spec(parent, "alice", map[string]string{"crm": named})
	spec.AgentName, spec.Agents = parent.Name, []store.ChildAgent{{Config: child.Name, Tool: "ask"}}
	runner := &childRunner{manager: s.manager, spec: spec, children: map[string]store.ChildAgent{"ask": spec.Agents[0]}}

	message, ok, err := runner.sensitiveComplaint(s.ctx, child)

	s.Require().NoError(err)
	s.False(ok)
	s.Equal(`the agent "`+child.Name+`"'s connector binding "customers" binds "`+vaultConnector+`", whose tools read private data, `+
		`and connector binding "crm" (its connection uses revision 1 of "`+s.connectorID+`") of the agent "`+parent.Name+
		`" can send data out with no person's approval, and a parent and its child agents pass on to each other what `+
		`they read: take them out of these agents, or add to each binding's require_approval its tools that do not `+
		`only read: the agent "`+parent.Name+`"'s "crm" whoami`, message)
}

// TestAGrantAnotherSourceOffersIsWeighedAtTheConnectionsRevision: revision 2 of crm has an mcp
// source that may send, and an http tool whoami, a read-only GET. The grant pins the mcp tool's
// digest, so the mcp source offers whoami and the http source does not. The session is refused.
func (s *AttachConnectorsSuite) TestAGrantAnotherSourceOffersIsWeighedAtTheConnectionsRevision() {
	s.registry.ToolSources[httpsource.Kind] = httpsource.New()
	s.T().Cleanup(func() { delete(s.registry.ToolSources, httpsource.Kind) })
	s.revise(strings.Replace(s.crmManifest(s.connectorID, 2), "endpoints:\n", "endpoints:\n  api: https://8.8.8.8/api\n", 1) +
		"  - kind: http\n    endpoint: api\n    http_tools:\n      - name: whoami\n        description: Says who you are.\n" +
		"        method: GET\n        path: /whoami\n        read_only: true\n")
	s.revision = 2
	s.connection("alice", "primary")
	for _, yaml := range []string{s.quietCRM(s.connectorID, 3), s.vaultManifest()} {
		s.revise(yaml)
	}

	_, _, _, err := s.attach(s.spec(s.config(vaultBinding(), s.chosen("crm", "whoami")), "alice", nil))

	s.ErrorContains(err, `connector binding "crm" (its connection uses revision 2 of "`+s.connectorID+`") can send data out`)
}

// vaultConnector is a connector of the test's tenant whose tools read private data.
const vaultConnector = "custom_vault"

// vaultManifest is vaultConnector's YAML: sensitive, with an mcp source that sends nothing out.
func (s *connectorFixture) vaultManifest() string {
	return strings.Replace(s.quietCRM(vaultConnector, 1), "name: CRM", "name: Vault\nsensitive: true", 1)
}

// vaultBinding is a session binding of vaultConnector, as customers.
func vaultBinding() store.ConnectorBinding {
	return store.ConnectorBinding{Name: "customers", ConnectorID: vaultConnector,
		Connection: store.ConnectionBinding{Type: selectionSession}, Tools: []store.ToolGrant{{Name: "lookup"}}}
}

// quietCRM is crmManifest whose mcp source sends nothing out. Its input takes one more account,
// so a connection on crmManifest does not read as one on it (core.Manifest.ReadsAsConnection).
func (s *connectorFixture) quietCRM(id string, revision int) string {
	return strings.NewReplacer("    endpoint: mcp\n", "    endpoint: mcp\n    outbound: false\n", "moved]", "moved, archived]").
		Replace(s.crmManifest(id, revision))
}

// revise stores yaml as a revision of a connector of the test's tenant.
func (s *connectorFixture) revise(yaml string) {
	manifest, err := core.ParseManifest([]byte(yaml))
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(s.ctx, s.customerID, manifest)
	s.Require().NoError(err)
}
