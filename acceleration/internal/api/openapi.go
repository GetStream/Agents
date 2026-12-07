package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/jsonkeys"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routes"
	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/valuerule"
	"github.com/GetStream/Vision-Agents/acceleration/internal/apispec"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

const specDescription = `Routes speech-to-text and text-to-speech traffic across providers and reports what it cost. Every path is scoped by modality, so the same provider serving two modalities is reported on separately. Who the caller is depends on ROUTER_AUTH_MODE: ` + "`api_key`" + `, the default, verifies an HS256-signed JWT against the secret belonging to the ` + "`api_key`" + ` query parameter; ` + "`proxy`" + ` verifies an HS256-signed JWT minted by the gateway using ` + "`ROUTER_AUTH_SIGNING_KEYS`" + `; ` + "`noauth`" + ` (development only, requires ` + "`DEVELOPMENT=true`" + `) parses an unsigned JWT with ` + "`alg`" + ` unset.

Every operation is server-side only unless it is marked ` + "`x-client-accessible`" + `. Everything else is refused with a 403 unless the caller's JWT carries ` + "`kind: server`" + `, because a device holding an end-user token may hold a conversation and may not rewrite the agent holding it.

An end user comes at one of three levels — anonymous, guest or authenticated — and an app may turn the first two away, in which case their requests are refused with a 403 whatever they ask for.

A session belongs to whoever opened it, and an end user reaches only their own. The session records the customer, the end user and which kind of caller that was, and one that does not match is told the session does not exist rather than that it may not have it. A caller presenting a verified token is a different owner from an anonymous one claiming the same name, so naming somebody else's user id gets an anonymous caller nowhere. The exception is a session a backend opened in a named user's name, which that user's own device reaches: a server-side JWT may carry ` + "`user_id`" + ` to say who it is acting for, and is then held only to the daily quotas the customer set for that user, never to the router's default.

An end user's device is capped at a number of model responses (a reply of a text or speech-to-speech model, or a search) and a number of tokens per UTC day, counted against both the ` + "`user_id`" + ` its token names and the address it came from, an IPv6 address by its /64. A caller with nothing left is answered 429 with a ` + "`Retry-After`" + ` naming the seconds until the limit resets; on a socket the same refusal arrives as an ` + "`error`" + ` frame, because the socket was already open when the day ran out. A server-side caller is held only to quotas the customer set: one naming a user counts toward that user's quota, and is refused only work that asks a model for something (a session, a turn, a run, a search, a socket), never a read. The router's default allowances, which count devices only, are ROUTER_RATE_LIMIT_MESSAGES_PER_DAY and ROUTER_RATE_LIMIT_TOKENS_PER_DAY, and a deployment with no Redis to count in caps nothing.
`

// Router API authentication: a Bearer JWT (and ?api_key= in api_key mode).
var specSecurity = []map[string][]string{
	{"BearerAuth": {}, "ApiKey": {}},
	{"BearerAuth": {}},
}

var securitySchemes = map[string]*huma.SecurityScheme{
	"ApiKey": {
		Type: "apiKey",
		In:   "query",
		Name: "api_key",
		Description: "The public API key identifying the app and its HS256 signing secret " +
			"(required in api_key mode). In noauth mode it only labels the request. Proxy mode ignores it " +
			"and reads the api_key claim of the token instead.",
	},
	"BearerAuth": {
		Type:         "http",
		Scheme:       "bearer",
		BearerFormat: "JWT",
		Description: "A JWT carrying `kind` (`server`, `authenticated`, `guest`, or `anonymous`), " +
			"optional `user_id`, and (in proxy/noauth modes) `organization_id` and `app_id`. " +
			"Signed HS256 in `api_key` and `proxy` modes, or unsigned (alg unset) in " +
			"`noauth` mode. On WebSocket upgrades in `api_key` and `noauth` modes, pass `stream-auth.<jwt>` " +
			"alongside `stream-agents.v1` in `Sec-WebSocket-Protocol`. In `proxy` mode, send the token in " +
			"`Authorization: Bearer` on the upgrade too.",
	},
	"ManageAuth": {
		Type:         "http",
		Scheme:       "bearer",
		BearerFormat: "JWT",
		Description: "An HS256-signed Management API JWT signed with one of `ROUTER_AUTH_MANAGE_KEYS`, " +
			"carrying `kid` in its header and `scope` (`manage` or `activity:read`), `actor_id`, `iat`, `exp` " +
			"(lifetime at most 15 minutes), and optional `actor_name` in its payload. A deployment with no manage keys " +
			"configured answers 400 `not_configured` on every management operation.",
	},
}

