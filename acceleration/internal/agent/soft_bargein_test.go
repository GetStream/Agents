package agent

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sttrouter"
)

type pausableTestEdge struct {
	*loopbackEdge
	paused  atomic.Bool
	resumes atomic.Int32
	drops   atomic.Int32
}

func (p *pausableTestEdge) PauseSpeech()  { p.paused.Store(true) }
func (p *pausableTestEdge) ResumeSpeech() { p.paused.Store(false); p.resumes.Add(1) }
func (p *pausableTestEdge) DropSpeech() {
	p.paused.Store(false)
	p.drops.Add(1)
	p.loopbackEdge.DropSpeech()
}

func (s *AgentSuite) startSoftBargeInReply(line1, words string, wordsGate <-chan struct{}) *pausableTestEdge {
	var edge *pausableTestEdge
	s.edgeFactory = func(base *loopbackEdge) Edge {
		edge = &pausableTestEdge{loopbackEdge: base}
		return edge
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			_, _ = w.Write([]byte(floorInfo))
		case "/v1/agents":
			_, _ = w.Write([]byte(`{"agent":"a"}`))
		case "/v1/decide":
			body, _ := io.ReadAll(r.Body)
			speaking := bytes.Contains(body, []byte(`"speaking":true`))
			dec := endsAtOnce
			if speaking {
				dec = line1
			}
			_, _ = w.Write([]byte(dec + "\n"))
			if r.URL.Query().Get("transcript") == "true" {
				if fl, ok := w.(http.Flusher); ok {
					fl.Flush()
				}
				if speaking && wordsGate != nil {
					<-wordsGate
				}
				_, _ = fmt.Fprintf(w, `{"transcript":{"text":%q,"language":"English"},"transcript_ms":2}`+"\n", words)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	s.T().Cleanup(srv.Close)

	client := audiofloor.New(srv.URL, audiofloor.Opus, nil)
	s.floor, s.floorMode = client, audiofloor.Act
	s.hearingWith = func(hearing *sttrouter.Options) {
		sttrouter.RegisterAudioFloor(hearing.Registry, client)
		hearing.Config = routing.ModalityConfig{
			Providers: []routing.ProviderConfig{{
				Provider: audiofloor.ProviderName, Model: audiofloor.DefaultModel, Languages: []string{"en"}, Realtime: true,
			}},
			Aliases: map[string]routing.Alias{"en-low-latency": {Languages: []string{"en"}, RequireRealtime: true}},
		}
	}
	s.T().Cleanup(func() { s.hearingWith = nil })
	s.join(true)

	edge.holdSpeech(true)
	said := s.sayQuietly("Here is the full weather forecast for Lisbon tomorrow.")
	s.synthesises(said.TurnID)
	s.replyWentOut()
	return edge
}

func (s *AgentSuite) TestSoftBargeInPausesOnOnsetAndResumesOnContinue() {
	wordsGate := make(chan struct{})
	defer close(wordsGate)
	const line1 = `{"answer":"continue","answer_probability":0.96,"options":[{"name":"stop","p":0.02},{"name":"shorten","p":0.02},{"name":"continue","p":0.96},{"name":"ignore","p":0}],"ruling":{"disposition":"ignore","floor":"continue"}}`
	edge := s.startSoftBargeInReply(line1, "uh huh", wordsGate)

	line := &callerLine{s: s, participant: stt.Participant{ID: "alice"}}
	line.say(240, false)
	line.say(40, true)
	s.eventually(func() bool { return edge.paused.Load() }, "playout did not mute on onset")

	// Line-1 Continue resumes playout before line-2 words unblock.
	line.say(360, true)
	s.eventually(func() bool { return !edge.paused.Load() && edge.resumes.Load() > 0 }, "playout did not resume on line-1 continue")
	s.Zero(edge.drops.Load())
	s.Zero(countOf[Interrupted](s.reported()))
}

func (s *AgentSuite) TestSoftBargeInStaysMutedOnStopAndDropsCleanly() {
	wordsGate := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(wordsGate)
		}
	}()
	const line1 = `{"answer":"stop","answer_probability":0.96,"options":[{"name":"stop","p":0.96},{"name":"shorten","p":0.02},{"name":"continue","p":0.02},{"name":"ignore","p":0}],"ruling":{"disposition":"respond","floor":"stop"}}`
	edge := s.startSoftBargeInReply(line1, "Actually stop right there.", wordsGate)

	line := &callerLine{s: s, participant: stt.Participant{ID: "alice"}}
	line.say(240, false)
	line.say(400, true)
	s.eventually(func() bool { return edge.paused.Load() }, "playout did not mute on onset")
	s.never(func() bool { return !edge.paused.Load() }, "playout must stay muted while Stop awaits words")

	released = true
	close(wordsGate)
	s.eventually(func() bool { return edge.drops.Load() > 0 && countOf[Interrupted](s.reported()) == 1 }, "confirmed Stop did not drop")
	s.False(edge.paused.Load())
	s.Zero(edge.resumes.Load())
}

