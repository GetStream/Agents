// Package payload defines the wire request and response shapes for session operations.
package payload

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reservedid"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/returnurl"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/scheduling"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

const (
	// createSessionOperation is the endpoint name the reserved user id switch logs for createSession.
	createSessionOperation = "CreateSession"

	// teamField is where a refusal of the request's team points.
	teamField = "team"
)

// CreateSessionInput is the createSession request.
type CreateSessionInput struct {
	Body CreateSessionRequest
}

// Validate forwards body validation to CreateSessionRequest, scoping field paths under "body".
func (in *CreateSessionInput) Validate(ctx context.Context) error {
	return fielderr.Prefix("body", in.Body.Validate(ctx))
}

// CreateSessionOutput is the createSession response.
type CreateSessionOutput struct {
	Body Session
}

// CreateSessionRequest is the CreateSessionRequest schema.
type CreateSessionRequest struct {
	Agent             *string                    `json:"agent,omitempty" doc:"The name of an agent config to start from, as an alternative to config_id. It is what a caller actually knows the agent as: \"docs\" rather than an id they never chose. A name matching nothing is refused rather than silently starting an unconfigured agent, and naming both this and config_id is refused too, since there is no sensible answer when they disagree."`
	AgentId           *string                    `json:"agent_id,omitempty" doc:"Keys transcripts and statistics. Empty means the call id. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Backchannel       *bool                      `json:"backchannel,omitempty" doc:"Murmur while a participant is still talking, the way a person does." default:"false"`
	Call              *SessionCall               `json:"call,omitempty" doc:"An existing Stream call for the agent to join, such as the default call the people are already on, in place of agent:<session id>. Left out, the agent joins agent:<session id>, which joining creates. It needs start_voice, because a session held in writing is on no call, and it cannot be given with phone. The session has to act in the customer's own Stream app: app tenancy with an app of its own, or the deployment's own customer. A session acting in a Stream app shared with other customers (deployment tenancy, or app tenancy falling back to the deployment's app) is refused with a 403, since a call there could be another customer's. The call has to be in the Stream app the session acts in: a call another session runs in another app is refused. The router does not ask Stream whether the call exists, and joining one that does not creates it. The call runs on its own type's audio settings: the built-in agent type turns DTX and noise cancellation off so turn detection hears every word, and the default type has DTX on and noise cancellation on. Voice stopped and started again goes back to this call. Every session on one named call has the call id as its agent_id when none is given, so they share statistics and the agent's Stream Chat user; each keeps its own conversation channel. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	ConnectorBindings *[]SessionConnectorBinding `json:"connector_bindings,omitempty" maxItems:"64" doc:"The connection to use for each of the agent config's connector bindings chosen per session (connection.type session), by its alias. Each must be the verified caller's own connection to the binding's connector: an end user's, or the one a backend names with X-Stream-User-Id, never an anonymous caller's or a guest's. A binding with a fixed connection cannot be given one here, and an alias the config does not declare is refused. A session binding given none here uses the caller's own connection to its connector when exactly one of theirs is connected. Otherwise, with none connected or more than one, a required binding fails the session; an optional one is left out and reported with a connector_unavailable event (no_selection). A fork chooses the same connections again, against the config as it is then and the caller asking for the fork."`
	ConfigId          *string                    `json:"config_id,omitempty" doc:"An agent config to start from. Everything else in this request overrides what the config says, so a caller can reuse a configuration and still change one thing about this call."`
	ContextTruncated  *bool                      `json:"context_truncated,omitempty" doc:"Older history was omitted from the model context."`
	Custom            *map[string]interface{}    `json:"custom,omitempty" doc:"Anything the caller wants to remember about the session, handed back untouched and never read by the router. Sessions can be queried by these, which is what makes them worth writing."`
	Description       *string                    `json:"description,omitempty" doc:"A longer note about the conversation, searched alongside the title."`
	Greeting          *schema.Greeting           `json:"greeting,omitempty" doc:"What the agent opens the call with, over what the config says. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	History           *[]schema.HistoryMessage   `json:"history,omitempty" doc:"The conversation so far, for a backend that keeps its own: a thread in its own Slack app, say, that outlives any one session. Send it when a session closed and the thread goes on: open a new session with the thread's messages here, oldest first, then send the message to answer to the responses endpoint. The model is handed them before the first response, as a resumed conversation's history is. They are recorded nowhere, as turns, transcript or Chat messages, so add incognito to keep nothing at all. Up to 100 messages and 60000 characters of text, the most a session reads back of a conversation the router kept; more is refused rather than cut. Server-side only: a device sending it is refused with a 403, because an assistant message puts words in the agent's mouth." maxItems:"100" serverside:"true"`
	Id                *string                    `json:"id,omitempty" doc:"The id to hold the session by, so a caller can know it before the session exists. It may be any string of up to 64 letters, digits, - and _, such as your own record's id, that nobody has used for a session before. A UUID is held lowercase. Omitted, the router generates a UUIDv7."`
	// LegacyConversationId is the Stream Chat CID a session resumed before v0.6.35, which
	// clients built against an older SDK (the getstream.io Ask panel among them) still send.
	LegacyConversationId *string                 `json:"conversation_id,omitempty" hidden:"true"`
	Incognito            *bool                   `json:"incognito,omitempty" doc:"Hold the conversation and record nothing about it: no session row, no turns, no transcript, and no Stream Chat channel. The session still works exactly as any other while it is running; it simply cannot be found afterwards, which is the point. Forking one is refused, because there is nothing to fork from." default:"false"`
	Instructions         *string                 `json:"instructions,omitempty" doc:"What the agent is told to be for this session alone, in place of its config's instructions: a role given at call time, such as the brief of a customer somebody practises on, without a stored config per brief. Empty or left out, the config's instructions stand. There is no limit but the request body's, as a config's instructions have none. They are held only by the running session: a session carried on in writing after it ended in another process, a fork of a session no longer running and a fork naming a config run on the config's instructions again. Server-side only: a device sending them is refused with a 403, because what the agent is told decides who it is, and a device could make it impersonate a different agent." serverside:"true"`
	Keyterms             *[]string               `json:"keyterms,omitempty" doc:"Business-specific words the transcriber would otherwise get wrong. Up to 100 terms, and providers that cannot be told about vocabulary ignore them."`
	Languages            *[]string               `json:"languages,omitempty" doc:"Language hints, which narrow the candidates in every modality."`
	Llm                  *string                 `json:"llm,omitempty" doc:"A provider/model or a capability shortcut. Omit it and the config decides, or llm-fast when there is no config. These carry no schema default on purpose: a generated client that filled one in would send it, and a caller naming a config would silently lose the model it configured. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	MaxTokens            *int                    `json:"max_tokens,omitempty" doc:"Server-side only: a device sending it is refused with a 403." serverside:"true"`
	MaxToolRounds        *int                    `json:"max_tool_rounds,omitempty" doc:"The reply to a tool result, counted since the user last spoke, that is offered no more tools and made to answer from what it has. Zero is the default of 8; a negative number never withdraws them, for a written conversation that chains many lookups. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Memory               *SessionMemory          `json:"memory,omitempty"`
	MinConfidence        *float64                `json:"min_confidence,omitempty" doc:"How sure the transcriber must be before the agent answers rather than checks what was meant."`
	ModelOverwrites      *schema.ModelOverwrites `json:"model_overwrites,omitempty" doc:"Server-side only: a device sending it is refused with a 403." serverside:"true"`
	FloorControl         *schema.FloorControl    `json:"floor_control,omitempty" doc:"The model that controls the floor in this session, and how long a caller may wait once they stop, over the agent config's. Left out or null, the config's; an empty object is no choice, which the router's default rules; {model: flow-controller} keeps the flow controller whatever that default. A model the session was opened with, named here or the config's then, is its for its life, reopened included; no choice is stored as none, so a reopened session takes its config's choice as it is then, and the router's default after it. Server-side only: a device sending it is refused with a 403, because whether a model rules when the agent answers is the app's to decide." serverside:"true"`
	EndOfTurn            any                     `json:"end_of_turn,omitempty" hidden:"true"` // refused: floor_control's max_wait_ms replaced it
	ResumeHistory        *schema.ResumeHistory   `json:"resume_history,omitempty" doc:"How a conversation this session carries on is handed back to the model, over the agent config's and the app's and organization's policy, field by field: a field given here wins, one left out keeps the next level's. The session keeps what it was opened with, so reopening it after it ended reads the conversation the same way. Server-side only: a device sending it is refused with a 403, because what the model is sent is billed to the app." serverside:"true"`
	Navigating           *bool                   `json:"navigating,omitempty" doc:"The agent placed this call, so let recordings finish and answer their menus." default:"false"`
	Phone                *SessionPhone           `json:"phone,omitempty" doc:"Server-side only: a device sending it is refused with a 403." serverside:"true"`
	ProjectId            *string                 `json:"project_id,omitempty" doc:"What the conversation belongs to. Sent server-side it is also recorded as the \"project\" cost tag, so spend breaks down by project without the caller labelling it twice; a tag spelled out in tags, or the agent config's, wins. A device's groups the session and is no cost tag."`
	ReturnUrl            *string                 `json:"return_url,omitempty" doc:"The app's own page a login or step-up the chat asks for goes back to, as createAuthorization's return_url: the launch page takes the handoff only from a page of its origin, and the browser comes back to it with connection_id and status added to its query. The same rules as createAuthorization's return_url apply, and a URL they refuse is answered with a 400 invalid_request naming the rule (an error frame on the session socket). Absent or empty, those consents go back to the dashboard. It is kept with the session, so a chat carried on after it ended and a fork go back to it too. An end user's device may send it: a consent the chat asks for is only ever for the caller's own connection, shown to the caller alone, and bound to the first browser that hands it off, so the URL only decides where the caller's own consent lands."`
	Search               *string                 `json:"search,omitempty" doc:"The model that the session searches the web with, or none for no search tool. If you do not send it, the session uses the value of the config, or search-fast without a config. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	StartVoice           *bool                   `json:"start_voice,omitempty" doc:"Start voice as the session opens, as startSessionVoice does: the agent joins the call named in call, else agent:<session id>, which joining creates, and returns once it is there. Left out, the conversation is held in writing until voice is started." default:"false"`
	Sts                  *string                 `json:"sts,omitempty" doc:"A speech-to-speech target. Naming one makes the session native once voice is started: the model hears and speaks for itself, so no transcriber, conversation model or voice is opened. Omit it and the config decides. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Stt                  *string                 `json:"stt,omitempty" doc:"Omit it and the config decides, or en-low-latency when there is no config. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Tags                 *map[string]string      `json:"tags,omitempty" doc:"Cost labels, carried onto every request the session makes. Merged with the agent config's tags; where both name a key, this one wins. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Team                 *string                 `json:"team,omitempty" minLength:"1" maxLength:"59" doc:"The team the session's work is counted under, its team spend limits included, as team:<name> is among a token's usage categories: 1 to 59 letters, digits, _ . and -. Left out, the session is counted under the team the caller's token names, else the agent config's team tag. A token naming another team is refused with a 400: the team a token was signed for is not moved. Server-side only: a device sending it is refused with a 403, since its team is the one its token was signed for." serverside:"true"`
	Timezone             *string                 `json:"timezone,omitempty" doc:"The end user's IANA timezone, such as Europe/Amsterdam, which a device knows and the router does not. It sets the zone the agent reads dates in for this session and, for a user the caller may name, is remembered as theirs for the scheduled tasks and sessions that follow. An unknown zone is refused with a 400 invalid_timezone."`
	Title                *string                 `json:"title,omitempty" doc:"What to call the conversation, for a list a person reads, until the router names a persistent one for what was said. Never shown to the model: what a conversation is called is a label on it rather than part of it."`
	ToolTimeoutMs        *int                    `json:"tool_timeout_ms,omitempty" doc:"How long the model waits for the result of a tool the caller or a worker runs, in milliseconds. Zero or omitted is 30 seconds. A tool's own timeout_ms replaces it for that tool, which is how one slow tool, such as one that draws a picture, gets longer without every tool waiting as long."`
	Tools                *[]SessionTool          `json:"tools,omitempty"`
	Tts                  *string                 `json:"tts,omitempty" doc:"Omit it and the config decides, or en-low-latency when there is no config. Server-side only: a device sending it is refused with a 403." serverside:"true"`
	Ui                   *bool                   `json:"ui,omitempty" doc:"Whether the model is told its config's ui_instructions in this session. Left out or true, it is told them after the instructions; false leaves them out, for a client that shows no UI. It is no filter: instructions that teach UI themselves still do, and a UI block the model writes is still split off the reply. Reopening or forking the session keeps it. A device may send it, since it only chooses whether to use what the agent's owner wrote."`
	UserId               *string                 `json:"user_id,omitempty" doc:"The user ID the agent joins the call as. It does not own the session: the caller does, from its auth. A backend opens a session for one of its end users with the query parameter user_id. Server-side only: a device that sends it gets a 403. If you leave it out, the agent config's user ID is used, or vision-agent when the config has none." serverside:"true"`
	UserName             *string                 `json:"user_name,omitempty" doc:"The name the agent joins the call with and writes Chat messages under. Server-side only: a device that sends it gets a 403. If you leave it out, the agent config's user name is used, or Vision Agent when the config has none." serverside:"true"`
	Video                *schema.SessionVideo    `json:"video,omitempty"`
	Voice                *string                 `json:"voice,omitempty" doc:"The voice to speak in: a provider's own voice id, or one of your voices by id or by the name you gave it. Prefix it with custom: to mean only the latter: without the prefix a name that is not one of yours is passed through to the provider's library, and with it a name that is not one of yours is refused. A native session (sts) takes the vendor's own voice name instead, such as marin at OpenAI. Server-side only: a device sending it is refused with a 403." serverside:"true"`
}