// sharedResponses are the error responses every operation describes in the same words, by
// status code and the name each is declared under.
var sharedResponses = map[string]string{
	"400": "BadRequest",
	"401": "Unauthorized",
	"402": "PaymentRequired",
	"403": "Forbidden",
	"404": "NotFound",
	"500": "InternalError",
	"503": "Unavailable",
}

var responseDescriptions = map[string]string{
	"BadRequest": "The router refused the request. The code gives the reason. For a field that is " +
		"not valid, the code is validation_failed. For a feature that this deployment does not " +
		"have, the code is not_configured. The description of ErrorDetail.code gives the other codes.",
	"Unauthorized": "Authentication credentials are missing or invalid",
	"PaymentRequired": "The organization may not spend money now, so work that costs money is " +
		"refused: its credit is spent (insufficient_credits), its spend hard limit for the day " +
		"or the month is reached whatever its credit (system_limit_reached), or a budget is " +
		"spent (spend_limit_reached). The message says which, and for a limit when it resets. " +
		"Work on a model that costs nothing is still served.",
	"Forbidden": "The caller is known and may not do this. Usually the operation is " +
		"server-side only: it needs a JWT with kind: server, " +
		"which means it cannot be reached from an end user's device. With code " +
		"account_suspended, the organization is suspended, and every request is refused until " +
		"it is restored; the message says to contact support.",
	"NotFound": "The resource does not exist. The code is not_found.",
	"InternalError": "Something went wrong that is not the caller's doing. The body says " +
		"only that: quote the response's X-Request-Id to find out more.",
	"Unavailable": "The request cannot be served now and may be retried. With code " +
		"spend_check_unavailable, the router could not share what the organization is spending " +
		"with the other routers for a while, so work that costs money is refused until it can; " +
		"Retry-After says when to try again, and work on a model that costs nothing is still served.",
}

// answerHeaders are what an answer to a customer's backend says of money, declared once under
// components/headers and referred to from every answer that can carry them.
var answerHeaders = map[string]*huma.Header{
	headerCostMicros: {
		Description: "What the request cost, in millionths of a dollar: the sum of the usage it recorded. " +
			"Sent on a success to a server-side caller when the request recorded any, and never to an end user's " +
			"device. An operation that answers before its work runs, such as createResponse or respondSession, sends none.",
		Schema: &huma.Schema{Type: huma.TypeInteger, Format: "int64"},
	},
	headerCostEstimated: {
		Description: "true when some of X-Stream-Cost-Micros is the router's own count, because the " +
			"vendor never said what the work used. Absent otherwise.",
		Schema: &huma.Schema{Type: huma.TypeString, Enum: []any{"true"}},
	},
	headerBalanceMicros: {
		Description: "The organization's credit left, in millionths of a dollar, less what its work under " +
			"way holds: the figure admission refuses at. Sent on a success and on a refusal for money to " +
			"a server-side caller once the router has read the organization's account, and never to " +
			"an end user's device. A router that " +
			"bills nobody sends none.",
		Schema: &huma.Schema{Type: huma.TypeInteger, Format: "int64"},
	},
	headerBalanceWarning: {
		Description: "low when X-Stream-Balance-Micros is at or below the organization's warning " +
			"threshold (its policy's balance_warning_micros, else its tier's), exhausted at or below " +
			"0. Absent while the balance is above the threshold.",
		Schema: &huma.Schema{Type: huma.TypeString, Enum: []any{balanceLow, balanceExhausted}},
	},
}

// costHeaderNames are the headers an answer that recorded work carries, and balanceHeaderNames
// the ones every answer to a backend carries, a refusal for money included.
var (
	costHeaderNames    = []string{headerCostMicros, headerCostEstimated}
	balanceHeaderNames = []string{headerBalanceMicros, headerBalanceWarning}
)

// declareHeaders refers the response to the named headers of answerHeaders.
func declareHeaders(response *huma.Response, names ...string) {
	if response.Headers == nil {
		response.Headers = map[string]*huma.Header{}
	}
	for _, name := range names {
		response.Headers[name] = &huma.Header{Ref: "#/components/headers/" + name}
	}
}

