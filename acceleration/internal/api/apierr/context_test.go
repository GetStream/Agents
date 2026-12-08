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
	for _, key := range []string{"exception_fields", "feature", "uses", "limit"} {
		s.NotContains(answer["error"], key)
	}
}

// errors.Is matches an APIError target with == only when APIError is comparable. A map field makes APIError not comparable.
func (s *APIErrSuite) TestASharedFailureWithExceptionFieldsIsFoundByErrorsIs() {
	shared := Conflict("x").WithExceptionFields(map[string]string{"name": "x"})

	s.True(errors.Is(fmt.Errorf("wrap: %w", shared), shared))
	s.False(errors.Is(fmt.Errorf("wrap: %w", Conflict("x")), shared))
}

func (s *APIErrSuite) TestFeatureAndUsesAreSent() {
	failure := APIError{Type: ErrorTypeConflict, Code: "conflict", Message: "x", Feature: "billing",
		Uses: &ConnectorUses{Connections: []ConnectorUseConnection{{ID: "c1"}}}}

	encoded, err := json.Marshal(failure)
	s.Require().NoError(err)

	s.Contains(string(encoded), `"feature":"billing"`)
	s.Contains(string(encoded), `"uses":{"connections":[{"id":"c1"}],"bindings":[]}`)
}
