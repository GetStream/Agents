package valuerule

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

type labelled struct {
	Label string `json:"label" validate:"notblank"`
}

// listed is reached only through an array, and labelled only through a map.
type listed struct {
	Label string `json:"label" validate:"notblank"`
}

type Common struct {
	Shared   *string `json:"shared,omitempty" validate:"notblank"`
	Override string  `json:"override,omitempty" validate:"notblank"`
}

// Tagline is embedded without being a struct, so Huma leaves it out of the schema.
type Tagline string

type nested struct {
	Label string  `json:"label" validate:"notblank"`
	Next  *nested `json:"next,omitempty"`
}

type probeBody struct {
	*Common
	Tagline
	Name     string              `json:"name" validate:"notblank"`
	Note     *string             `json:"note,omitempty" validate:"notblank"`
	Count    *int                `json:"count,omitempty" minimum:"1"`
	Inner    *nested             `json:"inner,omitempty"`
	Many     []listed            `json:"many,omitempty"`
	ByKey    map[string]labelled `json:"by_key,omitempty"`
	Plain    *string             `required:"false" validate:"notblank"`
	Override string              `json:"override,omitempty"`
	// Huma leaves these two out of the schema, so they have no property to write a rule into.
	_       string `validate:"notblank"`
	Ignored string `json:"-" validate:"notblank"`
}

type variant struct {
	Text string `json:"text" validate:"notblank"`
}

// choice is a value whose schema is a oneOf of variant, as the router's content parts are.
type choice struct{}

func (choice) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{OneOf: []*huma.Schema{r.Schema(reflect.TypeFor[variant](), true, "")}}
}

type anyChoice struct{}

func (anyChoice) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{AnyOf: []*huma.Schema{r.Schema(reflect.TypeFor[variant](), true, "")}}
}

type allChoice struct{}

func (allChoice) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{AllOf: []*huma.Schema{r.Schema(reflect.TypeFor[variant](), true, "")}}
}

type choiceBody struct {
	Part choice `json:"part"`
}

type anyChoiceBody struct {
	Part anyChoice `json:"part"`
}

type allChoiceBody struct {
	Part allChoice `json:"part"`
}

// notChoice is a value whose schema is a not of variant: a text that is not a variant passes.
type notChoice struct{}

func (notChoice) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{Not: r.Schema(reflect.TypeFor[variant](), true, "")}
}

type notChoiceBody struct {
	Part notChoice `json:"part"`
}

type probeInput[B any] struct {
	Body B
}

// serve registers an operation whose body is B on an API that applies the rules as Huma adds
// each operation.
func serve[B any](t *testing.T) humatest.TestAPI {
	t.Helper()
	config := huma.DefaultConfig("probe", "1")
	config.OnAddOperation = append(config.OnAddOperation, ApplyToOperation)
	_, api := humatest.New(t, config)
	huma.Register(api, huma.Operation{OperationID: "probe", Method: http.MethodPost, Path: "/probe"},
		func(context.Context, *probeInput[B]) (*struct{}, error) { return &struct{}{}, nil })
	return api
}

// refusals is each location Huma refused in the answer to body, with its message.
func refusals(t *testing.T, api humatest.TestAPI, body string) map[string]string {
	t.Helper()
	recorded := api.Post("/probe", strings.NewReader(body))
	found := map[string]string{}
	if recorded.Code == http.StatusNoContent || recorded.Code == http.StatusOK {
		return found
	}
	var answer huma.ErrorModel
	require.NoError(t, json.Unmarshal(recorded.Body.Bytes(), &answer), recorded.Body.String())
	for _, detail := range answer.Errors {
		found[detail.Location] = detail.Message
	}
	return found
}

func TestABlankTextIsRefusedInTheSameAnswerAsHumasOwnTags(t *testing.T) {
	api := serve[probeBody](t)

	require.Equal(t, map[string]string{
		"body.name":  "expected string to be not blank",
		"body.note":  "expected string to be not blank",
		"body.count": "expected number >= 1",
	}, refusals(t, api, `{"name": "   ", "note": "\t\n", "count": 0}`))
	require.Equal(t, map[string]string{"body.name": "expected string to be not blank"},
		refusals(t, api, `{"name": ""}`), "an empty text is blank too")
}

