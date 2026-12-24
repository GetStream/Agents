package routes

import "strings"

// Version is the prefix All puts the API, management and webhook routes under. A route file
// writes its paths without it; code that sends a request to one of these routes adds it back.
const Version = "/v1"

// Unversioned is path without its Version prefix, for a path that a sender holds whole and a route
// file registers under the prefix All sets.
func Unversioned(path string) string { return strings.TrimPrefix(path, Version) }

// The paths of the routes only a peer router calls. Each is served by hand and named in no spec,
// and the code that sends to it uses the same constant.
const (
	ScheduledPeerPath   = "/internal/scheduled-tasks/deliver"
	ChatInboundPeerPath = "/internal/chat-inbound/answer"
	ThreadTurnPeerPath  = "/internal/thread/answer"
	UnansweredPeerPath  = "/internal/phone/end-unanswered"
	MachinePeerPath     = "/internal/phone/machine"
)

// The paths, without Version, of webhook routes that other code names too: the one a sender hands
// out as a URL, or one a log or an activity filter matches.
const (
	TelnyxCallHookPath    = "/phone/hooks/telnyx"
	TelnyxEventsHookPath  = TelnyxCallHookPath + "/events"
	TwilioEventsHookPath  = "/phone/hooks/twilio/events"
	ChatInboundPath       = "/chat/internal/messages"
	ConnectorEventsPath   = "/agents/connectors/events/"
	ProviderAppEventsPath = "/connectors/events/"
)

// OAuthClientEventsSegment follows the connector id in the events URL of a record that has an
// events id. The URL then has one segment more than ProviderAppEventsPath's, so the two routes never
// match the same path.
const OAuthClientEventsSegment = "/oauth-client/"

// The consent routes keep their version in the path: the callback is the redirect URI each OAuth
// provider has on file, whatever version the API is on.
const (
	ConnectorOAuthPath          = "/v1/agents/connectors/oauth"
	ConnectorLaunchPath         = ConnectorOAuthPath + "/launch/"
	ConnectorCallbackPath       = ConnectorOAuthPath + "/callback"
	ConnectorClientMetadataPath = "/.well-known/oauth-client-metadata"
)
