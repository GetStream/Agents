package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

const (
	introduced  = "The caller has been introduced and transferred, and you have left the call."
	transferred = "The caller has been transferred and you have left the call."
	personLeft  = "That did not work: the person you transferred the caller to joined and then left, so you are still on " +
		"the call with the caller. You can try again if the caller wants you to. Tell the caller, in your own words."

	blankSummary = `{"destination":"Sales","summary":" "}`
)

// introduces has a person answer a warm transfer. It returns the turn of the introduction once the
// voice has the text and has sent no sound.
func (s *AgentSuite) introduces() string {
	s.ringsWarm(warmTransfer)
	s.silencesVoice(true)
	s.speak(human)
	return s.awaitsIntroduction()
}

// silencesVoice has the voice take text and send no sound, until it is called with false.
func (s *AgentSuite) silencesVoice(silent bool) {
	s.voice.mu.Lock()
	defer s.voice.mu.Unlock()
	s.voice.silent = silent
}

func (s *AgentSuite) awaitsIntroduction() string {
	s.eventually(func() bool { return s.spokenText(aliceSummary) }, "the human was never introduced")
	said := s.voice.spoken()
	return said[len(said)-1].ID
}

// finishesSaying has the voice send the rest of a turn.
func (s *AgentSuite) finishesSaying(turnID string) {
	s.synthesises(turnID)
	s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Characters: int64(len(aliceSummary)), AudioDurationMs: 10})
}

// interruptsIntroduction has the API interrupt the introduction, and the voice report that it stopped.
func (s *AgentSuite) interruptsIntroduction(turnID string) {
	s.agent.Interrupt()
	s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true})
}

// overhears gives the agent a chorus-asr ruling on what a participant has said while still talking.
func (s *AgentSuite) overhears(participant stt.Participant, words string, floor harness.Floor) {
	s.agent.setPausesAsked(participant.ID, true)
	pauseAsker{s.agent}.Overheard(participant, audiofloor.Ruled{
		Check: audiofloor.Check{Ruling: harness.Decided{Disposition: harness.Wait, Floor: floor}},
		Words: words, Utterance: 1, Began: time.Now(),
	})
}

func (s *AgentSuite) rulesOnTheFloor(ruling string) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	s.flow.reply = []string{ruling}
}

// Each row is one way the router lets speech stop the agent.
func (s *AgentSuite) TestSpeechDoesNotCutAnIntroduction() {
	for name, talks := range map[string]func(){
		"settled, a greeting": func() { s.says(human, "Hello, this is Anna") },
		"settled, the caller": func() { s.says(alice, "wait, one more thing") },
		"settled, a word":     func() { s.says(human, "Hello?") },
		"settled, a question, shortens": func() {
			s.rulesOnTheFloor(`{"disposition":"respond","floor":"shorten"}`)
			s.says(human, "who is calling please?")
		},
		"talking, a name": func() {
			s.rulesOnTheFloor(`{"disposition":"wait","floor":"stop"}`)
			s.mutters(human, "Bob Miller from sales")
		},
		"talking, chorus-asr":                 func() { s.overhears(human, "hi there, how can I", harness.Stop) },
		"talking, chorus-asr, the caller":     func() { s.overhears(alice, "no wait, is that", harness.Stop) },
		"shortened, chorus-asr":               func() { s.overhears(human, "this is", harness.Shorten) },
		"shortened, chorus-asr, the caller":   func() { s.overhears(alice, "and also my", harness.Shorten) },
		"settled, chorus-asr hears the human": func() { s.agent.setPausesAsked(human.ID, true); s.says(human, "Sales, good morning") },
	} {
		for moment, someWentOut := range map[string]bool{"before the first frame": false, "in the middle": true} {
			s.Run(name+", "+moment, func() {
				s.onFakeClock(func() {
					turnID := s.introduces()
					asked := len(s.model.requests())
					if someWentOut {
						s.heardSomeOf(turnID)
					}

					talks()

					time.Sleep(3 * time.Second)
					s.Zero(s.voice.interrupted(), "the voice was told to stop")
					s.Zero(countOf[Interrupted](s.reported()))
					s.Zero(countOf[OverlapDecided](s.reported()), "somebody was given a floor that nobody can take")
					s.False(slices.ContainsFunc(s.reported(), func(event Event) bool {
						decided, ok := event.(Decided)
						return ok && strings.HasPrefix(decided.TurnID, overlapPrefix)
					}), "the model was asked about a floor that nobody can take")
					s.False(s.left(), "the agent left before the introduction ended")
					s.finishesSaying(turnID)
					s.eventually(s.left, "the agent stayed on a call it had handed over")
					s.Equal([]string{introduced}, resultsOf(s.reported()))
					s.Len(s.model.requests(), asked, "the agent began a reply that its own leaving cuts")
				})
			})
		}
	}
}

func (s *AgentSuite) TestSpeechDoesNotPauseAnIntroduction() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.heardSomeOf(turnID)

		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		s.False(s.agent.canSoftPauseLocked(turnID))
	})
}

