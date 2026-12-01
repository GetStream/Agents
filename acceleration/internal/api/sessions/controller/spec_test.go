package controller

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type SpecSuite struct {
	suite.Suite
}

func TestSpecSuite(t *testing.T) {
	suite.Run(t, new(SpecSuite))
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
		IdentifyAs(&spec, config)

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
		IdentifyAs(&spec, c.identity)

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
