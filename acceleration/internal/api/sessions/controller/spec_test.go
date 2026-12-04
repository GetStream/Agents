package controller

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type SpecSuite struct {
	suite.Suite
}

func TestSpecSuite(t *testing.T) {
	suite.Run(t, new(SpecSuite))
}

// A field read into the wrong place, or not at all, would open the session as something its caller did not ask for.
func (s *SpecSuite) TestEveryFieldOfTheRequestReachesTheSession() {
	said := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	s.Equal(session.Spec{
		ID: "id", CustomerID: "app", CallType: "default", CallID: "call", Team: "sales", PersistConversation: true,
		ConversationID: "agent:held", Incognito: true, Instructions: "be brief", NoUI: true, Title: "title", Description: "about",
		History:       []conversation.HistoryLine{{Role: "user", Text: "hello", Name: "Ann", At: said}},
		Custom:        map[string]any{"order": "42"},
		ResumeHistory: store.ResumeHistory{MaxMessages: 3}, FloorControl: store.FloorControl{Model: "flow-controller"},
		ModelOverwrites: store.ModelOverwrites{LLM: "over/llm"}, Timezone: "Europe/Amsterdam",
		UserID: "user", UserName: "Name", AgentID: "agent", Greeting: "Hi", VaryGreeting: true, Navigating: true,
		LLMTarget: "llm", STTTarget: "stt", TTSTarget: "tts", STSTarget: "sts", SearchTarget: "search", Voice: "voice",
		MaxTokens: 11, ToolTimeoutMs: 12, MaxToolRounds: 13, Backchannel: true, MinConfidence: 0.5,
		LanguageHints: []string{"nl"}, Keyterms: []string{"Stream"},
		ConnectorSelections: []session.ConnectorSelection{{Name: "crm", ConnectionID: "connection"}},
		ReturnURL:           "https://example.com/back", Tags: routing.Tags{"cost": "x"},
		Memory:      session.MemorySpec{UserID: "remembered", AppID: "deployment", Filter: map[string]string{"k": "v"}},
		Phone:       &session.PhoneSpec{Number: "+1", Vendor: "telnyx", VendorCallID: "leg"},
		Voicemail:   &session.VoicemailPlan{Message: "call back"},
		VideoSource: "camera", VideoMaxFrames: 2,
		Tools: []harness.Tool{{Name: "lookup"}},
	}, SpecOf(payload.CreateSessionRequest{
		Id: new("id"), Call: &payload.SessionCall{Type: "default", Id: "call"}, StartVoice: new(true), Team: new("sales"),
		LegacyConversationId: new("agent:held"), Incognito: new(true), Instructions: new("be brief"), Ui: new(false),
		Title: new("title"), Description: new("about"),
		History:       &[]schema.HistoryMessage{{Role: "user", Text: "hello", Name: new("Ann"), CreatedAt: &said}},
		Custom:        &map[string]any{"order": "42"},
		ResumeHistory: &schema.ResumeHistory{MaxMessages: new(3)}, FloorControl: &schema.FloorControl{Model: new("flow-controller")},
		ModelOverwrites: &schema.ModelOverwrites{Llm: new("over/llm")}, Timezone: new(" Europe/Amsterdam "),
		UserId: new("user"), UserName: new("Name"), AgentId: new("agent"), Navigating: new(true),
		Greeting: &schema.Greeting{Text: "Hi", Mode: new(schema.GreetingMode(store.GreetingVariation))},
		Llm:      new("llm"), Stt: new("stt"), Tts: new("tts"), Sts: new("sts"), Search: new("search"), Voice: new("voice"),
		MaxTokens: new(11), ToolTimeoutMs: new(12), MaxToolRounds: new(13), Backchannel: new(true), MinConfidence: new(0.5),
		Languages: &[]string{"nl"}, Keyterms: &[]string{"Stream"},
		ConnectorBindings: &[]payload.SessionConnectorBinding{{Name: "crm", ConnectionId: "connection"}},
		ReturnUrl:         new("https://example.com/back"), Tags: &map[string]string{"cost": "x"},
		Memory: &payload.SessionMemory{UserId: new("remembered"), AppId: new("deployment"), Filter: &map[string]string{"k": "v"}},
		Phone: &payload.SessionPhone{Number: "+1", Vendor: new("telnyx"), VendorCallId: new("leg"), Voicemail: &payload.SessionVoicemail{
			Action: payload.VoicemailActionLeaveMessage, Message: new("call back"),
		}},
		Video: &schema.SessionVideo{Source: new("camera"), MaxFrames: new(2)},
		Tools: &[]payload.SessionTool{{Name: "lookup"}},
	}, "app", nil))
}