func (s *AgentSuite) TestARulingFromBeforeTheIntroductionDoesNotCutIt() {
	for _, cause := range []string{causeSettled, causeTalking, causeUnheard, causeShortened} {
		s.Run(cause, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()

				s.agent.perform(Action{Kind: ActInterrupt, Participant: alice, Interruption: interruption{cause: cause}})

				s.Zero(s.voice.interrupted())
				s.finishesSaying(turnID)
				s.eventually(s.left, "the agent stayed on a call it had handed over")
				s.Equal([]string{introduced}, resultsOf(s.reported()))
			})
		})
	}
}

func (s *AgentSuite) TestWordsSaidOverAnIntroductionThatIsCutAreAnswered() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		asked := len(s.model.requests())
		s.agent.converse.keepAside(human.ID, "close the door please")
		s.says(human, "Hello, this is Anna")
		time.Sleep(time.Second)
		s.says(alice, "hi Anna, thanks for helping")
		time.Sleep(time.Second)
		s.Len(s.model.requests(), asked, "the agent began a reply over its introduction")

		s.interruptsIntroduction(turnID)

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
		time.Sleep(time.Minute)
		s.Len(s.model.requests(), asked+1)
		var read []string
		for _, message := range s.model.requests()[asked].Input {
			read = append(read, message.Content)
		}
		said := strings.Join(read, "\n")
		for _, words := range []string{"Hello, this is Anna", "hi Anna, thanks for helping", introductionCut} {
			s.Equal(1, strings.Count(said, words), "the model did not read once: "+words)
		}
		s.Equal("close the door please", s.agent.converse.takeAside(human.ID), "the next reply to her does not see the aside")
	})
}

// joins has a person answer, and returns how long the introduction took to begin.
func (s *AgentSuite) joins(greets func()) time.Duration {
	s.ringsWarm(warmTransfer)
	joined := time.Now()
	s.speak(human)
	greets()
	for !s.spokenText(aliceSummary) {
		s.Require().Less(time.Since(joined), time.Minute, "the human was never introduced")
		time.Sleep(10 * time.Millisecond)
	}
	return time.Since(joined)
}

func (s *AgentSuite) TestAnIntroductionBeginsOneSecondAfterASilentPersonJoins() {
	s.onFakeClock(func() {
		began := s.joins(func() {})

		s.GreaterOrEqual(began, time.Second)
		s.Less(began, 1500*time.Millisecond)
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.True(s.agent.floor().Introducing, "a reply can start while the agent leaves")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) TestAnIntroductionWaitsForAGreetingAndNoReplyAnswersIt() {
	s.onFakeClock(func() {
		s.joins(func() {
			var greeting string
			for _, word := range strings.Fields("Hello this is Anna from sales how can I help you today") {
				greeting = strings.TrimSpace(greeting + " " + word)
				s.mutters(human, greeting)
				time.Sleep(200 * time.Millisecond)
				s.False(s.spokenText(aliceSummary), "the agent talked over the greeting")
			}
		})

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.True(s.inHistory("Hello this is Anna from sales how can I help you today"))
		s.Len(s.model.requests(), 1, "the agent began a reply that its own leaving cuts")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) TestAnIntroductionDoesNotWaitForeverForPeopleToStopTalking() {
	s.onFakeClock(func() {
		began := s.joins(func() {
			go func() {
				words := "thank you for calling"
				for range 40 {
					words += " again"
					s.mutters(human, words)
					time.Sleep(200 * time.Millisecond)
				}
			}()
		})

		s.GreaterOrEqual(began, 5*time.Second)
		s.Less(began, 5500*time.Millisecond)
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		time.Sleep(10 * time.Second)
	})
}

func (s *AgentSuite) TestAnInterruptWhileThePersonGreetsStopsTheIntroductionAndTheAgentSpeaks() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.personJoins()

		s.agent.Interrupt()

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
		s.never(s.left, "the agent left without an introduction")
		s.False(s.spokenText(aliceSummary))
		s.Equal([]string{introductionCut}, resultsOf(s.reported()))
	})
}

// No row cancels the transfer's context, so the agent has to learn of the cut from the introduction itself.
func (s *AgentSuite) TestAnIntroductionThatDoesNotReachItsEndIsNotReportedAsOne() {
	for name, ends := range map[string]func(turnID string){
		"the voice stops early": func(turnID string) {
			s.heardSomeOf(turnID)
			s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true, AudioDurationMs: 10})
		},
		"the voice makes no sound": func(turnID string) {
			s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID})
		},
		"a key is pressed": func(turnID string) {
			s.agent.keyPressed(human)
			s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true})
		},
		"a key is pressed as the end plays out": func(turnID string) {
			s.edge.holdSpeech(true)
			s.finishesSaying(turnID)
			time.Sleep(time.Second)
			s.agent.keyPressed(human)
		},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()

				ends(turnID)

				s.Equal(introductionCut, s.awaitToolRan().Result)
				s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
				s.never(s.left, "the agent left after an introduction that was cut")
			})
		})
	}
}

// A voice that refuses the text is not a cut introduction, so the model gets the usual tool failure.
func (s *AgentSuite) TestAnIntroductionTheVoiceRefusesIsTheSameErrorAsBefore() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.voice.mu.Lock()
		s.voice.refuses = errors.New("the voice is down")
		s.voice.mu.Unlock()
		s.speak(human)

		s.Equal("That did not work: the tool failed. Tell the caller, in your own words.", s.awaitToolRan().Result)
		s.never(s.left, "the agent left without an introduction")
	})
}

