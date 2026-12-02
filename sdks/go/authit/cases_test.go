package authit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/suite"
)

type CasesSuite struct {
	suite.Suite
	file File
}

func TestCasesSuite(t *testing.T) {
	suite.Run(t, new(CasesSuite))
}

func (s *CasesSuite) SetupSuite() {
	file, err := Load(casesPath)
	s.Require().NoError(err)
	s.file = file
}

// env is a local run in mode at stage, with the main app and any fixtures named.
func env(mode, stage string, fixtures ...string) Env {
	e := Env{URL: "http://router.invalid", Mode: mode, Stage: stage, Where: "L", Signer: SignerStreamSecret,
		App: App{Key: "key-1", Secret: "secret-1"}, Fixtures: map[string]App{}}
	for _, name := range fixtures {
		e.Fixtures[name] = App{Key: "key-" + name, Secret: "secret-" + name}
	}
	return e
}

func (s *CasesSuite) plan(id string, e Env) Plan {
	for _, plan := range Select(s.file, e) {
		if plan.Case.ID == id {
			return plan
		}
	}
	s.FailNow("no case " + id)
	return Plan{}
}

func (s *CasesSuite) TestEveryMatrixRowIsACase() {
	var ids []string
	for _, c := range s.file.Cases {
		ids = append(ids, c.ID)
	}
	want := []string{"M1", "M2", "M3", "M4", "M5", "M6", "M7",
		"K1", "K2", "K3", "K4", "K5", "K6", "K7", "K8", "K9", "K10",
		"G1", "G2", "G2b", "G2c", "G3", "G4", "G5", "G6", "G7", "G8", "G9", "G10", "G11",
		"P1", "P2", "P3", "P4", "P5",
		"X1", "X2", "X3", "X4", "X4b", "X5", "X6", "X7", "X8"}
	s.Equal(want, ids)
}

func (s *CasesSuite) TestAStageBeforeSinceRunsTodayAndFromSinceTheTarget() {
	before := s.plan("G1", env(ModeAPIKey, "T1"))
	s.False(before.Target)
	s.Require().Len(before.Steps, 1)
	s.Equal([]int{401}, before.Steps[0].Expect.Statuses, "today a key alone is refused")

	after := s.plan("G1", env(ModeAPIKey, "T2"))
	s.True(after.Target)
	s.Equal([]int{201}, after.Steps[0].Expect.Statuses, "from T2 a page mints with the key alone")
}

func (s *CasesSuite) TestACaseForAnotherModeIsSkippedWithTheReason() {
	plan := s.plan("G1", env(ModeProxy, "T1"))
	s.Empty(plan.Steps)
	s.Contains(plan.Reason, "nothing for mode proxy")
}

func (s *CasesSuite) TestAStagingOnlyRunSkipsLocalRows() {
	e := env(ModeAPIKey, "T1")
	e.Where = "S"
	plan := s.plan("M4", e)
	s.Contains(plan.Reason, "runs [L]")
}

func (s *CasesSuite) TestAMissingFixtureSkipsOnlyItsVariant() {
	without := s.plan("G3", env(ModeProxy, "T1"))
	s.Len(without.Steps, 1, "the unknown key still runs")

	with := s.plan("G3", env(ModeProxy, "T1", "suspended", "expired_key"))
	s.Len(with.Steps, 3)

	k10 := s.plan("K10", env(ModeAPIKey, "T1"))
	s.Contains(k10.Reason, "AUTH_IT_FIXTURE_NO_GUESTS_NO_ANONYMOUS_API_KEY")
}

func (s *CasesSuite) TestRowsThatCannotRunOverHTTPAreNeverPlanned() {
	for _, id := range []string{"M1", "M7", "G2c", "P3", "P4"} {
		for _, mode := range []string{ModeProxy, ModeAPIKey, ModeNoAuth} {
			s.Empty(s.plan(id, env(mode, "T5")).Steps, id+" in "+mode)
		}
	}
}

func (s *CasesSuite) TestHeavyRowsWaitToBeAskedFor() {
	s.Contains(s.plan("G4", env(ModeAPIKey, "T1")).Reason, "AUTH_IT_HEAVY")
	heavy := env(ModeAPIKey, "T1")
	heavy.Heavy = true
	s.NotEmpty(s.plan("G4", heavy).Steps)
}

func (s *CasesSuite) TestAGapIsAGapOnlyOnStaging() {
	local := s.plan("K6", env(ModeProxy, "T2"))
	s.False(local.Gap)
	e := env(ModeProxy, "T2")
	e.Where = "S"
	s.True(s.plan("K6", e).Gap)
}

