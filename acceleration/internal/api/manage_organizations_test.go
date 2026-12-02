//go:build integration

package api

import (
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// The organization and app upsert the gateway calls on agent.sync (auth-refactor T1).

func (s *ManageSuite) organizationPath(id string) string {
	return "/v1/manage/organizations/" + id
}

func (s *ManageSuite) TestASyncedOrganizationIsCreatedWithItsTierAndKYC() {
	id := "org-" + s.utils.uuid()
	verified := true

	var put ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(id),
		ManagedOrganizationInput{Tier: "pro", KycVerified: &verified}, &put))

	s.Equal(id, put.OrganizationId)
	s.Equal("pro", put.Tier)
	s.Require().NotNil(put.KycVerified)
	s.True(*put.KycVerified)
	s.NotNil(put.TierSeenAt)

	var got ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodGet, s.organizationPath(id), nil, &got))
	s.Equal(put, got)

	tier, err := s.store.OrganizationTiers.Get(s.T().Context(), id)
	s.Require().NoError(err)
	s.Equal("pro", tier.Tier, "the policy engine reads the synced tier")
}

func (s *ManageSuite) TestAFieldLeftOutStaysAsItIs() {
	id := "org-" + s.utils.uuid()
	verified := false
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(id),
		ManagedOrganizationInput{Tier: "free", KycVerified: &verified}, nil))

	var onlyTier ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(id), ManagedOrganizationInput{Tier: "pro"}, &onlyTier))
	s.Equal("pro", onlyTier.Tier)
	s.Require().NotNil(onlyTier.KycVerified, "KYC left out is kept")
	s.False(*onlyTier.KycVerified)

	verified = true
	var onlyKYC ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(id), ManagedOrganizationInput{KycVerified: &verified}, &onlyKYC))
	s.Equal("pro", onlyKYC.Tier, "a tier left out is kept")
	s.True(*onlyKYC.KycVerified)
}

func (s *ManageSuite) TestASyncKeepsTheNameTheDashboardGave() {
	org := s.app.organization

	var got ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(org.ID), ManagedOrganizationInput{Tier: "enterprise"}, &got))

	s.Equal(org.Name, got.Name)
	s.Equal("enterprise", got.Tier)
}

// A tier a request carried later than the sync is not overwritten by an older sync, and the
// other way around: the latest seen wins, whoever wrote it.
func (s *ManageSuite) TestALaterTierARequestCarriedIsNotUndoneByASync() {
	id := "org-" + s.utils.uuid()
	later := time.Now().Add(time.Hour)
	s.Require().NoError(s.store.OrganizationTiers.Upsert(s.T().Context(), &store.OrganizationTier{OrganizationID: id, Tier: "pro", SeenAt: later}))

	var got ManagedOrganization
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, s.organizationPath(id), ManagedOrganizationInput{Tier: "free"}, &got))

	s.Equal("pro", got.Tier)
}

func (s *ManageSuite) TestAnOrganizationNeverHeardOfIsNotFound() {
	s.Equal(http.StatusNotFound, s.staff.do(http.MethodGet, s.organizationPath("org-"+s.utils.uuid()), nil, nil))
}

func (s *ManageSuite) TestAnIDTheUsageRecordsCannotCarryIsRefused() {
	s.Equal(http.StatusBadRequest, s.staff.do(http.MethodPut, s.organizationPath("a%7Cb"), ManagedOrganizationInput{Tier: "pro"}, nil))
	s.Equal(http.StatusBadRequest, s.staff.do(http.MethodPut, "/v1/manage/apps/app-1", ManagedAppInput{OrganizationId: "a|b"}, nil))
}

func (s *ManageSuite) TestTheUpsertNeedsTheManageKey() {
	caller := s.staff.with(manageKeyHeader, "")
	s.Equal(http.StatusUnauthorized, caller.do(http.MethodPut, s.organizationPath("org-x"), ManagedOrganizationInput{Tier: "pro"}, nil))
	s.Equal(http.StatusUnauthorized, caller.do(http.MethodPut, "/v1/manage/apps/app-x", ManagedAppInput{OrganizationId: "org-x"}, nil))
	s.Equal(http.StatusUnauthorized, s.serverClient.do(http.MethodPut, "/v1/manage/apps/"+s.app.app.ID, ManagedAppInput{OrganizationId: "org-x"}, nil),
		"an app's own backend cannot move itself")
}

func (s *ManageSuite) TestASyncedAppJoinsItsOrganization() {
	app, org := "app-"+s.utils.uuid(), "org-"+s.utils.uuid()

	var got ManagedApp
	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, "/v1/manage/apps/"+app, ManagedAppInput{OrganizationId: org}, &got))
	s.Equal(ManagedApp{AppId: app, OrganizationId: org}, got)

	owner, err := s.store.AppOrganizations.OrganizationOf(s.T().Context(), app)
	s.Require().NoError(err)
	s.Equal(org, owner)
	s.Equal(http.StatusOK, s.staff.do(http.MethodGet, s.organizationPath(org), nil, nil), "its organization is created with it")
}

func (s *ManageSuite) TestASyncedAppMovesToAnotherOrganization() {
	other := "org-" + s.utils.uuid()

	s.Require().Equal(http.StatusOK, s.staff.do(http.MethodPut, "/v1/manage/apps/"+s.app.app.ID, ManagedAppInput{OrganizationId: other}, nil))

	owner, err := s.store.AppOrganizations.OrganizationOf(s.T().Context(), s.app.app.ID)
	s.Require().NoError(err)
	s.Equal(other, owner)
}
