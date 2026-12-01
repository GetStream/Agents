package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
)

const somethingWentWrong = apierr.SomethingWentWrong

// These types are aliases, not copies, so that apierr.Of matches a failure built here.
type (
	ErrorType     = apierr.ErrorType
	APIError      = apierr.APIError
	ErrorResponse = apierr.ErrorResponse
	ErrorDetail   = apierr.ErrorDetail
)

const (
	ErrorTypeInvalidRequest       = apierr.ErrorTypeInvalidRequest
	ErrorTypeAuthentication       = apierr.ErrorTypeAuthentication
	ErrorTypePermission           = apierr.ErrorTypePermission
	ErrorTypePaymentRequired      = apierr.ErrorTypePaymentRequired
	ErrorTypeNotFound             = apierr.ErrorTypeNotFound
	ErrorTypeMethodNotAllowed     = apierr.ErrorTypeMethodNotAllowed
	ErrorTypeNotAcceptable        = apierr.ErrorTypeNotAcceptable
	ErrorTypeConflict             = apierr.ErrorTypeConflict
	ErrorTypeGone                 = apierr.ErrorTypeGone
	ErrorTypePayloadTooLarge      = apierr.ErrorTypePayloadTooLarge
	ErrorTypeUnsupportedMediaType = apierr.ErrorTypeUnsupportedMediaType
	ErrorTypeRateLimited          = apierr.ErrorTypeRateLimited
	ErrorTypeInternal             = apierr.ErrorTypeInternal
	ErrorTypeUnavailable          = apierr.ErrorTypeUnavailable
	ErrorTypeTimeout              = apierr.ErrorTypeTimeout
)

// Codes a failure is told apart by when its type alone does not say enough. Every other
// failure has the code of its type.
const (
	codeValidationFailed         = "validation_failed"
	codeMissingCustomer          = "missing_customer"
	codeMissingOrganization      = "missing_organization"
	codeServerSideOnly           = "server_side_only"
	codeNotConfigured            = "not_configured"
	codeModalityNotRouted        = "modality_not_routed"
	codeAgentConfigNotFound      = "agent_config_not_found"
	codeCallNotFound             = "call_not_found"
	codeCampaignNotFound         = "campaign_not_found"
	codeContactNotFound          = "contact_not_found"
	codeContactDuplicate         = "contact_duplicate"
	codeCampaignLocked           = "campaign_locked"
	codeCampaignNotReady         = "campaign_not_ready"
	codeConsentRequired          = "consent_required"
	codeChannelAccountNotFound   = "channel_account_not_found"
	codeCommandNotFound          = "command_not_found"
	codeConnectionNotFound       = "connection_not_found"
	codeKnowledgeBaseNotFound    = "knowledge_base_not_found"
	codeKnowledgeBaseInUse       = "knowledge_base_in_use"
	codeKnowledgeDocNotFound     = "knowledge_document_not_found"
	codeKnowledgeURLNotFound     = "knowledge_url_not_found"
	codeRouterConfigNotFound     = "router_config_not_found"
	codeSessionNotFound          = "session_not_found"
	codeSimulationNotFound       = "simulation_not_found"
	codeSimulationRunNotFound    = "simulation_run_not_found"
	codeSkillNotFound            = "skill_not_found"
	codeVoiceNotFound            = "voice_not_found"
	codeModelNotFound            = "model_not_found"
	codeProviderKeyNotFound      = "provider_key_not_found"
	codeProviderTakesNoKey       = "provider_takes_no_key"
	codeCardedSessionToNative    = "carded_session_to_native"
	codeUnsyncedChanges          = "unsynced_changes"
	codePhoneNumberNeedsAddress  = "phone_number_needs_address"
	codePhoneVendorFailed        = "phone_vendor_failed"
	codePhoneNumberSettling      = "phone_number_settling"
	codeTelephonySuspended       = "telephony_suspended"
	codeVerificationRequired     = "verification_required"
	codeTelephonyNotSuspended    = "telephony_not_suspended"
	codeNameTaken                = "name_taken"
	codeImportRunning            = "import_running"
	codeShardUnavailable         = "shard_unavailable"
	codeScheduledTaskNotFound    = "scheduled_task_not_found"
	codeInvalidTimezone          = "invalid_timezone"
	codeTooManyTasks             = "too_many_tasks"
	codeTaskChanged              = "task_changed"
	codeRoleTaken                = "role_taken"
	codeChannelConnectionTaken   = "channel_connection_taken"
	codeCallUnanswered           = "call_unanswered"
	codeNoOAuthClient            = "no_oauth_client"
	codeInvalidConfig            = "invalid_config"
	codeToolNotConfigured        = "tool_not_configured"
	codeConcurrencyLimited       = "concurrency_limited"
	codeModelFailed              = "model_failed"
	codePromptInjection          = "prompt_injection"
	codePromptInjectionUnchecked = "prompt_injection_unchecked"
	codeImageUnavailable         = "image_unavailable"
	codeInvalidImage             = "invalid_image"
	codeDocumentTooLarge         = "document_too_large"
	codeDocumentUnreadable       = "document_unreadable"
	codeInvalidUsageCategories   = "invalid_usage_categories"
	codeMemoryUnavailable        = "memory_unavailable"
	codePhoneTaken               = "phone_taken"
	codeBranchLimitReached       = "branch_limit_reached"
	codeBranchUnavailable        = "branch_unavailable"
	codeBranchTooLong            = "branch_too_long"
	codeSwitchUnfinished         = "switch_unfinished"
	// The price list's management operations (price_lists.go).
	codeInvalidPrice         = "invalid_price"
	codePriceMetersMismatch  = "price_meters_mismatch"
	codePriceTiersMismatch   = "price_tiers_mismatch"
	codeSKUInUse             = "sku_in_use"
	codeSKUChanged           = "sku_changed"
	codeConfirmationRequired = "confirmation_required"
	codeIdempotencyKeyReused = "idempotency_key_reused"
	codePriceChangeInForce   = "price_change_in_force"
	codePriceChangeNotFound  = "price_change_not_found"
	codePriceChangeExists    = "price_change_exists"
	codePriceListNotSeeded   = "price_list_not_seeded"
	codePriceListBusy        = "price_list_busy"
	// Admission's refusals about money (money.go).
	codeAccountSuspended    = "account_suspended"
	codeInsufficientCredits = "insufficient_credits"
	codeTopUpRequired       = "top_up_required"
	codeSystemLimitReached  = "system_limit_reached"
	codeSpendLimitReached   = "spend_limit_reached"
	codeUserLimitReached    = "user_limit_reached"
	// Work the organization's tier limits refuse, with the limit in ErrorDetail.Limit.
	codeTierLimitReached = "tier_limit_reached"
	// codeSpendCheckUnavailable is billable work refused while this router cannot share what it
	// holds with the others (money.go).
	codeSpendCheckUnavailable = "spend_check_unavailable"
	// A policy that still sends a budget, which spend limits replaced (policies.go).
	codeBudgetMoved = "budget_moved"
	// An account read on a deployment, or for an app, that the usage service bills nothing for
	// (account.go).
	codeBillingNotEnabled = "billing_not_enabled"
	// A number another app holds where this one's lines are made (phone.go).
	codePhoneNumberHeldElsewhere = "phone_number_held_elsewhere"
)

