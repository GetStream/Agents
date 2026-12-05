package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
	sessionpayload "github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
)

// How the router validates what a request sends, in the order a request meets it:
//
//   - The request's struct says what it takes: a required field is a value, an optional
//     one a pointer, and tags (minimum, enum, pattern, maxItems, ...) bound it. Huma
//     validates all of it before a handler runs and answers a 400 validation_failed.
//   - A field only a backend may send carries a serverside tag (package serverside).
//     validateServerSideFields refuses a request an end user's device sent it in, with
//     a 403 server_side_only, before input rules run.
//   - A rule a tag cannot say, such as two fields that exclude each other or a value that
//     has to parse, is Validate(context.Context) error on the request type (inputValidator),
//     returning fielderr.Errors (answered as 400 validation_failed) or an apierr.APIError
//     when the refusal needs its own status or code.
//
// Legacy operations still in package api may implement huma.ResolverWithPath directly;
// new controllers implement Validate with no Huma dependency.
//
// A handler is left with what only stored state can decide.

type inputValidator interface {
	Validate(ctx context.Context) error
}

// validators run in order before the handler of every operation, the ones register declares
// and the controllers humabind registers.
var validators = []humabind.ValidateFunc{
	validateServerSideFields,
	validateInput,
}

// register declares an operation. Use it, not huma.Register, so that the standard
// validators run before the handler.
func register[I, O any](api huma.API, operation huma.Operation, handler func(context.Context, *I) (*O, error)) {
	humabind.RegisterOperation(api, operation, validators, handler)
}

// validateServerSideFields refuses a request when a caller that is not server-side sent a field
// marked serverside.
func validateServerSideFields(ctx context.Context, input any) error {
	if created, ok := input.(*sessionpayload.CreateSessionInput); ok {
		created.Body.DropSwiftV071Defaults() // KA-60: remove once Swift v0.7.1 apps are gone
	}
	if failure, refused := serverside.Refuse(ctx, input); refused {
		return failure
	}
	return nil
}

// validateInput runs a request's transport-free Validate method and turns fielderr.Errors into
// a 400 validation_failed envelope. Any other error (such as an apierr.APIError with its own
// status or code) is returned as is.
func validateInput(ctx context.Context, input any) error {
	validator, ok := input.(inputValidator)
	if !ok {
		return nil
	}
	return validationError(validator.Validate(ctx))
}

// validationError turns an error returned by Validate or Check into an APIError when it is
// fielderr.Errors, leaving an APIError (or nil) unchanged.
func validationError(err error) error {
	if err == nil {
		return nil
	}
	if errs, ok := errors.AsType[fielderr.Errors](err); ok {
		return apierr.ValidationFailed(errs.Error())
	}
	return err
}

// validationRefusal is the failure a request is refused with for the errors Huma's schema
// validator returned: an APIError is answered as it is, and huma.ErrorDetails are a 400
// validation_failed naming each.
func validationRefusal(problems []error) APIError {
	for _, problem := range problems {
		if failure, ok := errors.AsType[APIError](problem); ok {
			return failure
		}
	}
	failure, _ := huma.NewError(http.StatusUnprocessableEntity, "validation failed", problems...).(APIError)
	return failure
}

// invalid is a Huma-shaped field refusal for legacy Resolve methods still in package api.
func invalid(prefix *huma.PathBuffer, field, message string, value any) *huma.ErrorDetail {
	location := prefix.String()
	if field != "" {
		location = prefix.With(field)
	}
	return &huma.ErrorDetail{Message: message, Location: location, Value: value}
}

// problems collects the non-nil Huma field refusals among details.
func problems(details ...*huma.ErrorDetail) []error {
	var found []error
	for _, detail := range details {
		if detail != nil {
			found = append(found, detail)
		}
	}
	return found
}

// blankProblem refuses a required text that is empty or only spaces, for legacy Resolve methods.
func blankProblem(prefix *huma.PathBuffer, field, text, message string) *huma.ErrorDetail {
	if strings.TrimSpace(text) != "" {
		return nil
	}
	return invalid(prefix, field, message, nil)
}

// topLevelModelProblem refuses a model named beside the options rather than in them. The
// request types of the routed modalities declare model only to read it here: a client that
// sent one would otherwise be answered by a provider it did not choose.
func topLevelModelProblem(prefix *huma.PathBuffer, model any) *huma.ErrorDetail {
	if model == nil {
		return nil
	}
	return invalid(prefix, "model", "a request takes no top-level model: name it in options.target", nil)
}

// tagsProblem refuses cost labels a request's tags may not hold.
func tagsProblem(prefix *huma.PathBuffer, sent *map[string]string) *huma.ErrorDetail {
	if err := tagsSent(sent).Validate(); err != nil {
		return invalid(prefix, "tags", err.Error(), nil)
	}
	return nil
}

// problemOf is a refusal a domain package's validation made of the request as a whole, or of
// the field when it names one, and nil when err is nil.
func problemOf(prefix *huma.PathBuffer, field string, err error) *huma.ErrorDetail {
	if err == nil {
		return nil
	}
	return invalid(prefix, field, err.Error(), nil)
}