// saysNothingAsThePersonJoins has the person answer a transfer that has no introduction. The caller
// speaks before that and after it, and the voice makes no sound. It returns whether the agent had left
// before the caller spoke again.
func (s *AgentSuite) saysNothingAsThePersonJoins(arguments string) bool {
	s.ringsWarm(arguments)
	s.silencesVoice(true)
	// After a cold transfer the agent leaves at once, and these words must not come in the same moment.
	time.Sleep(time.Second)
	s.says(alice, "hello? are you there?")
	time.Sleep(time.Second)
	s.speak(human)
	time.Sleep(time.Second)
	left := s.left()
	s.says(alice, "wait, one more thing")
	time.Sleep(5 * time.Second)
	s.True(s.left(), "the agent stayed on a call it had handed over")
	s.Equal([]string{transferred}, resultsOf(s.reported()))
	return left
}

// A cold transfer has no introduction, so the agent leaves as soon as it has dialled.
func (s *AgentSuite) TestAColdTransferLeavesAtOnce() {
	s.onFakeClock(func() {
		s.True(s.saysNothingAsThePersonJoins(coldTransfer))
		s.Zero(s.voice.interrupted())
		s.Len(s.model.requests(), 1)
	})
}

// A blank summary has no introduction, so people can still stop the agent and get an answer.
func (s *AgentSuite) TestAWarmTransferWithABlankSummaryLetsTheCallerStopTheAgent() {
	s.onFakeClock(func() {
		s.False(s.saysNothingAsThePersonJoins(blankSummary))
		s.Equal(2, s.voice.interrupted())
		s.Len(s.model.requests(), 2)
	})
}

func (s *AgentSuite) TestAnIntroductionCutInAReplyToAToolIsToldToTheCaller() {
	s.onFakeClock(func() {
		s.Equal(introductionCut, s.joinsInAToolsReply(func() { s.agent.Interrupt() }))
	})
}

func (s *AgentSuite) TestAPersonWhoLeavesInAReplyToAToolIsToldToTheCaller() {
	s.onFakeClock(func() {
		s.Equal(personLeft, s.joinsInAToolsReply(func() { s.leaves(human) }))
	})
}

// joinsInAToolsReply has a person join a transfer made in a reply to a tool. It calls then once they are on
// the call, and returns what the model was told about the transfer.
func (s *AgentSuite) joinsInAToolsReply(then func()) string {
	s.ringsWarm(warmTransfer)
	s.nobodyAnswers()
	go func() {
		for len(s.line.handedOver()) < 2 {
			time.Sleep(10 * time.Millisecond)
		}
		s.speak(human)
		for len(transferredIn(s.reported())) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		then()
	}()
	return s.inAToolsReply(warmTransfer)
}

func (s *AgentSuite) TestEverybodyWhoSpeaksBeforeTheIntroductionIsKeptWhenItIsCut() {
	s.onFakeClock(func() {
		s.speculates = true
		s.ringsWarm(warmTransfer)
		s.rulesOnTheFloor(`{"disposition":"respond","floor":"continue"}`)
		asked := len(s.model.requests())
		s.personJoins()
		s.says(human, "Good morning, Anna speaking")
		s.says(alice, "hi Anna, I need help with an invoice")
		s.eventually(func() bool {
			return s.inHistory("hi Anna, I need help with an invoice") && s.inHistory("Good morning, Anna speaking")
		}, "somebody's words were lost")
		s.False(s.spokenText(aliceSummary))
		s.agent.preSpeculate(alice, "and one more")
		s.Len(s.model.requests(), asked, "a reply was asked for that nobody would hear")

		s.agent.Interrupt()

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
		s.Len(s.model.requests(), asked+1)
	})
}

func (s *AgentSuite) TestAToolUpdateIsNotSaidBeforeTheIntroduction() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.personJoins()
		s.agent.mu.Lock()
		s.agent.toolUpdates = map[string]toolUpdate{"call-9": {text: "still looking", verbatim: true}}
		s.agent.mu.Unlock()

		s.eventually(s.left, "the agent stayed on a call it had handed over")

		s.False(s.spokenText("still looking"))
	})
}

func (s *AgentSuite) TestATurnAnsweredDuringTheIntroductionKeepsTheWordsBeforeItAndDropsItsReply() {
	s.onFakeClock(func() {
		s.speculates = true
		s.ringsWarm(warmTransfer)
		ready := candidate{ID: "turn-9", Text: "is anybody there", Participant: alice, ReadyAt: time.Now()}
		s.isAnsweredWhileItRings()
		time.Sleep(time.Second)
		s.agent.speculate(s.agent.harness, ready, false, false, noOpinion)
		s.Require().Contains(s.agent.speculations, ready.ID)
		s.silencesVoice(true)
		s.personJoins()

		s.agent.perform(Action{Kind: ActAnswer, Participant: alice, Candidate: ready, Unanswered: "one more question"})

		s.True(s.inHistory("one more question is anybody there"))
		s.agent.speculate(s.agent.harness, candidate{ID: "turn-10", Text: "hello", Participant: alice}, false, false, noOpinion)
		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		s.Empty(s.agent.speculations, "a reply nobody will hear is being written")
	})
}

