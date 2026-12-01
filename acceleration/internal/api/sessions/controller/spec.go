package controller

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// KeyDeviceAgent gives an end user's device's voice session an agent id nobody chose.
//
// Why: a voice session that names no agent id is keyed under its call id, which is its session
// id, and a device picks that. The agent id is the Chat user the conversation is created by
// and written as, which a device may not choose (errDeviceAgentID). A text session is given a
// fresh one already. One that carries on a conversation is left as it is: opening that
// conversation refuses an agent id other than the one it was kept under.
func KeyDeviceAgent(serverSide bool, spec *session.Spec) {
	if serverSide || spec.Text || spec.AgentID != "" || spec.ConversationID != "" {
		return
	}
	spec.AgentID = session.NewAgentID()
}

// IdentifyAs gives a new session the identity its config sets wherever the request named none.
//
// Why: a device may not name who the agent is (refuseDeviceAgentIdentity), so the app's backend
// names it once on the config. A user_id or user_name at its default counts as naming none:
// clients generated before the schema dropped its defaults (CHA-7262) still send them. A session carrying on a conversation is given no agent id: opening the conversation
// refuses any but the one it was kept under, which the conversation supplies. Nor is an
// incognito session, which keeps no conversation: a message hook hands a message in
// agent:<agent id> to the newest session under that id that keeps none (routeArrivingMessage),
// so one shared agent id would hand any Chat user's message to the newest visitor's session.
// The agent id's Chat user, which a text session writes as, is made with the identity's
// user_name when a new conversation makes it.
func IdentifyAs(spec *session.Spec, identity store.AgentIdentity) {
	ActAs(spec, identity)
	if identity.AgentID != "" && spec.AgentID == "" && spec.ConversationID == "" && !spec.Incognito {
		spec.AgentID, spec.AgentIDName = identity.AgentID, identity.UserName
	}
}

// ActAs gives a session the user its config's identity sets wherever it named none
// (IdentifyAs). A session carried on from its row or forked is rebuilt from the config as it is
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
