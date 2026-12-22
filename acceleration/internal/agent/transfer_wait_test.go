package agent

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stsrouter"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	salesNumber  = "+15550001111"
	aliceSummary = "Alice needs a refund on order 12."
	warmTransfer = `{"destination":"Sales","summary":"` + aliceSummary + `"}`

	nobodyAnswered = "That did not work: nobody answered the transfer, so you are still on the call with the caller. " +
		"You can try again if the caller wants you to. Tell the caller, in your own words."
	leftTheCall = "you have left the call"

	stillRinging = "That did not work: the phone from your last transfer may still be ringing. " +
		"Wait a minute before you start a new transfer. Tell the caller, in your own words."

	coldTransfer = `{"destination":"Support"}`
)

var (
	alice = stt.Participant{ID: "alice"}
	human = stt.Participant{ID: "human"}
)

// ringsWarm has alice ask for a person, and returns once the transfer the model answers with
// rings at Sales.
func (s *AgentSuite) ringsWarm(arguments string) {
	s.onACall()
	s.offerDestinations(
		Destination{Name: "Sales", Number: salesNumber, Warm: true},
		Destination{Name: "Support", Number: "+15550002222"},
	)
	s.join(true)
	s.model.reply = []string{"One moment."}
	s.model.then = []string{"I am still here."}
	s.asksFor("transfer", arguments)
	s.speak(alice)
	s.says(alice, "I want a person")
	s.eventually(func() bool { return len(s.line.handedOver()) == 1 }, "nobody was dialled")
}

// callsNext has the model's next reply make another call.
func (s *AgentSuite) callsNext(id, arguments string) {
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	s.model.callsOn = len(s.model.asked) + 1
	s.model.calls = []llm.ToolCall{{ID: id, Name: "transfer", Arguments: arguments}}
}

func (s *AgentSuite) inHistory(text string) bool {
	return slices.ContainsFunc(s.history(), func(m llm.Message) bool { return strings.Contains(m.Content, text) })
}

func (s *AgentSuite) TestAWarmTransferNobodyAnswersKeepsTheAgentOnTheCall() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		dialled := time.Now()

		s.Require().Eventually(func() bool { return len(toolsRanIn(s.reported())) == 1 }, 2*time.Minute, 100*time.Millisecond,
			"the transfer never gave up")
		gaveUp := time.Since(dialled)

		s.Equal(nobodyAnswered, toolsRanIn(s.reported())[0].Result)
		s.True(s.inHistory(nobodyAnswered), "the model was not told that nobody answered")
		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller was left in silence")
		s.never(s.left, "the agent left the caller alone")
		s.Empty(transferredIn(s.reported()), "a transfer nobody answered was reported")
		s.False(s.spokenText("Alice needs a refund"), "the summary was said to nobody")

		s.Require().Len(s.line.rang(), 1)
		ring := s.line.rang()[0]
		s.Positive(ring, "the phone was left to ring for as long as the vendor likes")
		// Twilio can ring five seconds longer than it is asked to.
		s.Less(ring+5*time.Second, gaveUp, "somebody could answer after the agent gave up")
	})
}

func (s *AgentSuite) TestAWarmTransferNobodyAnsweredCanBeTriedAgain() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.callsNext("call-2", warmTransfer)
		time.Sleep(arrivalTimeout)
		s.eventually(func() bool { return len(s.line.handedOver()) == 2 }, "the same transfer was not dialled again")

		s.speak(human)

		s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]Transferred{{TurnID: "call-2", To: salesNumber, Summary: aliceSummary}},
			transferredIn(s.reported()))
	})
}

func (s *AgentSuite) TestACallerIsToldWhenTheSecondTryIsNotAnsweredEither() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.model.mu.Lock()
		s.model.replyOn = map[int][]string{2: {"I will try them again."}, 3: {"They are still not answering."}}
		s.model.mu.Unlock()
		s.callsNext("call-2", warmTransfer)
		time.Sleep(arrivalTimeout)
		s.eventually(func() bool { return len(s.line.handedOver()) == 2 }, "the same transfer was not dialled again")

		time.Sleep(arrivalTimeout)

		s.eventually(func() bool { return s.spokenText("They are still not answering.") }, "the caller was left in silence")
		s.False(s.left(), "the agent left the caller alone")
	})
}

