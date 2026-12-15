//go:build integration

package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

// ActivityKeySuite verifies scoped Management API tokens: activity:read reaches the two
// activity routes and the usage and credit routes (with current or previous rotated signing key) and is refused 403 on
// manage-only routes, while manage reaches all /v1/manage/* routes.
type ActivityKeySuite struct {
	RouterSuite
}

func TestActivityKeySuite(t *testing.T) {
	runSuite(t, new(ActivityKeySuite))
}

func (s *ActivityKeySuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *ActivityKeySuite) activityPaths() []string {
	day := daysAgo(1, 0)
	return []string{activityPath(day, day, 1), "/v1/manage/orgs/" + s.app.organization.ID + "/activity"}
}

func (s *ActivityKeySuite) bearer(token string) *testClient {
	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return &testClient{suite: &s.RouterSuite, header: h, kind: noCredential}
}

func (s *ActivityKeySuite) TestEitherRotatedManageKeyReadsBothActivityRoutes() {
	for _, pair := range []struct{ kid, secret string }{
		{suiteManageKeyID, suiteManageKey},
		{suitePreviousManageKeyID, suitePreviousManageKey},
	} {
		tok := s.manageToken(pair.kid, pair.secret, auth.ScopeActivityRead, "digest-job", "Digest")
		for _, path := range s.activityPaths() {
			status, body := s.bearer(tok).call(http.MethodGet, path, nil)
			s.Equal(http.StatusOK, status, pair.kid+" "+path+": "+string(body))
		}
	}
}

func (s *ActivityKeySuite) TestManageScopeAlsoReadsBothActivityRoutes() {
	caller := s.manageClient(auth.ScopeManage, "staff:1", "Staff")
	for _, path := range s.activityPaths() {
		s.Equal(http.StatusOK, caller.do(http.MethodGet, path, nil, nil), path)
	}
}

func (s *ActivityKeySuite) TestUnauthenticatedAndWrongTokensAreRefused() {
	wrongSecret := s.manageToken(suiteManageKeyID, suiteManageKey+"-bad", auth.ScopeActivityRead, "job", "")
	unknownKid := s.manageToken("m99", suiteManageKey, auth.ScopeActivityRead, "job", "")
	for name, caller := range map[string]*testClient{
		"wrong secret":     s.bearer(wrongSecret),
		"unknown kid":      s.bearer(unknownKid),
		"no token":         s.bearer(""),
		"an app's backend": s.serverClient,
		"an end user":      s.client,
	} {
		s.Run(name, func() {
			for _, path := range s.activityPaths() {
				s.refused(caller, http.MethodGet, path, http.StatusUnauthorized)
			}
		})
	}
}

func (s *ActivityKeySuite) TestActivityReadScopeReachesNoOtherManageRoute() {
	for _, pair := range []struct{ kid, secret string }{
		{suiteManageKeyID, suiteManageKey},
		{suitePreviousManageKeyID, suitePreviousManageKey},
	} {
		tok := s.manageToken(pair.kid, pair.secret, auth.ScopeActivityRead, "digest-job", "")
		caller := s.bearer(tok)
		s.refused(caller, http.MethodGet, "/v1/manage/use-cases", http.StatusForbidden)
		s.refused(caller, http.MethodPost, "/v1/manage/stats/rollup", http.StatusForbidden)
		s.refused(caller, http.MethodGet, "/v1/manage/status", http.StatusForbidden)
		s.refused(caller, http.MethodGet, "/v1/phone/use-cases", http.StatusUnauthorized)
	}
	// Control: manage scope reaches them.
	s.Equal(http.StatusOK, s.staffClient().do(http.MethodGet, "/v1/manage/use-cases", nil, nil))
}

// Defect: the 403 for the activity:read scope naming only the activity operations, so a caller
// does not learn that the usage and credit reports are for the same scope.
func (s *ActivityKeySuite) TestTheRefusalOfTheActivityReadScopeNamesTheOperationsItReaches() {
	caller := s.bearer(s.manageToken(suiteManageKeyID, suiteManageKey, auth.ScopeActivityRead, "digest-job", ""))

	status, message := caller.failure(http.MethodGet, "/v1/manage/status", nil)

	s.Equal(http.StatusForbidden, status)
	s.Equal(`the scope claim of the management JWT does not allow this operation: use the scope "manage", or "activity:read" for the activity, usage and credit operations`, message)
}

func (s *ActivityKeySuite) refused(caller *testClient, method, path string, wantStatus int) {
	status, body := caller.call(method, path, nil)
	s.Require().Equal(wantStatus, status, method+" "+path+": "+string(body))
	var answered ErrorResponse
	s.Require().NoError(json.Unmarshal(body, &answered), string(body))
	for _, secret := range []string{suiteManageKey, suitePreviousManageKey} {
		s.NotContains(string(body), secret, path)
	}
}