// introducesNatively returns once a native model has been asked for the introduction.
func (s *AgentSuite) introducesNatively() *takingBackSTS {
	model := s.ringsNative()
	s.speak(human)
	s.eventually(func() bool { prompts, _, _ := model.told(); return len(prompts) == 1 }, "the human was never introduced")
	return model
}

func (s *AgentSuite) TestANativeIntroductionWaitsForTheCallerToFinish() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		model.emitter.Send(sts.SpeechStarted{Participant: alice, At: time.Now()})
		s.speak(human)
		time.Sleep(3 * time.Second)
		prompts, _, _ := model.told()
		s.Empty(prompts, "the model was made to speak over the caller")

		model.emitter.Send(sts.SpeechStopped{Participant: alice, At: time.Now()})
		model.replies()
		time.Sleep(time.Second)

		prompts, _, _ = model.told()
		s.Len(prompts, 1, "the human was never introduced")
	})
}

func (s *AgentSuite) TestANativeIntroductionThatHasNotBegunOutlivesTheCallersWords() {
	for name, talks := range map[string]func(model *takingBackSTS){
		"the model hears the caller": func(model *takingBackSTS) {
			model.emitter.Send(sts.SpeechStarted{Participant: alice, At: time.Now()})
			model.emitter.Send(sts.SpeechStopped{Participant: alice, At: time.Now()})
		},
		"the model takes the transfer back": func(model *takingBackSTS) { model.takesBack("call-1") },
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				model := s.introducesNatively()

				talks(model)

				time.Sleep(3 * time.Second)
				s.False(s.left(), "the agent left before the introduction")
				model.replies()
				s.eventually(s.left, "the agent stayed on a call it had handed over")
				s.Equal([]string{introduced}, resultsOf(s.reported()))
			})
		})
	}
}

func (s *AgentSuite) TestAnotherNativeReplyIsNotTakenForTheIntroduction() {
	s.onFakeClock(func() {
		model := s.introducesNatively()
		model.emitter.Send(sts.ResponseStarted{ResponseID: "r2", Generation: 2})
		model.emitter.Send(sts.ResponseComplete{ResponseID: "r2", Generation: 2, Interrupted: true})
		model.emitter.Send(sts.ResponseStarted{ResponseID: "r3", Generation: 3})
		model.emitter.Send(sts.ResponseComplete{ResponseID: "r3", Generation: 3})

		s.Equal(introductionCut, s.awaitToolRan().Result)
	})
}

func (s *AgentSuite) TestANativeIntroductionTheProviderStopsKeepsTheAgent() {
	for name, takesBack := range map[string]bool{"and takes the call back": true, "and keeps the call": false} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				model := s.introducesNatively()
				model.emitter.Send(sts.ResponseStarted{ResponseID: "r2", Generation: 2})
				if takesBack {
					model.takesBack("call-1")
				}

				model.emitter.Send(sts.ResponseComplete{ResponseID: "r2", Generation: 2, Interrupted: true})

				s.Equal(introductionCut, s.awaitToolRan().Result)
				time.Sleep(time.Second)
				s.False(s.left(), "the agent left after an introduction that was cut")
				prompts, answers, _ := model.told()
				told := slices.Concat(prompts[1:], answers)
				s.Require().Len(told, 1, "the model was not told once")
				s.Contains(told[0], introductionCut)
			})
		})
	}
}

func (s *AgentSuite) TestAnotherTurnThatEndsIsNotTakenForTheIntroduction() {
	s.onFakeClock(func() {
		turnID := s.introduces()

		s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: "turn-of-another-reply", Characters: 5, AudioDurationMs: 10})
		s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true, AudioDurationMs: 10})

		s.Equal(introductionCut, s.awaitToolRan().Result)
	})
}

func (s *AgentSuite) TestAnEarlierReplyCanStillBeStoppedBeforeTheIntroduction() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.edge.holdSpeech(true)
		s.personJoins()

		s.agent.perform(Action{Kind: ActInterrupt, Participant: alice, Interruption: interruption{cause: causeSettled}})

		s.Equal(1, s.voice.interrupted())
	})
}

func (s *AgentSuite) TestASecondTurnWhileTheIntroductionPlaysOutTakesNoFloor() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.edge.holdSpeech(true)
		s.says(human, "Hello, this is Anna")
		time.Sleep(2 * time.Second)
		s.finishesSaying(turnID)
		s.rulesOnTheFloor(`{"disposition":"respond","floor":"stop"}`)

		s.says(human, "who is calling please?")

		time.Sleep(3 * time.Second)
		s.Zero(countOf[OverlapDecided](s.reported()))
		s.True(s.inHistory("who is calling please?"))
		s.edge.holdSpeech(false)
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

