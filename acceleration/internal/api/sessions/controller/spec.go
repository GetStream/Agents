package controller

import (
	"context"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// SpecOf turns a request into what the session package needs, over whatever config it
// named. The customer comes from the trusted header rather than the body: a caller naming
// its own would be billing somebody else.
//
// The request wins wherever it says anything, so a caller can reuse a configuration and
// still change one thing about this call. A field the request omits is one the config
// decides, and a field neither mentions falls to the session defaults.
func SpecOf(request payload.CreateSessionRequest, appID string, config *store.AgentConfig) session.Spec {
	var spec session.Spec
	if config != nil {
		spec = session.FromConfig(*config)
	}
	spec.ID = schema.Value(request.Id)
	spec.CustomerID = appID
	// A phone call is a call from the start. Anything else is held in writing until voice
	// is started, which start_voice does as the session opens.
	spec.Text = !schema.Value(request.StartVoice) && request.Phone == nil
	if request.Call != nil {
		spec.CallType, spec.CallID = request.Call.Type, request.Call.Id
	}
	// Over the config's team tag: the backend opening it knows which team the work is for.
	if request.Team != nil {
		spec.Team = *request.Team
	}
	// The conversation is kept in Stream Chat unless it is incognito, which Normalize turns
	// off, so any Chat client can read it back, typed and spoken.
	spec.PersistConversation = true
	spec.ConversationID = schema.Value(request.LegacyConversationId)
	for _, said := range schema.Value(request.History) {
		spec.History = append(spec.History, conversation.HistoryLine{
			Role: string(said.Role), Text: said.Text, Name: schema.Value(said.Name), At: schema.Value(said.CreatedAt),
		})
	}

	spec.Incognito = schema.Value(request.Incognito)
	if schema.Value(request.Instructions) != "" {
		spec.Instructions = *request.Instructions
	}
	spec.NoUI = request.Ui != nil && !*request.Ui
	spec.Title = schema.Override(spec.Title, request.Title)
	spec.Description = schema.Override(spec.Description, request.Description)
	if request.Custom != nil {
		spec.Custom = *request.Custom
	}
	spec.ResumeHistory = agentconfig.ResumeHistoryOr(spec.ResumeHistory, request.ResumeHistory)
	spec.FloorControl = agentconfig.FloorControlOr(spec.FloorControl, request.FloorControl)
	if request.ModelOverwrites != nil {
		spec.ModelOverwrites = ModelOverwritesOf(*request.ModelOverwrites)
	}

	spec.Timezone = strings.TrimSpace(schema.Value(request.Timezone))
	spec.UserID = schema.Override(spec.UserID, request.UserId)
	spec.UserName = schema.Override(spec.UserName, request.UserName)
	spec.AgentID = schema.Override(spec.AgentID, request.AgentId)
	if config != nil {
		identifyAs(&spec, config.Identity)
	}
	if request.Greeting != nil {
		var mode string
		spec.Greeting, mode = agentconfig.GreetingOf(request.Greeting)
		spec.VaryGreeting = mode == store.GreetingVariation
	}
	spec.Navigating = schema.Override(spec.Navigating, request.Navigating)
	spec.LLMTarget = schema.Override(spec.LLMTarget, request.Llm)
	spec.STTTarget = schema.Override(spec.STTTarget, request.Stt)
	spec.TTSTarget = schema.Override(spec.TTSTarget, request.Tts)
	spec.STSTarget = schema.Override(spec.STSTarget, request.Sts)
	spec.SearchTarget = schema.Override(spec.SearchTarget, request.Search)
	spec.Voice = schema.Override(spec.Voice, request.Voice)
	spec.MaxTokens = schema.Override(spec.MaxTokens, request.MaxTokens)
	spec.ToolTimeoutMs = schema.Override(spec.ToolTimeoutMs, request.ToolTimeoutMs)
	spec.MaxToolRounds = schema.Override(spec.MaxToolRounds, request.MaxToolRounds)
	spec.Backchannel = schema.Override(spec.Backchannel, request.Backchannel)
	spec.MinConfidence = schema.Override(spec.MinConfidence, request.MinConfidence)

	if request.Languages != nil {
		spec.LanguageHints = *request.Languages
	}
	if request.Keyterms != nil {
		spec.Keyterms = *request.Keyterms
	}
	for _, chosen := range schema.Value(request.ConnectorBindings) {
		spec.ConnectorSelections = append(spec.ConnectorSelections,
			session.ConnectorSelection{Name: chosen.Name, ConnectionID: chosen.ConnectionId})
	}
	spec.ReturnURL = schema.Value(request.ReturnUrl)
	// Cost labels are merged rather than replaced: a config labels which agent the spend
	// belongs to and a call labels which conversation, and both are worth billing on.
	if request.Tags != nil {
		if spec.Tags == nil {
			spec.Tags = routing.Tags{}
		}
		for key, tag := range *request.Tags {
			spec.Tags[key] = tag
		}
	}
	if request.Memory != nil {
		spec.Memory = session.MemorySpec{
			UserID: schema.Value(request.Memory.UserId),
			AppID:  schema.Value(request.Memory.AppId),
		}
		if request.Memory.Filter != nil {
			spec.Memory.Filter = *request.Memory.Filter
		}
	}
	if request.Phone != nil {
		spec.Phone = &session.PhoneSpec{
			Number:       request.Phone.Number,
			Vendor:       schema.Value(request.Phone.Vendor),
			VendorCallID: schema.Value(request.Phone.VendorCallId),
		}
		if plan := request.Phone.Voicemail; plan != nil {
			spec.Voicemail = &session.VoicemailPlan{}
			if plan.Action == payload.VoicemailActionLeaveMessage {
				spec.Voicemail.Message = schema.Value(plan.Message)
			}
		}
	}
	if request.Video != nil {
		spec.VideoSource = schema.Override(spec.VideoSource, request.Video.Source)
		spec.VideoMaxFrames = schema.Override(spec.VideoMaxFrames, request.Video.MaxFrames)
	}
	if request.Tools != nil {
		for _, tool := range *request.Tools {
			spec.Tools = append(spec.Tools, ToolOf(tool))
		}
	}
	return spec
}

// KeyDeviceMemory keeps the memories of an end user's device's session under the user its token
// names. A device that sends memory gets its own memory whether or not it names its own user id,
// and is refused for any other id. An anonymous caller's name is a claim nobody checked, so its
// session remembers nothing, and it is refused when it names a memory user id. A backend's
// session keeps the user id the backend sent.
func KeyDeviceMemory(ctx context.Context, request payload.CreateSessionRequest, spec *session.Spec) (apierr.APIError, bool) {
	if request.Memory == nil || reqctx.ServerSideFrom(ctx) {
		return apierr.APIError{}, false
	}
	named := schema.Value(request.Memory.UserId)
	if !reqctx.KindFrom(ctx).Verified() {
		if named != "" {
			return payload.ErrAnonymousMemory, true
		}
		return apierr.APIError{}, false
	}
	caller := reqctx.CallerFrom(ctx).UserID
	if named != "" && named != caller {
		return payload.ErrDeviceMemoryUser, true
	}
	spec.Memory.UserID = caller
	return apierr.APIError{}, false
}

// KeyDeviceAgent gives an end user's device's voice session an agent id nobody chose.
//
// Why: a voice session that names no agent id is keyed under its call id, which is its session
// id, and a device picks that. The agent id is the Chat user the conversation is created by
// and written as, so only a backend may send agent_id. A text session is given a
// fresh one already. One that carries on a conversation is left as it is: opening that
// conversation refuses an agent id other than the one it was kept under.
func KeyDeviceAgent(serverSide bool, spec *session.Spec) {
	if serverSide || spec.Text || spec.AgentID != "" || spec.ConversationID != "" {
		return
	}
	spec.AgentID = session.NewAgentID()
}

// identifyAs gives a new session the identity its config sets wherever the request named none.
//
// Why: only a backend may name who the agent is (user_id, user_name and agent_id are server-side
// only), so the app's backend names it once on the config for its devices' sessions. A user_id or user_name at its default counts as naming none:
// clients generated before the schema dropped its defaults (CHA-7262) still send them. A session carrying on a conversation is given no agent id: opening the conversation
// refuses any but the one it was kept under, which the conversation supplies. Nor is an
// incognito session, which keeps no conversation: a message hook hands a message in
// agent:<agent id> to the newest session under that id that keeps none (routeArrivingMessage),
// so one shared agent id would hand any Chat user's message to the newest visitor's session.
// The agent id's Chat user, which a text session writes as, is made with the identity's
// user_name when a new conversation makes it.
func identifyAs(spec *session.Spec, identity store.AgentIdentity) {
	ActAs(spec, identity)
	if identity.AgentID != "" && spec.AgentID == "" && spec.ConversationID == "" && !spec.Incognito {
		spec.AgentID, spec.AgentIDName = identity.AgentID, identity.UserName
	}
}

// ActAs gives a session the user its config's identity sets wherever it named none
// (identifyAs). A session carried on from its row or forked is rebuilt from the config as it is
// now, and its row keeps no agent user, so it takes the config's too.
func ActAs(spec *session.Spec, identity store.AgentIdentity) {
	if identity.UserID != "" && (spec.UserID == "" || spec.UserID == session.DefaultUserID) {
		spec.UserID = identity.UserID
	}
	if identity.UserName != "" && (spec.UserName == "" || spec.UserName == session.DefaultUserName) {
		spec.UserName = identity.UserName
	}
}

// ToolOf is one of the caller's tools as the session offers it.
func ToolOf(tool payload.SessionTool) harness.Tool {
	declared := harness.Tool{
		Name: tool.Name, Description: tool.Description, DisplayTitle: schema.Value(tool.DisplayTitle),
		Interruptible: schema.Value(tool.Interruptible), Timeout: time.Duration(schema.Value(tool.TimeoutMs)) * time.Millisecond,
	}
	if tool.Parameters != nil {
		declared.Parameters = *tool.Parameters
	}
	if tool.Executor != nil && *tool.Executor == payload.SessionToolExecutorClient {
		declared.Client = true
	}
	if approval := tool.Approval; approval != nil && approval.Title != "" {
		declared.Approval = &harness.ToolApproval{
			Title: approval.Title, Message: schema.Value(approval.Message), ReasonArgument: schema.Value(approval.ReasonArgument),
			AllowTitle: schema.Value(approval.AllowTitle), DeclineTitle: schema.Value(approval.DeclineTitle),
		}
	}
	return declared
}

// ModelOverwritesOf reads what the caller asked to change about the models. The name is
// longer than it wants to be because overwritesOf already means the per-provider option
// blocks a router config carries, which are a different thing entirely.
func ModelOverwritesOf(sent schema.ModelOverwrites) store.ModelOverwrites {
	return store.ModelOverwrites{
		LLM: schema.Value(sent.Llm), STT: schema.Value(sent.Stt), TTS: schema.Value(sent.Tts),
		STS: schema.Value(sent.Sts), Search: schema.Value(sent.Search),
		Thinking:        string(schema.Value(sent.Thinking)),
		Temperature:     sent.Temperature,
		MaxOutputTokens: sent.MaxOutputTokens,
		Verbosity:       string(schema.Value(sent.Verbosity)),
	}
}
