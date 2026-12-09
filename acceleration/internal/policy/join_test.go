//go:build integration

package policy

import (
	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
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

// An app with no apps row yet is held to the policy of the organization it came in under, from
// the Join that named it, so its first requests are not ones that escape the organization's floor.
func (s *PolicySuite) TestAnAppWithNoRowIsHeldToTheOrganizationItJoinedUnder() {
	no := false
	s.save(store.ScopeOrganization, s.org, store.PolicyDocument{
		DataPolicy:    store.PolicyDataPolicy{AllowTraining: &no},
		AllowedModels: &[]string{"openai/gpt-5.6-luna"},
	})
	joined, stranger := "app-"+uuid.NewString(), "app-"+uuid.NewString()

	s.enforcer.Join(s.ctx, joined, s.org)

	admitted, err := s.enforcer.Admit(s.ctx, ownerOf(joined))
	s.Require().NoError(err)
	s.Require().NotNil(admitted.DataPolicy.AllowTraining, "the organization's floor")
	s.False(*admitted.DataPolicy.AllowTraining)
	s.Equal([]string{"openai/gpt-5.6-luna"}, admitted.Models, "and its model list")

	other, err := s.enforcer.Admit(s.ctx, ownerOf(stranger))
	s.Require().NoError(err)
	s.Nil(other.DataPolicy.AllowTraining, "an app that joined no organization has no floor")
	s.Nil(other.Models)
}
