package session

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/llmtest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
)

// whoModel answers who picked up a placed call: at once, or once released when gated.
type whoModel struct {
	mu       sync.Mutex
	answer   string
	asked    []string
	purposes []string
	gate     chan struct{}
}

func (w *whoModel) create(ctx context.Context, params llm.ResponseParams) (*llm.Stream, error) {
	w.mu.Lock()
	w.asked = append(w.asked, params.Input[0].Content)
	w.purposes = append(w.purposes, params.Purpose)
	gate := w.gate
	w.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	w.mu.Lock()
	answer := w.answer
	w.mu.Unlock()
	script := llmtest.New(llm.StreamOptions{Provider: "stub", Model: "stub-llm"})
	script.OutputText(`{"answer": "` + answer + `"}`)
	script.Done()
	return script.Stream(), nil
}

// gated holds every answer until release is called, which answers answer.
func (w *whoModel) gated() (release func(answer string)) {
	gate := make(chan struct{})
	w.mu.Lock()
	w.gate = gate
	w.mu.Unlock()
	var once sync.Once
	return func(answer string) {
		once.Do(func() {
			w.mu.Lock()
			w.answer = answer
			w.mu.Unlock()
			close(gate)
		})
	}
}

func (w *whoModel) questions() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

const (
	greeting       = "Hi, you have reached the front desk. Nobody can take your call right now, please leave a message after the tone."
	longAnswer     = "Good morning, this is the front desk of the dental clinic, how can I help you today?"
	machineMessage = "Hi, this is the dental clinic calling about your appointment."
)

// shortens sets a bound of the reader for one test.
func (s *SessionSuite) shortens(bound *time.Duration, to time.Duration) {
	was := *bound
	*bound = to
	s.T().Cleanup(func() { *bound = was })
}

// readsWhoPicksUp has a placed call on the customer's own trunk ring a caller, with who as
// what the model says when asked who picked up.
func (s *SessionSuite) readsWhoPicksUp(message, answer string) *Session {
	s.who = &whoModel{answer: answer}
	s.phones = s.telephonyFor(nil)
	s.manages()
	spec := leavesVoicemail(message)
	spec.Phone.Vendor = phone.SIPTrunkVendor
	created := s.rings(spec, caller)
	s.settles(created)
	return created
}

// telephonyFor is a phone service whose only vendor, telnyx, is provider when one is given.
func (s *SessionSuite) telephonyFor(provider phone.Provider) *phone.Service {
	config, err := phone.DefaultConfig()
	s.Require().NoError(err)
	for i := range config.Vendors {
		if config.Vendors[i].Vendor == "telnyx" {
			config.Vendors[i].Credentials = nil
		}
	}
	registry := phone.NewRegistry(config)
	if provider != nil {
		registry.Register("telnyx", func() (phone.Provider, error) { return provider, nil })
	}
	telephony, err := phone.NewService(phone.ServiceOptions{Registry: registry, Logger: slog.New(slog.DiscardHandler)})
	s.Require().NoError(err)
	return telephony
}

// answeredTo reports whether the agent's model was asked to answer text.
func (s *SessionSuite) answeredTo(text string) bool {
	for _, request := range s.model.requests() {
		for _, message := range request.Input {
			if strings.Contains(message.Content+llm.TextOf(message.Parts), text) {
				return true
			}
		}
	}
	return false
}

