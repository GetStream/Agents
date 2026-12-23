package agent

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

const introduced = "The caller has been introduced and transferred, and you have left the call."

// introduces has a person answer a warm transfer. It returns the turn of the introduction once the
// voice has the text and has sent no sound.
func (s *AgentSuite) introduces() string {
	s.ringsWarm(warmTransfer)
	s.voice.mu.Lock()
	s.voice.silent = true
	s.voice.mu.Unlock()
	s.speak(human)
	return s.awaitsIntroduction()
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

// overhears has chorus-asr rule on words of a participant who is still talking.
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
		s.introduces()
		asked := len(s.model.requests())
		s.agent.converse.keepAside(human.ID, "close the door please")
		s.says(human, "Hello, this is Anna")
		time.Sleep(time.Second)
		s.says(alice, "hi Anna, thanks for helping")
		time.Sleep(time.Second)
		s.Len(s.model.requests(), asked, "the agent began a reply over its introduction")

		s.agent.Interrupt()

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

func (s *AgentSuite) TestAnIntroductionBeginsSoonAfterASilentPersonJoins() {
	s.onFakeClock(func() {
		began := s.joins(func() {})

		s.GreaterOrEqual(began, greetingDue)
		s.Less(began, 2*time.Second)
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

		s.GreaterOrEqual(began, greetingLimit)
		s.Less(began, greetingLimit+time.Second)
		s.eventually(s.left, "the agent stayed on a call it had handed over")
		time.Sleep(10 * time.Second)
	})
}

func (s *AgentSuite) TestAnInterruptWhileThePersonGreetsStopsTheIntroductionAndTheAgentSpeaks() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		s.speak(human)
		s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")

		s.agent.Interrupt()

		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
		s.never(s.left, "the agent left without an introduction")
		s.False(s.spokenText(aliceSummary))
		s.Equal([]string{introductionCut}, resultsOf(s.reported()))
	})
}

// The transfer's context stays open in each row, so only the introduction itself says that it was cut.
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

// The expected result is the one that the router gave before speech stopped cutting introductions.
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

// The expected values are the ones that the router gave before speech stopped cutting introductions.
func (s *AgentSuite) TestATransferWithNoIntroductionIsAsBefore() {
	for name, row := range map[string]struct {
		arguments        string
		leavesAtOnce     bool
		stopped, replies int
	}{
		"cold":                      {arguments: coldTransfer, leavesAtOnce: true, replies: 1},
		"warm with a blank summary": {arguments: `{"destination":"Sales","summary":" "}`, stopped: 2, replies: 2},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.ringsWarm(row.arguments)
				s.voice.mu.Lock()
				s.voice.silent = true
				s.voice.mu.Unlock()
				s.says(alice, "hello? are you there?")
				time.Sleep(time.Second)
				s.speak(human)
				time.Sleep(time.Second)
				s.Equal(row.leavesAtOnce, s.left())

				s.says(alice, "wait, one more thing")

				time.Sleep(5 * time.Second)
				s.True(s.left(), "the agent stayed on a call it had handed over")
				s.Equal(row.stopped, s.voice.interrupted())
				s.Len(s.model.requests(), row.replies)
				s.Equal([]string{"The caller has been transferred and you have left the call."}, resultsOf(s.reported()))
			})
		})
	}
}

func (s *AgentSuite) TestAnIntroductionCutInAReplyToAToolIsToldToTheCaller() {
	s.onFakeClock(func() {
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
			s.agent.Interrupt()
		}()

		s.Equal(introductionCut, s.inAToolsReply(warmTransfer))
	})
}

func (s *AgentSuite) TestEverybodyWhoSpeaksBeforeTheIntroductionIsKeptWhenItIsCut() {
	s.onFakeClock(func() {
		s.speculates = true
		s.ringsWarm(warmTransfer)
		s.rulesOnTheFloor(`{"disposition":"respond","floor":"continue"}`)
		asked := len(s.model.requests())
		s.speak(human)
		s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")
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
		s.speak(human)
		s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")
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
		s.voice.mu.Lock()
		s.voice.silent = true
		s.voice.mu.Unlock()
		s.speak(human)
		s.eventually(func() bool { return len(transferredIn(s.reported())) == 1 }, "nobody joined")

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
