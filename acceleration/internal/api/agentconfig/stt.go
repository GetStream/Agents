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

// STTRefusal is the 400 validation_failed for a transcriber refused because its stt names no
// model or shortcut of this deployment (agent.UnknownSTTError), and false for any other error.
// at is the field of the request body that set the stt. When at names an agent config, the
// message says to change the stt of that config.
func STTRefusal(err error, at string, inConfig bool) (apierr.APIError, bool) {
	_, refused := errors.AsType[*agent.UnknownSTTError](err)
	unknown, named := errors.AsType[*routing.UnknownTargetError](err)
	if !refused || !named {
		return apierr.APIError{}, false
	}
	message := unknown.Error()
	if inConfig {
		message = configSTTMessage(*unknown)
	}
	return apierr.ValidationFailed(field.List(field.Invalid(at, message, nil)).Prefix("body").Error()).
		WithExceptionFields(map[string]string{at: message}), true
}

// configSTTMessage tells the caller that the stt of the agent config is unknown, and what to change.
func configSTTMessage(unknown routing.UnknownTargetError) string {
	if unknown.Instead != "" {
		return fmt.Sprintf("the stt model %q of the agent config is retired: change stt in the agent config to %q",
			unknown.Target, unknown.Instead)
	}
	return fmt.Sprintf("the stt model %q of the agent config does not exist: change stt in the agent config",
		quote.Value(unknown.Target))
}
