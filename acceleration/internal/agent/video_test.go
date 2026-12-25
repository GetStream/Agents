package agent

import (
	"log/slog"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stsrouter"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// seeingSTS is a speech-to-speech model that keeps the frames it is sent, or refuses them as a
// model that takes no images does.
type seeingSTS struct {
	*stubSTS
	blind bool

	mu   sync.Mutex
	seen [][]byte
}

func (s *seeingSTS) SendFrame(frame llm.ImagePart) error {
	if s.blind {
		return sts.ErrNoImages
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, frame.Data)
	return nil
}

func (s *seeingSTS) frames() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.seen...)
}

// filmedEdge is a loopback that also carries what the participants show.
type filmedEdge struct {
	*loopbackEdge
	frames chan InboundFrame
	once   sync.Once
}

func (e *filmedEdge) Video() <-chan InboundFrame { return e.frames }

func (e *filmedEdge) Leave() error {
	e.once.Do(func() { close(e.frames) })
	return e.loopbackEdge.Leave()
}

// shows has a participant's camera show a frame of data.
func (e *filmedEdge) shows(participant stt.Participant, data string) {
	e.frames <- InboundFrame{Participant: participant, Image: llm.ImagePart{MIME: "image/jpeg", Data: []byte(data), Video: true}}
}

// onlooker is somebody in the call besides the caller.
var onlooker = stt.Participant{ID: "onlooker", UserID: "onlooker"}

// joinFilmed joins a speech-to-speech agent with video on, on a call that carries video, over
// a model that takes images unless blind. Like GPT-Live, the model sees only in a session
// opened for video.
func (s *AgentSuite) joinFilmed(blind bool) (*filmedEdge, *seeingSTS) {
	model := &seeingSTS{stubSTS: newStubSTS("")}
	config, err := routing.DefaultConfig()
	s.Require().NoError(err)
	models := stsrouter.NewRegistry()
	models.Register("openai", func(spec routing.Spec) (sts.STS, error) {
		model.blind = blind || !spec.Video
		return model, nil
	})
	conversing, err := stsrouter.New(stsrouter.Options{Config: config[routing.STS], Registry: models, Logger: slog.New(slog.DiscardHandler)})
	s.Require().NoError(err)
	s.T().Cleanup(conversing.Close)

	s.edge = newLoopbackEdge()
	edge := &filmedEdge{loopbackEdge: s.edge, frames: make(chan InboundFrame, 8)}
	s.agent, err = New(Options{CustomerID: "acme", Edge: edge, STS: conversing, STSTarget: "openai/gpt-realtime-2", Video: true})
	s.Require().NoError(err)
	s.events = collect(s.agent)
	s.T().Cleanup(func() { _ = s.agent.Close() })
	s.Require().NoError(s.agent.Join(s.ctx))
	return edge, model
}

func (s *AgentSuite) TestASpeechToSpeechModelSeesWhatTheCallerShows() {
	edge, model := s.joinFilmed(false)

	edge.shows(caller, "the caller's kitchen")
	edge.shows(caller, "the caller's fridge")

	s.Eventually(func() bool { return len(model.frames()) == 2 }, settleFor, time.Millisecond)
	s.Equal([][]byte{[]byte("the caller's kitchen"), []byte("the caller's fridge")}, model.frames())
}

func (s *AgentSuite) TestAModelSeesTheCallersSharedScreenRatherThanTheirCamera() {
	edge, model := s.joinFilmed(false)
	frame := func(screen bool, data string, expires time.Time) InboundFrame {
		return InboundFrame{Participant: caller, ScreenShare: screen, Expires: expires,
			Image: llm.ImagePart{MIME: "image/jpeg", Data: []byte(data), Video: true}}
	}

	edge.frames <- frame(true, "the caller's slides", time.Now().Add(time.Second))
	edge.frames <- frame(false, "the caller's face", time.Now().Add(time.Minute))
	s.Eventually(func() bool { return len(edge.frames) == 0 }, settleFor, time.Millisecond)
	time.Sleep(time.Second)
	edge.frames <- frame(false, "the caller's face again", time.Now().Add(time.Minute))

	s.Eventually(func() bool { return len(model.frames()) == 2 }, settleFor, time.Millisecond)
	s.Equal([][]byte{[]byte("the caller's slides"), []byte("the caller's face again")}, model.frames(),
		"the camera is seen again once the screen's frame expired")
}

func (s *AgentSuite) TestAModelThatHearsTheCallerSeesNobodyElse() {
	edge, model := s.joinFilmed(false)
	s.speak(caller)
	s.Eventually(func() bool { heard, _ := model.hearing(); return heard > 0 }, settleFor, time.Millisecond)

	edge.shows(onlooker, "the onlooker's desk")
	edge.shows(caller, "the caller's kitchen")

	s.Eventually(func() bool { return len(model.frames()) == 1 }, settleFor, time.Millisecond)
	s.Equal([][]byte{[]byte("the caller's kitchen")}, model.frames())
}

func (s *AgentSuite) TestAModelThatTakesNoImagesKeepsTheCallGoing() {
	edge, model := s.joinFilmed(true)

	for range 3 {
		edge.shows(caller, "the caller's kitchen")
	}
	// The agent has taken the last frame, so it has answered the ones before it.
	s.Eventually(func() bool { return len(edge.frames) == 0 }, settleFor, time.Millisecond)
	s.speak(caller)

	s.Eventually(func() bool { heard, _ := model.hearing(); return heard > 0 }, settleFor, time.Millisecond)
	_, closed := model.hearing()
	s.False(closed, "a refused frame must not end the model's session")
	s.Zero(countOf[Error](s.reported()), "a refused frame is no failure of the call")
	s.Zero(countOf[Left](s.reported()))
}