func (*CreateSessionRequest) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["max_tokens"].Format = ""
	s.Properties["max_tool_rounds"].Format = ""
	s.Properties["tool_timeout_ms"].Format = ""
	return s
}

// Validate checks POST /v1/agents/sessions's body, including the rules for call.
// It runs after server-side field checks.
func (r *CreateSessionRequest) Validate(ctx context.Context) error {
	return r.Check(ctx, r.validateCall())
}

// Check checks what is wrong with a new session's request: first who sent it (refuseCaller, 403),
// then every field that is wrong, all in one fielderr.Errors answer (400 validation_failed), else a
// timezone nobody knows (400 invalid_timezone), else an invalid floor_control or retired
// end_of_turn (400 invalid_request). extra are field errors found before, listed first: Validate
// passes the rules for call, and the session socket passes none, as it takes no call.
//
// Which fields a device may send is checked before Check runs (serverside.Refuse), so a device is
// refused with 403 before field rules run on fields it may not send.
func (r *CreateSessionRequest) Check(ctx context.Context, extra ...*fielderr.Error) error {
	if err := r.refuseCaller(ctx); err != nil {
		return err
	}
	found := append(fielderr.List(extra...), r.validateFields(ctx)...)
	if len(found) > 0 {
		return found
	}
	if zone := schema.Value(r.Timezone); zone != "" {
		if _, err := scheduling.LoadZone(zone); err != nil {
			return apierr.InvalidTimezone("timezone: " + err.Error())
		}
	}
	if r.EndOfTurn != nil {
		return apierr.ErrEndOfTurn
	}
	if err := r.FloorControl.Validate(); err != nil {
		return apierr.InvalidRequest(err.Error())
	}
	return nil
}