// The cold transfer waits for the agent's last words and can end at any moment of the warm one. Each
// row ends it at another moment around the start of the introduction.
func (s *AgentSuite) TestAColdTransferThatEndsBesideAWarmOneDoesNotBreakTheIntroduction() {
	for after := greetingDue - 30*time.Millisecond; after < greetingDue+50*time.Millisecond; after += 2 * time.Millisecond {
		s.Run(after.String(), func() {
			s.onFakeClock(func() {
				s.onACall()
				s.offerDestinations(
					Destination{Name: "Sales", Number: salesNumber, Warm: true},
					Destination{Name: "Support", Number: supportNumber},
				)
				s.join(true)
				s.model.reply = []string{"One moment."}
				s.model.calls = []llm.ToolCall{
					{ID: "cold", Name: "transfer", Arguments: coldTransfer},
					{ID: "warm", Name: "transfer", Arguments: warmTransfer},
				}
				s.speak(alice)
				s.edge.holdSpeech(true)
				s.says(alice, "I want a person")
				time.Sleep(3 * time.Second)
				if len(s.line.handedOver()) == 1 {
					// The warm transfer started first, so the cold one was refused.
					return
				}
				s.speak(human)
				s.eventually(func() bool { return len(transferredIn(s.reported())) == 2 }, "nobody joined")

				time.Sleep(after)
				s.edge.holdSpeech(false)

				time.Sleep(20 * time.Second)
				s.True(s.left(), "the agent stayed on a call it had handed over")
			})
		})
	}
}

// personJoins has the person answer, and returns before the introduction begins.
func (s *AgentSuite) personJoins() {
	s.speak(human)
	s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")
	s.Require().False(s.spokenText(aliceSummary), "the introduction has already begun")
}

func (s *AgentSuite) leaves(participant stt.Participant) {
	s.agent.attend(Attendance{Participant: participant})
}

// keepsTransferringTo has a person join a warm transfer of a model that answers everything with
// another one.
func (s *AgentSuite) keepsTransferringTo(greets func()) string {
	s.keepsTransferring()
	s.eventually(func() bool { return len(s.line.attempted()) == 1 }, "nobody was dialled")
	time.Sleep(time.Second)
	s.silencesVoice(true)
	s.personJoins()
	greets()
	turnID := s.awaitsIntroduction()
	s.silencesVoice(false)
	return turnID
}

// dialsNobodyElse checks that the model tried again and that no other phone rang.
func (s *AgentSuite) dialsNobodyElse() {
	time.Sleep(time.Minute)
	s.Contains(resultsOf(s.reported()), callerNotAsked, "the model did not try again")
	s.Len(s.line.attempted(), 1, "a phone rang that nobody asked for")
	s.Empty(s.line.hungUp(), "a person who had joined was hung up")
	s.False(s.left())
}

func (s *AgentSuite) TestAModelDoesNotDialAgainByItselfAfterACutIntroductionToASilentPerson() {
	s.onFakeClock(func() {
		turnID := s.keepsTransferringTo(func() {})

		s.interruptsIntroduction(turnID)

		s.dialsNobodyElse()
	})
}

func (s *AgentSuite) TestAModelDoesNotDialAgainByItselfAfterACutIntroductionToAPersonWhoGreeted() {
	s.onFakeClock(func() {
		turnID := s.keepsTransferringTo(func() { s.says(human, "Hello, Anna speaking") })

		s.interruptsIntroduction(turnID)

		s.dialsNobodyElse()
	})
}

func (s *AgentSuite) TestAModelDoesNotDialAgainByItselfAfterThePersonLeft() {
	s.onFakeClock(func() {
		turnID := s.keepsTransferringTo(func() {})

		s.leaves(human)
		s.finishesSaying(turnID)

		s.dialsNobodyElse()
	})
}

func (s *AgentSuite) TestAModelDoesNotDialAgainByItselfAfterTheVoiceRefusedTheIntroduction() {
	s.onFakeClock(func() {
		s.keepsTransferring()
		s.eventually(func() bool { return len(s.line.attempted()) == 1 }, "nobody was dialled")
		time.Sleep(time.Second)
		s.voice.mu.Lock()
		s.voice.refuses = errors.New("the voice is down")
		s.voice.mu.Unlock()
		s.speak(human)
		s.awaitsIntroduction()
		s.voice.mu.Lock()
		s.voice.refuses = nil
		s.voice.mu.Unlock()

		s.dialsNobodyElse()
	})
}

func (s *AgentSuite) TestANativeModelDoesNotDialAgainByItselfAfterItRefusedTheIntroduction() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		model.calls.Lock()
		model.promptErr, model.keepsAsking = errors.New("the model is down"), true
		model.calls.Unlock()

		s.speak(human)

		time.Sleep(time.Minute)
		_, answers, _ := model.told()
		s.Equal([]string{"That did not work: the tool failed. Tell the caller, in your own words.", callerNotAsked}, answers[:2])
		s.Len(s.line.attempted(), 1, "a phone rang that nobody asked for")
	})
}

func (s *AgentSuite) TestAnIntroductionThatNeverEndsLetsTheAgentLeaveAfterAMinute() {
	s.onFakeClock(func() {
		s.introduces()
		s.says(human, "hello? is anybody there?")

		time.Sleep(59 * time.Second)
		s.False(s.left(), "the agent gave up too soon")
		time.Sleep(2 * time.Second)

		s.True(s.left(), "the agent stayed, and answers nobody")
		s.Equal([]string{transferred}, resultsOf(s.reported()))
		s.Zero(s.voice.interrupted())
	})
}

func (s *AgentSuite) TestAVoiceThatNeverTakesTheIntroductionLetsTheAgentLeaveAfterAMinute() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		release := make(chan struct{})
		defer close(release)
		s.voice.mu.Lock()
		s.voice.synthesizing, s.voice.synthesisRelease = make(chan struct{}), release
		s.voice.mu.Unlock()
		s.speak(human)
		s.awaitsIntroduction()

		time.Sleep(59 * time.Second)
		s.False(s.left(), "the agent gave up too soon")
		time.Sleep(2 * time.Second)

		s.True(s.left(), "the agent stayed, and answers nobody")
		s.Equal([]string{transferred}, resultsOf(s.reported()))
	})
}

