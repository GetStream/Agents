package apierr

import (
	"encoding/json"
	"errors"
	"fmt"
)

func (s *APIErrSuite) TestExceptionFieldsAreSentNextToTheCode() {
	fields := map[string]string{"skills.0.name": "Enter a value."}

	encoded, err := json.Marshal(InvalidRequest("x").WithExceptionFields(fields))
	s.Require().NoError(err)

	var answer ErrorResponse
	s.Require().NoError(json.Unmarshal(encoded, &answer))
	s.Equal(fields, answer.Error.ExceptionFields)
	s.Equal("invalid_request", answer.Error.Code)
}

func (s *APIErrSuite) TestAFailureWithoutContextSendsNoContextFields() {
	encoded, err := json.Marshal(NotFound("x"))
	s.Require().NoError(err)

	var answer map[string]map[string]any
	s.Require().NoError(json.Unmarshal(encoded, &answer))
	for _, key := range []string{"exception_fields", "context", "feature", "uses", "limit"} {
		s.NotContains(answer["error"], key)
	}
}

// errors.Is matches an APIError target with == only when APIError is comparable. A map field makes APIError not comparable.
func (s *APIErrSuite) TestASharedFailureWithExceptionFieldsIsFoundByErrorsIs() {
	shared := Conflict("x").WithExceptionFields(map[string]string{"name": "x"})

	s.True(errors.Is(fmt.Errorf("wrap: %w", shared), shared))
	s.False(errors.Is(fmt.Errorf("wrap: %w", Conflict("x")), shared))
}

func (s *APIErrSuite) TestLimitFeatureAndUsesAreSentInContext() {
	failure := APIError{Type: ErrorTypeConflict, Code: "conflict", Message: "x", Limit: "per_day", Feature: "billing",
		Uses: &ConnectorUses{Connections: []ConnectorUseConnection{{ID: "c1"}}}}

	encoded, err := json.Marshal(failure)
	s.Require().NoError(err)

	var answer map[string]map[string]json.RawMessage
	s.Require().NoError(json.Unmarshal(encoded, &answer))
	s.JSONEq(`{"limit":"per_day","feature":"billing","uses":{"connections":[{"id":"c1"}],"bindings":[]}}`,
		string(answer["error"]["context"]))
	for _, key := range []string{"limit", "feature", "uses"} {
		s.NotContains(answer["error"], key, "%s is only in context", key)
	}
}

func (s *APIErrSuite) TestExceptionFieldsStayNextToTheCodeWhenTheFailureHasContext() {
	failure := NotConfigured("billing", "x").WithExceptionFields(map[string]string{"name": "x"})

	encoded, err := json.Marshal(failure)
	s.Require().NoError(err)

	var answer ErrorResponse
	s.Require().NoError(json.Unmarshal(encoded, &answer))
	s.Equal(map[string]string{"name": "x"}, answer.Error.ExceptionFields)
	s.Require().NotNil(answer.Error.Context)
	s.Equal("billing", answer.Error.Context.Feature)
}
