package api

import (
	"encoding/json"
	"net/http"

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
	codeMissingOrganization      = "missing_organization"
	codeServerSideOnly           = "server_side_only"
	codeNotConfigured            = apierr.CodeNotConfigured
	codeModalityNotRouted        = "modality_not_routed"
	codeAgentConfigNotFound      = apierr.CodeAgentConfigNotFound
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
	codeSessionNotFound          = apierr.CodeSessionNotFound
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
	codeInvalidTimezone          = apierr.CodeInvalidTimezone
	codeTooManyTasks             = "too_many_tasks"
	codeTaskChanged              = "task_changed"
	codeRoleTaken                = "role_taken"
	codeChannelConnectionTaken   = "channel_connection_taken"
	codeCallUnanswered           = apierr.CodeCallUnanswered
	codeNoOAuthClient            = "no_oauth_client"
	codeInvalidConfig            = "invalid_config"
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
	codeAccountSuspended    = apierr.CodeAccountSuspended
	codeInsufficientCredits = apierr.CodeInsufficientCredits
	codeTopUpRequired       = apierr.CodeTopUpRequired
	codeSystemLimitReached  = apierr.CodeSystemLimitReached
	codeSpendLimitReached   = apierr.CodeSpendLimitReached
	codeUserLimitReached    = apierr.CodeUserLimitReached
	// Work the organization's tier limits refuse, with the limit in ErrorDetail.Limit.
	codeTierLimitReached = "tier_limit_reached"
	// codeSpendCheckUnavailable is billable work refused while this router cannot share what it
	// holds with the others (money.go).
	codeSpendCheckUnavailable = apierr.CodeSpendCheckUnavailable
	// A policy that still sends a budget, which spend limits replaced (policies.go).
	codeBudgetMoved = "budget_moved"
	// An account read on a deployment, or for an app, that the usage service bills nothing for
	// (account.go).
	codeBillingNotEnabled = "billing_not_enabled"
	// A number another app holds where this one's lines are made (phone.go).
	codePhoneNumberHeldElsewhere = "phone_number_held_elsewhere"
)

// The constructors live in apierr, so a controller can use them too. These delegates spare the call sites here.

func newAPIError(errorType ErrorType, message string) APIError { return apierr.New(errorType, message) }
func invalidRequest(message string) APIError                   { return apierr.InvalidRequest(message) }
func unauthenticated(message string) APIError                  { return apierr.Unauthenticated(message) }
func forbidden(message string) APIError                        { return apierr.Forbidden(message) }
func paymentRequired(code, message string) APIError            { return apierr.PaymentRequired(code, message) }
func notFound(message string) APIError                         { return apierr.NotFound(message) }
func unknownOr(err, missing error, unknown APIError) error {
	return apierr.UnknownOr(err, missing, unknown)
}
func conflict(message string) APIError                { return apierr.Conflict(message) }
func gone(message string) APIError                    { return apierr.Gone(message) }
func payloadTooLarge(message string) APIError         { return apierr.PayloadTooLarge(message) }
func rateLimited(message string) APIError             { return apierr.RateLimited(message) }
func unavailable(message string) APIError             { return apierr.Unavailable(message) }
func notConfigured(message string) APIError           { return apierr.NotConfigured(message) }
func toolNotConfigured(err error) APIError            { return apierr.ToolNotConfigured(err) }
func invalidTimezone(message string) APIError         { return apierr.InvalidTimezone(message) }
func internalError() APIError                         { return apierr.Internal() }
func statusError(status int, message string) APIError { return apierr.StatusError(status, message) }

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