func (s *AgentSuite) TestATransferThatCouldNotBeDialledCanBeTriedAgain() {
	for name, warm := range map[string]bool{"warm": true, "cold": false} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.onACall()
				s.line.transferErr = fmt.Errorf("the trunk is down")
				s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: warm})
				s.join(true)
				s.model.reply = []string{"One moment."}
				s.model.then = []string{"That line is down."}
				s.asksFor("transfer", warmTransfer)
				s.speak(alice)
				s.says(alice, "I want a person")
				s.eventually(func() bool { return s.spokenText("That line is down.") }, "the caller was not told")
				s.line.mu.Lock()
				s.line.transferErr = nil
				s.line.mu.Unlock()
				s.callsNext("call-2", warmTransfer)

				s.says(alice, "please try again")

				s.eventually(func() bool { return len(s.line.handedOver()) == 1 }, "the transfer was not dialled again")
			})
		})
	}
}

func (s *AgentSuite) TestACallerWhoSpeaksWhileAWarmTransferRingsIsAnsweredAndTheTransferGoesOn() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		time.Sleep(5 * time.Second)

		s.says(alice, "hello? are you there?")

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller was not answered")
		s.True(s.inHistory(stillRunning), "the model was not told that the transfer is still running")
		s.never(s.left, "the agent left the caller alone")
		s.Empty(transferredIn(s.reported()), "nobody is on the call yet")

		s.speak(human)

		s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Len(transferredIn(s.reported()), 1)
		s.Len(s.line.attempted(), 1)
	})
}

func (s *AgentSuite) TestACallerWhoSpokeWhileAWarmTransferRangIsToldLaterThatNobodyAnswered() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		time.Sleep(5 * time.Second)
		s.says(alice, "hello? are you there?")
		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller was not answered")
		s.model.mu.Lock()
		s.model.then = []string{"Nobody picked up."}
		s.model.mu.Unlock()

		time.Sleep(arrivalTimeout)

		s.eventually(func() bool { return s.spokenText("Nobody picked up.") }, "the caller was never told")
		s.True(s.inHistory(fmt.Sprintf(lateResult, "transfer", "call-1")+"\n"+nobodyAnswered), "the model was not told the result")
		s.Empty(unanswered(s.history()))
		s.False(s.left(), "the agent left the caller alone")
		s.Empty(transferredIn(s.reported()))
	})
}

func (s *AgentSuite) TestASecondTransferWhileAWarmOneRingsIsRefused() {
	for name, arguments := range map[string]string{"warm": warmTransfer, "cold": coldTransfer} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.ringsWarm(warmTransfer)
				s.callsNext("call-2", arguments)

				s.says(alice, "hurry up please")

				ran := s.awaitToolRan()
				s.Equal("call-2", ran.ID)
				s.Equal("That did not work: another transfer is still in progress. Wait for its result before you start a new one. "+
					"Tell the caller, in your own words.", ran.Result)
				s.Equal([]string{salesNumber}, s.line.attempted())
				s.speak(human)
				s.eventually(func() bool { return s.spokenText(aliceSummary) },
					"the refused transfer ended the one that rings")
			})
		})
	}
}