// A field the request leaves out is the config's, so writing an empty one over it would lose what the config says.
func (s *SpecSuite) TestARequestThatSaysNothingLeavesTheConfigAsItIs() {
	config := store.AgentConfig{
		CustomerID: "another app", ID: "cfg_1", Name: "docs", Instructions: "be brief", Greeting: "Hi", Keyterms: []string{"Stream"},
		Tags: map[string]string{"cost": "x"}, Models: store.AgentModels{LLM: "llm", STT: "stt", TTS: "tts", STS: "sts", Search: "search", Voice: "voice"},
		Identity: store.AgentIdentity{AgentID: "support", UserID: "support-bot", UserName: "Support"},
	}

	want := session.FromConfig(config)
	want.CustomerID, want.Text, want.PersistConversation = "app", true, true
	want.AgentID, want.AgentIDName, want.UserID, want.UserName = "support", "Support", "support-bot", "Support"
	s.Equal(want, SpecOf(payload.CreateSessionRequest{Instructions: new(""), Ui: new(true)}, "app", &config))
}

// A cost label dropped from either side would leave that spend out of the bill it belongs to.
func (s *SpecSuite) TestTheTagsOfARequestAreAddedToTheConfigs() {
	config := store.AgentConfig{Tags: map[string]string{"agent": "docs", "cost": "x"}}

	s.Equal(routing.Tags{"agent": "docs", "cost": "y", "call": "c"},
		SpecOf(payload.CreateSessionRequest{Tags: &map[string]string{"cost": "y", "call": "c"}}, "app", &config).Tags)
}

// A phone call held in writing would be a call on which nobody speaks.
func (s *SpecSuite) TestAPhoneSessionSpeaksFromTheStart() {
	s.False(SpecOf(payload.CreateSessionRequest{Phone: &payload.SessionPhone{Number: "+1"}}, "app", nil).Text)
	s.False(SpecOf(payload.CreateSessionRequest{StartVoice: new(true)}, "app", nil).Text)
	s.True(SpecOf(payload.CreateSessionRequest{StartVoice: new(false)}, "app", nil).Text)
}

// A plan to hang up that kept its message would have it spoken to an answering machine.
func (s *SpecSuite) TestAVoicemailPlanToHangUpHasNoMessage() {
	spec := SpecOf(payload.CreateSessionRequest{Phone: &payload.SessionPhone{Voicemail: &payload.SessionVoicemail{
		Action: payload.VoicemailActionHangUp, Message: new("call back"),
	}}}, "app", nil)

	s.Equal(&session.VoicemailPlan{}, spec.Voicemail)
}

// A config's identity fills in only what the request left to it.
func (s *SpecSuite) TestASessionTakesTheConfigsIdentityWhereTheRequestNamedNone() {
	config := store.AgentIdentity{AgentID: "support", UserID: "support-bot", UserName: "Support"}
	for name, c := range map[string]struct {
		asked, want session.Spec
	}{
		"nothing named": {
			asked: session.Spec{},
			want:  session.Spec{AgentID: "support", AgentIDName: "Support", UserID: "support-bot", UserName: "Support"},
		},
		"the defaults named": {
			asked: session.Spec{UserID: session.DefaultUserID, UserName: session.DefaultUserName},
			want:  session.Spec{AgentID: "support", AgentIDName: "Support", UserID: "support-bot", UserName: "Support"},
		},
		"its own named": {
			asked: session.Spec{AgentID: "own", UserID: "alice", UserName: "Own"},
			want:  session.Spec{AgentID: "own", UserID: "alice", UserName: "Own"},
		},
		"carrying on a conversation": {
			asked: session.Spec{ConversationID: "agent:held"},
			want:  session.Spec{ConversationID: "agent:held", UserID: "support-bot", UserName: "Support"},
		},
		"incognito": {
			asked: session.Spec{Incognito: true},
			want:  session.Spec{Incognito: true, UserID: "support-bot", UserName: "Support"},
		},
	} {
		spec := c.asked
		identifyAs(&spec, config)

		s.Equal(c.want, spec, name)
	}
}

