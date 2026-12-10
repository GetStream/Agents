// Package apierr holds the failure the API answers a request with, and the envelope it is sent in.
package apierr

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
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
	{ErrorTypeInvalidRequest, http.StatusBadRequest, errcode.InvalidRequest},
	{ErrorTypeAuthentication, http.StatusUnauthorized, errcode.Unauthenticated},
	{ErrorTypePermission, http.StatusForbidden, errcode.Forbidden},
	{ErrorTypePaymentRequired, http.StatusPaymentRequired, errcode.PaymentRequired},
	{ErrorTypeNotFound, http.StatusNotFound, errcode.NotFound},
	{ErrorTypeMethodNotAllowed, http.StatusMethodNotAllowed, errcode.MethodNotAllowed},
	{ErrorTypeNotAcceptable, http.StatusNotAcceptable, errcode.NotAcceptable},
	{ErrorTypeConflict, http.StatusConflict, errcode.Conflict},
	{ErrorTypeGone, http.StatusGone, errcode.Gone},
	{ErrorTypePayloadTooLarge, http.StatusRequestEntityTooLarge, errcode.PayloadTooLarge},
	{ErrorTypeUnsupportedMediaType, http.StatusUnsupportedMediaType, errcode.UnsupportedMediaType},
	{ErrorTypeRateLimited, http.StatusTooManyRequests, errcode.RateLimited},
	{ErrorTypeInternal, http.StatusInternalServerError, errcode.InternalError},
	{ErrorTypeUnavailable, http.StatusServiceUnavailable, errcode.Unavailable},
	{ErrorTypeTimeout, http.StatusGatewayTimeout, errcode.Timeout},
}

func (ErrorType) Schema(registry huma.Registry) *huma.Schema {
	values := make([]string, 0, len(errorTypes))
	for _, known := range errorTypes {
		values = append(values, string(known.errorType))
	}
	return schema.NamedEnum(registry, "ErrorType", "The kind of failure. Each type has one HTTP status: "+
		`"invalid_request" 400, "authentication" 401, "payment_required" 402, `+
		`"permission" 403, "not_found" 404, "method_not_allowed" 405, "not_acceptable" 406, "conflict" 409, "gone" 410, `+
		`"payload_too_large" 413, "unsupported_media_type" 415, "rate_limited" 429, "internal" 500, `+
		`"unavailable" 503, "timeout" 504.`, values...)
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
	// Feature is the feature a not_configured is about, empty for every other code.
	Feature string
	// Uses lists what uses a connector when the router refuses to delete it. It is nil for every
	// other failure.
	Uses *ConnectorUses
	// exceptionFields is a pointer so that APIError stays comparable. errors.Is matches a shared
	// failure with == only when its type is comparable. callFailure also compares an APIError with ==.
	exceptionFields *map[string]string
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

// WithExceptionFields returns the failure with the fields of the request that it is about. Each
// key is the path of a field in the JSON of the request. Each value is a text to show at that field.
func (e APIError) WithExceptionFields(fields map[string]string) APIError {
	if len(fields) == 0 {
		e.exceptionFields = nil
		return e
	}
	e.exceptionFields = &fields
	return e
}

// ExceptionFields returns the fields of the request that the failure is about. It returns nil
// when the failure has no fields.
func (e APIError) ExceptionFields() map[string]string {
	if e.exceptionFields == nil {
		return nil
	}
	return *e.exceptionFields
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
		Message:         e.Message,
		Type:            e.Type,
		Code:            e.Code,
		DocURL:          e.DocURL(),
		ExceptionFields: e.ExceptionFields(),
		Context:         e.context(),
	}})
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), err
}

// context is what the failure's code adds to it, nil when it adds nothing.
func (e APIError) context() *ErrorContext {
	if e.Limit == "" && e.Feature == "" && e.Uses == nil {
		return nil
	}
	return &ErrorContext{Limit: e.Limit, Feature: e.Feature, Uses: e.Uses}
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
	schema.Description = "The body of each error response. An unexpected failure is a 500 with the type internal " +
		"and the message \"" + SomethingWentWrong + "\". The X-Request-Id response header identifies " +
		"the request in the log of the router."
	return schema
}

