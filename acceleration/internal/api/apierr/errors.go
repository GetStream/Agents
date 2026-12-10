package apierr

import "github.com/GetStream/Vision-Agents/acceleration/internal/errcode"

var ErrMissingCustomer = APIError{
	Type: ErrorTypeAuthentication, Code: errcode.MissingCustomer,
	Message: "This request is not authenticated. Send your key ID as ?api_key=<key_id> and a JWT signed with its secret in the Authorization header: Authorization: Bearer <jwt>.",
}

// ErrNoConfigs is what the config and skill paths say on a deployment without a database.
// They are stored rather than computed, so there is nothing to serve without one.
var ErrNoConfigs = NotConfigured("agent_configs", "agent configs are not available: no database configured")

// ErrNoConnectors is what the connector paths say on a deployment without a database, where
// no connector definition is stored.
var ErrNoConnectors = NotConfigured("connectors", "connector definitions are not available: no database configured")

// ErrUnknownConfig is what a caller is told about a config that is not theirs, which is the
// same thing they are told about one that never existed.
var ErrUnknownConfig = NotFound("no such agent config")

// ErrNoSessions is what every session path says on a deployment that only inspects routing.
var ErrNoSessions = NotConfigured("sessions", "this deployment does not run sessions")

// ErrNoManagement is what every management path says on a deployment with no manage keys. It names
// no setting, since any caller reads it, an unauthenticated one included.
var ErrNoManagement = NotConfigured("management", "this deployment does not run the management API")

// ErrUnknownSession is what a caller is told about a session that is not theirs, which is the
// same thing they are told about one that never existed.
var ErrUnknownSession = NotFound("no such session")

// ErrTeamsUnreadable refuses a config to an end user whose teams Stream did not tell, in an
// app that keeps each team's configs to its own users. Opening it anyway would let anybody in
// while Stream is down, and a 404 would say the config is gone when asking again may work.
var ErrTeamsUnreadable = Unavailable("could not read the user's teams from Stream; try again shortly")

// ErrNoChorusASR refuses stream/chorus-asr on a router with no chorus-asr server to ask.
var ErrNoChorusASR = NotConfigured("chorus_asr", "floor_control: this router does not take stream/chorus-asr: leave floor_control out, "+
	"send {}, or name flow-controller")

// ErrEndOfTurn refuses end_of_turn, which floor_control's max_wait_ms replaced.
var ErrEndOfTurn = InvalidRequest("end_of_turn is no longer read: send floor_control: " +
	"{model: stream/chorus-asr, max_wait_ms: N}, where max_wait_ms is how long a caller may wait once they stop")

// ErrCallWithPhone refuses a call named for a phone session, which is on its own call.
var ErrCallWithPhone = InvalidRequest("call cannot be given with phone: a phone session is on its own call, agent:<session id>")

// ErrCallInAnotherApp refuses a call another Stream app holds than the one the session acts
// in: the agent would join a call of the same name in its own app, where nobody is.
var ErrCallInAnotherApp = InvalidRequest("the call is in another Stream app than the one this session acts in")

// ErrCallInSharedApp refuses a call named by a session that acts in a Stream app shared with
// other customers: every customer's calls are in that app, so a named call could be anyone's.
var ErrCallInSharedApp = Forbidden("call can be named only by a session that acts in the customer's own " +
	"Stream app: this one acts in an app shared with other customers, whose calls are not this customer's to join")

// ErrProviderKeyUnavailable is the answer when a request would run on the app's own provider key,
// but the key could not be opened under the app's data key (routing.ErrCustomerKeyUnavailable).
// appkeys logs a KMS error that caused it, and providerkeys.Open logs any other cause.
var ErrProviderKeyUnavailable = Unavailable("Your provider key for this model could not be read because the key " +
	"that protects it is unavailable. Nothing was sent to the provider. Try again in a few minutes.")

// ErrCallUnchecked refuses a session id whose call the router could not tell the customer of.
var ErrCallUnchecked = Unavailable("could not tell whose call that session id is, try again")

var ErrNoMemory = NotConfigured("memory", "memory is not available: no memory provider configured")