func (s *AgentSuite) TestAWarmTransferBesideAnotherCallInTheSameReplyStillHandsOver() {
	for name, beside := range map[string]llm.ToolCall{
		"a second transfer":              {ID: "call-2", Name: "transfer", Arguments: warmTransfer},
		"a second transfer, id reused":   {ID: "call-1", Name: "transfer", Arguments: warmTransfer},
		"another tool that owes a reply": {ID: "call-2", Name: "press_keypad", Arguments: `{"digits":""}`},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.onACall()
				s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
				s.join(true)
				s.model.reply = []string{"One moment."}
				s.asksFor("transfer", warmTransfer)
				s.model.calls = append(s.model.calls, beside)
				s.speak(alice)
				s.says(alice, "I want a person")
				s.eventually(func() bool { return len(toolsRanIn(s.reported())) == 1 }, "the other call was not answered")

				s.speak(human)

				s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")
				s.eventually(s.left, "the agent stayed on a call it had handed over")
				s.Equal([]string{salesNumber}, s.line.attempted())
			})
		})
	}
}

// Only a reply that waits for the transfer is left out of what the agent still has to do.
func (s *AgentSuite) TestAReplyOwedWhileAWarmTransferRingsKeepsTheAgentBusy() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.agent.mu.Lock()
		s.agent.toolReply, s.agent.pendingTools = true, 0
		s.agent.mu.Unlock()

		s.True(s.agent.Busy())
	})
}

func (s *AgentSuite) TestAWarmTransferRingingAsTheAgentClosesIsNoTransfer() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)

		s.Require().NoError(s.agent.Close())

		s.Empty(transferredIn(s.reported()), "nobody was on the call to transfer to")
		s.Empty(toolsRanIn(s.reported()))
		s.False(s.inHistory(leftTheCall), "the conversation says the caller was transferred")
	})
}

func (s *AgentSuite) TestAnInterruptFromTheAPIDropsAWarmTransferAndKeepsTheAgent() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)

		s.agent.Interrupt()

		result := s.awaitToolRan().Result
		s.NotContains(result, leftTheCall)
		s.NotContains(result, "nobody answered", "the phone was still ringing")
		s.never(s.left, "the agent left the caller alone")
		s.Empty(transferredIn(s.reported()))
	})
}

// asksAgain has alice ask for a person again. It returns why the model's transfer was refused, and
// nothing if it was dialled.
func (s *AgentSuite) asksAgain(id, arguments string) string {
	dialled := len(s.line.attempted())
	s.callsNext(id, arguments)
	s.says(alice, "please try again, "+id)
	var refusal string
	s.eventually(func() bool {
		if len(s.line.attempted()) > dialled {
			return true
		}
		for _, ran := range toolsRanIn(s.reported()) {
			if ran.ID == id {
				refusal = ran.Result
			}
		}
		return refusal != ""
	}, "the model's transfer came to nothing")
	return refusal
}

func (s *AgentSuite) TestNoTransferIsDialledWhileAnInterruptedOneMayStillRing() {
	for name, arguments := range map[string]string{"warm": warmTransfer, "cold": coldTransfer} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.ringsWarm(warmTransfer)
				dialled := time.Now()
				time.Sleep(20 * time.Second)
				s.agent.Interrupt()

				s.Equal(stillRinging, s.asksAgain("call-2", arguments))
				time.Sleep(time.Until(dialled.Add(44 * time.Second)))
				s.Equal(stillRinging, s.asksAgain("call-3", arguments))
				time.Sleep(time.Until(dialled.Add(46 * time.Second)))
				s.Empty(s.asksAgain("call-4", arguments))

				s.Len(s.line.attempted(), 2)
			})
		})
	}
}

func (s *AgentSuite) TestAnInterruptedDialMayStillRing() {
	s.onFakeClock(func() {
		s.onACall()
		dialling := make(chan struct{})
		s.line.dialling = dialling
		s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
		s.join(true)
		s.model.reply = []string{"One moment."}
		s.asksFor("transfer", warmTransfer)
		s.speak(alice)
		s.says(alice, "I want a person")
		<-dialling

		s.agent.Interrupt()

		s.awaitToolRan()
		s.Equal(stillRinging, s.asksAgain("call-2", warmTransfer))
		s.Len(s.line.attempted(), 1)
	})
}