// There is one Huma API per process, so its error constructor is set once for all of it.
func init() {
	huma.NewError = func(status int, message string, errs ...error) huma.StatusError {
		details := make([]string, 0, len(errs))
		for _, err := range withoutRefusedValues(errs) {
			details = append(details, err.Error())
		}
		if len(details) > 0 {
			message += ": " + strings.Join(details, "; ")
		}
		// The spec promises a 400 for a request that does not validate, where Huma's own
		// answer is a 422.
		if status == http.StatusUnprocessableEntity {
			failure := invalidRequest(message)
			failure.Code = codeValidationFailed
			return failure
		}
		return statusError(status, message)
	}
	huma.NewErrorWithContext = answerFailure
}

// withoutRefusedValues is errs as an answer or the request log may repeat them. A detail names
// the value it refused. The value of a secret is the secret, for a field missing or
// unexpected the value is the whole object around it, and for the body as a whole (of a
// content type not read, JSON of the wrong type, or text that does not parse) it is the body,
// whatever else they carry. Only a single value at a field that is not a secret, and short
// enough to read, is repeated back.
func withoutRefusedValues(errs []error) []error {
	kept := make([]error, 0, len(errs))
	for _, err := range errs {
		var detail *huma.ErrorDetail
		if errors.As(err, &detail) && (detail.Value == nil || detail.Location == "body" || strings.Contains(strings.ToLower(detail.Location), "secret") || !scalar(detail.Value) || long(detail.Value)) {
			kept = append(kept, errors.New(detail.Message+" ("+detail.Location+")"))
			continue
		}
		kept = append(kept, err)
	}
	return kept
}

// long reports whether a refused value is text too long to repeat.
func long(value any) bool {
	text, ok := value.(string)
	return ok && len(text) > quote.Limit
}

// scalar reports whether a value is one thing rather than an object or a list of them.
func scalar(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array, reflect.Struct, reflect.Pointer, reflect.Interface:
		return false
	}
	return true
}

// namedEnum declares a string enum as a schema of its own, where a Huma enum tag would
// repeat the values inline on every field using it, and returns the reference to it.
func namedEnum(registry huma.Registry, name, description string, values ...string) *huma.Schema {
	return schema.NamedEnum(registry, name, description, values...)
}

// optionalParam is a query parameter a request may leave out (schema.OptionalParam), under
// the name this package's handlers read it by.
type optionalParam[T any] struct {
	schema.OptionalParam[T]
}

// ptr is the value when the request named one, and nil when it left it out.
func (o optionalParam[T]) ptr() *T { return o.Ptr() }

// itemLimit is a length bound on the items of an array, which a struct tag can only put on
// the array itself.
func itemLimit(length int) *int {
	return &length
}

// errorResponse is a failure an operation describes in words of its own, answered in the
// Error shape every other failure is.
func errorResponse(description string) *huma.Response {
	return humabind.ErrorResponse(description)
}

// bodyLocation is the location Huma gives a refusal of the request body as a whole, and the start of every body
// field's location (body.name).
const bodyLocation = "body"

// jsonFormat reads and writes JSON as Huma's own format does, and refuses a body with two keys that fill one struct
// field, such as name and NAME. Huma decodes a body twice: into an any for the schema check, where a failure is
// answered as a body that does not parse, and then into the request's own type, where a failure is answered as one
// that does not validate. An any has no struct to fill, so the check refuses only on the second decode, and the
// caller gets a 400 validation_failed.
var jsonFormat = huma.Format{
	Marshal: huma.DefaultJSONFormat.Marshal,
	Unmarshal: func(data []byte, v any) error {
		if err := json.Unmarshal(data, v); err != nil {
			return err
		}
		return jsonkeys.Check(data, bodyLocation, v)
	},
}

