package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
)

// How the router validates what a request sends, in the order a request meets it:
//
//   - The request's struct says what it takes: a required field is a value, an optional
//     one a pointer, and tags (minimum, enum, pattern, maxItems, ...) bound it. Huma
//     validates all of it before a handler runs and answers a 400 validation_failed.
//   - A field only a backend may send carries a serverside tag (package serverside). register
//     refuses a request an end user's device sent it in, with a 403, before the handler runs.
//   - A rule a tag cannot say, such as two fields that exclude each other or a value that
//     has to parse, is a huma.Resolver on the request type. It returns huma.ErrorDetails
//     located at the field, so the caller reads which field is wrong and why.
//
// A handler is left with what only stored state can decide.

// validators run in order before the handler of every operation, the ones register declares
// and the controllers humabind registers.
var validators = []humabind.ValidateFunc{
	validateServerSideFields,
}

// register declares an operation. Use it, not huma.Register, so that a field marked
// serverside is refused from a client-side caller without the handler checking it.
func register[I, O any](api huma.API, operation huma.Operation, handler func(context.Context, *I) (*O, error)) {
	humabind.RegisterOperation(api, operation, validators, handler)
}

// validateServerSideFields refuses a request when a caller that is not server-side sent a field
// marked serverside.
func validateServerSideFields(ctx context.Context, input any) error {
	if failure, refused := serverside.Refuse(ctx, input); refused {
		return failure
	}
	return nil
}

// validationRefusal is the failure a request is refused with for the errors its Resolve returned, as
// Huma answers them: an APIError is answered as it is, for a refusal that has a status or a
// code of its own, and the rest, huma.ErrorDetails, are a 400 validation_failed naming each.
func validationRefusal(problems []error) APIError {
	for _, problem := range problems {
		if failure, ok := errors.AsType[APIError](problem); ok {
			return failure
		}
	}
	failure, _ := huma.NewError(http.StatusUnprocessableEntity, "validation failed", problems...).(APIError)
	return failure
}

// topLevelModelProblem refuses a model named beside the options rather than in them. The
// request types of the routed modalities declare model only to read it here: a client that
// sent one would otherwise be answered by a provider it did not choose.
func topLevelModelProblem(prefix *huma.PathBuffer, model any) *huma.ErrorDetail {
	if model == nil {
		return nil
	}
	return fielderr.Invalid(prefix, "model", "a request takes no top-level model: name it in options.target", nil)
}

// tagsProblem refuses cost labels a request's tags may not hold.
func tagsProblem(prefix *huma.PathBuffer, sent *map[string]string) *huma.ErrorDetail {
	if err := tagsSent(sent).Validate(); err != nil {
		return fielderr.Invalid(prefix, "tags", err.Error(), nil)
	}
	return nil
}

// problemOf is a refusal a domain package's validation made of the request as a whole, or of
// the field when it names one, and nil when err is nil.
func problemOf(prefix *huma.PathBuffer, field string, err error) *huma.ErrorDetail {
	if err == nil {
		return nil
	}
	return fielderr.Invalid(prefix, field, err.Error(), nil)
}
