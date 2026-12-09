// Package apierr holds the failure the API answers a request with, and the envelope it is sent in.
package apierr

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
)

// errorDocs is where every code is explained, under an anchor of its own name.
const errorDocs = "https://getstream.io/agents/docs/api/errors/#"

// SomethingWentWrong is all a client is told of a failure that is not its own: what went
// wrong is in the access log, under the request id.
const SomethingWentWrong = "something went wrong"

// ErrorType is the kind of a failure, and decides the status it is answered with.
type ErrorType string

const (
	ErrorTypeInvalidRequest       ErrorType = "invalid_request"
	ErrorTypeAuthentication       ErrorType = "authentication"
	ErrorTypePermission           ErrorType = "permission"
	ErrorTypePaymentRequired      ErrorType = "payment_required"
	ErrorTypeNotFound             ErrorType = "not_found"
	ErrorTypeMethodNotAllowed     ErrorType = "method_not_allowed"
	ErrorTypeNotAcceptable        ErrorType = "not_acceptable"
	ErrorTypeConflict             ErrorType = "conflict"
	ErrorTypeGone                 ErrorType = "gone"
	ErrorTypePayloadTooLarge      ErrorType = "payload_too_large"
	ErrorTypeUnsupportedMediaType ErrorType = "unsupported_media_type"
	ErrorTypeRateLimited          ErrorType = "rate_limited"
	ErrorTypeInternal             ErrorType = "internal"
	ErrorTypeUnavailable          ErrorType = "unavailable"
	ErrorTypeTimeout              ErrorType = "timeout"
)

// errorTypes are the types in the order the spec lists them, with the status each is
// answered with and the code a failure of that type has when nothing names it better.
var errorTypes = []struct {
	errorType ErrorType
	status    int
	code      string
}{
	{ErrorTypeInvalidRequest, http.StatusBadRequest, "invalid_request"},
	{ErrorTypeAuthentication, http.StatusUnauthorized, "unauthenticated"},
	{ErrorTypePermission, http.StatusForbidden, "forbidden"},
	{ErrorTypePaymentRequired, http.StatusPaymentRequired, "payment_required"},
	{ErrorTypeNotFound, http.StatusNotFound, "not_found"},
	{ErrorTypeMethodNotAllowed, http.StatusMethodNotAllowed, "method_not_allowed"},
	{ErrorTypeNotAcceptable, http.StatusNotAcceptable, "not_acceptable"},
	{ErrorTypeConflict, http.StatusConflict, "conflict"},
	{ErrorTypeGone, http.StatusGone, "gone"},
	{ErrorTypePayloadTooLarge, http.StatusRequestEntityTooLarge, "payload_too_large"},
	{ErrorTypeUnsupportedMediaType, http.StatusUnsupportedMediaType, "unsupported_media_type"},
	{ErrorTypeRateLimited, http.StatusTooManyRequests, "rate_limited"},
	{ErrorTypeInternal, http.StatusInternalServerError, "internal_error"},
	{ErrorTypeUnavailable, http.StatusServiceUnavailable, "unavailable"},
	{ErrorTypeTimeout, http.StatusGatewayTimeout, "timeout"},
}

func (ErrorType) Schema(registry huma.Registry) *huma.Schema {
	values := make([]string, 0, len(errorTypes))
	for _, known := range errorTypes {
		values = append(values, string(known.errorType))
	}
	return schema.NamedEnum(registry, "ErrorType", "The kind of failure, which decides the status "+
		"it is answered with: invalid_request 400, authentication 401, payment_required 402, "+
		"permission 403, not_found 404, method_not_allowed 405, not_acceptable 406, conflict 409, gone 410, "+
		"payload_too_large 413, unsupported_media_type 415, rate_limited 429, internal 500, "+
		"unavailable 503, timeout 504.", values...)
}

// APIError is a failure an operation answers with on purpose: its type decides the
// status, and the client reads all of it. Any other error an operation returns is answered
// as an internal one, saying nothing of what went wrong.
type APIError struct {
	Type    ErrorType
	Code    string
	Message string
	// Limit is the limit a tier_limit_reached is over, empty for every other code.
	Limit string
	// reason is the text the access line gives as error for this failure. The caller is not sent it.
	reason LoggedReason
}

func (e APIError) Error() string { return e.Message }

// Status is the HTTP status the failure is answered with.
func (e APIError) Status() int {
	for _, known := range errorTypes {
		if known.errorType == e.Type {
			return known.status
		}
	}
	return http.StatusInternalServerError
}

// GetStatus is Status, under the name Huma asks for it by.
func (e APIError) GetStatus() int { return e.Status() }

// LoggedReason is text the router wrote to say why a request was refused. It is a type of its own
// so that only a literal or a constant can be logged: err.Error() or any other string does not
// compile as one, and those can quote what a caller or a provider sent.
type LoggedReason string