func (s *CasesSuite) TestABadFileIsRefused() {
	dir := s.T().TempDir()
	for name, body := range map[string]string{
		"stage":      "version: 1\ncases: [{id: A, runs: [L], since: T9, today: [{modes: [proxy], skip: x}]}]",
		"mode":       "version: 1\ncases: [{id: A, runs: [L], since: T1, today: [{modes: [direct], skip: x}]}]",
		"credential": "version: 1\ncases: [{id: A, runs: [L], since: T1, today: [{modes: [proxy], steps: [{as: root, method: GET, path: /x, expect: 200}]}]}]",
		"empty":      "version: 1\ncases: [{id: A, runs: [L], since: T1, today: [{modes: [proxy]}]}]",
		"repeated":   "version: 1\ncases: [{id: A, runs: [L], since: T1, today: [{modes: [proxy], skip: x}]}, {id: A, runs: [L], since: T1, today: [{modes: [proxy], skip: x}]}]",
		"expect":     "version: 1\ncases: [{id: A, runs: [L], since: T1, today: [{modes: [proxy], steps: [{as: server, method: GET, path: /x, expect: maybe}]}]}]",
	} {
		path := filepath.Join(dir, name+".yaml")
		s.Require().NoError(os.WriteFile(path, []byte(body), 0o600))
		_, err := Load(path)
		s.Error(err, name)
	}
}

func (s *CasesSuite) TestTheEnvironmentContract() {
	vars := map[string]string{"AUTH_IT_URL": "http://x/", "AUTH_IT_MODE": "api_key", "AUTH_IT_API_KEY": "k", "AUTH_IT_SECRET": "s",
		"AUTH_IT_FIXTURE_SUSPENDED_API_KEY": "k2", "AUTH_IT_FIXTURE_SUSPENDED_SECRET": "s2"}
	var all []string
	for name, value := range vars {
		all = append(all, name+"="+value)
	}
	e, err := envFrom(func(name string) string { return vars[name] }, all)
	s.Require().NoError(err)
	s.Equal("http://x", e.URL)
	s.Equal("T1", e.Stage)
	s.Equal("L", e.Where)
	s.Equal(SignerStreamSecret, e.Signer)
	s.Equal(App{Key: "k2", Secret: "s2"}, e.Fixtures["suspended"])

	_, err = envFrom(func(string) string { return "" }, nil)
	s.ErrorContains(err, "AUTH_IT_URL")
	vars["AUTH_IT_SECRET"] = ""
	_, err = envFrom(func(name string) string { return vars[name] }, all)
	s.ErrorContains(err, "AUTH_IT_SECRET")
}

// seen is what a fake router recorded of one request.
type seen struct {
	header http.Header
	query  map[string][]string
	claims jwt.MapClaims
	alg    string
}

func parse(token string) (jwt.MapClaims, string) {
	claims := jwt.MapClaims{}
	parsed, _, _ := jwt.NewParser().ParseUnverified(token, claims)
	alg := ""
	if parsed != nil && parsed.Method != nil {
		alg = parsed.Method.Alg()
	}
	return claims, alg
}

func (s *CasesSuite) record(e Env, step Step) seen {
	request, err := buildRequest(e, step, map[string]string{"t": "captured.token.value"})
	s.Require().NoError(err)
	token := strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")
	claims, alg := parse(token)
	return seen{header: request.Header, query: request.URL.Query(), claims: claims, alg: alg}
}

func (s *CasesSuite) TestAPIKeyCredentialsAreWhatTheRouterReads() {
	e := env(ModeAPIKey, "T1")
	server := s.record(e, Step{As: "server", Method: "GET", Path: "/x"})
	s.Equal("key-1", server.header.Get("X-Api-Key"))
	s.Equal("server", server.header.Get("Stream-Auth-Type"))
	s.Equal(true, server.claims["server"])
	s.Equal("HS256", server.alg)

	acting := s.record(e, Step{As: "server_for:u1", Method: "GET", Path: "/x"})
	s.Equal("u1", acting.header.Get("X-Stream-User-Id"))

	guest := s.record(e, Step{As: "guest:g1", Method: "GET", Path: "/x"})
	s.Equal("jwt", guest.header.Get("Stream-Auth-Type"))
	s.Equal("g1", guest.claims["user_id"])
	s.Equal("guest", guest.claims["role"])

	anonymous := s.record(e, Step{As: "anonymous", Method: "GET", Path: "/x"})
	s.NotContains(anonymous.claims, "user_id")
	s.NotContains(anonymous.claims, "server")

	none := s.record(e, Step{As: "none", Method: "GET", Path: "/x"})
	s.Empty(none.header.Get("Authorization"))

	s.Equal("none", s.record(e, Step{As: "alg_none", Method: "GET", Path: "/x"}).alg)
	expired := s.record(e, Step{As: "expired", Method: "GET", Path: "/x"})
	exp, _ := expired.claims.GetExpirationTime()
	s.True(exp.Before(time.Now()))
	s.Equal("authit-unknown-key", s.record(e, Step{As: "unknown_key", Method: "GET", Path: "/x"}).header.Get("X-Api-Key"))

	captured := s.record(e, Step{As: "token:${t}", Method: "GET", Path: "/x"})
	s.Equal("Bearer captured.token.value", captured.header.Get("Authorization"))
}

