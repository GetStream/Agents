package apierr

import (
	"errors"
	"net/http"
	"strings"
)

// Codes a failure is told apart by when its type alone does not say enough. Other codes of
// this kind are still in internal/api.
const (
	codeMissingCustomer     = "missing_customer"
	CodeNotConfigured       = "not_configured"
	CodeAgentConfigNotFound = "agent_config_not_found"
	CodeSessionNotFound     = "session_not_found"
	CodeInvalidTimezone     = "invalid_timezone"
	CodeCallUnanswered      = "call_unanswered"
	codeToolNotConfigured   = "tool_not_configured"
	// Admission's refusals about money.
	CodeAccountSuspended    = "account_suspended"
	CodeInsufficientCredits = "insufficient_credits"
	CodeTopUpRequired       = "top_up_required"
	CodeSystemLimitReached  = "system_limit_reached"
	CodeSpendLimitReached   = "spend_limit_reached"
	CodeUserLimitReached    = "user_limit_reached"
	// CodeSpendCheckUnavailable is billable work refused while this router cannot share what it
	// holds with the others.
	CodeSpendCheckUnavailable = "spend_check_unavailable"
)

// New is a failure of errorType with the code of its type. A failure a client
// tells apart by more than its type is an APIError value of its own, with a code of its own.
func New(errorType ErrorType, message string) APIError {
	failure := APIError{Type: errorType, Message: message}
	for _, known := range errorTypes {
		if known.errorType == errorType {
			failure.Code = known.code
		}
	}
	return failure
}

func InvalidRequest(message string) APIError {
	return New(ErrorTypeInvalidRequest, message)
}

func Unauthenticated(message string) APIError {
	return New(ErrorTypeAuthentication, message)
}

func Forbidden(message string) APIError {
	return New(ErrorTypePermission, message)
}

// PaymentRequired is work refused for money: the code says whose money and why.
func PaymentRequired(code, message string) APIError {
	return APIError{Type: ErrorTypePaymentRequired, Code: code, Message: message}
}

func NotFound(message string) APIError {
	return New(ErrorTypeNotFound, message)
}

// UnknownOr returns unknown if err wraps missing, the error of the store when it has no such row.
// It returns all other errors without change, so that the router logs them and sends a 500.
func UnknownOr(err, missing error, unknown APIError) error {
	if errors.Is(err, missing) {
		return unknown
	}
	return err
}

func Conflict(message string) APIError {
	return New(ErrorTypeConflict, message)
}

func Gone(message string) APIError {
	return New(ErrorTypeGone, message)
}

func PayloadTooLarge(message string) APIError {
	return New(ErrorTypePayloadTooLarge, message)
}

func RateLimited(message string) APIError {
	return New(ErrorTypeRateLimited, message)
}

func Unavailable(message string) APIError {
	return New(ErrorTypeUnavailable, message)
}

// NotConfigured is a feature this deployment does not offer: the caller asked for it, so
// it is the request that cannot be served, whatever it says.
func NotConfigured(message string) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: CodeNotConfigured, Message: message}
}

// ToolNotConfigured is a function a session under an agent config was asked to offer that
// none of the config's tool groups names.
func ToolNotConfigured(err error) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: codeToolNotConfigured,
		Message: strings.TrimPrefix(err.Error(), "session: ") + ": name it in a tool group under tools in agent.yaml or the agent config"}
}

// InvalidTimezone is a zone a request named that nobody knows.
func InvalidTimezone(message string) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: CodeInvalidTimezone, Message: message}
}

// Internal is the answer to a failure that is not the caller's.
func Internal() APIError {
	return New(ErrorTypeInternal, SomethingWentWrong)
}

// StatusError is the failure Huma reports with a status of its own: a body it could not
// read, one that does not validate, a media type it does not serve.
func StatusError(status int, message string) APIError {
	if status >= http.StatusInternalServerError {
		return Internal()
	}
	for _, known := range errorTypes {
		if known.status == status {
			return New(known.errorType, message)
		}
	}
	return InvalidRequest(message)
}
