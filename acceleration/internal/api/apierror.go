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
	codeValidationFailed         = apierr.CodeValidationFailed
	codeMissingOrganization      = apierr.CodeMissingOrganization
	codeServerSideOnly           = apierr.CodeServerSideOnly
	codeNotConfigured            = apierr.CodeNotConfigured
	codeContactDuplicate         = apierr.CodeContactDuplicate
	codeCampaignLocked           = apierr.CodeCampaignLocked
	codeCampaignNotReady         = apierr.CodeCampaignNotReady
	codeConsentRequired          = apierr.CodeConsentRequired
	codeKnowledgeBaseInUse       = apierr.CodeKnowledgeBaseInUse
	codeProviderTakesNoKey       = apierr.CodeProviderTakesNoKey
	codeCardedSessionToNative    = apierr.CodeCardedSessionToNative
	codeUnsyncedChanges          = apierr.CodeUnsyncedChanges
	codePhoneNumberNeedsAddress  = apierr.CodePhoneNumberNeedsAddress
	codePhoneVendorFailed        = apierr.CodePhoneVendorFailed
	codePhoneNumberSettling      = apierr.CodePhoneNumberSettling
	codeTelephonySuspended       = apierr.CodeTelephonySuspended
	codeVerificationRequired     = apierr.CodeVerificationRequired
	codeNameTaken                = apierr.CodeNameTaken
	codeImportRunning            = apierr.CodeImportRunning
	codeShardUnavailable         = apierr.CodeShardUnavailable
	codeInvalidTimezone          = apierr.CodeInvalidTimezone
	codeTooManyTasks             = apierr.CodeTooManyTasks
	codeTaskChanged              = apierr.CodeTaskChanged
	codeRoleTaken                = apierr.CodeRoleTaken
	codeChannelConnectionTaken   = apierr.CodeChannelConnectionTaken
	codeNoOAuthClient            = apierr.CodeNoOAuthClient
	codeInvalidConfig            = apierr.CodeInvalidConfig
	codeConcurrencyLimited       = apierr.CodeConcurrencyLimited
	codeModelFailed              = apierr.CodeModelFailed
	codePromptInjection          = apierr.CodePromptInjection
	codePromptInjectionUnchecked = apierr.CodePromptInjectionUnchecked
	codeImageUnavailable         = apierr.CodeImageUnavailable
	codeInvalidImage             = apierr.CodeInvalidImage
	codeDocumentTooLarge         = apierr.CodeDocumentTooLarge
	codeDocumentUnreadable       = apierr.CodeDocumentUnreadable
	codeInvalidUsageCategories   = apierr.CodeInvalidUsageCategories
	codeMemoryUnavailable        = apierr.CodeMemoryUnavailable
	codePhoneTaken               = apierr.CodePhoneTaken
	codeBranchLimitReached       = apierr.CodeBranchLimitReached
	codeBranchUnavailable        = apierr.CodeBranchUnavailable
	codeBranchTooLong            = apierr.CodeBranchTooLong
	codeSwitchUnfinished         = apierr.CodeSwitchUnfinished
	// The price list's management operations (price_lists.go).
	codeInvalidPrice         = apierr.CodeInvalidPrice
	codePriceMetersMismatch  = apierr.CodePriceMetersMismatch
	codePriceTiersMismatch   = apierr.CodePriceTiersMismatch
	codeSKUInUse             = apierr.CodeSKUInUse
	codeSKUChanged           = apierr.CodeSKUChanged
	codeConfirmationRequired = apierr.CodeConfirmationRequired
	codeIdempotencyKeyReused = apierr.CodeIdempotencyKeyReused
	codePriceChangeInForce   = apierr.CodePriceChangeInForce
	codePriceChangeExists    = apierr.CodePriceChangeExists
	codePriceListNotSeeded   = apierr.CodePriceListNotSeeded
	codePriceListBusy        = apierr.CodePriceListBusy
	// Admission's refusals about money (internal/api/refusal).
	codeAccountSuspended    = apierr.CodeAccountSuspended
	codeInsufficientCredits = apierr.CodeInsufficientCredits
	codeTopUpRequired       = apierr.CodeTopUpRequired
	codeSystemLimitReached  = apierr.CodeSystemLimitReached
	codeSpendLimitReached   = apierr.CodeSpendLimitReached
	codeUserLimitReached    = apierr.CodeUserLimitReached
	// Work the organization's tier limits refuse, with the limit in ErrorDetail.Limit.
	codeTierLimitReached = apierr.CodeTierLimitReached
	// codeSpendCheckUnavailable is billable work refused while this router cannot share what it
	// holds with the others (internal/api/refusal).
	codeSpendCheckUnavailable = apierr.CodeSpendCheckUnavailable
	// A policy that still sends a budget, which spend limits replaced (policies.go).
	codeBudgetMoved = apierr.CodeBudgetMoved
	// A number another app holds where this one's lines are made (phone.go).
	codePhoneNumberHeldElsewhere = apierr.CodePhoneNumberHeldElsewhere
)

// The constructors live in apierr, so a controller can use them too. These delegates spare the call sites here.

func newAPIError(errorType ErrorType, message string) APIError { return apierr.New(errorType, message) }
func invalidRequest(message string) APIError                   { return apierr.InvalidRequest(message) }
func unauthenticated(message string) APIError                  { return apierr.Unauthenticated(message) }
func forbidden(message string) APIError                        { return apierr.Forbidden(message) }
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
	noteReason(w, failure.Reason())
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.Status())
	_ = json.NewEncoder(w).Encode(failure)
}

// writeOperationError answers an operation with failure from a middleware that stops the
// request before the operation runs.
func writeOperationError(ctx huma.Context, failure APIError) {
	if w, ok := ctx.BodyWriter().(http.ResponseWriter); ok {
		noteRefusal(w, failure.Code)
		noteReason(w, failure.Reason())
	}
	ctx.SetHeader("Content-Type", "application/json")
	ctx.SetStatus(failure.Status())
	_ = json.NewEncoder(ctx.BodyWriter()).Encode(failure)
}
