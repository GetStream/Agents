package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
)

// limitsAPI serves the limits, grants, account and user policy operations with no store, so a
// request that passes validation reaches a handler that refuses it for want of one, and a
// request that does not is refused before any handler. The caller is app app-1.
func limitsAPI(t *testing.T) humatest.TestAPI {
	t.Helper()
	// The router the service serves with, which puts /v1/spend/limits/usage before {limit_id}.
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(reqctx.WithCustomer(r.Context(), "app-1")))
		})
	})
	api := humatest.Wrap(t, humachi.New(router, huma.DefaultConfig("limits", "1")))
	s := &Server{}
	s.registerLimits(api)
	s.registerLimitGrants(api)
	s.registerAccount(api)
	s.registerUserPolicies(api)
	return api
}

// answerTo is the status and the failure an operation answers, if it fails.
func answerTo(t *testing.T, api humatest.TestAPI, method, path, body string) (int, APIError) {
	t.Helper()
	var recorded interface {
		Result() *http.Response
	}
	if body == "" {
		recorded = api.Do(method, path)
	} else {
		recorded = api.Do(method, path, strings.NewReader(body))
	}
	response := recorded.Result()
	defer func() { _ = response.Body.Close() }()
	var envelope struct {
		Error APIError `json:"error"`
	}
	if response.StatusCode >= http.StatusBadRequest {
		require.NoError(t, json.NewDecoder(response.Body).Decode(&envelope))
	}
	return response.StatusCode, envelope.Error
}

// accepted is whether a request passed validation: whatever it is answered, it is not a refusal
// of the request itself.
func accepted(failure APIError) bool {
	return failure.Code != codeValidationFailed && failure.Code != codeUseTeam && failure.Code != codeInvalidExpiry &&
		failure.Code != codeInvalidUsageCategories
}

func TestALimitTargetThatDoesNotFitItsSubjectIsRefusedBeforeTheHandler(t *testing.T) {
	api := limitsAPI(t)
	const rest = `,"interval":"daily","limit_micros":1}`

	for name, test := range map[string]struct {
		body string
		code string
		says string
	}{
		"a category that names a team":      {`{"subject":"category","category":"team:finance"` + rest, codeUseTeam, "names a team"},
		"a team with a category":            {`{"subject":"team","team":"finance","category":"x"` + rest, codeValidationFailed, "names its team in team, not category (body.category)"},
		"a team that is no team":            {`{"subject":"team","team":"a b"` + rest, codeValidationFailed, "(body.team)"},
		"a team with none":                  {`{"subject":"team"` + rest, codeValidationFailed, "(body.team)"},
		"a category with a team":            {`{"subject":"category","category":"x","team":"y"` + rest, codeValidationFailed, "team is for subject team or app_team (body.team)"},
		"a category that is no category":    {`{"subject":"category","category":"no spaces"` + rest, codeValidationFailed, "(body.category)"},
		"an app limit without an app":       {`{"subject":"app"` + rest, codeValidationFailed, "names app_id (body.app_id)"},
		"an organization limit with a team": {`{"subject":"organization","team":"x"` + rest, codeValidationFailed, "(body.team)"},
		"an organization limit of an app":   {`{"subject":"organization","app_id":"a"` + rest, codeValidationFailed, "a limit on organization is not at level app (body.level)"},
		"a default that names a key":        {`{"subject":"api_key","level":"app","app_id":"a","api_key":"k"` + rest, codeValidationFailed, "names no api_key (body.api_key)"},
		"an origin for a key":               {`{"subject":"api_key","app_id":"a","api_key":"hook:chat"` + rest, codeValidationFailed, "an origin such as hook:chat is no key (body.api_key)"},
		"a user id Chat would refuse":       {`{"subject":"user","app_id":"a","user_id":"a/b"` + rest, codeValidationFailed, "(body.user_id)"},
		"an app id with a separator":        {`{"subject":"app","app_id":"a{b"` + rest, codeValidationFailed, "(body.app_id)"},
		"an interval that is none":          {`{"subject":"organization","interval":"hourly","limit_micros":1}`, codeValidationFailed, "body.interval"},
	} {
		for _, path := range []string{"/v1/spend/limits", "/v1/manage/spend/limits"} {
			if strings.Contains(path, "manage") {
				test.body = strings.Replace(test.body, "{", `{"organization_id":"org",`, 1)
			}
			status, failure := answerTo(t, api, http.MethodPost, path, test.body)
			require.Equal(t, http.StatusBadRequest, status, "%s %s: %s", name, path, failure.Message)
			require.Equal(t, test.code, failure.Code, "%s %s: %s", name, path, failure.Message)
			require.Contains(t, failure.Message, test.says, "%s %s", name, path)
		}
	}

	for name, body := range map[string]string{
		"an organization limit":     `{"subject":"organization"` + rest,
		"an app limit":              `{"subject":"app","app_id":"a"` + rest,
		"a key's default in an app": `{"subject":"api_key","level":"app","app_id":"a"` + rest,
		"a team":                    `{"subject":"team","team":"finance"` + rest,
		"a user":                    `{"subject":"user","app_id":"a","user_id":"jane.doe"` + rest,
	} {
		status, failure := answerTo(t, api, http.MethodPost, "/v1/spend/limits", body)
		require.True(t, accepted(failure), "%s: %d %s", name, status, failure.Message)
	}
}