// ErrorDetail is what went wrong.
type ErrorDetail struct {
	Message         string            `json:"message" doc:"The description of the failure, for a person. The text can change. A program must use code."`
	Type            ErrorType         `json:"type"`
	Code            string            `json:"code" doc:"The code of the failure, for a program. Each type has a default code: invalid_request, unauthenticated, forbidden, payment_required, not_found, method_not_allowed, not_acceptable, conflict, gone, payload_too_large, unsupported_media_type, rate_limited, internal_error, unavailable and timeout. A failure has the default code of its type when no other code is more specific. A 404 always has the code not_found. The other codes are validation_failed, missing_customer, missing_organization, server_side_only, permission_denied (a 403: the caller's token does not give the permission that the operation or a feature of the session needs. The message lists each missing permission), not_configured (a 400: this deployment does not have the feature), unsynced_changes (a sync with a check would write over the edits of another person), name_taken (a 409: another agent config, router config or voice already has the name. For a skill, another skill of the same agent config has it. Use a different name), role_taken (a 409: another agent config has the role), import_running (a 409: an import of the app already runs on this router. The router runs one import at a time. The same import can succeed after the first import ends), channel_connection_taken (a 409: another live agent config binds the channel connection as fixed. One agent answers the messages of a channel connection. The message has the name of that config), call_unanswered (a 409: nobody answered the call for a phone session. The message shows how the call ended: busy, no_answer, failed or canceled. The router refuses to open the session. If the status arrives while the agent joins the call, the router ends the session at once. The router stores the session as ended), call_not_confirmed (a 503: the phone vendor did not confirm a call or a transfer. The call can still ring. Do not place it again at once), call_refused (a 403: the router refused a call or a transfer to the number. Examples are a person who opted out, a number that is not a sandbox recipient and a premium-rate number. The message gives the reason. A retry with the same number does not fix this), sandbox_minutes_reached (a 403: a sandboxed app used all its call minutes for the day, so the router refused a call or a transfer. The minutes are available again the next day), no_oauth_client (a 400: the router found no OAuth client for the connector when the user consented. The message has each way that the app can give the connector a client), invalid_config (a 400: the agent config that a run selects cannot start a session), tool_not_configured (a 400: a session got functions that are in no tool group of its agent config. The message has the names of the functions), insufficient_credits (a 402: the credit of the organization is spent. The router refuses work that costs money until the organization adds credit. The router still serves a model that costs nothing), top_up_required (a 402: the organization has only trial credit. A purchase of a phone number or a 10DLC registration needs a top-up), system_limit_reached (a 402: the organization reached its spend hard limit for the day or the month. The credit does not change this. The message gives the interval, the amount and the time of the reset), spend_limit_reached (a 402: one of the spend limits of the organization is spent. The limit can be on the organization, an app, a key, a usage category or a team. The message gives the limit and the time of its reset. Until then, the router refuses a retry), user_limit_reached (a 429: a spend limit on the end user of the request is spent. This stops only that user. Retry-After contains the number of seconds until the window of the limit ends), spend_check_unavailable (a 503: for a short time, the router could not share the spend of the organization with the other routers. Until it can, the router refuses work that costs money. The router still serves a model that costs nothing. Retry-After contains the number of seconds to wait), budget_moved (a 400: a policy sets a budget. Spend limits replaced budgets), limit_above_parent (a 400: a spend limit is above a limit of its parent in the same interval. The message has the limit of the parent), limit_exists (a 409: the subject already has a limit at that level and interval. The message gives the ID of that limit), no_limit (a 409: the subject has no spend limit to reset or to grant past. Make a limit first), use_team (a 400: the request sets a category that starts with team:. Use the team field for a team), invalid_expiry (a 400: the expires_at of a grant is not in the future, or it is more than 366 days away), too_many_grants (a 409: the organization has 20 live grants, which is the maximum), tier_limit_reached (a 400: the work is above a tier limit of the organization. context.limit contains the name of the limit. For a call or a transfer, the limit can be a country that the channel limits of the organization do not allow. It can also be the minutes of the day, the recipients of the day or the calls at the same time. For an agent config, the limit can be a sandbox that is larger or more open than the sandbox limits of the organization. The message has the limit), account_suspended (a 403: the organization is suspended. The router refuses each request until Stream restores the organization. This includes a request for a model that costs nothing. The message says: contact support), telephony_suspended (a 403: the telephony of the app is suspended. Contact Stream support), verification_required (a 403: the organization is not verified. Verify it in the Stream dashboard), phone_number_needs_address (a 400: the phone number needs a verified address. Select another number), phone_vendor_failed (a 503: the phone vendor did not complete the request), phone_number_settling (a 409: the phone vendor still sets up the new phone number. Release it again in a minute), phone_number_held_elsewhere (a 409: another app has the phone number), phone_taken (a 409: the phone number is linked to another user of the app. Unlink it from that user first), concurrency_limited (a 429: the app has the maximum number of runs in progress. Retry-After contains the number of seconds to wait), shard_unavailable (a 503: no region where the agent or the app can do the work is available now), model_failed (a 503: the model failed or gave no answer), prompt_injection (a 400: the prompt injection screen refused the input of a run or a tool result that it read. A retry with the same input does not fix this), prompt_injection_unchecked (a 503: the policy requires the prompt injection screen, and the screen could not check the input of a run or a tool result in time. The router did not send the response. The same request can succeed later), image_unavailable (a 400: the router could not get an image that a run received, or the image is not a JPEG, PNG, WebP or GIF. A retry with the same image does not fix this), invalid_image (a 400: the bytes of an image are not a JPEG, PNG, WebP or GIF. This applies also when the declared media type says that they are. Send the image in one of those formats), document_too_large (a 413: a file sent with a response has too many pages or too much text. This applies to the file alone, or together with the files that the conversation has. The message gives the limit), document_unreadable (a 400: the router could not read a file sent with a response. Examples are a file with a password, a damaged file and a file with no text. A retry with the same file does not fix this), invalid_usage_categories (a 400: the usage categories of the request are not valid. The request sets them in the usage_categories and team claims of the token. This error occurs when there are more than 10 categories. It also occurs when a category is not 1 to 64 characters of A-Z, a-z, 0-9, _ . : -. It also occurs when more than one category names a team, or when the team has more than 59 characters), memory_unavailable (a 503: the memory store could not delete the data that the request selects. The router deleted nothing, and the same request can succeed later), knowledge_base_in_use (a 409: agent configs use the knowledge base. The message has the names of those agent configs. Change knowledge_namespace in them first), carded_session_to_native (a 400: a session with episode cards cannot change to a speech-to-speech model. Start a new session), provider_takes_no_key (a 400: the request sets a key for a provider that never accepts the key of a customer. The message has the providers that take a key), campaign_locked (a 409: the router cannot make the change in the current state of the campaign. Examples are a change to the sequence of a launched campaign, and a request to resume a campaign that runs), campaign_not_ready (a 400: the router cannot launch the campaign, because it does not have what it needs to call people. The message shows what is missing), consent_required (a 400: the launch request does not set consent to true. With consent, you state that the people of the campaign agreed to get calls), contact_duplicate (a 409: another contact of the campaign has the same to_number), branch_limit_reached (a 409: the conversation has the maximum number of edit and regenerate points that Stream Chat stores. The maximum is 100. The router refuses a regenerate or an edit. Continue the conversation in a new chat. Questions and reads continue to work), branch_too_long (a 409: the branch that an activation would bring back has more than 100 messages to send again. Continue the conversation in a new chat), branch_unavailable (a 410: an operation, such as a memory truncate, deleted the copies of a hidden branch. You cannot read the branch or bring it back), and switch_unfinished (a 409: a regenerate, an edit or an activation of the session failed after Stream Chat possibly rewound. The router cannot complete the switch because Stream Chat does not answer. Until it completes, the router refuses the questions, regenerates, edits and activations of the session. Try again: each of them first tries to complete the switch. The refusals stop when Stream Chat answers). A scheduled task also has invalid_schedule (the router cannot read the schedule: at and in both or neither, a date, time or duration that does not parse, or until without repeat), schedule_in_past, schedule_too_far (a one-shot, or an in, more than one year ahead), invalid_timezone, timezone_unknown (the request gave no zone, and the user and the config have no zone), invalid_repeat, interval_too_short (a run moved to less than 15 minutes from now, and earlier than the run that it replaces), too_many_tasks (a 409: the user has the maximum number of active tasks) and task_changed (a 409: the task changed between the read and the save of the request. Another edit, a pause or a delivery changed it. The router saved nothing. Read the task again and retry). The price list operations of Stream staff also have invalid_price (a 400: the entries of the price change do not make a correct price list), price_meters_mismatch (a 400: the prices of an entry do not have the same meters as its rates), price_tiers_mismatch (a 400: the price tiers of an entry are not the same as its rate tiers), sku_in_use (a 400: another entry uses the SKU), sku_changed (a 400: the change gives a different SKU to an entry in force), confirmation_required (a 409: the change moves a price by a factor of 2 or more, or removes the price of a routed model. Set confirm to true), idempotency_key_reused (a 409: another price change has the idempotency key. Set a new key), price_change_in_force (a 409: only a scheduled price change from the API can be cancelled), price_change_exists (a 409: a price change with the same name was made in the same second), price_list_not_seeded (a 503: the price list is not loaded yet. Try again later) and price_list_busy (a 503: another write to the price list is in progress. Retry-After contains the number of seconds to wait). The router can add more codes. A client must handle a code that is not in this list."`
	DocURL          string            `json:"doc_url" format:"uri" doc:"The URL of the documentation of the code."`
	ExceptionFields map[string]string `json:"exception_fields,omitempty" doc:"The fields of the request that caused the failure, with any code. Each key is the path of a field in the request JSON, with dots between the parts. An array index is a part, for example skills.0.name. The path of a query parameter starts with \"query.\", for example query.limit. Each value is a text to show at that field, usually a sentence for a person."`
	Context         *ErrorContext     `json:"context,omitempty" doc:"More data about the failure. Only some codes have it. The description of each field gives its code."`
}