// openAPIConfig builds the Huma/OpenAPI configuration shared by every Router
// serving this API.
func (s *Server) openAPIConfig() huma.Config {
	responses := make(map[string]*huma.Response, len(responseDescriptions))
	for name, description := range responseDescriptions {
		responses[name] = &huma.Response{
			Description: description,
			Content: map[string]*huma.MediaType{
				"application/json": {Schema: &huma.Schema{Ref: "#/components/schemas/ErrorResponse"}},
			},
		}
	}
	declareHeaders(responses["PaymentRequired"], balanceHeaderNames...)
	config := huma.Config{
		OpenAPI: &huma.OpenAPI{
			OpenAPI: "3.1.0",
			Info: &huma.Info{
				Title:       "Model Router",
				Version:     "0.2.0",
				Description: specDescription,
			},
			Servers:  []*huma.Server{{URL: "http://localhost:8080"}},
			Security: specSecurity,
			Components: &huma.Components{
				Schemas:         huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer),
				Responses:       responses,
				Headers:         answerHeaders,
				SecuritySchemes: securitySchemes,
			},
			OnAddOperation: []huma.AddOpFunc{shareErrorResponses, apispec.DeprecateParams, valuerule.ApplyToOperation},
		},
		// Huma reads every JSON media type with the format of its suffix, so "json" covers application/foo+json.
		Formats:       map[string]huma.Format{"application/json": jsonFormat, "json": jsonFormat},
		DefaultFormat: "application/json",
		Transformers:  []huma.Transformer{noteRefusals},
	}
	// The generated operations ignore a field they do not know, and a client written
	// against a newer spec sends them.
	config.AllowAdditionalPropertiesByDefault = true
	return config
}

// RouteDeps builds the route-level dependency container from this Server's
// config-wired dependencies and auth middleware. Route files in internal/api/routes
// attach auth and logging middleware from the returned *routes.Deps.
func (s *Server) RouteDeps() *routes.Deps {
	d := &routes.Deps{
		Container:     s.deps(),
		AppAuth:       s.appAuthMiddleware(),
		ManageAuth:    s.manageAuthMiddleware(),
		RequestLog:    apirouting.MiddlewareFunc(func(next http.Handler) http.Handler { return s.withRequestLog(s.mux, next) }),
		NameOperation: nameHumaOperation,
		Sessions:      s.sessionDeps(),
		Simulations:   s.simulationDeps(),
		Health:        s.healthController(),
		CreateGuest:   s.createGuestController(),

		WatchSession:        s.watchSession,
		OpenSocketSession:   s.openSocketSession,
		ListAgentLogs:       s.listAgentLogs,
		StreamAgentLogs:     s.streamAgentLogs,
		GetAgentLog:         s.getAgentLog,
		UploadKnowledgeFile: s.uploadKnowledgeFile,
		ExportData:          s.exportData,
		ImportData:          s.importData,
		ListDataChanges:     s.listDataChanges,
		StreamModality:      s.streamModality,
		DispatchCalls:       s.dispatchCalls,

		RegisterLegacyApp: func(app *apirouting.Router) {
			s.registerPolicies(app)
			s.registerPrices(app)
			s.registerSettings(app)
			s.registerSessionQuery(app)
			s.registerSessionUpdate(app)
			s.registerSessionStop(app)
			s.registerSessionVoice(app)
			s.registerSessionDelete(app)
			s.registerMemories(app)
			s.registerUserPhones(app)
			s.registerSessionTools(app)
			s.registerConfigs(app)
			s.registerServer(app)
			s.registerRouterconfigs(app)
			s.registerVoices(app)
			s.registerCustomModels(app)
			s.registerProviderKeys(app)
			s.registerScheduledTasks(app)
			s.registerKnowledge(app)
			s.registerKnowledgeurls(app)
			s.registerPhone(app)
			s.registerConversations(app)
			s.registerCampaigns(app)
			s.registerCampaignContacts(app)
			s.registerCalls(app)
			s.registerReviews(app)
			s.registerRuns(app)
			s.registerClaimGuest(app)
			s.registerSessions(app)
			s.registerResponses(app)
			s.registerBranches(app)
			s.registerSearch(app)
			s.registerClassify(app)
			s.registerRecordings(app)
			s.registerImages(app)
			s.registerDetection(app)
			s.registerOCR(app)
			s.registerConfigPatch(app)
			s.registerSync(app)
			s.registerAudit(app)
			s.registerConnectors(app)
			s.registerOAuthClients(app)
			s.registerConnectorProviderApps(app)
			s.registerEventDestinations(app)
			s.registerConnections(app)
			s.registerAuthorizations(app)
			s.registerConnectionTools(app)
			s.registerConnectionRecords(app)
			s.registerChannels(app)
			s.registerDLC(app)
			s.registerUserPolicies(app, nil)
			s.registerLimitGrants(app, nil)
			s.registerLimits(app, nil)
			s.registerAccount(app, nil)
		},

		RegisterLegacyActivity: func(act *apirouting.Router) {
			s.registerOrganizationActivity(act)
			s.registerActivity(act)
		},

		RegisterLegacyAdmin: func(admin *apirouting.Router) {
			s.registerManage(admin)
			s.registerPriceLists(admin)
			s.registerSuspensions(admin)
			s.registerManageConnectorProviderApps(admin)
			s.registerManageDLC(admin)
			s.registerManageRollup(admin)
			s.registerUserPolicies(nil, admin)
			s.registerLimitGrants(nil, admin)
			s.registerLimits(nil, admin)
			s.registerAccount(nil, admin)
		},

		Webhooks: routes.WebhookHandlers{
			AnswerPhoneCall:            s.inTokenShard("", s.answerPhoneCall),
			ReceiveCallStatus:          s.inTokenShard("status", s.receiveCallStatus),
			ReceiveCallMachine:         s.inTokenShard("machine report", s.receiveCallMachine),
			ReceiveCallEvent:           s.receiveCallEvent,
			ReceiveTelnyxCall:          s.receiveTelnyxCall,
			ReceiveTelnyxEvent:         s.receiveTelnyxEvent,
			ReceiveTwilioCall:          s.receiveTwilioCall,
			ReceiveTwilioEvent:         s.receiveTwilioEvent,
			ReceiveDLCReport:           s.receiveDLCReport,
			ReceiveMessageEvent:        s.receiveMessageEvent,
			ReceiveChatInbound:         s.receiveChatInbound,
			ReceiveConnectorEvent:      s.receiveConnectorEvent,
			ReceiveProviderAppEvent:    s.receiveProviderAppEvent,
			AnswerProviderAppHandshake: s.answerProviderAppHandshake,
			ReceiveConnectionEvent:     s.receiveConnectionEvent,
			ReceiveChannelMessage:      s.receiveChannelMessage,
		},

		Consent: routes.ConsentHandlers{
			ServeLaunch:         s.serveConnectorLaunch,
			HandOffLaunch:       s.handOffConnectorLaunch,
			FinishConsent:       s.finishConnectorConsent,
			ServeClientMetadata: s.serveConnectorClientMetadata,
		},

		Peers: routes.PeerHandlers{
			DeliverScheduled:  s.deliverScheduledForPeer,
			AnswerChatInbound: s.answerChatInboundForPeer,
			AcceptTask:        s.acceptTaskForPeer,
			AnswerThreadTurn:  s.answerThreadTurnForPeer,
			EndUnanswered:     s.endUnansweredForPeer,
			TellMachine:       s.tellMachineForPeer,
		},
	}
	if s.connectorTransports != nil {
		d.ProxyConnection = s.proxyConnection
	}
	return d
}