// Each field of the identity stands alone: one the config leaves empty leaves the session as it was.
func (s *SpecSuite) TestAConfigsIdentityFieldLeftEmptyNamesNothing() {
	for name, c := range map[string]struct {
		identity store.AgentIdentity
		want     session.Spec
	}{
		"none":         {want: session.Spec{UserID: session.DefaultUserID, UserName: session.DefaultUserName}},
		"agent id":     {identity: store.AgentIdentity{AgentID: "support"}, want: session.Spec{AgentID: "support", UserID: session.DefaultUserID, UserName: session.DefaultUserName}},
		"user id":      {identity: store.AgentIdentity{UserID: "support-bot"}, want: session.Spec{UserID: "support-bot", UserName: session.DefaultUserName}},
		"display name": {identity: store.AgentIdentity{UserName: "Support"}, want: session.Spec{UserID: session.DefaultUserID, UserName: "Support"}},
	} {
		spec := session.Spec{UserID: session.DefaultUserID, UserName: session.DefaultUserName}
		identifyAs(&spec, c.identity)

		s.Equal(c.want, spec, name)
	}
}

// An agent id overwritten here would replace the one the config's identity gave a device's voice session.
func (s *SpecSuite) TestADevicesVoiceSessionKeepsAnAgentIDItAlreadyHas() {
	spec := session.Spec{ID: "bob", AgentID: "support"}
	KeyDeviceAgent(false, &spec)

	s.Equal("support", spec.AgentID)
}

// A missing check here would key a device's voice session under its call id, which the device chose.
func (s *SpecSuite) TestOnlyADevicesVoiceSessionIsGivenAnAgentID() {
	device, backend := session.Spec{ID: "bob"}, session.Spec{ID: "bob"}
	KeyDeviceAgent(false, &device)
	KeyDeviceAgent(true, &backend)

	s.NotEmpty(device.AgentID)
	s.NotEqual("bob", device.AgentID)
	s.Empty(backend.AgentID)
}

// A field written to the wrong place would change what the model is offered, or what the user is asked to approve.
func (s *SpecSuite) TestEveryFieldOfADeclaredToolReachesTheSession() {
	s.Equal(harness.Tool{
		Name: "share", Description: "Share a place", DisplayTitle: "Sharing", Interruptible: true, Client: true,
		Timeout: 1500 * time.Millisecond, Parameters: map[string]any{"type": "object"},
		Approval: &harness.ToolApproval{
			Title: "Share it?", Message: "Only the city.", ReasonArgument: "purpose", AllowTitle: "Yes", DeclineTitle: "No",
		},
	}, ToolOf(payload.SessionTool{
		Name: "share", Description: "Share a place", DisplayTitle: new("Sharing"), Interruptible: new(true),
		Executor: new(payload.SessionToolExecutorClient), TimeoutMs: new(1500),
		Parameters: &map[string]any{"type": "object"},
		Approval: &payload.SessionToolApproval{
			Title: "Share it?", Message: new("Only the city."), ReasonArgument: new("purpose"),
			AllowTitle: new("Yes"), DeclineTitle: new("No"),
		},
	}))
}

// A missing check would fail on a nil pointer, run a backend's tool on the device, or ask an approval with no question.
func (s *SpecSuite) TestAToolSaysNothingItsCallerLeftOut() {
	s.Equal(harness.Tool{Name: "lookup"}, ToolOf(payload.SessionTool{Name: "lookup"}))
	s.Equal(harness.Tool{Name: "lookup"}, ToolOf(payload.SessionTool{
		Name: "lookup", Executor: new(payload.SessionToolExecutorServer),
		Approval: &payload.SessionToolApproval{Message: new("No title")},
	}))
}

// An overwrite read into the wrong field would run the session on a model the caller did not name for it.
func (s *SpecSuite) TestEveryModelOverwriteIsReadIntoItsOwnField() {
	s.Equal(store.ModelOverwrites{
		LLM: "l/l", STT: "s/s", TTS: "t/t", STS: "ss/ss", Search: "se/se", Thinking: "high", Verbosity: "low",
		Temperature: new(0.2), MaxOutputTokens: new(64),
	}, ModelOverwritesOf(schema.ModelOverwrites{
		Llm: new("l/l"), Stt: new("s/s"), Tts: new("t/t"), Sts: new("ss/ss"), Search: new("se/se"),
		Thinking: new(schema.ModelOverwritesThinkingHigh), Verbosity: new(schema.ModelOverwritesVerbosityLow),
		Temperature: new(0.2), MaxOutputTokens: new(64),
	}))
}