// ErrorContext is what one code adds to a failure. Each field is present only with its own code.
type ErrorContext struct {
	Limit   string         `json:"limit,omitempty" doc:"The tier limit that caused the refusal. Only a failure with the code tier_limit_reached has it. For a call or a transfer: \"country\", \"per_day\", \"recipients_per_day\" or \"concurrent\". For the sandbox of an agent config: \"sandbox_network\", \"sandbox_cpu\", \"sandbox_memory_gb\" or \"sandbox_disk_gb\". The router can add more values."`
	Feature string         `json:"feature,omitempty" doc:"The feature that this deployment does not have. Only a failure with the code not_configured has it. For example: agent_configs, sessions, memory, spend_limits, connectors, connections, knowledge, knowledge_urls, telephony, sip_trunks, dlc, campaigns, billing, price_list, policies, scheduled_tasks, voices, simulations, management or agent_call_type. The router can add more values."`
	Uses    *ConnectorUses `json:"uses,omitempty" doc:"All the connections and bindings that use the connector. Only the 409 response to a request that deletes the connector without force=true contains it."`
}

// ConnectorUses lists what uses a connector. A delete without force=true is refused while the
// connector has uses.
type ConnectorUses struct {
	Connections []ConnectorUseConnection `json:"connections" nullable:"false" doc:"The live connections to the connector."`
	Bindings    []ConnectorUseBinding    `json:"bindings" nullable:"false" doc:"The bindings of live agent configs that use the connector."`
}

// ConnectorUseConnection is one connection to a connector.
type ConnectorUseConnection struct {
	ID string `json:"id" doc:"The ID of the connection."`
}

// ConnectorUseBinding is one binding of an agent config that names a connector.
type ConnectorUseBinding struct {
	ConfigName string `json:"config_name" doc:"The name of the agent config."`
	Binding    string `json:"binding" doc:"The alias of the binding in the agent config."`
}

// MarshalJSON writes an empty list as [].
func (u ConnectorUses) MarshalJSON() ([]byte, error) {
	type plain ConnectorUses
	if u.Connections == nil {
		u.Connections = []ConnectorUseConnection{}
	}
	if u.Bindings == nil {
		u.Bindings = []ConnectorUseBinding{}
	}
	return json.Marshal(plain(u))
}