// newAPI registers every operation declared in Go on router, and returns the API whose
// OpenAPI document describes them.
func (s *Server) newAPI(router chi.Router) huma.API {
	var mux *chi.Mux
	if m, ok := router.(*chi.Mux); ok {
		mux = m
	}
	humaAPI := humabind.New(humachi.New(router, s.openAPIConfig()), validators...)
	rt := apirouting.New(
		apirouting.WithMux(mux),
		apirouting.WithAPI(humaAPI),
		apirouting.WithPostMount(func(r *apirouting.Router) {
			documentHandWritten(r.HumaAPI())
		}),
	)
	routes.All(rt, s.RouteDeps())
	rt.Mount()
	return humaAPI
}

// deps is what this server's controllers run on.
func (s *Server) deps() deps.Container {
	return deps.New(deps.Options{
		Sessions:   s.sessions,
		Store:      s.store,
		Stream:     s.stream,
		UserTeams:  s.userTeams,
		Tasks:      s.tasks,
		Logger:     s.logger,
		Auth:       s.authenticator,
		ManageAuth: s.manageAuth,
		AuthMode:   s.authMode,
	})
}

func (s *Server) sessionDeps() sessions.Deps {
	return sessions.NewDeps(s.deps(), s.audioFloor)
}

func (s *Server) simulationDeps() simulations.Deps {
	return simulations.NewDeps(s.deps(), s.simulations)
}