func (s *AgentSuite) TestAnInterruptedSummaryHoldsUpNoOtherTransfer() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.edge.holdSpeech(true)
		s.speak(human)
		s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")

		s.agent.Interrupt()

		s.awaitToolRan()
		s.edge.holdSpeech(false)
		s.Empty(s.asksAgain("call-2", warmTransfer))
	})
}

func (s *AgentSuite) TestAReplyOwedAfterAnInterruptedTransferKeepsTheAgentBusy() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.agent.Interrupt()
		s.awaitToolRan()
		s.agent.mu.Lock()
		s.agent.toolReply, s.agent.pendingTools = true, 1
		s.agent.mu.Unlock()

		s.True(s.agent.Busy(), "a reply owed to another tool was not counted")
	})
}

func (s *AgentSuite) TestAWarmTransferWithNoSummaryLeavesOnlyOnceThePersonIsOn() {
	s.onFakeClock(func() {
		s.ringsWarm(`{"destination":"Sales"}`)
		time.Sleep(10 * time.Second)
		s.False(s.left(), "the agent left before anybody answered")
		s.Empty(transferredIn(s.reported()))
		said := len(s.voice.spoken())

		s.speak(human)

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]Transferred{{TurnID: "call-1", To: salesNumber}}, transferredIn(s.reported()))
		s.Len(s.voice.spoken(), said, "there was no summary to say")
	})
}

func (s *AgentSuite) TestTalkingOverTheSummaryKeepsTheAgentOnTheCall() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.edge.holdSpeech(true)
		s.speak(human)
		s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")

		s.says(alice, "wait, one more thing")

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller was not answered")
		s.edge.holdSpeech(false)
		s.never(s.left, "the agent left while the caller talked to it")
	})
}

func (s *AgentSuite) TestAColdTransferRingsForAsLongAsTheVendorLikes() {
	s.onFakeClock(func() {
		s.ringsWarm(`{"destination":"Support","summary":"` + aliceSummary + `"}`)

		s.eventually(s.left, "the agent waited for somebody to answer a cold transfer")
		s.Equal([]time.Duration{0}, s.line.rang())
		s.Equal([]Transferred{{TurnID: "call-1", To: "+15550002222"}}, transferredIn(s.reported()))
	})
}

// takingBackSTS is a speech-to-speech model that takes its tool calls back when the caller
// speaks, as Gemini does, and refuses an answer to a call it took back.
type takingBackSTS struct {
	*stubSTS

	calls    sync.Mutex
	open     map[string]bool
	prompts  []string
	answers  []string
	refusals int
}

func (s *takingBackSTS) asks(id, name, arguments string) {
	s.calls.Lock()
	s.open[id] = true
	s.calls.Unlock()
	s.emitter.Send(sts.ToolCall{ResponseID: "r1", CallID: id, Name: name, Arguments: arguments})
}

func (s *takingBackSTS) takesBack(id string) {
	s.calls.Lock()
	delete(s.open, id)
	s.calls.Unlock()
	s.emitter.Send(sts.ToolCancel{CallIDs: []string{id}})
}

func (s *takingBackSTS) Answer(id, output string, _ error) error {
	s.calls.Lock()
	defer s.calls.Unlock()
	if !s.open[id] {
		s.refusals++
		return fmt.Errorf("no tool call %q is waiting for an answer", id)
	}
	delete(s.open, id)
	s.answers = append(s.answers, output)
	return nil
}

func (s *takingBackSTS) Prompt(text string) error {
	s.calls.Lock()
	defer s.calls.Unlock()
	s.prompts = append(s.prompts, text)
	return nil
}

func (s *takingBackSTS) told() (prompts, answers []string, refusals int) {
	s.calls.Lock()
	defer s.calls.Unlock()
	return slices.Clone(s.prompts), slices.Clone(s.answers), s.refusals
}