// Because is the failure with the reason its access line gives as error. The answer's message is
// not logged, so a refusal is logged by its reason alone.
func (e APIError) Because(reason LoggedReason) APIError {
	e.reason = reason
	return e
}

// Reason is the reason the failure is logged with, empty when it has none.
func (e APIError) Reason() LoggedReason { return e.reason }

// LoggedText is Reason as a string (core.LoggedError), empty when the failure has none.
func (e APIError) LoggedText() string { return string(e.reason) }

// apiError lets Of read the APIError out of a type that embeds it.
func (e APIError) apiError() APIError { return e }

// Of returns the APIError v answers with: an APIError itself, or a type embedding one
// (refusal.MoneyAnswer); false for anything else.
func Of(v any) (APIError, bool) {
	answer, ok := v.(interface{ apiError() APIError })
	if !ok {
		return APIError{}, false
	}
	return answer.apiError(), true
}

// DocURL is where the failure's code is explained.
func (e APIError) DocURL() string { return errorDocs + e.Code }

// MarshalJSON answers the failure in the error envelope every failure has.
func (e APIError) MarshalJSON() ([]byte, error) {
	encoded := &bytes.Buffer{}
	encoder := json.NewEncoder(encoded)
	// A message quotes what was wrong with the request, which is read rather than put in
	// a page: "expected length >= 1" should not arrive as "\u003e=".
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(ErrorResponse{Error: ErrorDetail{
		Message: e.Message,
		Type:    e.Type,
		Code:    e.Code,
		DocURL:  e.DocURL(),
		Limit:   e.Limit,
	}})
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), err
}

// Schema documents the failure as the envelope it is answered in.
func (APIError) Schema(registry huma.Registry) *huma.Schema {
	return registry.Schema(reflect.TypeFor[ErrorResponse](), true, "")
}

// ErrorResponse is the body of every failure the router answers with.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

func (*ErrorResponse) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "The body of every failure. A failure that is not the caller's own " +
		"is a 500 of type internal saying only \"" + SomethingWentWrong + "\": quote the " +
		"response's X-Request-Id to find out more."
	return schema
}