// An overwrite left out would fail on a nil pointer.
func (s *SpecSuite) TestAModelOverwriteLeftOutIsEmpty() {
	s.Equal(store.ModelOverwrites{}, ModelOverwritesOf(schema.ModelOverwrites{}))
}

// device is an end user's device of kind, going by userID.
func device(kind auth.Kind, userID string) context.Context {
	return routing.WithCaller(reqctx.WithKind(context.Background(), kind), routing.Caller{UserID: userID})
}

// memoryOf is the memory a session asked for with memory gets for the caller in ctx, or the refusal.
func (s *SpecSuite) memoryOf(ctx context.Context, memory *payload.SessionMemory) (session.MemorySpec, apierr.APIError, bool) {
	request := payload.CreateSessionRequest{Memory: memory}
	spec := SpecOf(request, "app", nil)
	failure, refused := KeyDeviceMemory(ctx, request, &spec)
	return spec.Memory, failure, refused
}

// A device's memory is its own whether it names itself or nobody, and what else it sends about memory is kept.
func (s *SpecSuite) TestADeviceRemembersUnderTheUserOfItsToken() {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest} {
		for _, sent := range []*payload.SessionMemory{
			{}, {UserId: new("alice")}, {UserId: new("")}, {AppId: new("web"), Filter: &map[string]string{"team": "a"}},
		} {
			memory, _, refused := s.memoryOf(device(kind, "alice"), sent)

			s.False(refused, kind)
			s.Equal(session.MemorySpec{UserID: "alice", AppID: schema.Value(sent.AppId), Filter: schema.Value(sent.Filter)},
				memory, kind)
		}
	}
}

// A device that asks for no memory gets none, since a session that remembers bills the memory store.
func (s *SpecSuite) TestADeviceThatSendsNoMemoryRemembersNothing() {
	memory, _, refused := s.memoryOf(device(auth.KindAuthenticated, "alice"), nil)

	s.False(refused)
	s.Zero(memory)
}

func (s *SpecSuite) TestADeviceMayNotNameAnotherUsersMemories() {
	for _, kind := range []auth.Kind{auth.KindAuthenticated, auth.KindGuest} {
		_, failure, refused := s.memoryOf(device(kind, "alice"), &payload.SessionMemory{UserId: new("bob")})

		s.True(refused, kind)
		s.Equal(payload.ErrDeviceMemoryUser, failure, kind)
	}
}

// An anonymous caller's name is a claim nobody checked, so memories kept under it could be anybody's.
func (s *SpecSuite) TestAnAnonymousCallerRemembersNothing() {
	memory, _, refused := s.memoryOf(device(auth.KindAnonymous, "bob"), &payload.SessionMemory{})

	s.False(refused)
	s.Empty(memory.UserID)
}

func (s *SpecSuite) TestAnAnonymousCallerNamingAMemoryUserIsRefused() {
	_, failure, refused := s.memoryOf(device(auth.KindAnonymous, "bob"), &payload.SessionMemory{UserId: new("bob")})

	s.True(refused)
	s.Equal(payload.ErrAnonymousMemory, failure)
}

// A backend names whose memories a session reads, and acting for a user does not change that.
func (s *SpecSuite) TestABackendRemembersUnderTheUserItNames() {
	backend := reqctx.WithServerSide(context.Background(), true)
	actingForAlice := routing.WithCaller(backend, routing.Caller{UserID: "alice", ServerSide: true})

	for name, ctx := range map[string]context.Context{"for itself": backend, "for alice": actingForAlice} {
		named, _, refused := s.memoryOf(ctx, &payload.SessionMemory{UserId: new("bob")})
		s.False(refused, name)
		s.Equal("bob", named.UserID, name)

		unnamed, _, refused := s.memoryOf(ctx, &payload.SessionMemory{})
		s.False(refused, name)
		s.Empty(unnamed.UserID, name)
	}
}