func (s *AgentSuite) TestSoftBargeInShortenWatchdogAndClose() {
	s.onFakeClock(func() {
		var edge *pausableTestEdge
		s.edgeFactory = func(base *loopbackEdge) Edge {
			edge = &pausableTestEdge{loopbackEdge: base}
			return edge
		}
		s.actsOnChorusASR()
		s.join(true)

		caller := stt.Participant{ID: "alice"}
		s.model.reply = nil
		s.speak(caller)
		s.eventually(s.agent.actsOnChorusASR, "chorus-asr never heard caller")
		s.says(caller, "what's the weather in Lisbon")
		s.eventually(func() bool { return countOf[Responding](s.reported()) == 1 && len(s.model.requests()) == 1 }, "reply never started")
		turn := s.model.requests()[0].ID
		s.heardSomeOf(turn)
		s.replyWentOut()

		edge.holdSpeech(true)
		pauseAsker{s.agent}.PausePlayout()
		s.Require().True(edge.paused.Load())
		pauseAsker{s.agent}.Overheard(caller, audiofloor.Ruled{
			Check: audiofloor.Check{Ruling: harness.Decided{Disposition: harness.Respond, Floor: harness.Stop}}, Words: "uh huh", AudioMs: 400, WordsMs: 20,
		})
		s.False(edge.paused.Load())

		pauseAsker{s.agent}.PausePlayout()
		s.Require().True(edge.paused.Load())
		pauseAsker{s.agent}.Overheard(caller, audiofloor.Ruled{
			Check: audiofloor.Check{Ruling: harness.Decided{Disposition: harness.Respond, Floor: harness.Shorten}}, Words: "just Porto", AudioMs: 500, WordsMs: 20,
		})
		s.False(edge.paused.Load())
		time.Sleep(shortenTail + 10*time.Millisecond)
		s.eventually(func() bool { return s.agent.abandonedTurn(turn) }, "shortened reply must abandon after shortenTail")

		// Watchdog auto-resumes after maxPlayoutPause without advancing spokenMs; Close cancels timer cleanly.
		said := s.sayQuietly("A long forecast awaiting decision.")
		edge.holdSpeech(true)
		s.synthesises(said.TurnID)
		s.replyWentOut()
		s.agent.mu.Lock()
		u := s.agent.heard[said.TurnID]
		s.agent.mu.Unlock()
		s.Require().NotNil(u)
		u.publishedUs.Store(5_000_000)

		pauseAsker{s.agent}.PausePlayout()
		s.agent.mu.Lock()
		heardAtPause := s.agent.cutShortLocked(said.TurnID, time.Now()).heardMs
		s.agent.mu.Unlock()
		time.Sleep(maxPlayoutPause / 2)
		s.True(edge.paused.Load())
		s.agent.mu.Lock()
		s.InDelta(heardAtPause, s.agent.cutShortLocked(said.TurnID, time.Now()).heardMs, 1.0)
		s.agent.mu.Unlock()
		time.Sleep(maxPlayoutPause/2 + 20*time.Millisecond)
		s.eventually(func() bool { return !edge.paused.Load() }, "watchdog did not auto-resume")
		time.Sleep(200 * time.Millisecond)
		s.agent.mu.Lock()
		s.InDelta(heardAtPause+200.0, s.agent.cutShortLocked(said.TurnID, time.Now()).heardMs, 30.0)
		s.agent.mu.Unlock()

		// Reused timer re-arms and auto-resumes on a second pause after an earlier timeout.
		pauseAsker{s.agent}.PausePlayout()
		s.Require().True(edge.paused.Load())
		time.Sleep(maxPlayoutPause + 20*time.Millisecond)
		s.eventually(func() bool { return !edge.paused.Load() }, "reused watchdog did not auto-resume")

		pauseAsker{s.agent}.PausePlayout()
		s.Require().True(edge.paused.Load())
		s.Require().NoError(s.agent.Close())
		s.False(edge.paused.Load())
		s.agent.mu.Lock()
		s.Nil(s.agent.playoutPauseTimer)
		s.Empty(s.agent.playoutPausedTurn)
		s.True(s.agent.playoutPausedFrom.IsZero())
		s.agent.mu.Unlock()
	})
}

func (s *AgentSuite) TestSoftBargeInPauseResumeZeroAlloc() {
	var edge *pausableTestEdge
	s.edgeFactory = func(base *loopbackEdge) Edge {
		edge = &pausableTestEdge{loopbackEdge: base}
		return edge
	}
	s.actsOnChorusASR()
	s.join(true)
	s.speak(stt.Participant{ID: "alice"})
	s.eventually(s.agent.actsOnChorusASR, "chorus-asr never heard caller")

	edge.holdSpeech(true)
	said := s.sayQuietly("Here is a steady reply for allocation checks.")
	s.synthesises(said.TurnID)
	s.replyWentOut()

	// Warm up lazily initialized watchdog timer once per Agent lifetime.
	pauseAsker{s.agent}.PausePlayout()
	s.Require().True(edge.paused.Load())
	pauseAsker{s.agent}.ResumePlayout()
	s.Require().False(edge.paused.Load())

	s.Zero(testing.AllocsPerRun(50, func() {
		pauseAsker{s.agent}.PausePlayout()
		pauseAsker{s.agent}.ResumePlayout()
	}))

	s.agent.mu.Lock()
	pausedTurn := s.agent.playoutPausedTurn
	pausedFrom := s.agent.playoutPausedFrom
	s.agent.mu.Unlock()
	s.Empty(pausedTurn)
	s.True(pausedFrom.IsZero())
}
