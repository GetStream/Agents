package api

import (
	"context"
	"encoding/json"
	"errors"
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

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/valuerule"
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
	route := apirouting.New(apirouting.WithAPI(humabind.New(api, validators...)))
	route.Post("/probe", apirouting.LegacyHumaController(huma.Operation{OperationID: "probe"},
		func(context.Context, *probeRequest) (*probeResponse, error) {
			response := &probeResponse{}
			response.Body.OK = true
			return response, nil
		}))
	route.Mount()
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
	route := apirouting.New(apirouting.WithAPI(humabind.New(api, validators...)))
	(&Server{}).registerSessionQuery(route.Prefix("/v1"))
	route.Mount()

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
				for _, entry := range serverside.Fields(body) {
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
// parameters of a request, whether its body is a pointer, and the validate tags of a struct no
// operation reads. It reads them from the source.
func TestRequestStructsFollowTheValidationRules(t *testing.T) {
	files := token.NewFileSet()
	marked, ruled := 0, 0
	var hidden []token.Position
	parameters := []string{"path", "query", "header", "cookie"}
	err := filepath.WalkDir(".", func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if isHiddenOperation(node) {
				hidden = append(hidden, files.Position(node.Pos()))
			}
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
			if rules, ok := tag.Lookup(valuerule.Tag); ok {
				ruled++
				if err := valuerule.Check(rules); err != nil {
					t.Errorf("%s: %v", at, err)
				}
				if !isText(astField.Type) {
					t.Errorf("%s: a validate rule fits only a string or *string", at)
				}
				if _, ok := tag.Lookup("pattern"); ok {
					t.Errorf("%s: a validate rule would replace the field's pattern tag; keep one of them", at)
				}
				for _, parameter := range parameters {
					if _, ok := tag.Lookup(parameter); ok {
						t.Errorf("%s: a validate rule is applied to a request body only, so a %s parameter says it with Huma's tags", at, parameter)
					}
				}
			}
			value, ok := tag.Lookup(serverside.Tag)
			if !ok {
				return true
			}
			marked++
			if value != "true" {
				t.Errorf(`%s: the field must be tagged serverside:"true"`, at)
			}
			for _, parameter := range parameters {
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
	require.NotZero(t, ruled, "the validate fields are found")
	for _, at := range hidden {
		t.Errorf("%s: Huma never passes a hidden operation to OnAddOperation, so the validate rules of its body would not apply; do not hide the operation", at)
	}
}

// isHiddenOperation reports whether node is the field `Hidden: true` of an operation.
func isHiddenOperation(node ast.Node) bool {
	pair, ok := node.(*ast.KeyValueExpr)
	if !ok {
		return false
	}
	key, ok := pair.Key.(*ast.Ident)
	value, isIdent := pair.Value.(*ast.Ident)
	return ok && isIdent && key.Name == "Hidden" && value.Name == "true"
}

func TestAHiddenOperationIsFound(t *testing.T) {
	found := func(source string) bool {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", source, 0)
		require.NoError(t, err)
		hidden := false
		ast.Inspect(file, func(node ast.Node) bool {
			hidden = hidden || isHiddenOperation(node)
			return true
		})
		return hidden
	}
	require.True(t, found("package x\nvar o = huma.Operation{Hidden: true}"))
	require.False(t, found("package x\nvar o = huma.Operation{Hidden: false}"))
	require.False(t, found("package x\nvar o = huma.Operation{Deprecated: true}"))
}

// isText reports whether a field's type is string or *string.
func isText(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "string"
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

// ruleBody refuses the name "bad" with a field error and the name "teapot" with an APIError.
type ruleBody struct {
	Name string `json:"name"`
}

func (r *ruleBody) Validate(context.Context) error {
	switch r.Name {
	case "bad":
		return field.Errors{*field.Invalid("name", "is not allowed", r.Name)}
	case "teapot":
		return APIError{Type: ErrorTypePermission, Code: "own_code", Message: "no tea"}
	}
	return nil
}

// valueRuleBody validates with a value receiver and is sent as a pointer, so a request without it has nil.
type valueRuleBody struct {
	Name string `json:"name"`
}

func (r valueRuleBody) Validate(context.Context) error {
	if r.Name == "" {
		return field.Errors{*field.Invalid("name", "is required", r.Name)}
	}
	if r.Name == "bad" {
		return field.Errors{*field.Invalid("name", "is not allowed", r.Name)}
	}
	return nil
}

type plainBody struct {
	Name string `json:"name"`
}

type bodyOnlyRequest struct {
	Body ruleBody
}

type pointerBodyRequest struct {
	Body *valueRuleBody
}

// bodyAndPathRequest has its own rule, which needs a query parameter beside the body.
type bodyAndPathRequest struct {
	Cursor string `query:"cursor"`
	Body   ruleBody
}

func (r *bodyAndPathRequest) Validate(context.Context) error {
	if r.Cursor == "bad" {
		return field.Errors{*field.Invalid("query.cursor", "is not a valid cursor", r.Cursor)}
	}
	return nil
}

type plainBodyRequest struct {
	Body plainBody
}

type inputOnlyRequest struct {
	Cursor string `query:"cursor"`
}

func (r *inputOnlyRequest) Validate(context.Context) error {
	if r.Cursor == "bad" {
		return field.Errors{*field.Invalid("query.cursor", "is not a valid cursor", r.Cursor)}
	}
	return nil
}

type probeAnswer struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

// serveInput serves a request type on /probe through routing, so the standard validators run.
func serveInput[I any](t *testing.T) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, huma.DefaultConfig("probe", "1"))
	route := apirouting.New(apirouting.WithAPI(humabind.New(api, validators...)))
	route.Post("/probe", apirouting.LegacyHumaController(huma.Operation{OperationID: "probe"},
		func(context.Context, *I) (*probeAnswer, error) {
			answer := &probeAnswer{}
			answer.Body.OK = true
			return answer, nil
		}))
	route.Mount()
	return api
}

func TestValidateInputValidatesTheBodyItself(t *testing.T) {
	t.Run("a body refusal is a 400 at body.<field>", func(t *testing.T) {
		status, failure := answerOf(t, serveInput[bodyOnlyRequest](t), `{"name":"bad"}`)
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, codeValidationFailed, failure.Code)
		require.Equal(t, "validation failed: is not allowed (body.name: bad)", failure.Message)
	})

	t.Run("a body that passes is served", func(t *testing.T) {
		status, _ := answerOf(t, serveInput[bodyOnlyRequest](t), `{"name":"fine"}`)
		require.Equal(t, http.StatusOK, status)
	})

	t.Run("an APIError from the body is answered as it is", func(t *testing.T) {
		status, failure := answerOf(t, serveInput[bodyOnlyRequest](t), `{"name":"teapot"}`)
		require.Equal(t, http.StatusForbidden, status)
		require.Equal(t, APIError{Type: ErrorTypePermission, Code: "own_code", Message: "no tea"}, failure)
	})

	t.Run("a pointer body that was not sent runs nothing, and one that was sent is validated", func(t *testing.T) {
		api := serveInput[pointerBodyRequest](t)
		status, _ := answerOf(t, api, ``)
		require.Equal(t, http.StatusOK, status)

		status, failure := answerOf(t, api, `{"name":"bad"}`)
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, "validation failed: is not allowed (body.name: bad)", failure.Message)
	})

	t.Run("a body without a Validate method is served", func(t *testing.T) {
		status, _ := answerOf(t, serveInput[plainBodyRequest](t), `{"name":"bad"}`)
		require.Equal(t, http.StatusOK, status)
	})

	t.Run("a request without a body is validated by its own method", func(t *testing.T) {
		api := serveInput[inputOnlyRequest](t)
		status, _ := answerOf(t, api, ``)
		require.Equal(t, http.StatusOK, status)

		recorded := api.Post("/probe?cursor=bad", strings.NewReader(``))
		require.Equal(t, http.StatusBadRequest, recorded.Code)
		require.Contains(t, recorded.Body.String(), "query.cursor")
	})
}

func TestTheRequestsOwnRuleRunsOnlyWhenTheBodyIsClean(t *testing.T) {
	api := serveInput[bodyAndPathRequest](t)

	t.Run("a refused body is answered without the request's own rule", func(t *testing.T) {
		recorded := api.Post("/probe?cursor=bad", strings.NewReader(`{"name":"bad"}`))
		require.Equal(t, http.StatusBadRequest, recorded.Code)
		require.Contains(t, recorded.Body.String(), "body.name")
		require.NotContains(t, recorded.Body.String(), "query.cursor")
	})

	t.Run("a refused body with an APIError is answered without the request's own rule", func(t *testing.T) {
		recorded := api.Post("/probe?cursor=bad", strings.NewReader(`{"name":"teapot"}`))
		require.Equal(t, http.StatusForbidden, recorded.Code)
		require.Contains(t, recorded.Body.String(), "own_code")
	})

	t.Run("a clean body lets the request's own rule run", func(t *testing.T) {
		recorded := api.Post("/probe?cursor=bad", strings.NewReader(`{"name":"fine"}`))
		require.Equal(t, http.StatusBadRequest, recorded.Code)
		require.Contains(t, recorded.Body.String(), "validation failed: is not a valid cursor (query.cursor: bad)")
	})

	t.Run("both are clean and the request is served", func(t *testing.T) {
		recorded := api.Post("/probe?cursor=ok", strings.NewReader(`{"name":"fine"}`))
		require.Equal(t, http.StatusOK, recorded.Code)
	})
}

func TestValidateBodyIsTheOnePlaceThatWritesBody(t *testing.T) {
	body := &ruleBody{Name: "bad"}
	err := validateBody(t.Context(), body)
	failure, ok := errors.AsType[APIError](err)
	require.True(t, ok)
	require.Equal(t, codeValidationFailed, failure.Code)
	require.Equal(t, "validation failed: is not allowed (body.name: bad)", failure.Message)

	require.NoError(t, validateBody(t.Context(), &ruleBody{Name: "fine"}))
}

type notABodyRequest struct {
	Payload ruleBody
}

type bodyHolder struct {
	Body ruleBody
}

type embeddedBodyRequest struct {
	bodyHolder
}

type embeddedBodyPointerRequest struct {
	*bodyHolder
}

func TestValidateInputSkipsWhatIsNotARequestWithABody(t *testing.T) {
	skipped := []struct {
		name  string
		input any
	}{
		{"a struct value", bodyOnlyRequest{Body: ruleBody{Name: "bad"}}},
		{"a nil pointer", (*bodyOnlyRequest)(nil)},
		{"a pointer to something else", new(string)},
		{"nil", nil},
		{"a field that is not named Body", &notABodyRequest{Payload: ruleBody{Name: "bad"}}},
		{"a nil pointer to an embedded struct with a Body", &embeddedBodyPointerRequest{}},
		{"a nil pointer Body", &pointerBodyRequest{}},
	}
	for _, c := range skipped {
		t.Run(c.name, func(t *testing.T) {
			require.NoError(t, validateInput(t.Context(), c.input))
		})
	}
}

func TestValidateInputValidatesABodyPromotedFromAnEmbeddedStruct(t *testing.T) {
	err := validateInput(t.Context(), &embeddedBodyRequest{bodyHolder{Body: ruleBody{Name: "bad"}}})
	failure, ok := errors.AsType[APIError](err)
	require.True(t, ok)
	require.Equal(t, "validation failed: is not allowed (body.name: bad)", failure.Message)

	require.NoError(t, validateInput(t.Context(), &embeddedBodyRequest{bodyHolder{Body: ruleBody{Name: "fine"}}}))
	require.Error(t, validateInput(t.Context(), &bodyOnlyRequest{Body: ruleBody{Name: "bad"}}), "the same body is refused in a request")
}