// refuseCaller refuses a new session for who asks for it. A backend may not act for a user id that
// Stream keeps for itself. An anonymous caller may not name a conversation, because nobody checked
// the name it goes by, so the conversation could be somebody else's. A device may name only its
// own memories, and an anonymous caller none.
func (r *CreateSessionRequest) refuseCaller(ctx context.Context) error {
	if failure, refused := reservedid.RefuseActingFor(ctx, createSessionOperation); refused {
		return failure
	}
	if schema.Value(r.LegacyConversationId) != "" && !reqctx.KindFrom(ctx).Verified() {
		return ErrAnonymousConversation
	}
	if named := memoryUserID(r.Memory); named != "" && !reqctx.ServerSideFrom(ctx) {
		if !reqctx.KindFrom(ctx).Verified() {
			return ErrAnonymousMemory
		}
		if named != reqctx.CallerFrom(ctx).UserID {
			return ErrDeviceMemoryUser
		}
	}
	return nil
}

// DropSwiftV071Defaults treats user_id vision-agent and user_name Vision Agent as not sent. The
// Swift SDK v0.7.1 sends both on every new session, and its apps would otherwise get a 403, since
// only a backend may send these fields. A session that names neither gets the same defaults, so a
// backend that sends them sees no change. Remove it once apps on v0.7.1 are gone (KA-60).
func (r *CreateSessionRequest) DropSwiftV071Defaults() {
	if schema.Value(r.UserId) == session.DefaultUserID {
		r.UserId = nil
	}
	if schema.Value(r.UserName) == session.DefaultUserName {
		r.UserName = nil
	}
}

