package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/slackapps"
)

func TestAUseCaseReviewIsRefusedBeforeTheHandlerForWhatTagsAndResolveSay(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("review", "1"))
	(&Server{}).registerDLC(api)

	for name, test := range map[string]struct {
		body string
		says string
	}{
		"an unknown decision":               {`{"decision":"maybe"}`, "decision"},
		"no decision":                       {`{"notes":"x"}`, "decision"},
		"a rejection with no notes":         {`{"decision":"reject"}`, "body.notes"},
		"a hand-back with blank notes":      {`{"decision":"request_changes","notes":"  \n"}`, "body.notes"},
		"notes past the limit":              {`{"decision":"approve","notes":"` + strings.Repeat("a", 4097) + `"}`, "body.notes"},
		"a reviewer past the limit":         {`{"decision":"approve","reviewer":"` + strings.Repeat("a", 256) + `"}`, "body.reviewer"},
		"a rejection with notes of nothing": {`{"decision":"reject","notes":""}`, "body.notes"},
	} {
		recorded := api.Post("/v1/ops/use-cases/uc/review", strings.NewReader(test.body))
		var envelope struct {
			Error APIError `json:"error"`
		}
		require.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &envelope), name)
		require.Equal(t, http.StatusBadRequest, recorded.Code, name)
		require.Equal(t, codeValidationFailed, envelope.Error.Code, name)
		require.Contains(t, envelope.Error.Message, test.says, name)
	}

	for name, body := range map[string]string{
		"an approval with nothing else": `{"decision":"approve"}`,
		"a rejection with notes":        `{"decision":"reject","notes":"not 10DLC"}`,
	} {
		recorded := api.Post("/v1/ops/use-cases/uc/review", strings.NewReader(body))
		require.Contains(t, recorded.Body.String(), "not_configured", name+": it reaches the handler")
	}
}

func TestTheReviewQueueRefusesAStatusAndALimitItDoesNotTake(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("queue", "1"))
	(&Server{}).registerDLC(api)

	for _, query := range []string{"status=done", "limit=0", "limit=201"} {
		recorded := api.Get("/v1/ops/use-cases?" + query)
		require.Equal(t, http.StatusBadRequest, recorded.Code, query)
		require.Contains(t, recorded.Body.String(), codeValidationFailed, query)
	}
	for _, query := range []string{"", "status=submitted", "limit=200"} {
		recorded := api.Get("/v1/ops/use-cases?" + query)
		require.Contains(t, recorded.Body.String(), "not_configured", query+": it reaches the handler")
	}
}

func TestAnAllowedRangeThatIsNoAddressIsRefusedNamingIt(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("provider-app", "1"))
	(&Server{}).registerConnectorProviderApps(api)

	recorded := api.Put("/v1/agents/connectors/slack_bot/provider-app", strings.NewReader(
		`{"name":"Acme","allowed_ip_address_ranges":["203.0.113.0/24","router.example","2001:db8::1","10.0.0.0/33"]}`))

	require.Equal(t, http.StatusBadRequest, recorded.Code)
	body := recorded.Body.String()
	require.Contains(t, body, codeValidationFailed)
	require.Contains(t, body, "body.allowed_ip_address_ranges[1]")
	require.Contains(t, body, "body.allowed_ip_address_ranges[3]")
	require.NotContains(t, body, "allowed_ip_address_ranges[0]")
	require.NotContains(t, body, "allowed_ip_address_ranges[2]")

	recorded = api.Put("/v1/agents/connectors/slack_bot/provider-app", strings.NewReader(
		`{"name":"Acme","allowed_ip_address_ranges":["203.0.113.0/24","2001:db8::1"]}`))
	require.NotContains(t, recorded.Body.String(), codeValidationFailed, "a valid range reaches the handler")
}

func TestAManifestSlackWouldRefuseIsAnsweredInFixedWords(t *testing.T) {
	connector := core.Manifest{ID: "slack_bot", Endpoints: map[string]string{"authorize": "https://slack.com/oauth/v2/authorize"}}
	require.True(t, slackapps.Serves(connector), "the connector is one Slack serves, so only the template can be refused")

	_, err := providerAppManifest(connector, slackapps.Template{Name: "Acme", RedirectURL: "http://secret-host.internal:9/cb"})

	failure, ok := errors.AsType[APIError](err)
	require.True(t, ok, "%T", err)
	require.Equal(t, errManifestRefused, failure)
	require.NotContains(t, failure.Message, "secret-host", "nothing of the URL, which only the operator sets")
}
