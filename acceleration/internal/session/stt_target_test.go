package session

import (
	"errors"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
)

// madeUpSTT is an stt that names no model or shortcut of the manager's deployment.
const madeUpSTT = "live-chat-stt"

// voiceOn is a voice session on a call whose transcriber is stt.
func voiceOn(stt string) Spec {
	return Spec{Origin: OriginBackend, CallID: "call-1", CustomerID: "acme",
		LLMTarget: "en-low-latency", STTTarget: stt, TTSTarget: "en-low-latency"}
}

func (s *SessionSuite) TestAVoiceSessionWhoseTranscriberDoesNotExistIsRefusedBeforeItJoinsItsCall() {
	s.manages()

	_, err := s.manager.Create(s.ctx, voiceOn(madeUpSTT))

	_, unknown := errors.AsType[*agent.UnknownSTTError](err)
	s.True(unknown, "%v", err)
	s.ErrorIs(err, routing.ErrRequest, "the caller's to change")
	s.Empty(s.edges, "no call was joined")
}

func (s *SessionSuite) TestAModelOverwriteOntoATranscriberThatDoesNotExistIsRefused() {
	s.manages()
	spec := voiceOn("en-low-latency")
	spec.ModelOverwrites = store.ModelOverwrites{STT: madeUpSTT}

	_, err := s.manager.Create(s.ctx, spec)

	_, unknown := errors.AsType[*agent.UnknownSTTError](err)
	s.True(unknown, "%v", err)
	s.Empty(s.edges)
}

func (s *SessionSuite) TestASessionThatOpensNoTranscriberMayNameOneThatDoesNotExist() {
	// On 2a89643a0 both sessions started, and they still do, since neither opens a transcriber.
	s.speech = func() (sts.STS, error) { return &openSpeech{emitter: sts.NewEmitter(sts.EmitterBuffer)}, nil }
	s.manages()
	written := Spec{Origin: OriginBackend, Text: true, CustomerID: "acme", LLMTarget: "en-low-latency",
		STTTarget: madeUpSTT}
	native := voiceOn(madeUpSTT)
	native.STSTarget = "en-low-latency"

	for name, spec := range map[string]Spec{"written": written, "native": native} {
		created, err := s.manager.Create(s.ctx, spec)
		s.Require().NoError(err, name)
		s.Require().NoError(created.Close(), name)
	}
}

func (s *SessionSuite) TestAVoiceSessionThatSetsNoSTTIsRefusedBeforeItJoinsWhenTheDeploymentHasNoDefault() {
	s.hearsNoDefault = true
	s.manages()

	_, err := s.manager.Create(s.ctx, voiceOn(""))

	unknown, ok := errors.AsType[*routing.UnknownTargetError](err)
	s.Require().True(ok, "%v", err)
	s.Equal(defaultSTTTarget, unknown.Target)
	s.Empty(s.edges, "no call was joined")
}