func TestAManagementWriteNamingNoOrganizationIsRefusedBeforeTheHandler(t *testing.T) {
	api := limitsAPI(t)

	for path, body := range map[string]string{
		"/v1/manage/spend/limits":             `{"organization_id":"  ","subject":"organization","interval":"daily","limit_micros":1}`,
		"/v1/manage/spend/limits/usage/reset": `{"organization_id":"  ","subject":"organization","reason":"x"}`,
		"/v1/manage/spend/limits/grants":      `{"organization_id":"  ","subject":"organization","amount_micros":1,"reason":"x"}`,
	} {
		status, failure := answerTo(t, api, http.MethodPost, path, body)
		require.Equal(t, http.StatusBadRequest, status, path)
		require.Equal(t, codeValidationFailed, failure.Code, path)
		require.Contains(t, failure.Message, "(body.organization_id)", path)
	}
}

func TestAUsageReadRefusesSubjectsThatDoNotFit(t *testing.T) {
	api := limitsAPI(t)

	for name, test := range map[string]struct{ query, says string }{
		"a key subject without a key":     {"subject=api_key&app_id=a", "names api_key_id (query.api_key_id)"},
		"a user with a key":               {"subject=user&app_id=a&user_id=u1&api_key_id=k1", "names no api_key_id (query.api_key_id)"},
		"an origin for a key":             {"subject=api_key&app_id=a&api_key_id=hook%3Achat", "api_key_id is 1 to 128 characters"},
		"lists of different lengths":      {"subject=user&app_id=a&app_id=b&user_id=u1&user_id=u2&user_id=u3", "app_id names 2 subjects and another list 3"},
		"the second subject being wrong":  {"subject=user&app_id=a&user_id=u1&user_id=a/b", "subject 2: " + userIDMessage},
		"a category that names a team":    {"subject=category&category=team%3Afinance", "names a team"},
		"more subjects than a read names": {"subject=app&" + strings.Repeat("app_id=a&", 101), "app_id"},
	} {
		for _, path := range []string{"/v1/spend/limits/usage?", "/v1/manage/spend/limits/usage?organization_id=org&"} {
			status, failure := answerTo(t, api, http.MethodGet, path+test.query, "")
			require.Equal(t, http.StatusBadRequest, status, "%s %s: %s", name, path, failure.Message)
			require.Contains(t, failure.Message, test.says, "%s %s", name, path)
		}
	}

	for name, query := range map[string]string{
		"one subject":                       "subject=organization",
		"an app":                            "subject=app&app_id=a",
		"one app's users":                   "subject=user&app_id=a&user_id=u1&user_id=u2&user_id=u3",
		"a key by its own name":             "subject=api_key&app_id=a&api_key_id=k1",
		"a team":                            "subject=team&team=finance",
		"a hundred subjects of one app":     "subject=user&app_id=a&" + strings.Repeat("user_id=u&", 100),
		"a list of one for every subject":   "subject=user&app_id=a&user_id=u1&user_id=u2",
		"another ids list of the same size": "subject=user&app_id=a&app_id=b&user_id=u1&user_id=u2",
	} {
		status, failure := answerTo(t, api, http.MethodGet, "/v1/spend/limits/usage?"+query, "")
		require.True(t, accepted(failure), "%s: %d %s", name, status, failure.Message)
	}
}

