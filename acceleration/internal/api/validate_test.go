package api

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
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

// Validate is the transport-free rule a tag cannot say.
func (r *probeRequest) Validate(_ context.Context) error {
	var errs field.Errors
	if r.Cursor == "bad" {
		errs = append(errs, *field.Invalid("query.cursor", "is not a valid cursor", r.Cursor))
	}
	if r.Body.Other != nil && *r.Body.Other == "same" && r.Body.Name == "same" {
		errs = append(errs, *field.Invalid("body.other", "cannot repeat name", nil))
	}
	return errs.Err()
}

type probeRequest struct {
	Cursor string `query:"cursor"`
	Body   probeBody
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
			ctx = huma.WithContext(ctx, reqctx.WithServerSide(ctx.Context(), true))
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

	recorded := api.Post("/probe?cursor=bad", strings.NewReader(`{"name":"ok"}`))
	require.Equal(t, http.StatusBadRequest, recorded.Code)
	var envelope struct {
		Error APIError `json:"error"`
	}
	require.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &envelope))
	require.Equal(t, codeValidationFailed, envelope.Error.Code)
	require.Equal(t, "validation failed: is not a valid cursor (query.cursor: bad)", envelope.Error.Message)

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
	document := (&Server{}).newAPI(chi.NewRouter()).OpenAPI()
	checked := 0
	for _, item := range document.Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if operation == nil || operation.RequestBody == nil {
				continue
			}
			name := operation.OperationID
			// Huma skips a body's schema check only when asked to, and a body that is not checked
			// is checked by hand, which is what the rules replace with tags and Resolve.
			require.False(t, operation.SkipValidateBody, "%s skips validating its body: say what it takes with tags and Resolve", name)
			for _, content := range operation.RequestBody.Content {
				if content.Schema == nil || content.Schema.Ref == "" {
					continue
				}
				body := document.Components.Schemas.TypeFromRef(content.Schema.Ref)
				if body == nil {
					continue
				}
				checked++
				for _, entry := range serverside.FieldsOf(body) {
					switch entry.Kind {
					case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
					default:
						t.Errorf("%s: %s is marked %s but is not a pointer, slice, map or interface, so a zero value cannot be told from not sent",
							name, entry.Location, serverside.Tag)
					}
				}
				for _, tagged := range taggedServerSide(body, map[reflect.Type]bool{}) {
					require.Equal(t, "true", tagged.Tag.Get(serverside.Tag), `%s: %s must be tagged serverside:"true"`, name, tagged.Name)
				}
			}
		}
	}
	require.Greater(t, checked, 100, "the bodies of the operations are read")
}

// TestRequestStructsFollowTheValidationRules checks what Huma's schema registry does not hold: the
// parameters of a request, and whether its body is a pointer. It reads them from the source.
func TestRequestStructsFollowTheValidationRules(t *testing.T) {
	files := token.NewFileSet()
	marked := 0
	err := filepath.WalkDir(".", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			astField, ok := node.(*ast.Field)
			if !ok || astField.Tag == nil {
				return true
			}
			raw, err := strconv.Unquote(astField.Tag.Value)
			require.NoError(t, err)
			tag, at := reflect.StructTag(raw), files.Position(astField.Pos())

			_, pointer := astField.Type.(*ast.StarExpr)
			if pointer && len(astField.Names) == 1 && astField.Names[0].Name == "Body" && tag.Get("required") == "true" {
				t.Errorf("%s: a required body is a value, not a pointer tagged required", at)
			}
			value, ok := tag.Lookup(serverside.Tag)
			if !ok {
				return true
			}
			marked++
			if value != "true" {
				t.Errorf(`%s: the field must be tagged serverside:"true"`, at)
			}
			for _, parameter := range []string{"path", "query", "header", "cookie"} {
				if _, ok := tag.Lookup(parameter); !ok {
					continue
				}
				switch astField.Type.(type) {
				case *ast.ArrayType, *ast.MapType, *ast.InterfaceType:
				default:
					t.Errorf("%s: a %s parameter marked %s is not a slice, map or interface, so a zero value cannot be told from not sent", at, parameter, serverside.Tag)
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, marked, "the serverside fields are found")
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
	for member := range t.Fields() {
		if _, marked := member.Tag.Lookup(serverside.Tag); marked {
			found = append(found, member)
		}
		if member.IsExported() {
			found = append(found, taggedServerSide(member.Type, seen)...)
		}
	}
	return found
}
