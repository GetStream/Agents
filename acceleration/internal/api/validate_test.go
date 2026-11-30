package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
)

type probeBody struct {
	Name   string       `json:"name" minLength:"1"`
	Other  *string      `json:"other,omitempty"`
	Secret *string      `json:"secret,omitempty" serverside:"true"`
	Inner  *probeInner  `json:"inner,omitempty"`
	Many   []probeInner `json:"many,omitempty"`
}

type probeInner struct {
	Hidden *int `json:"hidden,omitempty" serverside:"true"`
}

// Resolve is the rule a tag cannot say.
func (b *probeBody) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	if b.Other != nil && *b.Other == "same" && b.Name == "same" {
		return problems(invalid(prefix, "other", "cannot repeat name", nil))
	}
	return nil
}

type probeRequest struct {
	Body probeBody
}

type probeResponse struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

// probeAPI serves probeRequest on /probe, as a backend when the request says so.
func probeAPI(t *testing.T) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, huma.DefaultConfig("probe", "1"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if ctx.Header("X-Backend") != "" {
			ctx = huma.WithValue(ctx, serverSideContextKey{}, true)
		}
		next(ctx)
	})
	register(api, huma.Operation{OperationID: "probe", Method: http.MethodPost, Path: "/probe"},
		func(context.Context, *probeRequest) (*probeResponse, error) {
			response := &probeResponse{}
			response.Body.OK = true
			return response, nil
		})
	return api
}

func answerOf(t *testing.T, api humatest.TestAPI, body string, headers ...any) (int, APIError) {
	t.Helper()
	args := append(headers, strings.NewReader(body))
	recorded := api.Post("/probe", args...)
	var envelope struct {
		Error APIError `json:"error"`
	}
	if recorded.Code >= 400 {
		require.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &envelope), recorded.Body.String())
	}
	return recorded.Code, envelope.Error
}

func TestAFieldOnlyABackendMaySendIsRefusedFromADevice(t *testing.T) {
	api := probeAPI(t)

	status, _ := answerOf(t, api, `{"name":"a","other":"b"}`)
	require.Equal(t, http.StatusOK, status, "a request without the field is served")

	status, failure := answerOf(t, api, `{"name":"a","secret":"x"}`)
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, codeServerSideOnly, failure.Code)
	require.Equal(t, "field secret can only be sent using server-side authentication", failure.Message)

	status, failure = answerOf(t, api, `{"name":"a","inner":{"hidden":1},"many":[{},{"hidden":0}],"secret":"x"}`)
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, "field secret can only be sent using server-side authentication; "+
		"field inner.hidden can only be sent using server-side authentication; "+
		"field many[1].hidden can only be sent using server-side authentication", failure.Message,
		"every field is named, where it is, and a zero value counts as sent")

	status, _ = answerOf(t, api, `{"name":"a","inner":{"hidden":1},"secret":"x"}`, "X-Backend: yes")
	require.Equal(t, http.StatusOK, status, "a backend may send them")
}

func TestAResolverRefusalNamesTheFieldAndIsABadRequest(t *testing.T) {
	api := probeAPI(t)

	status, failure := answerOf(t, api, `{"name":"same","other":"same"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, codeValidationFailed, failure.Code)
	require.Contains(t, failure.Message, "cannot repeat name")
	require.Contains(t, failure.Message, "body.other")

	status, failure = answerOf(t, api, `{"name":""}`)
	require.Equal(t, http.StatusBadRequest, status, "a tag refuses before the handler")
	require.Equal(t, codeValidationFailed, failure.Code)
	require.Contains(t, failure.Message, "body.name")

	status, _ = answerOf(t, api, ``)
	require.Equal(t, http.StatusBadRequest, status, "a body is required when it is not a pointer")
}

func TestARefusalThatNeedsItsOwnCodeIsAnsweredAsItIs(t *testing.T) {
	own := APIError{Type: ErrorTypePermission, Code: "own_code", Message: "no"}
	got := validationRefusal([]error{&huma.ErrorDetail{Message: "x", Location: "body.y"}, own})
	require.Equal(t, own, got)

	got = validationRefusal([]error{&huma.ErrorDetail{Message: "x", Location: "body.y"}})
	require.Equal(t, codeValidationFailed, got.Code)
	require.Contains(t, got.Message, "x")
}

func TestAQueryIsRefusedForAKeyOrALimitItDoesNotTake(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("query", "1"))
	(&Server{}).registerSessionQuery(api)

	for body, says := range map[string]string{
		`{"filters": {"project_id": "a"}}`:      "filters",
		`{"limit": 201}`:                        "limit",
		`{"limit": -1}`:                         "limit",
		`{"filter": {"nothing": "a"}}`:          "nothing",
		`{"sort": [{"field": "updated_at"}]}`:   "updated_at",
		`{"cursor": "not a cursor"}`:            "cursor",
		`{"filter": {"project_id": {"$x": 1}}}`: "$x",
	} {
		recorded := api.Post("/v1/agents/sessions/query", strings.NewReader(body))
		require.Equal(t, http.StatusBadRequest, recorded.Code, body)
		require.Contains(t, recorded.Body.String(), says, body)
	}
}

// TestRequestsFollowTheValidationRules is what keeps the rules in validate.go from eroding:
// it reads every operation the router registers.
func TestRequestsFollowTheValidationRules(t *testing.T) {
	type operationInput struct {
		operation *huma.Operation
		input     reflect.Type
	}
	var operations []operationInput
	for _, item := range (&Server{}).newAPI(chi.NewRouter()).OpenAPI().Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if operation == nil {
				continue
			}
			if input, ok := operation.Metadata[humabind.InputType].(reflect.Type); ok {
				operations = append(operations, operationInput{operation, input})
			}
		}
	}
	require.Greater(t, len(operations), 200, "every operation is registered through register")

	for _, one := range operations {
		name := one.operation.OperationID
		// Huma skips a body's schema check only when asked to, and a body that is not checked
		// is checked by hand, which is what the rules replace with tags and Resolve.
		require.False(t, one.operation.SkipValidateBody, "%s skips validating its body: say what it takes with tags and Resolve", name)

		for _, field := range serverSideFieldsOf(one.input) {
			switch field.kind {
			case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
			default:
				t.Errorf("%s: %s is marked %s but is not a pointer, slice, map or interface, so a zero value cannot be told from not sent",
					name, field.location, serverSideTag)
			}
		}
		if body, ok := one.input.FieldByName("Body"); ok && body.Type.Kind() == reflect.Pointer {
			require.NotEqual(t, "true", body.Tag.Get("required"),
				"%s: a required body is a value, not a pointer tagged required", name)
		}
		for _, tagged := range taggedServerSide(one.input, map[reflect.Type]bool{}) {
			require.Equal(t, "true", tagged.Tag.Get(serverSideTag), `%s: %s must be tagged serverside:"true"`, name, tagged.Name)
		}
	}
}

// taggedServerSide is every field marked serverside in t and the types it holds.
func taggedServerSide(t reflect.Type, seen map[reflect.Type]bool) []reflect.StructField {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	var found []reflect.StructField
	for field := range t.Fields() {
		if _, marked := field.Tag.Lookup(serverSideTag); marked {
			found = append(found, field)
		}
		if field.IsExported() {
			found = append(found, taggedServerSide(field.Type, seen)...)
		}
	}
	return found
}