// ErrorDetail is what went wrong.
type ErrorDetail struct {
	Message string    `json:"message" doc:"What went wrong, for a person to read. Its wording may change; branch on code."`
	Type    ErrorType `json:"type"`
	Code    string    `json:"code" doc:"What went wrong, for a program to branch on. Every type has a code of its own name (invalid_request, unauthenticated, forbidden, payment_required, not_found, method_not_allowed, not_acceptable, conflict, gone, payload_too_large, unsupported_media_type, rate_limited, internal_error, unavailable, timeout) that a failure has when nothing names it better. The others are validation_failed, missing_customer, missing_organization, server_side_only, not_configured (this deployment does not offer the feature), modality_not_routed, unsynced_changes (a sync asked to check would write over somebody's edits), name_taken (a 409: another agent config, router config or voice, or another skill of the same agent config, already has the name, so another name will do), import_running (a 409: an import of the app is already running on this router, which runs one at a time, so the same import once it ends can succeed), channel_connection_taken (a 409: another live agent config binds the channel connection as fixed, and one agent answers a channel connection's messages, so the message names that config), call_unanswered (a 409: the call placed for a phone session ended with nobody answering, and the message names how: busy, no_answer, failed or canceled. Opening the session is refused, or, when the status came while the agent was joining the call, the session is ended at once and kept as ended), no_oauth_client (a 400: a consent found no OAuth client for the connector, and the message names each way the connector lets the app give it one), invalid_config (a 400: an agent config a run names does not start a session), tool_not_configured (a 400: a session under an agent config was declared or given a function that none of the config's tool groups names, and the message names it), insufficient_credits (a 402: the organization's credit is spent, so work that costs money is refused until credit is added; a model that costs nothing is still served), system_limit_reached (a 402: the organization's spend hard limit for the day or the month is reached, whatever its credit, and the message names the interval, the amount and when it resets), spend_limit_reached (a 402: one of the organization's own spend limits is spent, on the organization, an app, a key, a usage category or a team, and the message says which and when it resets, so retrying before then is refused again), user_limit_reached (a 429: a spend limit on the one end user the request is for is spent, which stops that user and no one else, and Retry-After says when its window ends), spend_check_unavailable (a 503: the router could not share what the organization is spending with the other routers for a while, so work that costs money is refused until it can; a model that costs nothing is still served, and Retry-After says to try again in a few seconds), budget_moved (a 400: a policy sent a budget, which spend limits replaced), limit_above_parent (a 400: a spend limit is above a limit of its parent in the same interval, and the message names the parent's limit), limit_exists (a 409: the subject already has a limit at that level and interval, and the message names its id), no_limit (a 404: the subject has no spend limit to reset or grant past), use_team (a 400: a category starting team: was sent, where the team field names a team), invalid_expiry (a 400: a grant's expires_at is not in the future, or is more than 366 days away), too_many_grants (a 409: the organization has 20 live grants, as many as it may), tier_limit_reached (the organization's tier limits refuse the work, and limit says which: a 403 for a call or a transfer, to a country the tier does not reach, past its minutes or recipients of the day, or past its calls at once; a 400 for an agent config whose sandbox is bigger or more open than the organization's sandbox limits allow. The message names the tier and the limit), account_suspended (a 403: the organization is suspended, and every request is refused, one for a model that costs nothing included, until it is restored; the message says to contact support), concurrency_limited (a 429: the app has as many runs in flight as it may, and Retry-After says when to try again), model_failed (a 503: the model failed or gave no answer), prompt_injection (a 400: the prompt injection screen refused the input of a run or a tool result it read, which retrying an unchanged input does not fix), prompt_injection_unchecked (a 503: the policy fails closed on the prompt injection screen and the screen could not check the input of a run or a tool result it read in time, so the response was held; the same request later can succeed), image_unavailable (a 400: an image a run was handed could not be fetched or is not a JPEG, PNG, WebP or GIF, which retrying the same image does not fix), invalid_image (a 400: the bytes of an image are not a JPEG, PNG, WebP or GIF, even if the declared media type says they are. Send the image in one of those formats), document_too_large (a 413: a file sent with a response has more pages or text than one may, alone or with the files the conversation already holds, and the message names the limit), document_unreadable (a 400: a file sent with a response could not be read, such as one with a password, one that is damaged or one with no text in it, which retrying the same file does not fix), invalid_usage_categories (a 400: the usage categories the request names, in the token's usage_categories and team claims or in X-Stream-Usage-Categories, are more than 10, one is not 1 to 64 characters of A-Z, a-z, 0-9, _ . : -, more than one names a team, or the team is over 59 characters), memory_unavailable (a 503: the memory store could not delete what was asked, so nothing that waits on it was deleted either, and the same request later can succeed), billing_not_enabled (a 404: this deployment bills nobody, or the caller's app is in no organization it bills, so there is no account to read), provider_takes_no_key (a 400: a key was put for a provider whose work is never routed on a customer's own key here, and the message names the ones that are), campaign_locked (a 409: the campaign's state does not allow the change, such as a launched campaign's sequence, or resuming one that is running), campaign_not_ready (a 400: a launch found the campaign missing what it needs to ring anybody, and the message says what), consent_required (a 400: a launch did not say the people on the campaign agreed to be called), branch_limit_reached (a 409: the conversation has as many edit and regenerate points as Stream Chat keeps for it, 100, so a regenerate or an edit is refused and the conversation is continued in a new chat; asking and reading are unaffected), branch_too_long (a 409: the branch an activation would bring back is more than 100 messages to send again, so it is continued in a new chat), branch_unavailable (a 410: the copies of a hidden branch were deleted, as a memory truncate deletes them, so it can be neither read nor brought back), switch_unfinished (a 409: a regenerate, an edit or an activation of the session failed after Stream Chat may have rewound, and finishing it still fails because Stream Chat does not answer, so the session's questions, regenerates, edits and activations are refused meanwhile; try again: each one tries to finish it first, so it clears once Stream Chat answers), wrong_region (a 403: the app keeps its requests in one geography, and this one reached Stream through a region outside it. Send it again to the URL in the Stream-Region-URL header), and <resource>_not_found for agent_config, call, campaign, channel_account, command, connection, grant, knowledge_document, knowledge_url, limit, provider_key, router_config, scheduled_task, session, simulation, simulation_run, skill and voice. A scheduled task also has invalid_schedule (a schedule that does not read: at and in both or neither, a date, time or duration that does not parse, or until without repeat), schedule_in_past, schedule_too_far (a one-shot, or an in, more than a year ahead), invalid_timezone, timezone_unknown (no zone was given and neither the user nor the config has one), invalid_repeat, interval_too_short (a run moved to less than 15 minutes from now and earlier than the run it replaces), too_many_tasks (a 409: the user is at their active-task limit) and task_changed (a 409: the task changed between the request's read and its save, by another edit or pause or by a delivery; nothing was saved, and reading it again and retrying can succeed). More may be added, so a client should expect one it does not know."`
	DocURL  string    `json:"doc_url" format:"uri" doc:"Where the code is explained."`
	Limit   string    `json:"limit,omitempty" doc:"Which limit refused the work, present with tier_limit_reached only: country, per_day, recipients_per_day or concurrent for a call or a transfer, sandbox_network, sandbox_cpu, sandbox_memory_gb or sandbox_disk_gb for an agent config's sandbox. More may be added."`
}