// everySpaceTrimSpaceRemoves is a text of each space strings.TrimSpace would empty, as the store does.
var everySpaceTrimSpaceRemoves = map[string]string{
	"no-break space": "\u00a0", "em space": "\u2003", "vertical tab": "\v", "next line": "\u0085",
	"form feed": "\f", "line separator": "\u2028", "ideographic space": "\u3000", "mixed": " \u00a0\v\u2003 ",
}

func TestATextOfOnlyAnyKindOfSpaceIsRefused(t *testing.T) {
	api := serve[probeBody](t)

	for kind, text := range everySpaceTrimSpaceRemoves {
		require.Equal(t, strings.TrimSpace(text), "", kind)
		body, err := json.Marshal(map[string]string{"name": text})
		require.NoError(t, err)
		require.Equal(t, map[string]string{"body.name": "expected string to be not blank"},
			refusals(t, api, string(body)), kind)
	}
}

func TestATextWithALetterBetweenAnyKindOfSpacePasses(t *testing.T) {
	api := serve[probeBody](t)

	for kind, text := range everySpaceTrimSpaceRemoves {
		body, err := json.Marshal(map[string]string{"name": text + "a" + text})
		require.NoError(t, err)
		require.Empty(t, refusals(t, api, string(body)), kind)
	}
}

func TestATextWithOneCharacterThatIsNotASpacePasses(t *testing.T) {
	api := serve[probeBody](t)

	require.Empty(t, refusals(t, api, `{"name": "a"}`))
	require.Empty(t, refusals(t, api, `{"name": "  a  ", "note": "b"}`))
}

func TestTheRuleReachesEveryStructTheBodyHolds(t *testing.T) {
	api := serve[probeBody](t)

	require.Equal(t, map[string]string{
		"body.shared":           "expected string to be not blank",
		"body.inner.label":      "expected string to be not blank",
		"body.inner.next.label": "expected string to be not blank",
		"body.many[1].label":    "expected string to be not blank",
		"body.by_key.k.label":   "expected string to be not blank",
		"body.Plain":            "expected string to be not blank",
	}, refusals(t, api, `{"name": "a", "shared": " ", "inner": {"label": " ", "next": {"label": ""}},
		"many": [{"label": "ok"}, {"label": " "}], "by_key": {"k": {"label": " "}}, "Plain": " "}`))
	require.Empty(t, refusals(t, api, `{"name": "a", "override": " "}`),
		"a field of the body hides the embedded field of the same name, and its rule")
}

func TestTheRuleReachesAStructHeldByAOneOf(t *testing.T) {
	api := serve[choiceBody](t)

	require.NotEmpty(t, refusals(t, api, `{"part": {"text": "   "}}`), "a blank text in a oneOf variant is refused")
	require.Empty(t, refusals(t, api, `{"part": {"text": "a"}}`))

	require.NotEmpty(t, refusals(t, serve[anyChoiceBody](t), `{"part": {"text": "   "}}`), "anyOf")
	require.NotEmpty(t, refusals(t, serve[allChoiceBody](t), `{"part": {"text": "   "}}`), "allOf")

	notAPI := serve[notChoiceBody](t)
	require.Empty(t, refusals(t, notAPI, `{"part": {"text": "   "}}`), "blank text does not match the variant, so not is satisfied")
	require.NotEmpty(t, refusals(t, notAPI, `{"part": {"text": "a"}}`), "a text that matches the variant is refused by not")
}

func TestTheRuleIsWrittenIntoTheSpec(t *testing.T) {
	api := serve[probeBody](t)

	name := api.OpenAPI().Components.Schemas.Map()["ProbeBody"].Properties["name"]
	require.Equal(t, published(notBlankPattern), name.Pattern)
	require.Equal(t, "not blank", name.PatternDescription)
}

func TestThePatternRefusesExactlyTheTextsTrimSpaceEmpties(t *testing.T) {
	pattern := regexp.MustCompile(notBlankPattern)
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		text := string(r)
		require.Equal(t, strings.TrimSpace(text) != "", pattern.MatchString(text), "U+%04X", r)
	}
}