// waitsForItsLastWords has the agent's words before a transfer with no introduction take ten minutes.
func (s *AgentSuite) waitsForItsLastWords(arguments string) {
	s.onACall()
	s.offerDestinations(
		Destination{Name: "Sales", Number: salesNumber, Warm: true},
		Destination{Name: "Support", Number: supportNumber},
	)
	s.join(true)
	s.model.reply = []string{"One moment."}
	s.asksFor("transfer", arguments)
	s.speak(alice)
	s.edge.holdSpeech(true)
	s.says(alice, "I want a person")
	s.eventually(func() bool { return len(s.line.attempted()) == 1 }, "nobody was dialled")
	time.Sleep(time.Second)
	s.speak(human)

	time.Sleep(10 * time.Minute)
	s.False(s.left(), "the agent cut its own last words")
	s.edge.holdSpeech(false)
	s.eventually(s.left, "the agent stayed on a call it had handed over")
	s.Equal([]string{transferred}, resultsOf(s.reported()))
}

func (s *AgentSuite) TestAColdTransferWaitsForItsLastWordsWithNoLimit() {
	s.onFakeClock(func() { s.waitsForItsLastWords(coldTransfer) })
}

func (s *AgentSuite) TestAWarmTransferWithABlankSummaryWaitsForItsLastWordsWithNoLimit() {
	s.onFakeClock(func() { s.waitsForItsLastWords(blankSummary) })
}

// staysWithTheCaller checks that the caller was told once that the person left.
func (s *AgentSuite) staysWithTheCaller() {
	s.Equal(personLeft, s.awaitToolRan().Result)
	s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller heard only silence")
	time.Sleep(time.Minute)
	s.False(s.left(), "the agent left the caller alone")
	s.Len(s.model.requests(), 2)
	s.False(s.agent.Busy())
	s.Empty(s.line.hungUp(), "a person who had joined was hung up")
}

func (s *AgentSuite) TestAPersonWhoLeavesBeforeTheIntroductionIsNotIntroduced() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.personJoins()

		s.leaves(human)

		s.staysWithTheCaller()
		s.False(s.spokenText(aliceSummary), "the summary was said to nobody")
	})
}

func (s *AgentSuite) TestAPersonWhoLeavesDuringTheIntroductionKeepsTheAgentOnTheCall() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.silencesVoice(false)

		s.leaves(human)
		s.finishesSaying(turnID)

		s.staysWithTheCaller()
	})
}

func (s *AgentSuite) TestAPersonWhoLeavesAnIntroductionThatIsThenCutIsNotSaidToBeOnTheCall() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.silencesVoice(false)

		s.leaves(human)
		s.interruptsIntroduction(turnID)

		s.staysWithTheCaller()
	})
}

// The interrupt cancels the transfer after it has read which reply to stop, so the next reply starts there.
func (s *AgentSuite) TestThePersonWhoLeftDoesNotStopTheReplyAfterACutIntroduction() {
	s.onFakeClock(func() {
		s.introduces()
		s.leaves(human)
		s.agent.mu.Lock()
		s.agent.toolCancels["lookup"] = func() { s.agent.speakingTurn = "next-reply" }
		s.agent.mu.Unlock()

		s.agent.Interrupt()

		s.Equal(personLeft, s.awaitToolRan().Result)
		s.False(s.cutOff("next-reply"))
	})
}

func (s *AgentSuite) TestAnIntroductionThatNeverEndsIsStoppedWhenThePersonHasLeft() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.silencesVoice(false)
		s.leaves(human)

		time.Sleep(time.Minute)

		s.Equal(personLeft, s.awaitToolRan().Result)
		s.True(s.cutOff(turnID), "the summary goes on with nobody to hear it")
		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller heard only silence")
		s.never(s.left, "the agent left the caller alone")
	})
}

func (s *AgentSuite) TestThePersonIsStillIntroducedWhenTheCallerLeaves() {
	s.onFakeClock(func() {
		turnID := s.introduces()

		s.leaves(alice)
		s.finishesSaying(turnID)

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) TestAPersonWhoseTranscriberStopsHasNotLeft() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.agent.mu.Lock()
		listener := s.agent.listeners[human.ID]
		s.agent.mu.Unlock()

		s.agent.dropListener(human.ID, listener)
		s.finishesSaying(turnID)

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) TestTheLastOfManyPeopleWhoJoinedIsStillIntroduced() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.silencesVoice(true)
		s.speak(human)
		var others []stt.Participant
		for i := range 20 {
			others = append(others, stt.Participant{ID: fmt.Sprintf("human-%d", i)})
			s.speak(others[i])
		}
		turnID := s.awaitsIntroduction()

		for _, person := range others {
			s.leaves(person)
		}
		s.finishesSaying(turnID)

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

// Every participant of the cascade tests shares one transcriber, which stops when one of them leaves. The
// native tests keep the other people on the call.
func (s *AgentSuite) TestASecondPersonIsIntroducedWhenTheFirstOneLeaves() {
	s.onFakeClock(func() {
		model := s.introducesNatively()
		s.speak(stt.Participant{ID: "second-human"})
		time.Sleep(time.Second)

		s.leaves(human)
		model.replies()

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) TestAPersonWhoLeavesDoesNotCountTowardsTheLimit() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		for i := range 3 {
			person := stt.Participant{ID: fmt.Sprintf("human-%d", i)}
			s.speak(person)
			s.eventually(func() bool { return len(transferredIn(s.reported())) == i+1 }, "nobody joined")
			s.leaves(person)
			time.Sleep(greetingLimit + time.Second)
			model.hears(alice)
			model.asks(fmt.Sprintf("again-%d", i), "transfer", warmTransfer)
			s.eventually(func() bool { return len(s.line.attempted()) == i+2 }, "the transfer was not dialled again")
		}
	})
}