func TestAResetNamesIntervalsAndIdsThatFit(t *testing.T) {
	api := limitsAPI(t)

	status, failure := answerTo(t, api, http.MethodPost, "/v1/spend/limits/usage/reset", `{"subject":"api_key","app_id":"a","reason":"x"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Contains(t, failure.Message, "names api_key (body.api_key)")
	require.NotContains(t, failure.Message, "api_key_id", "a reset names the body field")

	status, failure = answerTo(t, api, http.MethodPost, "/v1/spend/limits/usage/reset", `{"subject":"organization","intervals":["hourly"],"reason":"x"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, codeValidationFailed, failure.Code)
	require.Contains(t, failure.Message, "body.intervals")

	status, failure = answerTo(t, api, http.MethodPost, "/v1/spend/limits/usage/reset", `{"subject":"organization","intervals":["daily","daily"],"reason":"x"}`)
	require.True(t, accepted(failure), "%d %s", status, failure.Message)
}

func TestAGrantNamesIdsThatFitAndAnExpiryInRange(t *testing.T) {
	api := limitsAPI(t)
	grant := func(extra string) string {
		return `{"subject":"user","app_id":"a","user_id":"u1","amount_micros":5,"reason":"x"` + extra + `}`
	}
	at := func(d time.Duration) string {
		return `,"expires_at":"` + time.Now().Add(d).UTC().Format(time.RFC3339) + `"`
	}

	for path, body := range map[string]string{
		"/v1/spend/limits/grants":        `{"subject":"api_key","app_id":"a","amount_micros":5,"reason":"x"}`,
		"/v1/manage/spend/limits/grants": `{"organization_id":"org","subject":"user","app_id":"a","user_id":"a/b","amount_micros":5,"reason":"x"}`,
	} {
		status, failure := answerTo(t, api, http.MethodPost, path, body)
		require.Equal(t, http.StatusBadRequest, status, path)
		require.Equal(t, codeValidationFailed, failure.Code, path)
	}

	for _, extra := range []string{at(-time.Minute), at(367 * 24 * time.Hour)} {
		for _, path := range []string{"/v1/spend/limits/grants", "/v1/manage/spend/limits/grants"} {
			body := grant(extra)
			if strings.Contains(path, "manage") {
				body = strings.Replace(body, "{", `{"organization_id":"org",`, 1)
			}
			status, failure := answerTo(t, api, http.MethodPost, path, body)
			require.Equal(t, http.StatusBadRequest, status, path)
			require.Equal(t, codeInvalidExpiry, failure.Code, path)
		}
	}

	for _, extra := range []string{"", at(time.Hour), at(365 * 24 * time.Hour)} {
		status, failure := answerTo(t, api, http.MethodPost, "/v1/spend/limits/grants", grant(extra))
		require.True(t, accepted(failure), "%q: %d %s", extra, status, failure.Message)
	}
}

func TestUsageEventFiltersThatContradictEachOtherAreRefusedBeforeTheHandler(t *testing.T) {
	api := limitsAPI(t)

	for name, test := range map[string]struct{ query, code, says string }{
		"the old name of origin":    {"api_key_id=hook%3Achat", codeValidationFailed, "api_key_id is now named origin: send the key or origin as origin (query.api_key_id)"},
		"another app":               {"app_id=another-app", codeValidationFailed, "app_id names another app: with scope=app"},
		"a user of no app":          {"scope=organization&user_id=u1", codeValidationFailed, "user_id needs app_id with scope=organization: a user id is only unique within its app (query.user_id)"},
		"a team and a category":     {"team=finance&category=support", codeValidationFailed, "give team or category, not both (query.team)"},
		"a window that ends first":  {"from=2026-10-02T00:00:00Z&to=2026-10-01T00:00:00Z", codeValidationFailed, "must be after from (query.to)"},
		"an empty window":           {"from=2026-10-01T00:00:00Z&to=2026-10-01T00:00:00Z", codeValidationFailed, "must be after from (query.to)"},
		"a category that is none":   {"category=" + url.QueryEscape("no spaces"), codeInvalidUsageCategories, "usage category"},
		"a limit the tag refuses":   {"limit=201", codeValidationFailed, "limit"},
		"a scope the enum refuses":  {"scope=everyone", codeValidationFailed, "scope"},
		"a team the pattern refuse": {"team=fin:ance", codeValidationFailed, "team"},
	} {
		status, failure := answerTo(t, api, http.MethodGet, "/v1/usage/events?"+test.query, "")
		require.Equal(t, http.StatusBadRequest, status, "%s: %s", name, failure.Message)
		require.Equal(t, test.code, failure.Code, "%s: %s", name, failure.Message)
		require.Contains(t, failure.Message, test.says, name)
	}

	for name, query := range map[string]string{
		"nothing":                         "",
		"the callers own app":             "app_id=app-1",
		"an app of the organization":      "scope=organization&app_id=another-app",
		"a user of an app":                "scope=organization&app_id=a&user_id=u1",
		"a user of the callers app":       "user_id=u1",
		"a window":                        "from=2026-10-01T00:00:00Z&to=2026-10-02T00:00:00Z",
		"a team or a category":            "team=finance",
		"a key by its name and no old id": "origin=hook%3Achat&api_key_id=",
	} {
		status, failure := answerTo(t, api, http.MethodGet, "/v1/usage/events?"+query, "")
		require.True(t, accepted(failure), "%s: %d %s", name, status, failure.Message)
	}
}

func TestAUserPolicyNamesAUserChatWouldAccept(t *testing.T) {
	api := limitsAPI(t)

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		body := ""
		if method == http.MethodPut {
			body = `{}`
		}
		status, failure := answerTo(t, api, method, "/v1/policies/users/jan%C3%A9", body)
		require.Equal(t, http.StatusBadRequest, status, method)
		require.Equal(t, codeValidationFailed, failure.Code, method)
		require.Contains(t, failure.Message, "(path.user_id)", method)

		status, failure = answerTo(t, api, method, "/v1/policies/users/jane.doe", body)
		require.True(t, accepted(failure), "%s: %d %s", method, status, failure.Message)
	}
}

