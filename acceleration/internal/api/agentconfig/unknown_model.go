package agentconfig

import (
	"errors"
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// ModelSource is where the stt or tts that a refusal is about came from. It decides what the
// message tells the caller to change.
type ModelSource int

const (
	// ModelOfRequest is a model that the field of the request holds.
	ModelOfRequest ModelSource = iota
	// ModelOfConfig is the model of the agent config that the field of the request names.
	ModelOfConfig
	// ModelOfSessionConfig is the model of the agent config that a running session started from.
	// The field of the request can replace it.
	ModelOfSessionConfig
)

// ModelRefusal returns the 400 `validation_failed` for an stt or a tts that names no model or
// shortcut of this deployment (`agent.UnknownModelError`), and false for any other error. `at` is
// the request field that set the model, and from says where the model came from.
func ModelRefusal(err error, at string, from ModelSource) (apierr.APIError, bool) {
	refused, ok := errors.AsType[*agent.UnknownModelError](err)
	unknown, named := errors.AsType[*routing.UnknownTargetError](err)
	if !ok || !named {
		return apierr.APIError{}, false
	}
	model := refused.Model
	message := unknown.Error()
	switch from {
	case ModelOfConfig:
		change := fmt.Sprintf("change %s in the agent config", model)
		message = configModelMessage(model, *unknown, change,
			func(instead string) string { return fmt.Sprintf("%s to %q", change, instead) })
	case ModelOfSessionConfig:
		message = configModelMessage(model, *unknown, "send "+model,
			func(instead string) string { return fmt.Sprintf("send %q as %s", instead, model) })
	}
	return apierr.ValidationFailed(field.List(field.Invalid(at, message, nil)).Prefix("body").Error()).
		WithExceptionFields(map[string]string{at: message}), true
}

// configModelMessage tells the caller that the model of the agent config is unknown, and what to
// do: change says it, and changeTo says it for the model that replaces a retired one.
func configModelMessage(model string, unknown routing.UnknownTargetError, change string, changeTo func(instead string) string) string {
	if unknown.Instead != "" {
		return fmt.Sprintf("the %s model %q of the agent config is retired: %s", model, unknown.Target, changeTo(unknown.Instead))
	}
	return fmt.Sprintf("the %s model %q of the agent config does not exist: %s", model, quote.Value(unknown.Target), change)
}