// validateFields lists every field of the request that is wrong.
func (r *CreateSessionRequest) validateFields(ctx context.Context) fielderr.Errors {
	var errs fielderr.Errors
	// The same rules as createAuthorization's, since it is the same attempt that seals it.
	if returnURL := schema.Value(r.ReturnUrl); returnURL != "" {
		if err := returnurl.Check(returnURL); err != nil {
			errs = append(errs, *fielderr.Invalid("return_url", err.Error(), nil))
		}
	}
	if plan := r.Phone; plan != nil && plan.Voicemail != nil &&
		plan.Voicemail.Action == VoicemailActionLeaveMessage && strings.TrimSpace(schema.Value(plan.Voicemail.Message)) == "" {
		errs = append(errs, *fielderr.Invalid("phone.voicemail.message", "is required to leave a message", nil))
	}
	if team := r.Team; team != nil {
		if err := usage.CheckTeam(*team); err != nil {
			errs = append(errs, *fielderr.Invalid(teamField,
				fmt.Sprintf("is not 1 to %d letters, digits, _ . and -", usage.MaxTeamLength), *team))
		} else if signed := routing.AttributionFrom(ctx).Team(); signed != "" && signed != *team {
			errs = append(errs, *fielderr.Invalid(teamField,
				fmt.Sprintf("is not the team %q the token was signed for, which the session is counted under", signed), *team))
		}
	}
	for _, named := range []struct{ field, userID string }{
		{"user_id", schema.Value(r.UserId)},
		{"agent_id", schema.Value(r.AgentId)},
		{"memory.user_id", memoryUserID(r.Memory)},
	} {
		if err := reservedid.Check(named.field, named.userID); err != nil {
			errs = append(errs, *err)
		}
	}
	if r.Memory != nil && r.Memory.Filter != nil {
		for _, label := range slices.Sorted(maps.Keys(*r.Memory.Filter)) {
			if memory.Reserved(label) {
				errs = append(errs, *fielderr.Invalid("memory.filter", "may not name "+label+", which the router writes", nil))
			}
		}
	}
	if err := reservedid.Check("call.id", callAgentID(*r)); err != nil && reservedid.Applies(ctx, createSessionOperation) {
		errs = append(errs, *err)
	}
	return errs
}