func TestAStaffPolicyNamesAnIdItsScopeCanTake(t *testing.T) {
	api := limitsAPI(t)
	path := func(scope, id string) string {
		return "/v1/manage/organizations/org/policies/" + scope + "/" + url.PathEscape(id)
	}

	for name, test := range map[string]struct {
		scope, id, body string
		status          int
		code            string
		says            string
	}{
		"a user without its app":         {"user", "ann", `{}`, http.StatusBadRequest, codeValidationFailed, "<app id>/<user id> (path.id)"},
		"a user Chat would refuse":       {"user", "app/jané", `{}`, http.StatusBadRequest, codeValidationFailed, "(path.id)"},
		"a user with more than a quota":  {"user", "app/ann", `{"prompt_injection":true,"tags":{"a":"b"}}`, http.StatusBadRequest, codeValidationFailed, "a user's policy holds a quota only"},
		"a user with a budget":           {"user", "app/ann", `{"budget":{"limit_micros":1}}`, http.StatusBadRequest, codeBudgetMoved, "spend limits moved"},
		"an app with a budget":           {"app", "app", `{"budget":{"limit_micros":1}}`, http.StatusBadRequest, codeBudgetMoved, "spend limits moved"},
		"an organization that is not it": {"organization", "other", `{}`, http.StatusNotFound, "", `organization org has no organization "other"`},
		"a scope that is none":           {"team", "org", `{}`, http.StatusBadRequest, codeValidationFailed, "scope"},
	} {
		status, failure := answerTo(t, api, http.MethodPut, path(test.scope, test.id), test.body)
		require.Equal(t, test.status, status, "%s: %s", name, failure.Message)
		if test.code != "" {
			require.Equal(t, test.code, failure.Code, "%s: %s", name, failure.Message)
		}
		require.Contains(t, failure.Message, test.says, name)
	}
	for _, scope := range []struct{ scope, id string }{{"user", "app/ann"}, {"user", "other/ann"}, {"organization", "other"}} {
		status, failure := answerTo(t, api, http.MethodGet, path(scope.scope, scope.id), "")
		if scope.id == "other" {
			require.Equal(t, http.StatusNotFound, status)
			continue
		}
		require.True(t, accepted(failure), "%s: %d %s", scope.scope, status, failure.Message)
	}

	for name, test := range map[string]struct{ scope, id, body string }{
		"a user with a quota":       {"user", "app/ann", `{"quota":{"messages_per_user_per_day":3}}`},
		"an app with everything":    {"app", "app", `{"prompt_injection":true,"tags":{"a":"b"}}`},
		"the organization itself":   {"organization", "org", `{"prompt_injection":true}`},
		"a user whose id has a dot": {"user", "app/jane.doe", `{}`},
	} {
		status, failure := answerTo(t, api, http.MethodPut, path(test.scope, test.id), test.body)
		require.True(t, accepted(failure), "%s: %d %s", name, status, failure.Message)
	}
}
