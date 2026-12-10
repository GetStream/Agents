package controller

import (
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

// unknownConnector is the answer for a connector id that is neither a built-in nor one of the app's own.
func unknownConnector(id string) apierr.APIError {
	return apierr.NotFound(fmt.Sprintf("the connector with ID %q does not exist", quote.Value(id)))
}

// refusal returns a 400 validation_failed for one body field. It is used when only the stored
// connector can say the field is wrong. path is the field's key in exception_fields.
func refusal(refused *field.Error, path string) apierr.APIError {
	return apierr.ValidationFailed(field.List(refused).Prefix("body").Error()).
		WithExceptionFields(map[string]string{path: refused.Message})
}
