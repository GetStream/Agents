package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

const (
	sampleRates = `{"input_tokens":{"usd":1,"per":1000000}}`
	// sampleEntry is an entry that is fine on its own.
	sampleEntry = `{"modality":"llm","provider":"p","model":"m","region":"us","rates":` + sampleRates + `,"prices":` + sampleRates + `}`
)

func priceChangeBody(extra string) string {
	return `{"name":"a_change","reason":"A new rate.","source":"the vendor","entries":[` + sampleEntry + `]` + extra + `}`
}

func priceListsAPI(t *testing.T) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, huma.DefaultConfig("price-lists", "1"))
	(&Server{}).registerPriceLists(api)
	return api
}

// refusedAs requires a 400 with code, whose message holds every one of says.
func refusedAs(t *testing.T, recorded *httptest.ResponseRecorder, code, name string, says ...string) {
	t.Helper()
	var envelope struct {
		Error APIError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &envelope), name+": "+recorded.Body.String())
	require.Equal(t, http.StatusBadRequest, recorded.Code, name)
	require.Equal(t, code, envelope.Error.Code, name)
	for _, text := range says {
		require.Contains(t, envelope.Error.Message, text, name)
	}
}

func TestAPriceChangeIsRefusedBeforeTheHandlerForWhatTagsAndResolveSay(t *testing.T) {
	api := priceListsAPI(t)
	farAhead := time.Now().UTC().Add(3 * 365 * 24 * time.Hour).Format(time.RFC3339)

	for name, test := range map[string]struct {
		body string
		says string
	}{
		"a blank reason":     {strings.Replace(priceChangeBody(""), `"A new rate."`, `"  \t"`, 1), "body.reason"},
		"a blank source":     {strings.Replace(priceChangeBody(""), `"the vendor"`, `" "`, 1), "body.source"},
		"a date years ahead": {priceChangeBody(`,"effective_at":"` + farAhead + `"`), "body.effective_at"},
		"no entries":         {`{"name":"a_change","reason":"r","source":"s"}`, "entries"},
		"null entries":       {`{"name":"a_change","reason":"r","source":"s","entries":null}`, "body.entries"},
		"empty entries":      {`{"name":"a_change","reason":"r","source":"s","entries":[]}`, "body.entries"},
		"a reason too long":  {strings.Replace(priceChangeBody(""), `"A new rate."`, `"`+strings.Repeat("a", 2001)+`"`, 1), "body.reason"},
	} {
		recorded := api.Post("/v1/manage/price-lists/changes/preview", strings.NewReader(test.body))
		refusedAs(t, recorded, codeValidationFailed, name, test.says)
	}

	recorded := api.Post("/v1/manage/price-lists/changes/preview", strings.NewReader(priceChangeBody("")))
	require.Contains(t, recorded.Body.String(), "not_configured", "a change fine on its own reaches the handler")
}

func TestAnEntryThatContradictsItselfKeepsItsDocumentedCode(t *testing.T) {
	api := priceListsAPI(t)
	entry := func(patch string) string {
		return `{"modality":"llm","provider":"p","model":"m","region":"us",` + patch + `}`
	}
	changeOf := func(entries ...string) string {
		return `{"name":"a_change","reason":"r","source":"s","entries":[` + strings.Join(entries, ",") + `]}`
	}
	prices := `"prices":` + sampleRates

	for name, test := range map[string]struct {
		body string
		code string
	}{
		"a local entry":       {changeOf(entry(`"local":true,"rates":` + sampleRates + `,` + prices)), codeInvalidPrice},
		"a version":           {changeOf(entry(`"version":"x","rates":` + sampleRates + `,` + prices)), codeInvalidPrice},
		"an item twice":       {changeOf(sampleEntry, sampleEntry), codeInvalidPrice},
		"a priced withdrawal": {changeOf(entry(`"withdrawn":true,"rates":` + sampleRates)), codeInvalidPrice},
		"a free price":        {changeOf(entry(`"free":true,` + prices)), codeInvalidPrice},
		"no rates":            {changeOf(entry(prices)), codeInvalidPrice},
		"other meters": {changeOf(entry(`"rates":` + sampleRates + `,"prices":{"output_tokens":{"usd":1,"per":1000000}}`)),
			codePriceMetersMismatch},
		"a tier short": {changeOf(entry(`"rates":` + sampleRates + `,"tiers":[{"above_input_tokens":1000,"rates":` + sampleRates + `}],` + prices)),
			codePriceTiersMismatch},
	} {
		for _, path := range []string{"/v1/manage/price-lists/changes/preview", "/v1/manage/price-lists/changes"} {
			recorded := api.Post(path, "Idempotency-Key: a-key", strings.NewReader(test.body))
			refusedAs(t, recorded, test.code, name+" "+path)
		}
	}

	for name, entries := range map[string][]string{
		"a withdrawal":  {entry(`"withdrawn":true`)},
		"a free entry":  {entry(`"free":true`)},
		"two items":     {sampleEntry, strings.Replace(sampleEntry, `"model":"m"`, `"model":"n"`, 1)},
		"the same item": {sampleEntry, strings.Replace(sampleEntry, `"region":"us"`, `"region":"eu"`, 1)},
	} {
		recorded := api.Post("/v1/manage/price-lists/changes/preview", strings.NewReader(changeOf(entries...)))
		require.Contains(t, recorded.Body.String(), "not_configured", name+": it reaches the handler")
	}
}

