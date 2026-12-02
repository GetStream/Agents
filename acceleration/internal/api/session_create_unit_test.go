package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
)

// A device opens a session on the models, limits, greeting, cost labels and phone line its
// app's backend chose; only the backend may name them.
func TestADeviceMayNotChooseASessionsPhoneModelsOrLabels(t *testing.T) {
	fields := map[string]struct {
		sent    CreateSessionRequest
		refusal string
	}{
		"phone":            {CreateSessionRequest{Phone: &SessionPhone{Number: "+15550100"}}, "field phone can only be sent using server-side authentication"},
		"vendor call":      {CreateSessionRequest{Phone: &SessionPhone{VendorCallId: new("v3:call")}}, "field phone can only be sent using server-side authentication"},
		"llm":              {CreateSessionRequest{Llm: new("openai/gpt-5")}, "field llm can only be sent using server-side authentication"},
		"stt":              {CreateSessionRequest{Stt: new("deepgram/nova-3")}, "field stt can only be sent using server-side authentication"},
		"tts":              {CreateSessionRequest{Tts: new("cartesia/sonic-3")}, "field tts can only be sent using server-side authentication"},
		"sts":              {CreateSessionRequest{Sts: new("openai/gpt-realtime")}, "field sts can only be sent using server-side authentication"},
		"search":           {CreateSessionRequest{Search: new("exa/search")}, "field search can only be sent using server-side authentication"},
		"voice":            {CreateSessionRequest{Voice: new("marin")}, "field voice can only be sent using server-side authentication"},
		"max_tokens":       {CreateSessionRequest{MaxTokens: new(64000)}, "field max_tokens can only be sent using server-side authentication"},
		"max_tool_rounds":  {CreateSessionRequest{MaxToolRounds: new(-1)}, "field max_tool_rounds can only be sent using server-side authentication"},
		"model_overwrites": {CreateSessionRequest{ModelOverwrites: &ModelOverwrites{Thinking: new(ModelOverwritesThinking("high"))}}, "field model_overwrites can only be sent using server-side authentication"},
		"greeting":         {CreateSessionRequest{Greeting: &Greeting{Text: "Your refund is approved."}}, "field greeting can only be sent using server-side authentication"},
		"tags":             {CreateSessionRequest{Tags: &map[string]string{"project": "another"}}, "field tags can only be sent using server-side authentication"},
		"empty phone":      {CreateSessionRequest{Phone: &SessionPhone{}}, "field phone can only be sent using server-side authentication"},
		"empty llm":        {CreateSessionRequest{Llm: new("")}, "field llm can only be sent using server-side authentication"},
		"empty stt":        {CreateSessionRequest{Stt: new("")}, "field stt can only be sent using server-side authentication"},
		"empty tts":        {CreateSessionRequest{Tts: new("")}, "field tts can only be sent using server-side authentication"},
		"empty sts":        {CreateSessionRequest{Sts: new("")}, "field sts can only be sent using server-side authentication"},
		"empty search":     {CreateSessionRequest{Search: new("")}, "field search can only be sent using server-side authentication"},
		"empty voice":      {CreateSessionRequest{Voice: new("")}, "field voice can only be sent using server-side authentication"},
		"zero max_tokens":  {CreateSessionRequest{MaxTokens: new(0)}, "field max_tokens can only be sent using server-side authentication"},
		"zero tool rounds": {CreateSessionRequest{MaxToolRounds: new(0)}, "field max_tool_rounds can only be sent using server-side authentication"},
		"empty overwrites": {CreateSessionRequest{ModelOverwrites: &ModelOverwrites{}}, "field model_overwrites can only be sent using server-side authentication"},
		"empty greeting":   {CreateSessionRequest{Greeting: &Greeting{}}, "field greeting can only be sent using server-side authentication"},
		"empty tags":       {CreateSessionRequest{Tags: &map[string]string{}}, "field tags can only be sent using server-side authentication"},
	}
	backend := reqctx.WithServerSide(context.Background(), true)
	for field, refused := range fields {
		t.Run(field, func(t *testing.T) {
			failure, ok := refuseSessionRequest(context.Background(), refused.sent)
			require.True(t, ok, "a device is refused")
			require.Equal(t, ErrorTypePermission, failure.Type)
			require.Contains(t, failure.Message, refused.refusal)

			_, ok = refuseSessionRequest(backend, refused.sent)
			require.False(t, ok, "the backend names it")
		})
	}
}

// What a device may still say about its own session is let through.
func TestADeviceStillLabelsAndShapesItsOwnSession(t *testing.T) {
	sent := CreateSessionRequest{
		ConfigId: new("c"), Title: new("Trip"), Description: new("Lisbon"), ProjectId: new("p"),
		Custom: &map[string]any{"pinned": true}, Incognito: new(true), Ui: new(false),
		Timezone: new("Europe/Lisbon"), Languages: &[]string{"pt"}, Keyterms: &[]string{"Alfama"},
		Tools: &[]SessionTool{{Name: "get_location"}}, StartVoice: new(true),
	}

	_, refused := refuseSessionRequest(context.Background(), sent)

	require.False(t, refused)
}

// createSession is a controller, so its request is refused through humabind rather than
// through register.
func TestCreateSessionRefusesItsRequestOverHTTP(t *testing.T) {
	router := chi.NewRouter()
	(&Server{}).newAPI(router)

	for body, refusal := range map[string]struct {
		status int
		code   string
	}{
		`{"llm":"openai/gpt-5"}`:                           {http.StatusForbidden, codeServerSideOnly},
		`{"timezone":"Mars/Olympus"}`:                      {http.StatusBadRequest, codeInvalidTimezone},
		`{"llm":"openai/gpt-5","timezone":"Mars/Olympus"}`: {http.StatusBadRequest, codeInvalidTimezone},
		`{"team":""}`:                                      {http.StatusBadRequest, codeValidationFailed},
	} {
		request := httptest.NewRequest(http.MethodPost, "/v1/agents/sessions", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		recorded := httptest.NewRecorder()
		router.ServeHTTP(recorded, request.WithContext(reqctx.WithCustomer(request.Context(), "acme")))

		require.Equal(t, refusal.status, recorded.Code, body)
		require.Contains(t, recorded.Body.String(), `"code":"`+refusal.code+`"`, body)
	}
}