func (s *SessionSuite) TestAGreetingTheModelCallsAMachineHearsTheMessageOnceItEnds() {
	s.shortens(&greetingQuiet, 4*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")

	s.callerSays(greeting)

	s.endedForVoicemail(created)
	s.Contains(s.saidText(), machineMessage)
	s.Require().Len(s.who.questions(), 1)
	s.Contains(s.who.questions()[0], greeting)
}

func (s *SessionSuite) TestTheMessageWaitsUntilTheMachineHasStoppedTalking() {
	s.shortens(&greetingQuiet, 8*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")

	s.callerSays(greeting)
	s.eventually(func() bool { return len(s.who.questions()) == 1 }, "the model was never asked")
	// The greeting goes on: each new word puts off the message.
	for _, more := range []string{"Or call our main line.", "We are open from nine to five.", "Thank you for calling."} {
		never(s.T(), func() bool { return slices.Contains(s.saidText(), machineMessage) }, 4*testTimeout, 5*time.Millisecond,
			"the message was said while the machine still talked")
		s.callerSays(more)
	}

	s.endedForVoicemail(created)
	s.Contains(s.saidText(), machineMessage)
}

func (s *SessionSuite) TestAMachineIsHungUpOnWithoutWaitingOutItsGreetingWhenThereIsNoMessage() {
	s.shortens(&greetingQuiet, time.Minute)
	created := s.readsWhoPicksUp("", "machine")

	s.callerSays(greeting)

	s.endedForVoicemail(created)
	s.NotContains(s.saidText(), machineMessage)
}

func (s *SessionSuite) TestAShortFirstAnswerIsAPersonWithNoModelAsked() {
	s.shortens(&machineReplyWait, time.Minute)
	s.shortens(&shortWait, 2*testTimeout)
	s.shortens(&machineWait, 4*testTimeout)
	for _, answer := range []string{"Hello?", "Yes?", "Hi, who is this?", "¿Bueno?", "Allô, oui ?"} {
		s.Run(answer, func() {
			created := s.readsWhoPicksUp(machineMessage, "machine")
			s.who.gated()

			s.callerSays(answer)

			s.eventually(func() bool { return s.answeredTo(answer) }, "the agent did not answer at once")
			said := len(s.voice.spoken())
			s.carriesOn(created, said)
			s.Empty(s.who.questions(), "a short answer was put to the model")
		})
	}
}

func (s *SessionSuite) TestTheFirstReplyWaitsForAModelThatAnswersInTime() {
	s.shortens(&machineReplyWait, time.Minute)
	s.readsWhoPicksUp(machineMessage, "human")
	release := s.who.gated()
	s.T().Cleanup(func() { release("human") })

	s.callerSays(longAnswer)
	s.eventually(func() bool { return len(s.who.questions()) == 1 }, "the model was never asked")

	never(s.T(), func() bool { return s.answeredTo(longAnswer) }, 4*testTimeout, 5*time.Millisecond,
		"the agent answered before the model said who picked up")
	release("human")
	s.eventually(func() bool { return s.answeredTo(longAnswer) }, "the agent never answered the person")
}

func (s *SessionSuite) TestASlowVerdictLetsTheFirstReplyGoAndAMachineStillGetsTheMessage() {
	s.shortens(&machineReplyWait, 2*testTimeout)
	s.shortens(&greetingQuiet, 4*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")
	release := s.who.gated()
	s.T().Cleanup(func() { release("machine") })

	s.callerSays(greeting)

	s.eventually(func() bool { return s.answeredTo(greeting) }, "the agent waited on the slow model past the bound")
	s.Require().NotEqual(Ended, created.State())
	release("machine")
	s.endedForVoicemail(created)
	s.Contains(s.saidText(), machineMessage)
}

func (s *SessionSuite) TestAPersonTheModelHearsCarriesOn() {
	s.shortens(&machineWait, 4*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "human")

	s.callerSays(longAnswer)

	s.eventually(func() bool { return s.answeredTo(longAnswer) }, "the agent never answered the person")
	s.carriesOn(created, len(s.voice.spoken()))
}

// A greeting is often taken as meant for the agent: hearing one must not end the check, so
// the bound still finds a machine there.
func (s *SessionSuite) TestAGreetingTheModelCannotTellLeavesTheMessageWhenTheCheckRunsOut() {
	s.shortens(&machineWait, 8*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "unsure")

	s.callerSays(greeting)

	s.endedForVoicemail(created)
	s.Contains(s.saidText(), machineMessage)
}

func (s *SessionSuite) TestTwoAnswersThatCannotTellMakeTheCallerAPerson() {
	s.shortens(&machineWait, 8*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "unsure")

	s.callerSays(longAnswer)
	s.eventually(func() bool { return len(s.who.questions()) == 1 }, "the model was never asked")
	s.callerSays("I said, this is the front desk of the dental clinic, who is calling please?")
	s.eventually(func() bool { return len(s.who.questions()) == 2 }, "the model was not asked again")

	// Past the bound, a check still on would take the caller for a machine.
	never(s.T(), func() bool { return created.EndReason() != "" }, 2*machineWait, 5*time.Millisecond,
		"the caller was taken for a machine")
	s.Contains(s.who.questions()[1], longAnswer, "the second ask did not read the first words too")
}

func (s *SessionSuite) TestACallWhoseVendorReportsWhoPicksUpIsNotRead() {
	s.who = &whoModel{answer: "machine"}
	s.phones = s.telephonyFor(reporting{})
	s.manages()
	spec := leavesVoicemail(machineMessage)
	spec.Phone.Vendor = "telnyx"
	created := s.rings(spec, caller)
	s.settles(created)

	s.callerSays(greeting)

	s.eventually(func() bool { return s.answeredTo(greeting) }, "the agent never answered")
	s.carriesOn(created, len(s.voice.spoken()))
	s.Empty(s.who.questions(), "the router read a call its vendor reports on")
}

// reporting is a vendor that posts who picked up its calls.
type reporting struct{ phone.Provider }

func (reporting) ReadMachine(string, []byte) (phone.MachineReport, error) {
	return phone.MachineReport{}, nil
}

// hearingOf waits for the session to be hearing text from the phone caller. Heard is sent
// only once the reader lets the turn go, so the words as they arrive are what a test can see.
func (s *SessionSuite) hearingOf(events <-chan Event, text string) {
	deadline := time.After(settleFor)
	for {
		select {
		case event := <-events:
			if hearing, ok := event.(agent.Hearing); ok && hearing.Text == text {
				return
			}
		case <-deadline:
			s.FailNow("the session never heard " + text)
		}
	}
}

// A greeting that pauses after its first word settles that word as a turn of its own.
func (s *SessionSuite) TestAShortFirstAnswerTheCallerGoesOnFromIsReadByTheModel() {
	s.shortens(&shortWait, time.Minute)
	s.shortens(&greetingQuiet, 4*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")
	events := s.watches(created)

	s.callerSays("Hola,")
	s.hearingOf(events, "Hola,")
	// The first word settles as a turn of its own before the machine goes on.
	never(s.T(), func() bool { return created.State() == Ended }, 4*testTimeout, 5*time.Millisecond, "the call ended early")
	s.callerSays("no podemos atender su llamada, deje su mensaje después del tono.")

	s.endedForVoicemail(created)
	s.Contains(s.saidText(), machineMessage)
	s.Require().Len(s.who.questions(), 1)
	s.Contains(s.who.questions()[0], "Hola,")
}

func (s *SessionSuite) TestTheEndOfAGreetingCountsFromItsLastWordsNotFromTheVerdict() {
	s.shortens(&machineReplyWait, 2*testTimeout)
	s.shortens(&greetingQuiet, 20*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")
	release := s.who.gated()
	s.T().Cleanup(func() { release("machine") })

	s.callerSays(greeting)
	s.eventually(func() bool { return len(s.who.questions()) == 1 }, "the model was never asked")
	// The machine has been quiet for the whole of greetingQuiet when the model answers.
	never(s.T(), func() bool { return slices.Contains(s.saidText(), machineMessage) }, greetingQuiet, 5*time.Millisecond,
		"the message was said before the model answered")
	release("machine")

	s.Require().Eventually(func() bool { return slices.Contains(s.saidText(), machineMessage) }, 8*testTimeout, 5*time.Millisecond,
		"the greeting was waited out again after the verdict")
	s.endedForVoicemail(created)
}

func (s *SessionSuite) TestTheModelCallThatReadsWhoPickedUpIsNamed() {
	s.shortens(&greetingQuiet, 4*testTimeout)
	created := s.readsWhoPicksUp(machineMessage, "machine")

	s.callerSays(greeting)

	s.endedForVoicemail(created)
	s.Equal([]string{"voicemail"}, s.who.purposes)
}

func (s *SessionSuite) TestAHangUpVerdictCutsTheReplyStillBeingWritten() {
	s.shortens(&machineReplyWait, 2*testTimeout)
	s.gated = newGatedLLM()
	created := s.readsWhoPicksUp("", "machine")
	release := s.who.gated()
	s.T().Cleanup(func() { release("machine") })

	s.callerSays(greeting)
	select {
	case <-s.gated.entered:
	case <-time.After(settleFor):
		s.FailNow("the agent never started its reply")
	}
	release("machine")
	s.endedForVoicemail(created)
	s.gated.answers(1)

	never(s.T(), func() bool {
		for _, text := range s.saidText() {
			if strings.HasPrefix(text, "Answer to") {
				return true
			}
		}
		return false
	}, 8*testTimeout, 5*time.Millisecond, "the reply to the greeting was spoken after the hang-up")
}

// The flow controller rules on a turn seconds after its words were said: the greeting's end
// counts from the words, so a late ruling does not wait the quiet out again.
func (s *SessionSuite) TestTheEndOfAGreetingCountsFromItsWordsNotFromALateRuling() {
	s.shortens(&machineReplyWait, 2*testTimeout)
	s.shortens(&greetingQuiet, 20*testTimeout)
	s.flowGated = newGatedLLM()
	created := s.readsWhoPicksUp(machineMessage, "machine")

	s.callerSays(greeting)
	select {
	case <-s.flowGated.entered:
	case <-time.After(settleFor):
		s.FailNow("the flow controller was never asked")
	}
	never(s.T(), func() bool { return len(s.who.questions()) > 0 }, greetingQuiet, 5*time.Millisecond,
		"the model was asked before the turn was ruled on")
	s.flowGated.answers(1)

	s.Require().Eventually(func() bool { return slices.Contains(s.saidText(), machineMessage) }, 8*testTimeout, 5*time.Millisecond,
		"the greeting was waited out again from the late ruling")
	s.endedForVoicemail(created)
}