// validateCall reports what is wrong with the call in a backend's request. Only POST
// /v1/agents/sessions runs it: the session socket takes no call and answers one with
// errSocketCall.
func (r *CreateSessionRequest) validateCall() *fielderr.Error {
	if r.Call == nil {
		return nil
	}
	var msg string
	switch {
	case r.Phone != nil:
		msg = "cannot be sent with phone: leave call out of a phone session"
	case !schema.Value(r.StartVoice):
		msg = "needs start_voice set to true"
	default:
		return nil
	}
	return fielderr.Invalid("call", msg, nil)
}

// callAgentID is the call id a voice session is keyed under as its agent id, when it names no
// agent id of its own (Spec.KeyedAgentID), and empty otherwise.
func callAgentID(request CreateSessionRequest) string {
	if request.Call == nil || schema.Value(request.AgentId) != "" {
		return ""
	}
	return request.Call.Id
}

// memoryUserID is the user id a session's memory names, empty when it names none.
func memoryUserID(memory *SessionMemory) string {
	if memory == nil {
		return ""
	}
	return schema.Value(memory.UserId)
}

// SessionConnectorBinding is the connection a session uses for one of its config's connector
// bindings. The alias pattern is AgentConnectorBinding's, so a name no binding could have is
// refused before the session looks for it. 64 is the most bindings a config holds
// (AgentConnectorBinding), so the most a session can choose for.
type SessionConnectorBinding struct {
	Name         string `json:"name" pattern:"^[a-z]([a-z0-9_-]{0,61}[a-z0-9-])?$" doc:"The binding's alias in the agent config."`
	ConnectionId string `json:"connection_id" minLength:"1" doc:"The caller's own connection to the binding's connector."`
}

func (*SessionConnectorBinding) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "The connection a session uses for one of its agent config's connector bindings " +
		"chosen per session. Only a reference: the credential stays sealed on the connection."
	s.AdditionalProperties = false
	return s
}