// ringsNative has a native agent's model make a warm transfer, and returns once it rings.
func (s *AgentSuite) ringsNative() *takingBackSTS {
	s.onACall()
	model := &takingBackSTS{stubSTS: newStubSTS(""), open: map[string]bool{}}
	registry := stsrouter.NewRegistry()
	registry.Register("openai", func(routing.Spec) (sts.STS, error) { return model, nil })
	destinations := []Destination{{Name: "Sales", Number: salesNumber, Warm: true}}
	s.joinNative(registry, Options{
		CustomerID: "acme", STSTarget: "openai/gpt-realtime-2", Telephony: s.line, Destinations: destinations,
		Tools: harness.Tools{Tools: []harness.Tool{DestinationTransfer(destinations)}},
	})
	s.speak(alice)
	s.eventually(func() bool {
		_, heard := s.agent.heardSoFar()[alice.ID]
		return heard
	}, "the caller was never heard")
	model.asks("call-1", "transfer", warmTransfer)
	s.eventually(func() bool { return len(s.line.handedOver()) == 1 }, "nobody was dialled")
	return model
}

func (s *AgentSuite) TestANativeModelIsToldThatNobodyAnswered() {
	s.onFakeClock(func() {
		model := s.ringsNative()

		time.Sleep(arrivalTimeout + time.Second)

		_, answers, _ := model.told()
		s.Equal([]string{nobodyAnswered}, answers)
		s.False(s.left(), "the agent left the caller alone")
		s.Empty(transferredIn(s.reported()))
	})
}

func (s *AgentSuite) TestANativeModelThatTookTheTransferBackIsToldLaterThatNobodyAnswered() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		model.takesBack("call-1")
		time.Sleep(5 * time.Second)
		s.False(s.left(), "the caller spoke and the agent left them alone")

		s.edge.holdSpeech(true)
		time.Sleep(arrivalTimeout)
		prompts, _, _ := model.told()
		s.Empty(prompts, "the result was prompted while the agent was still heard")
		s.edge.holdSpeech(false)
		time.Sleep(time.Second)

		prompts, answers, refusals := model.told()
		s.Equal([]string{fmt.Sprintf(lateResult, "transfer", "call-1") + "\n" + nobodyAnswered}, prompts)
		s.Empty(answers)
		s.Zero(refusals, "the model was answered a call it had taken back")
		s.False(s.left(), "the agent left the caller alone")
	})
}

func (s *AgentSuite) TestANativeModelThatTookTheTransferBackStillIntroducesThePerson() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		model.takesBack("call-1")
		time.Sleep(5 * time.Second)

		s.speak(human)
		time.Sleep(time.Second)
		model.emitter.Send(sts.ResponseStarted{ResponseID: "r2", Generation: 2})
		model.emitter.Send(sts.ResponseComplete{ResponseID: "r2", Generation: 2})

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		prompts, _, refusals := model.told()
		s.Require().Len(prompts, 1)
		s.Contains(prompts[0], aliceSummary)
		s.Zero(refusals, "the model was answered a call it had taken back")
		s.Len(transferredIn(s.reported()), 1)
	})
}

func (s *AgentSuite) TestANativeModelThatTakesTheTransferBackDuringTheIntroductionKeepsTheAgent() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		s.speak(human)
		s.eventually(func() bool { prompts, _, _ := model.told(); return len(prompts) == 1 }, "the human was never introduced")

		model.takesBack("call-1")

		s.awaitToolRan()
		model.emitter.Send(sts.ResponseStarted{ResponseID: "r2", Generation: 2})
		model.emitter.Send(sts.ResponseComplete{ResponseID: "r2", Generation: 2})
		s.never(s.left, "the agent left while the caller talked to it")
	})
}

func (s *AgentSuite) TestANativeTransferDroppedAfterTheModelTookItBackIsNotReported() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		model.takesBack("call-1")
		time.Sleep(time.Second)

		s.agent.Interrupt()

		s.awaitToolRan()
		time.Sleep(time.Second)
		prompts, answers, _ := model.told()
		s.Empty(prompts)
		s.Empty(answers)
		s.False(s.left(), "the agent left the caller alone")
	})
}
