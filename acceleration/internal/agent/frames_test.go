package agent

import (
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// videoEdge is a loopback that also carries what the participants show.
type videoEdge struct {
	*loopbackEdge
	video chan InboundFrame
	close *sync.Once
}

func (e videoEdge) Video() <-chan InboundFrame { return e.video }

func (e videoEdge) Leave() error {
	err := e.loopbackEdge.Leave()
	e.close.Do(func() { close(e.video) })
	return err
}

// showsVideo has the agent joined next on an edge that carries frames, and returns where the
// test sends them.
func (s *AgentSuite) showsVideo() chan InboundFrame {
	video := make(chan InboundFrame, 8)
	s.edgeFactory = func(edge *loopbackEdge) Edge {
		return videoEdge{loopbackEdge: edge, video: video, close: &sync.Once{}}
	}
	return video
}

// shows sends a frame of what participant shows, and waits until the agent holds it.
func (s *AgentSuite) shows(video chan InboundFrame, participant stt.Participant, screen bool, data string) {
	s.showsUntil(video, participant, screen, data, time.Time{})
}

// showsUntil is shows for a frame that expires.
func (s *AgentSuite) showsUntil(video chan InboundFrame, participant stt.Participant, screen bool, data string, expires time.Time) {
	video <- InboundFrame{Participant: participant, ScreenShare: screen, Image: llm.ImagePart{MIME: "image/jpeg", Data: []byte(data)}, Expires: expires}
	s.eventually(func() bool {
		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		return string(s.agent.frames[frameSource{participant: participant.ID, screen: screen}].Image.Data) == data
	}, "the agent never took the frame")
}

// imagesIn are the images a request shows the model, as their bytes.
func imagesIn(request llm.ResponseParams) []string {
	var shown []string
	for _, message := range request.Input {
		for _, part := range message.Parts {
			if part.Image != nil {
				shown = append(shown, string(part.Image.Data))
			}
		}
	}
	return shown
}

// withoutImages is input as it reads with every image taken out of it.
func withoutImages(input []llm.Message) []llm.Message {
	out := append([]llm.Message(nil), input...)
	for i, message := range out {
		if !message.HasImage() {
			continue
		}
		var words []llm.ContentPart
		for _, part := range message.Parts {
			if part.Image == nil && part.Text != "" && part.Text != frameCaptions[false] && part.Text != frameCaptions[true] {
				words = append(words, part)
			}
		}
		out[i].Parts, out[i].Content = nil, llm.TextOf(words)
	}
	return out
}

func (s *AgentSuite) TestACallersTurnShowsTheModelTheLatestFrameOfTheirCamera() {
	s.onFakeClock(func() {
		s.sees = true
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.shows(video, alice, false, "mug on the desk")
		s.shows(video, alice, false, "mug in her hand")
		s.says(alice, "what am I holding?")

		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the caller was never answered")
		request := s.model.requests()[0]
		s.Equal([]string{"mug in her hand"}, imagesIn(request), "the turn shows the frame from as they spoke, not an older one")
		asked := lastFromCaller(harness.WithoutNotes(request.Input))
		s.True(asked.HasImage(), "the frame goes with the caller's words")
		s.Equal("what am I holding?", llm.TextOf(asked.Parts[:1]))
	})
}

func (s *AgentSuite) TestATurnShowsTheSpeakersCameraAndScreenButNotAnotherParticipants() {
	s.onFakeClock(func() {
		s.sees = true
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		bob := stt.Participant{ID: "bob"}
		s.speak(alice)

		s.shows(video, alice, true, "alice's spreadsheet")
		s.shows(video, alice, false, "alice's face")
		s.shows(video, bob, false, "bob's face")
		s.says(alice, "what do you make of this?")

		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the caller was never answered")
		s.Equal([]string{"alice's face", "alice's spreadsheet"}, imagesIn(s.model.requests()[0]))
		var captions []string
		for _, part := range lastFromCaller(s.model.requests()[0].Input).Parts {
			if part.Text == frameCaptions[false] || part.Text == frameCaptions[true] {
				captions = append(captions, part.Text)
			}
		}
		s.Equal([]string{frameCaptions[false], frameCaptions[true]}, captions, "the model is told a camera from a screen")
	})
}

func (s *AgentSuite) TestATurnDoesNotShowACameraTurnedOffSinceItsLastFrame() {
	s.onFakeClock(func() {
		s.sees = true
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.showsUntil(video, alice, false, "alice's face", time.Now().Add(3*time.Second))
		s.showsUntil(video, alice, true, "alice's spreadsheet", time.Now().Add(time.Minute))
		time.Sleep(5 * time.Second)
		s.says(alice, "what do you make of this?")

		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the caller was never answered")
		s.Equal([]string{"alice's spreadsheet"}, imagesIn(s.model.requests()[0]),
			"the camera sent nothing newer once its frame expired, so it was turned off")
	})
}

func (s *AgentSuite) TestAModelThatTakesNoImagesIsShownNoFrames() {
	s.onFakeClock(func() {
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.shows(video, alice, false, "mug in her hand")
		s.says(alice, "what am I holding?")

		s.eventually(func() bool { return countOf[Responded](s.reported()) == 1 }, "the caller was never answered")
		s.Empty(imagesIn(s.model.requests()[0]))
	})
}

func (s *AgentSuite) TestAFrameIsShownWithTheTurnItCameBeforeAlone() {
	s.onFakeClock(func() {
		s.sees = true
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.shows(video, alice, false, "first frame")
		s.says(alice, "what am I holding?")
		s.eventually(func() bool { return countOf[Responded](s.reported()) == 1 }, "the first turn was never answered")
		s.quiet()
		s.says(alice, "thanks")
		s.eventually(func() bool { return countOf[Responded](s.reported()) == 2 }, "the second turn was never answered")
		s.quiet()
		s.shows(video, alice, false, "third frame")
		s.says(alice, "and now?")
		s.eventually(func() bool { return len(s.model.requests()) == 3 }, "the third turn was never answered")

		requests := s.model.requests()
		s.Empty(imagesIn(requests[1]), "a turn with no frame since the last shows none, not the last one again")
		s.Equal([]string{"third frame"}, imagesIn(requests[2]), "earlier frames do not pile up in later requests")
		for i := 1; i < len(requests); i++ {
			s.Equal(requests[0].Instructions, requests[i].Instructions, "request %d", i)
			s.True(startsWith(withoutImages(requests[i-1].Input), requests[i].Input),
				"request %d opens with request %d, but for its frame", i, i-1)
		}
	})
}

func (s *AgentSuite) TestAFrameIsStillSeenByTheReplyAfterATool() {
	s.onFakeClock(func() {
		s.sees = true
		s.ownsTools("order 1042 is a pair of running shoes")
		video := s.showsVideo()
		s.join(true)
		s.model.reply = []string{"Let me check."}
		s.model.then = []string{"Those are the shoes from order 1042."}
		s.asksFor("lookup_order", `{"order":"1042"}`)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.shows(video, alice, false, "running shoes")
		s.says(alice, "are these from order 1042?")

		s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the reply after the tool was never asked")
		s.Equal([]string{"running shoes"}, imagesIn(s.model.requests()[1]))
	})
}

func (s *AgentSuite) TestASpeculativeReplyShowsTheFrame() {
	s.onFakeClock(func() {
		s.sees = true
		s.speculates = true
		video := s.showsVideo()
		s.join(true)
		alice := stt.Participant{ID: "alice"}
		s.speak(alice)

		s.shows(video, alice, false, "mug in her hand")
		s.says(alice, "what am I holding?")

		s.eventually(func() bool { return len(s.edge.heard()) > 0 }, "the speculative reply was never spoken")
		s.Len(s.model.requests(), 1, "the reply started early is the one spoken")
		s.Equal([]string{"mug in her hand"}, imagesIn(s.model.requests()[0]))
		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		s.Empty(s.agent.frames, "the frame went with the turn it was spoken for, not the next")
	})
}

func (s *AgentSuite) TestWhatAParticipantShowedIsForgottenWhenTheyLeave() {
	s.onFakeClock(func() {
		s.sees = true
		video := s.showsVideo()
		s.join(true)
		bob := stt.Participant{ID: "bob", UserID: "bob"}

		s.shows(video, bob, false, "bob's face")
		s.shows(video, bob, true, "bob's screen")
		s.edge.attending <- Attendance{Participant: bob, Joined: false}

		s.eventually(func() bool { return countOf[ParticipantLeft](s.reported()) == 1 }, "bob never left")
		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		s.Empty(s.agent.frames)
	})
}

// A speech-to-speech model is shown the call by its own session, so the turns of a cascaded
// agent must not read the frames out from under it.