// Session is the Session schema.
type Session struct {
	Agent            *string                  `json:"agent,omitempty" doc:"The name the agent was addressed as. Recorded on the session as well as the config id, so renaming a config does not rewrite what older sessions were opened against."`
	AgentId          string                   `json:"agent_id"`
	CallId           string                   `json:"call_id" doc:"The call the agent is on while voice is started: the session's id unless a call was named. Empty while the conversation is held in writing."`
	CallOutcome      *SessionCallOutcome      `json:"call_outcome,omitempty" doc:"How the call the router placed for this session ended. Read by a backend only."`
	CallType         string                   `json:"call_type"`
	ClosedAt         *time.Time               `json:"closed_at,omitempty" doc:"When the session ended. Absent while it is still running."`
	ConfigId         *string                  `json:"config_id,omitempty" doc:"The agent config the session ran under, empty for one that spelled itself out."`
	ContextTruncated *bool                    `json:"context_truncated,omitempty" doc:"Older history was omitted from the model context."`
	ConversationId   *string                  `json:"conversation_id,omitempty" doc:"The Stream Chat channel the conversation is kept in, typed and spoken. Absent for an incognito session."`
	CreatedAt        time.Time                `json:"created_at"`
	Custom           *map[string]interface{}  `json:"custom,omitempty"`
	Description      *string                  `json:"description,omitempty"`
	EndFault         *schema.SessionEndFault  `json:"end_fault,omitempty" readOnly:"true" doc:"Whose doing end_reason was. Absent while the session is running."`
	EndReason        *schema.SessionEndReason `json:"end_reason,omitempty" readOnly:"true" doc:"Why the session ended. Absent while it is running, and for a session that ended before this was kept."`
	EndStage         *schema.SessionEndStage  `json:"end_stage,omitempty" readOnly:"true" doc:"How far the session had got when it ended. Absent while it is running."`
	ForkedFrom       *string                  `json:"forked_from,omitempty" doc:"The session this one continued from, empty for one opened fresh."`
	Id               string                   `json:"id"`
	Incognito        *bool                    `json:"incognito,omitempty" doc:"Nothing about this session was recorded. It is reported so a caller can see that what they asked for is what they got, but it is never read back from storage: an incognito session has no row to read it from."`
	Instructions     *string                  `json:"instructions,omitempty" doc:"What the agent was told, the session's own or its config's. Read by a backend only: a device is never given it."`
	LastResponseAt   *time.Time               `json:"last_response_at,omitempty" doc:"When the agent last answered. This is what a most-recently-used ordering of conversations reads, since a session renamed long after it ended has not become more recent."`
	Llm              *string                  `json:"llm,omitempty" doc:"The provider and model answering, once routing has picked one."`
	Modality         SessionModality          `json:"modality"`
	Mode             *schema.SessionMode      `json:"mode,omitempty"`
	ModelOverwrites  *schema.ModelOverwrites  `json:"model_overwrites,omitempty"`
	PinnedAt         *time.Time               `json:"pinned_at,omitempty" doc:"When the session was pinned. Absent for one that is not pinned."`
	ProjectId        *string                  `json:"project_id,omitempty"`
	Region           *string                  `json:"region,omitempty" readOnly:"true" doc:"The shard the session is kept in, which answers for its logs. Set on a listed session of a deployment with shards."`
	ReviewNotes      *string                  `json:"review_notes,omitempty" doc:"Why the review scored the conversation as it did. Read by a backend only."`
	ReviewScore      *int                     `json:"review_score,omitempty" doc:"How well the agent handled the conversation, from 1 to 5, written a few seconds after it ended. Read by a backend only."`
	State            SessionState             `json:"state"`
	Sts              *string                  `json:"sts,omitempty" doc:"The provider and model holding a native conversation, once routing has picked one."`
	Stt              *string                  `json:"stt,omitempty" doc:"The provider and model transcribing, once somebody has been heard."`
	Subagent         *string                  `json:"subagent,omitempty" doc:"The provider and model delegated work runs on."`
	Summary          *string                  `json:"summary,omitempty" doc:"What a model made of the conversation, written a few seconds after it ended. A session nobody spoke in has none. Read by a backend only."`
	Team             *string                  `json:"team,omitempty" doc:"The team the session's usage is counted under: the team the caller's token was signed for, else the one the session was opened with, else its agent config's tags: team. Absent for a session counted under none."`
	Text             *bool                    `json:"text,omitempty" doc:"The conversation is held in writing rather than on a call."`
	Title            *string                  `json:"title,omitempty"`
	Tts              *string                  `json:"tts,omitempty" doc:"The provider and model speaking."`
	UserId           string                   `json:"user_id" doc:"The name the agent joined the call as. It is not the owner of the session."`
	Usage            *schema.CallUsage        `json:"usage,omitempty" doc:"What the conversation spent over every model it called, typed and spoken, once it has ended. Read by a backend only."`
	Video            *schema.SessionVideo     `json:"video,omitempty"`
	Voice            *string                  `json:"voice,omitempty" doc:"The voice speaking, in the provider's own terms. It is the provider's default when the session asked for none."`
}

// SessionMemory Who the session's memories are about. Without a user id nothing is recalled or stored, which is the case for a call with nobody identified on it.
type SessionMemory struct {
	AppId  *string            `json:"app_id,omitempty" doc:"Tells apart two deployments that share one memory account. A device may set it or leave it out. It only narrows what is recalled: it does not keep the user's other memories out of reach."`
	Filter *map[string]string `json:"filter,omitempty" doc:"Your own labels, which narrow recall further. A filter never widens recall, because it is applied together with the user id. A device may set it or leave it out, so it does not keep a user's memories apart. To keep memories apart by group, such as workspaces, name a different user id for each group from your backend."`
	UserId *string            `json:"user_id,omitempty" doc:"The user the memories belong to. A backend may name any of its users, and if it sends none the session remembers nothing. A device may send only its own user id: its session always uses the user of its token, and an anonymous caller gets no memory."`
}

func (*SessionMemory) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "Who the session's memories are about. Without a user id nothing is recalled or stored, which is the case for a call with nobody identified on it."
	return s
}

// SessionModality How the user took part: text for a conversation held in writing, voice for a call, and video once the agent has seen the user's video. It only moves up, from text or voice to video.
type SessionModality string