// shareErrorResponses points an operation's error responses at the shared ones, and folds
// Huma's 422 into the 400 its error constructor answers with instead.
func shareErrorResponses(_ *huma.OpenAPI, operation *huma.Operation) {
	if _, ok := operation.Responses["422"]; ok {
		delete(operation.Responses, "422")
		if _, declared := operation.Responses["400"]; !declared {
			operation.Responses["400"] = &huma.Response{}
		}
	}
	// Any operation can fail in a way that is not the caller's.
	if _, ok := operation.Responses["500"]; !ok {
		operation.Responses["500"] = &huma.Response{}
	}
	// Any operation a customer calls can be refused for money. A socket is refused in a frame,
	// after the upgrade.
	_, socket := operation.Responses["101"]
	public := operation.Security != nil && len(operation.Security) == 0
	if _, ok := operation.Responses["402"]; !ok && !socket && !public && !staffOperation(operation) {
		operation.Responses["402"] = &huma.Response{}
	}
	// Whatever can be refused for money can be refused while the spend check is unavailable, and
	// can record work: its answers to a backend say what it cost and what credit is left.
	if _, ok := operation.Responses["402"]; ok {
		if _, declared := operation.Responses["503"]; !declared {
			operation.Responses["503"] = &huma.Response{}
		}
		for code, response := range operation.Responses {
			if strings.HasPrefix(code, "2") && response.Ref == "" {
				declareHeaders(response, append(slices.Clone(costHeaderNames), balanceHeaderNames...)...)
			}
		}
	}
	for code, name := range sharedResponses {
		// A failure the operation describes in words of its own keeps them.
		response, ok := operation.Responses[code]
		if !ok {
			continue
		}
		status, _ := strconv.Atoi(code)
		if response.Description == "" || response.Description == http.StatusText(status) {
			operation.Responses[code] = &huma.Response{Ref: "#/components/responses/" + name}
		}
	}
}

// operationSummary is what the access checks need to know about one operation in the
// spec, whichever half of it declares the operation.
type operationSummary struct {
	method, path string
	// id is the operation's OperationID, as declared.
	id string
	// public is an operation declaring no security at all, reached before there is a
	// caller to classify.
	public bool
	// open is an operation marked x-client-accessible.
	open bool
	// maxBody and bodyTimeout are the operation's MaxBodyBytes and BodyReadTimeout, 0 for one
	// that takes no body.
	maxBody     int64
	bodyTimeout time.Duration
}

// nameHumaOperation names the operation a huma.Register declared for the access line, by its id
// with the first letter upper-cased (pascalCase).
func nameHumaOperation(ctx huma.Context, next func(huma.Context)) {
	nameOperation(ctx.Context(), pascalCase(ctx.Operation().OperationID))
	next(ctx)
}

// specifiedOperations lists every operation document declares.
func specifiedOperations(document *huma.OpenAPI) []operationSummary {
	var operations []operationSummary
	for path, item := range document.Paths {
		for method, operation := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put,
			http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if operation == nil {
				continue
			}
			open, _ := operation.Extensions[clientAccessibleExtension].(bool)
			operations = append(operations, operationSummary{
				method: method,
				path:   path,
				id:     operation.OperationID,
				public: operation.Security != nil && len(operation.Security) == 0,
				open:   open,

				maxBody:     operation.MaxBodyBytes,
				bodyTimeout: operation.BodyReadTimeout,
			})
		}
	}
	return operations
}

// Spec renders the router's whole OpenAPI document, which is what api/openapi.yaml holds.
func Spec() ([]byte, error) {
	rendered, err := (&Server{}).newAPI(chi.NewRouter()).OpenAPI().Downgrade()
	if err != nil {
		return nil, err
	}
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(rendered))
	// Numbers stay as written rather than turning into floats yaml prints as 1e+08.
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	tidy(document)

	var out bytes.Buffer
	out.WriteString("# Generated by cmd/openapi from the operations in internal/api. Do not edit.\n")
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// tidy rewrites what Huma rendered into what clients are generated from: a number as a
// number rather than the json.Number yaml would quote, and no additionalProperties: true.
// Huma writes that on every object, and client generators turn it into a catch-all map
// on the type; a schema that means it says so with a schema of its own.
func tidy(value any) any {
	switch value := value.(type) {
	case map[string]any:
		if allowed, ok := value["additionalProperties"].(bool); ok && allowed {
			delete(value, "additionalProperties")
		}
		for key, child := range value {
			value[key] = tidy(child)
		}
	case []any:
		for i, child := range value {
			value[i] = tidy(child)
		}
	case string:
		// Huma writes a base64 string's encoding as the 3.1 contentEncoding, which the
		// downgrade spells base64. OpenAPI 3.0, which clients are generated from, says byte.
		if value == "base64" {
			return "byte"
		}
	case json.Number:
		if integer, err := value.Int64(); err == nil {
			return integer
		}
		float, _ := value.Float64()
		return float
	}
	return value
}
