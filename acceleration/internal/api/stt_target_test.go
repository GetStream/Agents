//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// madeUpSTT is an stt that no model and no shortcut of the suite's deployment has.
const madeUpSTT = "live-chat-stt"

// sttDoesNotExist is what a field that set madeUpSTT is told.
const sttDoesNotExist = `the target "` + madeUpSTT + `" does not exist`

// configSTTDoesNotExist is what a config_id or an agent whose config holds madeUpSTT is told.
const configSTTDoesNotExist = `the stt model "` + madeUpSTT + `" of the agent config does not exist: change stt in the agent config`

// unknownSTT is the answer to a request whose stt, set at the field at, does not exist.
func unknownSTT(at, message string) ErrorDetail {
	return ErrorDetail{
		Type: ErrorTypeInvalidRequest, Code: errcode.ValidationFailed, DocURL: errcode.DocURL(errcode.ValidationFailed),
		Message:         "validation failed: " + message + " (body." + at + ")",
		ExceptionFields: map[string]string{at: message},
	}
}

// storedVoiceConfig stores a voice config with stt as it is, as one saved before the stt was checked.
func (s *RouterSuite) storedVoiceConfig(name, stt string) store.AgentConfig {
	config := store.AgentConfig{CustomerID: s.customerID(), Name: name, Mode: store.AgentModeVoice,
		Models: store.AgentModels{STT: stt}}
	s.Require().NoError(s.store.AgentConfigs.Insert(context.Background(), &config))
	return config
}

// sessionRows counts the session rows and the call rows with the session id.
func (s *RouterSuite) sessionRows(id string) (sessions, calls int) {
	ctx := context.Background()
	sessions, err := s.store.ShardDB().NewSelect().Model((*store.AgentSession)(nil)).Where("id = ?", id).Count(ctx)
	s.Require().NoError(err)
	calls, err = s.store.ShardDB().NewSelect().Model((*store.Call)(nil)).Where("session_id = ?", id).Count(ctx)
	s.Require().NoError(err)
	return sessions, calls
}

// STTTargetSuite holds the tests of an stt that does not exist that need a deployment with a
// speech-to-speech model.
type STTTargetSuite struct {
	RouterSuite
}

func TestSTTTargetSuite(t *testing.T) {
	runSuite(t, new(STTTargetSuite))
}

func (s *STTTargetSuite) SetupSuite() {
	s.speechToSpeech = true
	s.RouterSuite.SetupSuite()
}

func (s *STTTargetSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *STTTargetSuite) TestASessionThatOpensNoTranscriberMayNameOneThatDoesNotExist() {
	// On 2a89643a0 these sessions started, and they still do, since a session in writing and one on
	// a speech-to-speech model open no transcriber.
	config := s.storedVoiceConfig("support", madeUpSTT)

	written := s.serverClient.createSession(CreateSessionRequest{ConfigId: &config.ID})
	sent := s.serverClient.createSession(CreateSessionRequest{Stt: pointerTo(madeUpSTT)})
	native := s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true),
		Sts: pointerTo("sts-fast"), Stt: pointerTo(madeUpSTT)})

	s.Equal(SessionModeText, value(written.Mode))
	s.Equal(SessionModeText, value(sent.Mode))
	s.Equal(SessionModeNative, value(native.Mode))
}

func (s *STTTargetSuite) TestMovingACallOffSpeechToSpeechOntoATranscriberThatDoesNotExistIsRefused() {
	// On 2a89643a0 the move was taken, and the cascade it started never heard the caller.
	opened := s.serverClient.createSession(CreateSessionRequest{StartVoice: pointerTo(true), Sts: pointerTo("sts-fast")})

	status, refused := s.serverClient.failureDetail(http.MethodPatch, "/v1/agents/sessions/"+opened.Id,
		UpdateSessionRequest{Sts: pointerTo(""), Llm: pointerTo("stub/stub-model"), Tts: pointerTo("stub/stub-model"),
			Stt: pointerTo(madeUpSTT)})

	s.Equal(http.StatusBadRequest, status)
	s.Equal(unknownSTT("stt", sttDoesNotExist), refused)
	s.Equal(SessionModeNative, value(s.serverClient.getSession(opened.Id).Mode), "the session stays on its speech-to-speech model")
}