// Defines values for SessionModality.
const (
	SessionModalityText  SessionModality = "text"
	SessionModalityVideo SessionModality = "video"
	SessionModalityVoice SessionModality = "voice"
)

// Valid indicates whether the value is a known member of the SessionModality enum.
func (e SessionModality) Valid() bool {
	switch e {
	case SessionModalityText:
		return true
	case SessionModalityVideo:
		return true
	case SessionModalityVoice:
		return true
	default:
		return false
	}
}

func (SessionModality) Schema(registry huma.Registry) *huma.Schema {
	return schema.NamedEnum(registry, "SessionModality", "How the user took part: text for a conversation held in writing, voice for a call, and video once the agent has seen the user's video. It only moves up, from text or voice to video.", "text", "voice", "video")
}

// SessionCall is an existing Stream call for the agent to join.
type SessionCall struct {
	Type string `json:"type" minLength:"1" doc:"The call type, such as default."`
	Id   string `json:"id" minLength:"1" doc:"The call id."`
}

func (*SessionCall) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "An existing Stream call for the agent to join, by its type and id."
	return s
}

// SessionPhone The number the session acts from, which is what turns transferring on.
type SessionPhone struct {
	Number       string            `json:"number" doc:"One of the customer's own numbers, written as +15551234567."`
	Vendor       *string           `json:"vendor,omitempty" doc:"Who carries an outbound leg."`
	VendorCallId *string           `json:"vendor_call_id,omitempty" doc:"The outbound leg, set for a call the agent placed. Without one the agent has no keypad to press at."`
	Voicemail    *SessionVoicemail `json:"voicemail,omitempty" doc:"What the agent does when an answering machine picks up the call placed. A vendor's verdict needs detect_voicemail on the call placed, on a vendor that reports a machine. A verdict the vendor cannot make counts as a machine while nobody has spoken to the agent. Without any verdict, a call where nobody speaks to the agent for 40 seconds after answering counts as a machine. A fax is hung up on. Absent, the agent talks to a machine as to a person. A speech-to-speech session cannot say a fixed message, so leave_message is refused for one; a session switched to speech-to-speech later hangs up without leaving it."`
}

func (*SessionPhone) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "The number the session acts from, which is what turns transferring on."
	return s
}

// SessionVoicemail is what the agent does when an answering machine picks up.
type SessionVoicemail struct {
	Action  VoicemailAction `json:"action"`
	Message *string         `json:"message,omitempty" maxLength:"1000" doc:"Said word for word once the machine's greeting has ended, or once the call counts as a machine, then the agent hangs up. Required for leave_message, and not only spaces. Ignored for hang_up."`
}

func (*SessionVoicemail) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "What the agent does when an answering machine picks up."
	return s
}

// VoicemailAction is what the agent does on reaching an answering machine.
type VoicemailAction string

const (
	VoicemailActionHangUp       VoicemailAction = "hang_up"
	VoicemailActionLeaveMessage VoicemailAction = "leave_message"
)

func (VoicemailAction) Schema(registry huma.Registry) *huma.Schema {
	return schema.NamedEnum(registry, "VoicemailAction", "hang_up: end the call at once, saying nothing.\n"+
		"leave_message: say message once the greeting has ended or once the call counts as a machine, then hang up.",
		"hang_up", "leave_message")
}

// SessionCallOutcome is how the call the router placed for a session ended.
type SessionCallOutcome struct {
	Outcome         *schema.CallOutcome `json:"outcome,omitempty" doc:"How the call ended. Absent while it is ringing or under way."`
	AnsweredAt      *time.Time          `json:"answered_at,omitempty" doc:"When the person picked up: their phone joined the call."`
	DurationSeconds *int                `json:"duration_seconds,omitempty" doc:"How long they talked, from answered_at to when their phone left, rounded to the nearest second. Absent until it has."`
}

func (*SessionCallOutcome) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "How the call the router placed for a session ended."
	return s
}

// SessionState Whether the agent is still in the call.
type SessionState string

// Defines values for SessionState.
const (
	Ended SessionState = "ended"
	Live  SessionState = "live"
)

// Valid indicates whether the value is a known member of the SessionState enum.
func (e SessionState) Valid() bool {
	switch e {
	case Ended:
		return true
	case Live:
		return true
	default:
		return false
	}
}

func (SessionState) Schema(registry huma.Registry) *huma.Schema {
	return schema.NamedEnum(registry, "SessionState", "Whether the agent is still in the call.", "live", "ended")
}