func TestAnIdempotencyKeyIsRefusedBeforeTheHandlerForWhatTagsAndResolveSay(t *testing.T) {
	api := priceListsAPI(t)

	for name, key := range map[string]string{
		"a missing key":    "",
		"a key too long":   strings.Repeat("k", 256),
		"a control":        "key\twith a tab",
		"a newline escape": "key\u0085next",
	} {
		args := []any{strings.NewReader(priceChangeBody(""))}
		if key != "" {
			args = append([]any{"Idempotency-Key: " + key}, args...)
		}
		recorded := api.Post("/v1/manage/price-lists/changes", args...)
		refusedAs(t, recorded, codeValidationFailed, name, "Idempotency-Key")
	}

	for name, key := range map[string]string{"a key": "a-key", "a key of the longest length": strings.Repeat("é", 255)} {
		recorded := api.Post("/v1/manage/price-lists/changes", "Idempotency-Key: "+key, strings.NewReader(priceChangeBody("")))
		require.Contains(t, recorded.Body.String(), "not_configured", name+": it reaches the handler")
	}
}

func TestACancelIsRefusedBeforeTheHandlerForAReasonAndAKeyItDoesNotTake(t *testing.T) {
	api := priceListsAPI(t)
	path := "/v1/manage/price-lists/changes/a_change/cancel"

	for name, test := range map[string]struct {
		body    string
		headers []any
		says    string
	}{
		"a blank reason":    {body: `{"reason":" \n"}`, says: "body.reason"},
		"an empty reason":   {body: `{"reason":""}`, says: "body.reason"},
		"a reason too long": {body: `{"reason":"` + strings.Repeat("a", 2001) + `"}`, says: "body.reason"},
		"a key too long":    {body: `{"reason":"r"}`, headers: []any{"Idempotency-Key: " + strings.Repeat("k", 256)}, says: "Idempotency-Key"},
		"a control":         {body: `{"reason":"r"}`, headers: []any{"Idempotency-Key: a\tb"}, says: "Idempotency-Key"},
	} {
		recorded := api.Post(path, append(test.headers, strings.NewReader(test.body))...)
		refusedAs(t, recorded, codeValidationFailed, name, test.says)
	}

	for name, headers := range map[string][]any{"no key": nil, "a key": {"Idempotency-Key: a-key"}} {
		recorded := api.Post(path, append(headers, strings.NewReader(`{"reason":"The vendor withdrew it."}`))...)
		require.Contains(t, recorded.Body.String(), "not_configured", name+": it reaches the handler")
	}
}

func TestTheActivePriceListIsRefusedATimeThatIsNotRFC3339(t *testing.T) {
	api := priceListsAPI(t)

	recorded := api.Get("/v1/manage/price-lists/active?at=yesterday")
	refusedAs(t, recorded, codeValidationFailed, "a word", "query.at")

	for _, at := range []string{"", "?at=2026-10-01T00:00:00Z", "?at=2026-10-01T00:00:00.123456789%2B02:00"} {
		recorded = api.Get("/v1/manage/price-lists/active" + at)
		require.Contains(t, recorded.Body.String(), "not_configured", at+": it reaches the handler")
	}
}