// ECMAScript reads \s, \p{Z} and \x{HHHH} differently from Go, and Python has no \p, so the
// published pattern names each character, with escapes ECMAScript (with and without the u flag),
// Python and .NET read alike. A character written as itself would break a generator's YAML.
func TestThePublishedPatternMeansTheSameInGoEcmaScriptAndPython(t *testing.T) {
	spec := published(notBlankPattern)
	for _, escape := range []string{`\s`, `\S`, `\p`, `\P`, `\x{`, `\d`, `\w`} {
		require.NotContains(t, spec, escape)
	}
	for _, character := range spec {
		require.Less(t, character, rune(0x80), "write %q as an escape", character)
	}
	require.Contains(t, spec, `\u2028\u2029`)
	_, err := regexp.Compile(spec)
	require.Error(t, err, "the spec's pattern is not Go's, so Huma checks the Go form")
}

func TestTheSchemaOfARegistryOutsideAnyOperationGetsTheRule(t *testing.T) {
	registry := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	schema := registry.Schema(reflect.TypeFor[labelled](), true, "")
	Apply(registry, schema)

	var result huma.ValidateResult
	huma.Validate(registry, schema, huma.NewPathBuffer([]byte("body"), 0), huma.ModeWriteToServer,
		map[string]any{"label": " "}, &result)
	require.Len(t, result.Errors, 1)
	require.Contains(t, result.Errors[0].Error(), "expected string to be not blank (body.label")
}

func TestAnUnknownRuleStopsTheOperationFromBeingRegistered(t *testing.T) {
	type misspelled struct {
		Name string `json:"name" validate:"nonblank"`
	}
	require.PanicsWithError(t, `valuerule: valuerule.misspelled.Name: there is no validate rule "nonblank"`,
		func() { serve[misspelled](t) })

	type secondUnknown struct {
		Name string `json:"name" validate:"notblank,trimmed"`
	}
	require.Panics(t, func() { serve[secondUnknown](t) }, "every rule of a list is checked")
}

func TestARuleOnAFieldThatIsNotAStringStopsTheOperationFromBeingRegistered(t *testing.T) {
	type number struct {
		Count int `json:"count" validate:"notblank"`
	}
	require.PanicsWithError(t,
		"valuerule: valuerule.number.Count: a validate rule fits only a string or *string, not int",
		func() { serve[number](t) })

	type list struct {
		Names []string `json:"names" validate:"notblank"`
	}
	require.Panics(t, func() { serve[list](t) })
}

func TestARuleOnAFieldWithAPatternStopsTheOperationFromBeingRegistered(t *testing.T) {
	type slug struct {
		Name string `json:"name" pattern:"^[a-z]+$" validate:"notblank"`
	}
	require.PanicsWithError(t,
		"valuerule: valuerule.slug.Name: the field has a pattern tag already, and a rule would replace it",
		func() { serve[slug](t) })
}

type withoutProperty struct {
	Name string `json:"name" validate:"notblank"`
}

// TransformSchema removes the property the rule is for.
func (*withoutProperty) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	delete(s.Properties, "name")
	return s
}

func TestARuleForAPropertyATransformRemovedNamesTheTypeAndField(t *testing.T) {
	require.PanicsWithError(t,
		`valuerule: valuerule.withoutProperty.Name: the schema has no property "name" to write the rule into`,
		func() { serve[withoutProperty](t) })
}

func TestAnOperationWithoutABodyIsServed(t *testing.T) {
	config := huma.DefaultConfig("probe", "1")
	config.OnAddOperation = append(config.OnAddOperation, ApplyToOperation)
	_, api := humatest.New(t, config)
	huma.Register(api, huma.Operation{OperationID: "list", Method: http.MethodGet, Path: "/list"},
		func(context.Context, *struct{}) (*struct{}, error) { return &struct{}{}, nil })

	require.Equal(t, http.StatusNoContent, api.Get("/list").Code)
}

func TestCheckAcceptsOnlyKnownRules(t *testing.T) {
	require.NoError(t, Check("notblank"))
	require.NoError(t, Check("notblank,notblank"))
	require.Error(t, Check(""))
	require.Error(t, Check("notblank,"))
}