// SessionTool One of the caller's own functions. The model is offered it by name and description; running it is the caller's business, over the events socket.
type SessionTool struct {
	Approval     *SessionToolApproval `json:"approval,omitempty"`
	Description  string               `json:"description" doc:"What the model is told the tool does, which is the whole of how it decides when to reach for one."`
	DisplayTitle *string              `json:"display_title,omitempty" doc:"What a call is doing, in words for the people in the conversation, such as \"Checking your location\". Shown on the reply's ai_tool_call attachment." maxLength:"80"`
	Executor     *SessionToolExecutor `json:"executor,omitempty" doc:"Who runs it. A client tool runs on a person's device: in a persistent conversation its call is shown as awaiting the device of the person whose command it answers (their user and the command's client_id), with its arguments, which every channel member can read. The caller still answers it over the events socket, once the device has reported. Defaults to server." enum:"server,client"`
	// Interruptible and TimeoutMs are the tool's own, beside the session's.
	Interruptible *bool                   `json:"interruptible,omitempty" doc:"Whether the caller interrupting the agent cancels a call in flight: the events socket is sent tool_cancel for it, and the model answers the new turn without it. Off, the default, the call goes on and its result is told when it comes."`
	Name          string                  `json:"name"`
	Parameters    *map[string]interface{} `json:"parameters,omitempty" doc:"A JSON Schema object describing the arguments."`
	TimeoutMs     *int                    `json:"timeout_ms,omitempty" doc:"How long one call may take before the model is told it failed and tool_cancel is sent, in place of the session's tool_timeout_ms. Zero or omitted takes the session's." minimum:"0" maximum:"1800000"`
}

func (*SessionTool) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["executor"].Extensions = map[string]any{"x-enum-varnames": []any{"SessionToolExecutorServer", "SessionToolExecutorClient"}}
	s.Description = "One of the caller's own functions. The model is offered it by name and description; running it is the caller's business, over the events socket."
	return s
}

// SessionToolExecutor is the SessionToolExecutor schema.
type SessionToolExecutor string

// Defines values for SessionToolExecutor.
const (
	SessionToolExecutorClient SessionToolExecutor = "client"
	SessionToolExecutorServer SessionToolExecutor = "server"
)

// Valid indicates whether the value is a known member of the SessionToolExecutor enum.
func (e SessionToolExecutor) Valid() bool {
	switch e {
	case SessionToolExecutorClient:
		return true
	case SessionToolExecutorServer:
		return true
	default:
		return false
	}
}

// SessionToolApproval Says a person must allow each call before it runs. In a persistent conversation the call's ai_tool_call attachment opens as awaiting_approval, addressed to the person whose command it answers (and, for a client tool, their install), and carries this question for their client to ask. The caller collects the answer and reports it over the events socket with tool_approval: allowed, the call goes on as it would have (awaiting_client for a client tool, running otherwise); declined, it is cancelled. The caller still answers the call with tool_result either way. Every channel member can read the question. On a voice call the router asks instead: it does not send the call, answers the model at once with the title, each {argument} in it filled in from the call, and offers the model confirm_tool_call. A cascade says the question as written; a speech-to-speech model is told to ask it in those words. Only a yes within 15 seconds of the question finishing sends the call, under its own id and with approved true, and the tool's timeout starts then. A no, or silence, declines it, and the call is never sent.
type SessionToolApproval struct {
	AllowTitle     *string `json:"allow_title,omitempty" doc:"The label of the button that allows the call." maxLength:"40"`
	DeclineTitle   *string `json:"decline_title,omitempty" doc:"The label of the button that declines it." maxLength:"40"`
	Message        *string `json:"message,omitempty" doc:"What allowing it shares or does, such as \"Only your city is shared.\"" maxLength:"240"`
	ReasonArgument *string `json:"reason_argument,omitempty" doc:"The argument, a string, in which the model says why it wants this call. Its text (at most 160 characters) is shown as the approval's reason, so it is visible to every channel member even for a server tool." maxLength:"64"`
	Title          string  `json:"title" doc:"The question, such as \"Share your location?\"." maxLength:"80"`
}

func (*SessionToolApproval) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "Says a person must allow each call before it runs. In a persistent conversation the call's ai_tool_call attachment opens as awaiting_approval, addressed to the person whose command it answers (and, for a client tool, their install), and carries this question for their client to ask. The caller collects the answer and reports it over the events socket with tool_approval: allowed, the call goes on as it would have (awaiting_client for a client tool, running otherwise); declined, it is cancelled. The caller still answers the call with tool_result either way. Every channel member can read the question. On a voice call the router asks instead: it does not send the call, answers the model at once with the title, each {argument} in it filled in from the call, and offers the model confirm_tool_call. A cascade says the question as written; a speech-to-speech model is told to ask it in those words. Only a yes within 15 seconds of the question finishing sends the call, under its own id and with approved true, and the tool's timeout starts then. A no, or silence, declines it, and the call is never sent."
	return s
}