func (s *AgentSuite) TestANativeModelIsToldWhenThePersonLeavesBeforeTheIntroduction() {
	s.onFakeClock(func() {
		model := s.ringsNative()
		s.personJoinsNatively()

		s.leaves(human)

		time.Sleep(10 * time.Second)
		prompts, answers, _ := model.told()
		s.Empty(prompts, "the model was asked to introduce nobody")
		s.Equal([]string{personLeft}, answers)
		s.False(s.left(), "the agent left the caller alone")
	})
}

func (s *AgentSuite) TestANativeModelIsToldWhenThePersonLeavesDuringTheIntroduction() {
	s.onFakeClock(func() {
		model := s.introducesNatively()

		s.leaves(human)
		// Audio that was on its way when the person left still arrives after it.
		s.speak(human)
		model.replies()

		time.Sleep(10 * time.Second)
		_, answers, _ := model.told()
		s.Equal([]string{personLeft}, answers)
		s.False(s.left(), "the agent left the caller alone")
	})
}

func (s *AgentSuite) TestANativeModelStillIntroducesThePersonWhenTheCallerLeaves() {
	s.onFakeClock(func() {
		model := s.introducesNatively()

		s.leaves(alice)
		model.replies()

		s.eventually(s.left, "the agent stayed on a call it had handed over")
		s.Equal([]string{introduced}, resultsOf(s.reported()))
	})
}

func (s *AgentSuite) personJoinsNatively() {
	s.speak(human)
	s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")
}

// calledBy is what a tool call says about the turn that asked for it.
type calledBy struct {
	sender    string
	requester string
	scheduled bool
}

// tracksAfterATypedTransfer has a typed turn of a scheduled task transfer the caller. The person then
// speaks over the introduction and it is cut. It returns what the tool call in the next reply says about
// who asked for it.
func (s *AgentSuite) tracksAfterATypedTransfer(asked options.LLM) calledBy {
	s.onACall()
	s.tools.Tools = append(s.tools.Tools, harness.Tool{Name: "track_parcel", Description: "track a parcel"})
	calls := make(chan calledBy, 1)
	s.runner = &stubToolRunner{run: func(ctx context.Context, _ llm.ToolCall) ([]llm.ContentPart, error) {
		sender, _ := SenderFrom(ctx)
		requester, _ := RequesterFrom(ctx)
		calls <- calledBy{sender: sender.UserID, requester: requester.UserID, scheduled: ScheduledCall(ctx)}
		return llm.TextParts("on its way"), nil
	}}
	s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
	s.join(true)
	s.model.reply, s.model.then = []string{"One moment."}, []string{"I am still here."}
	s.speak(alice)
	s.says(alice, "hello")
	time.Sleep(5 * time.Second)
	s.callsNext("call-1", warmTransfer)
	typed := routing.WithScheduledTurn(routing.WithCaller(WithWriter(s.ctx, "writer", "Wanda"), routing.Caller{UserID: "typist", Verified: true}))
	_, err := s.agent.RespondTo(typed, "get me a person", nil, asked)
	s.Require().NoError(err)
	s.eventually(func() bool { return len(s.line.attempted()) == 1 }, "nobody was dialled")
	time.Sleep(time.Second)
	s.silencesVoice(true)
	s.speak(human)
	turnID := s.awaitsIntroduction()

	// A typed turn can come between the transcript and the ruling on it, so the ruling is sent alone.
	s.agent.perform(Action{Kind: ActAnswer, Participant: human, Candidate: candidate{ID: "turn-9", Text: "track my parcel please", Participant: human}})

	s.silencesVoice(false)
	s.model.mu.Lock()
	s.model.callsOn = len(s.model.asked) + 1
	s.model.calls = []llm.ToolCall{{ID: "track", Name: "track_parcel", Arguments: `{}`}}
	s.model.mu.Unlock()
	s.interruptsIntroduction(turnID)
	time.Sleep(10 * time.Second)
	s.Require().Len(calls, 1, "the tool never ran")
	return <-calls
}

func (s *AgentSuite) TestAToolCallAfterWordsOverAnIntroductionIsNotOfTheTurnBefore() {
	s.onFakeClock(func() {
		s.Equal(calledBy{}, s.tracksAfterATypedTransfer(options.LLM{}))
	})
}