func (s *CasesSuite) TestGatewayCredentialsAreStreamsConvention() {
	e := env(ModeProxy, "T1")
	server := s.record(e, Step{As: "server", Method: "GET", Path: "/x"})
	s.Equal([]string{"key-1"}, server.query["api_key"])
	s.Equal("jwt", server.header.Get("stream-auth-type"), "a backend is a jwt caller whose token names nobody")
	s.False(strings.HasPrefix(server.header.Get("Authorization"), "Bearer "), "the gateway takes the token bare")
	s.NotContains(server.claims, "user_id")

	anonymous := s.record(e, Step{As: "anonymous", Method: "GET", Path: "/x"})
	s.Equal("anonymous", anonymous.header.Get("stream-auth-type"))
	s.Empty(anonymous.header.Get("Authorization"))

	socket, err := buildRequest(e, Step{As: "user:u1", Transport: "ws", Method: "GET", Path: "/s"}, nil)
	s.Require().NoError(err)
	s.Equal("ws", socket.URL.Scheme)
	s.NotEmpty(socket.URL.Query().Get("authorization"))
	s.Equal("jwt", socket.URL.Query().Get("stream-auth-type"))
}

func (s *CasesSuite) TestForgedHeadersGoAroundTheGateway() {
	e := env(ModeProxy, "T1")
	e.RouterURL = "http://router-direct.invalid"
	request, err := buildRequest(e, Step{As: "forged_headers", Method: "GET", Path: "/x"}, nil)
	s.Require().NoError(err)
	s.Equal("router-direct.invalid", request.URL.Host)
	s.Equal("authit-forged-app", request.Header.Get("X-Stream-App-Id"))
	s.Empty(request.Header.Get("Authorization"))
}

func (s *CasesSuite) TestNoAuthNamesTheCustomer() {
	e := env(ModeNoAuth, "T1")
	e.Signer = SignerUnsigned
	request := s.record(e, Step{As: "user:u1", Method: "GET", Path: "/x"})
	s.Equal("key-1", request.header.Get("X-Customer-Id"))
	s.Empty(request.header.Get("Authorization"))
}

func (s *CasesSuite) TestARunCapturesComparesAndStopsAtTheFirstMiss() {
	var minted int
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/agents/guests":
			minted++
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "guest-1", "token": "t", "refresh_secret": "r" + string(rune('0'+minted))})
		case r.URL.Path == "/v1/agents/sessions/guest-1":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "server_side_only", "message": "no"}})
		}
	}))
	defer router.Close()
	e := env(ModeAPIKey, "T1")
	e.URL = router.URL
	runner := NewRunner(e, 5*time.Second)

	err := runner.Run(context.Background(), []Step{
		{As: "none", Method: "POST", Path: "/v1/agents/guests", Expect: Expect{Statuses: []int{201}}, Capture: map[string]string{"g": "id", "r": "refresh_secret"}},
		{As: "server", Method: "GET", Path: "/v1/agents/sessions/${g}", Expect: Expect{Statuses: []int{200}}},
		{As: "none", Method: "POST", Path: "/v1/agents/guests", Expect: Expect{Statuses: []int{201}}, Same: map[string]string{"id": "g"}, Differs: map[string]string{"refresh_secret": "r"}},
	})
	s.NoError(err)

	err = runner.Run(context.Background(), []Step{
		{As: "user:u1", Method: "GET", Path: "/v1/agents/configs", Expect: Expect{Statuses: []int{200}}},
		{As: "user:u1", Method: "GET", Path: "/never", Expect: Expect{Statuses: []int{200}}},
	})
	s.ErrorContains(err, "step 1")
	s.ErrorContains(err, "answered 403 (server_side_only: no)")

	err = runner.Run(context.Background(), []Step{{As: "server", Method: "GET", Path: "/v1/agents/sessions/${nobody}", Expect: Expect{Authorized: true}}})
	s.ErrorContains(err, "${nobody} was not captured")
}

func (s *CasesSuite) TestAuthorizedIsAnythingButARefusal() {
	e := Expect{Authorized: true}
	s.True(e.Admits(200))
	s.True(e.Admits(404))
	s.True(e.Admits(101))
	s.False(e.Admits(401))
	s.False(e.Admits(403))
}