// newAPIError is a failure of errorType with the code of its type. A failure a client
// tells apart by more than its type is an APIError value of its own, with a code of its own.
func newAPIError(errorType ErrorType, message string) APIError {
	return APIError{Type: errorType, Code: errorType.Code(), Message: message}
}

func invalidRequest(message string) APIError {
	return newAPIError(ErrorTypeInvalidRequest, message)
}

func unauthenticated(message string) APIError {
	return newAPIError(ErrorTypeAuthentication, message)
}

func forbidden(message string) APIError {
	return newAPIError(ErrorTypePermission, message)
}

// paymentRequired is work refused for money: the code says whose money and why.
func paymentRequired(code, message string) APIError {
	return APIError{Type: ErrorTypePaymentRequired, Code: code, Message: message}
}

func notFound(message string) APIError {
	return newAPIError(ErrorTypeNotFound, message)
}

// unknownOr returns unknown if err wraps missing, the error of the store when it has no such row.
// It returns all other errors without change, so that the router logs them and sends a 500.
func unknownOr(err, missing error, unknown APIError) error {
	if errors.Is(err, missing) {
		return unknown
	}
	return err
}

func conflict(message string) APIError {
	return newAPIError(ErrorTypeConflict, message)
}

func gone(message string) APIError {
	return newAPIError(ErrorTypeGone, message)
}

func payloadTooLarge(message string) APIError {
	return newAPIError(ErrorTypePayloadTooLarge, message)
}

func rateLimited(message string) APIError {
	return newAPIError(ErrorTypeRateLimited, message)
}

func unavailable(message string) APIError {
	return newAPIError(ErrorTypeUnavailable, message)
}

// notConfigured is a feature this deployment does not offer: the caller asked for it, so
// it is the request that cannot be served, whatever it says.
func notConfigured(message string) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: codeNotConfigured, Message: message}
}

// toolNotConfigured is a function a session under an agent config was asked to offer that
// none of the config's tool groups names.
func toolNotConfigured(err error) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: codeToolNotConfigured,
		Message: strings.TrimPrefix(err.Error(), "session: ") + ": name it in a tool group under tools in agent.yaml or the agent config"}
}

// invalidTimezone is a zone a request named that nobody knows.
func invalidTimezone(message string) APIError {
	return APIError{Type: ErrorTypeInvalidRequest, Code: codeInvalidTimezone, Message: message}
}

// internalError is the answer to a failure that is not the caller's.
func internalError() APIError {
	return newAPIError(ErrorTypeInternal, somethingWentWrong)
}

// statusError is the failure Huma reports with a status of its own: a body it could not
// read, one that does not validate, a media type it does not serve.
func statusError(status int, message string) APIError {
	if status >= http.StatusInternalServerError {
		return internalError()
	}
	if errorType, ok := apierr.TypeOfStatus(status); ok {
		return newAPIError(errorType, message)
	}
	return invalidRequest(message)
}

// writeError answers a request served by hand with failure, in the envelope every
// operation answers with.
func writeError(w http.ResponseWriter, failure APIError) {
	noteRefusal(w, failure.Code)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.Status())
	_ = json.NewEncoder(w).Encode(failure)
}

// writeOperationError answers an operation with failure from a middleware that stops the
// request before the operation runs.
func writeOperationError(ctx huma.Context, failure APIError) {
	if w, ok := ctx.BodyWriter().(http.ResponseWriter); ok {
		noteRefusal(w, failure.Code)
	}
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(failure.Status())
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(failure)
}