func (s *AgentSuite) TestAReplyToWordsOverAnIntroductionIsToThePersonWhoSaidThem() {
	s.onFakeClock(func() {
		s.tracksAfterATypedTransfer(options.LLM{})

		var answered []string
		for _, event := range s.reported() {
			if responding, ok := event.(Responding); ok && strings.HasPrefix(responding.TurnID, toolPrefix) {
				answered = append(answered, responding.Participant.ID)
			}
		}
		s.Equal([]string{human.ID, human.ID}, answered)
	})
}

func (s *AgentSuite) TestAReplyToWordsOverAnIntroductionDoesNotKeepTheOptionsOfTheTurnBefore() {
	s.onFakeClock(func() {
		s.tracksAfterATypedTransfer(options.LLM{MaxOutputTokens: new(77)})

		requests := s.model.requests()
		s.Require().Len(requests, 4)
		s.Equal(77, requests[1].MaxOutputTokens, "the typed turn did not have its own options")
		s.NotEqual(77, requests[2].MaxOutputTokens)
	})
}

// A typed turn is offered no tools until somebody has spoken. Its reply can ask a skill, and the reply to
// the skill's answer can transfer the caller.
func (s *AgentSuite) TestWordsOverAnIntroductionLetTheNextTypedTurnUseTools() {
	s.onFakeClock(func() {
		s.onACall()
		s.delegates()
		s.subagent.reply = []string{"Sales can help."}
		s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
		s.join(true)
		s.model.reply, s.model.then = []string{`One moment. <ask skill="think">who can help</ask>`}, []string{"I am still here."}
		s.model.callsOn = 2
		s.model.calls = []llm.ToolCall{{ID: "call-1", Name: "transfer", Arguments: warmTransfer}}
		s.Require().NoError(s.agent.SimpleResponse(s.ctx, "get me a person"))
		s.eventually(func() bool { return len(s.line.attempted()) == 1 }, "nobody was dialled")
		s.silencesVoice(true)
		s.speak(human)
		turnID := s.awaitsIntroduction()
		s.agent.perform(Action{Kind: ActAnswer, Participant: human, Candidate: candidate{ID: "turn-9", Text: "hello", Participant: human}})
		s.silencesVoice(false)
		s.interruptsIntroduction(turnID)
		time.Sleep(5 * time.Second)

		s.Require().NoError(s.agent.SimpleResponse(s.ctx, "what is next"))

		time.Sleep(time.Second)
		requests := s.model.requests()
		s.Equal("none", requests[0].ToolChoice, "the first typed turn was offered tools")
		s.NotEqual("none", requests[len(requests)-1].ToolChoice)
	})
}

// waitsForAYes puts a question to the caller that they can answer only after they have heard it.
func (s *AgentSuite) waitsForAYes() {
	s.agent.askApproval(llm.ToolCall{ID: "call-9", Name: "lookup_order", Arguments: `{"order":"12"}`}, "Book order 12?")
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	s.agent.approvalQuestions = nil
	s.agent.approvals["call-9"].said = true
	s.agent.approvals["call-9"].turn = "turn-of-the-question"
}

func (s *AgentSuite) allowed() bool {
	_, allowed, err := s.agent.confirm(s.ctx, llm.ToolCall{ID: "yes", Name: confirmTool, Arguments: `{"tool_call_id":"call-9","allowed":true}`})
	s.Require().NoError(err)
	return allowed
}

func (s *AgentSuite) TestAYesSaidOverAnIntroductionAnswersTheQuestionBeforeIt() {
	s.onFakeClock(func() {
		s.runner = &stubToolRunner{result: "booked"}
		s.ringsWarm(warmTransfer)
		s.waitsForAYes()
		time.Sleep(5 * time.Second)
		s.silencesVoice(true)
		s.speak(human)
		s.awaitsIntroduction()

		s.says(alice, "yes please, book it")
		s.eventually(func() bool { return s.inHistory("yes please, book it") }, "the caller's words were lost")

		s.True(s.allowed(), "the caller's yes did not count")
	})
}

func (s *AgentSuite) TestAYesSaidWhileTheQuestionStillPlaysBeforeAnIntroductionDoesNotCount() {
	s.onFakeClock(func() {
		s.runner = &stubToolRunner{result: "booked"}
		s.ringsWarm(warmTransfer)
		time.Sleep(time.Second)
		s.edge.holdSpeech(true)
		s.waitsForAYes()
		s.personJoins()

		s.agent.perform(Action{Kind: ActAnswer, Participant: alice, Candidate: candidate{ID: "turn-9", Text: "yes please, book it", Participant: alice}})

		s.True(s.inHistory("yes please, book it"))
		s.False(s.allowed(), "a yes counted before the question was heard")
	})
}

func (s *AgentSuite) TestWordsOverAnIntroductionStartTheToolRoundsAgain() {
	s.onFakeClock(func() {
		s.toolRoundLimit = 2
		s.ringsWarm(warmTransfer)
		s.silencesVoice(true)
		s.agent.mu.Lock()
		s.agent.toolRounds = 1
		s.agent.mu.Unlock()
		s.speak(human)
		turnID := s.awaitsIntroduction()
		asked := len(s.model.requests())
		s.says(human, "Hello, this is Anna")
		time.Sleep(time.Second)

		s.interruptsIntroduction(turnID)

		s.eventually(func() bool { return len(s.model.requests()) == asked+1 }, "the people on the call heard only silence")
		s.NotEqual("none", s.model.requests()[asked].ToolChoice, "the reply could call no tool")
	})
}
