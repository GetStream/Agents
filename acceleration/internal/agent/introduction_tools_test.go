package agent

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	bookOrder12 = "Book order 12?"
	doNotBookIt = "no, do not book it"
	stopIt      = "no stop, do not send the parcel"
	tryAgain    = "yes, try them again"
	callerLost  = "the transcript lost the caller's words"
)

// moments are the two parts of the time in which the model does not get what people say.
var moments = map[string]bool{"while the person greets": false, "over the introduction": true}

// waitsForAYes gives the agent a question that it has said to participant. An empty participant leaves the
// question open to anybody.
func (s *AgentSuite) waitsForAYes(callID string, participant stt.Participant) {
	s.agent.askApproval(llm.ToolCall{ID: callID, Name: "lookup_order", Arguments: `{"order":"12"}`}, bookOrder12)
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	s.agent.approvalQuestions = nil
	waiting := s.agent.approvals[callID]
	waiting.said, waiting.turn, waiting.participant = true, "turn-of-the-question", participant.ID
}

// isOpen reports whether the agent still waits for the answer to a question.
func (s *AgentSuite) isOpen(callID string) bool {
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	return s.agent.approvals[callID].state.pending()
}

func (s *AgentSuite) allows(callID string) bool {
	_, ran, err := s.agent.confirm(s.ctx, llm.ToolCall{ID: "yes", Name: confirmTool, Arguments: `{"tool_call_id":"` + callID + `","allowed":true}`})
	s.Require().NoError(err)
	return ran
}

// asksThenIntroduces asks the caller a question while the phone rings, and has the person join. With
// begun, it returns once the introduction has begun.
func (s *AgentSuite) asksThenIntroduces(begun bool, asks func()) {
	s.runner = &stubToolRunner{result: "booked"}
	s.ringsWarm(warmTransfer)
	asks()
	time.Sleep(3 * time.Second)
	s.silencesVoice(true)
	s.personJoins()
	if begun {
		s.awaitsIntroduction()
	}
}

// cutsAnIntroduction waits for the introduction and has the API interrupt it.
func (s *AgentSuite) cutsAnIntroduction() {
	turnID := s.awaitsIntroduction()
	s.silencesVoice(false)
	s.interruptsIntroduction(turnID)
	time.Sleep(3 * time.Second)
}

func (s *AgentSuite) TestWordsOverAnIntroductionCloseTheQuestionBeforeIt() {
	for moment, begun := range moments {
		for _, words := range []string{doNotBookIt, yesBookIt, whoIsCalling} {
			s.Run(words+", "+moment, func() {
				s.onFakeClock(func() {
					s.asksThenIntroduces(begun, func() { s.waitsForAYes("call-9", alice) })

					s.says(alice, words)
					s.eventually(func() bool { return s.wasHeard(words) }, callerLost)
					time.Sleep(10 * time.Millisecond)

					s.False(s.isOpen("call-9"))
					s.cutsAnIntroduction()
					s.says(alice, tryAgain)
					time.Sleep(3 * time.Second)
					s.False(s.allows("call-9"), "a later yes ran the tool")
					s.Empty(s.runner.asked())
					s.True(s.inHistory(`The caller did not say yes to "Book order 12?"`), "the model does not know that the question is closed")
					s.Equal(1, countOf[ToolApprovalDecided](s.reported()))
				})
			})
		}
	}
}

// answersNext makes the model call confirm_tool_call for call-9 in its next reply.
func (s *AgentSuite) answersNext(id, allowed string) {
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	s.model.callsOn = len(s.model.asked) + 1
	s.model.calls = []llm.ToolCall{{ID: id, Name: confirmTool, Arguments: `{"tool_call_id":"call-9","allowed":` + allowed + `}`}}
}

func (s *AgentSuite) TestWordsOverAnIntroductionLeaveAnAnsweredQuestionAlone() {
	s.onFakeClock(func() {
		s.asksThenIntroduces(true, func() {
			s.waitsForAYes("call-9", alice)
			time.Sleep(time.Second)
			s.says(alice, yesBookIt)
			s.eventually(func() bool { return s.wasHeard(yesBookIt) }, callerLost)
			s.True(s.allows("call-9"))
		})

		s.says(alice, whoIsCalling)
		s.eventually(func() bool { return s.wasHeard(whoIsCalling) }, callerLost)
		time.Sleep(time.Second)

		s.Equal(1, countOf[ToolApprovalDecided](s.reported()), "the question was answered twice")
		s.False(s.inHistory("The caller did not say yes to"))
	})
}

// isAskedThenTransferred has the model book an order, which asks the caller first, and then transfer them. It
// returns after the person has joined. With begun, the introduction has begun too.
func (s *AgentSuite) isAskedThenTransferred(begun bool) {
	s.onACall()
	telephony := s.tools.Tools
	s.ownsTools("order 12 booked")
	s.approves()
	s.tools.Tools = append(s.tools.Tools, telephony...)
	s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
	s.join(true)
	s.agent.options.ToolRunner = s.runner
	s.model.reply, s.model.then = []string{"Sure."}, []string{"I am still here."}
	s.model.calls = []llm.ToolCall{{ID: "call-9", Name: "lookup_order", Arguments: `{"order":"12"}`}}
	s.speak(alice)
	s.says(alice, "book order 12")
	s.eventually(func() bool { return s.spokenText(bookOrder12) }, "the question was not asked")
	time.Sleep(time.Second)
	s.callsNext("call-10", warmTransfer)
	s.says(alice, "first get me a person")
	s.eventually(func() bool { return len(s.line.handedOver()) == 1 }, "nobody was dialled")
	time.Sleep(time.Second)
	s.silencesVoice(true)
	s.personJoins()
	if begun {
		s.awaitsIntroduction()
	}
}

func (s *AgentSuite) TestAYesAfterAnIntroductionDoesNotRunAToolThatTheCallerRefusedOverIt() {
	for moment, begun := range moments {
		s.Run(moment, func() {
			s.onFakeClock(func() {
				s.isAskedThenTransferred(begun)
				s.says(alice, doNotBookIt)
				time.Sleep(time.Second)
				s.cutsAnIntroduction()

				s.answersNext("yes", "true")
				s.says(alice, tryAgain)
				time.Sleep(3 * time.Second)

				s.True(s.inHistory(tryAgain), "the caller was not answered")
				s.Empty(s.runner.asked(), "the tool ran after the caller had said no")
			})
		})
	}
}

func (s *AgentSuite) TestATypedYesDuringAnIntroductionStillCounts() {
	for moment, begun := range moments {
		s.Run(moment, func() {
			s.onFakeClock(func() {
				s.isAskedThenTransferred(begun)
				s.answersNext("yes", "true")

				_, err := s.agent.RespondTo(routing.WithCaller(s.ctx, routing.Caller{UserID: "alice"}), "yes", nil, options.LLM{})
				s.Require().NoError(err)
				time.Sleep(3 * time.Second)

				s.Len(s.runner.asked(), 1)
			})
		})
	}
}

func (s *AgentSuite) TestWordsOverAnIntroductionCloseEveryQuestionThatTheirSpeakerMayAnswer() {
	s.onFakeClock(func() {
		s.asksThenIntroduces(true, func() {
			s.waitsForAYes("first", alice)
			s.waitsForAYes("second", alice)
			s.waitsForAYes("anybody", stt.Participant{})
			s.waitsForAYes("not-said", alice)
			s.agent.mu.Lock()
			s.agent.approvals["not-said"].said = false
			s.agent.mu.Unlock()
		})

		s.says(human, annaGreets)
		s.eventually(func() bool { return s.wasHeard(annaGreets) }, herWordsLost)
		time.Sleep(10 * time.Millisecond)
		s.False(s.isOpen("anybody"))
		s.True(s.isOpen("first"), "the person who joined closed a question to the caller")
		s.True(s.isOpen("second"), "the person who joined closed a question to the caller")

		s.says(alice, doNotBookIt)
		s.eventually(func() bool { return s.wasHeard(doNotBookIt) }, callerLost)
		time.Sleep(10 * time.Millisecond)
		s.False(s.isOpen("first"))
		s.False(s.isOpen("second"))
		s.True(s.isOpen("not-said"), "a question that nobody has heard was closed")
	})
}

func (s *AgentSuite) TestANoThatChorusASRRulesNotForTheAgentClosesTheQuestionOverAnIntroduction() {
	for moment, begun := range moments {
		s.Run(moment, func() {
			s.onFakeClock(func() {
				s.asksThenIntroduces(begun, func() { s.waitsForAYes("call-9", alice) })

				s.rulesByAudioNotForTheAgent(alice, "No.")
				time.Sleep(10 * time.Millisecond)

				s.False(s.isOpen("call-9"))
			})
		})
	}
}

func (s *AgentSuite) TestANoThatChorusASRRulesNotForTheAgentLeavesTheQuestionOpenWithoutAnIntroduction() {
	s.onFakeClock(func() {
		s.join(true)
		s.speak(alice)
		s.waitsForAYes("call-9", alice)

		s.rulesByAudioNotForTheAgent(alice, "No.")
		s.eventually(func() bool { return s.wasHeard("No.") }, callerLost)
		time.Sleep(10 * time.Millisecond)

		s.True(s.isOpen("call-9"))
	})
}

func (s *AgentSuite) TestAQuestionStaysOpenOverAnIntroductionWhenNobodyAnswers() {
	for name, talks := range map[string]func(){
		"nobody speaks": func() {},
		"a murmur":      func() { s.says(alice, "hmm") },
		"words that are not for the agent": func() {
			s.rulesOnTheFloor(`{"disposition":"ignore","floor":"stop"}`)
			s.says(alice, closeTheDoor)
		},
	} {
		for moment, begun := range moments {
			s.Run(name+", "+moment, func() {
				s.onFakeClock(func() {
					s.asksThenIntroduces(begun, func() { s.waitsForAYes("call-9", alice) })

					talks()
					time.Sleep(time.Second)
					s.rulesOnTheFloor(`{"disposition":"respond","floor":"stop"}`)
					s.cutsAnIntroduction()
					s.says(alice, yesBookIt)
					s.eventually(func() bool { return s.inHistory(yesBookIt) }, "the caller was not answered")

					s.True(s.allows("call-9"), "the caller's yes did not count")
				})
			})
		}
	}
}

// chorus-asr stops an earlier answer on the caller's no. Her sentence then ends with nothing more in it.
func (s *AgentSuite) TestANoThatStoppedAnEarlierAnswerClosesTheQuestion() {
	s.onFakeClock(func() {
		earlier := s.beganAnAnswer()
		s.waitsForAYes("call-9", alice)
		s.personJoins()
		s.overhears(alice, "No.", harness.Stop)
		s.eventually(func() bool { return s.cutOff(earlier) }, "the earlier answer went on")

		s.utters(alice, 1, stt.ModeFinal, "No.")
		s.eventually(func() bool { return s.wasHeard("No.") }, callerLost)
		time.Sleep(10 * time.Millisecond)

		s.False(s.isOpen("call-9"))
	})
}

// Without an introduction the model hears about the caller's no, so the router leaves the question open.
func (s *AgentSuite) TestANoThatStoppedAnAnswerLeavesTheQuestionOpenWithoutAnIntroduction() {
	s.onFakeClock(func() {
		s.join(true)
		turnID := s.replyGoingOut("Here is the menu.")
		s.waitsForAYes("call-9", nash)
		s.overhears(nash, "No.", harness.Stop)
		s.eventually(func() bool { return s.cutOff(turnID) }, "the answer went on")

		s.utters(nash, 1, stt.ModeFinal, "No.")
		s.eventually(func() bool { return s.wasHeard("No.") }, callerLost)
		time.Sleep(10 * time.Millisecond)

		s.True(s.isOpen("call-9"))
	})
}

// runsATool gives the agent a running tool, and returns whether it was cancelled. A held tool is one that
// the app did not ask to cancel.
func (s *AgentSuite) runsATool(held bool) func() bool {
	var cancelled atomic.Bool
	s.agent.mu.Lock()
	defer s.agent.mu.Unlock()
	s.agent.toolCancels["parcel"] = func() { cancelled.Store(true) }
	if held {
		s.agent.toolHolds["parcel"] = &toolHold{}
	}
	return cancelled.Load
}

// introducesBesideATool has somebody talk beside a running tool, and checks that the whole introduction
// plays. It returns whether the tool was cancelled.
func (s *AgentSuite) introducesBesideATool(begun, held bool, talks func()) bool {
	s.ringsWarm(warmTransfer)
	time.Sleep(3 * time.Second)
	s.silencesVoice(true)
	s.personJoins()
	if begun {
		s.heardSomeOf(s.awaitsIntroduction())
	}
	cancelled := s.runsATool(held)

	talks()

	turnID := s.awaitsIntroduction()
	time.Sleep(3 * time.Second)
	s.Zero(s.voice.interrupted(), "the introduction was cut")
	s.False(s.left(), "the agent left before the introduction ended")
	s.finishesSaying(turnID)
	s.eventually(s.left, "the agent stayed on a call it had handed over")
	s.Equal([]string{introduced}, resultsOf(s.reported()))
	return cancelled()
}

func (s *AgentSuite) TestAStopOverAnIntroductionCancelsOnlyTheToolThatAnInterruptionCancels() {
	for name, talks := range map[string]func(){
		"the caller":                         func() { s.says(alice, stopIt) },
		"the person":                         func() { s.says(human, "stop, who is this?") },
		"the caller still talks, chorus-asr": func() { s.overhears(alice, "no stop, do not", harness.Stop) },
		"the person still talks, chorus-asr": func() { s.overhears(human, "stop, who is", harness.Stop) },
	} {
		for moment, begun := range moments {
			s.Run(name+", "+moment, func() {
				s.onFakeClock(func() { s.True(s.introducesBesideATool(begun, false, talks)) })
			})
			s.Run(name+", "+moment+", a tool that goes on", func() {
				s.onFakeClock(func() { s.False(s.introducesBesideATool(begun, true, talks)) })
			})
		}
	}
}

func (s *AgentSuite) TestWordsThatDoNotStopTheAgentCancelNoToolOverAnIntroduction() {
	for name, talks := range map[string]func(){
		"shorten": func() {
			s.rulesOnTheFloor(`{"disposition":"respond","floor":"shorten"}`)
			s.says(alice, "and my address too")
		},
		"continue": func() {
			s.rulesOnTheFloor(`{"disposition":"respond","floor":"continue"}`)
			s.says(alice, "okay, one moment")
		},
		"not for the agent": func() {
			s.rulesOnTheFloor(`{"disposition":"ignore","floor":"stop"}`)
			s.says(alice, closeTheDoor)
		},
		"a murmur": func() { s.says(alice, "hmm") },
		"not for the agent, chorus-asr": func() {
			s.agent.setPausesAsked(alice.ID, true)
			pauseAsker{s.agent}.Overheard(alice, audiofloor.Ruled{
				Check: audiofloor.Check{Ruling: harness.Decided{Disposition: harness.Ignore, Floor: harness.Stop}},
				Words: closeTheDoor, Utterance: 1, Began: time.Now(),
			})
		},
		"shorten, chorus-asr": func() { s.overhears(alice, "and also my", harness.Shorten) },
	} {
		for moment, begun := range moments {
			s.Run(name+", "+moment, func() {
				s.onFakeClock(func() { s.False(s.introducesBesideATool(begun, false, talks)) })
			})
		}
	}
}

// An earlier answer still plays when the person joins, and the ruling stops it.
func (s *AgentSuite) TestOnlyAStopOfAnEarlierAnswerCancelsATool() {
	for floor, want := range map[string]bool{"stop": true, "shorten": false} {
		s.Run(floor, func() {
			s.onFakeClock(func() {
				var cancelled func() bool
				earlier := s.joinsOverAnEarlierReply(func() {
					cancelled = s.runsATool(false)
					s.rulesOnTheFloor(`{"disposition":"respond","floor":"` + floor + `"}`)
					s.says(alice, "and also my address")
				})

				s.True(s.cutOff(earlier), "the earlier answer went on")
				s.Equal(want, cancelled())
				s.edge.holdSpeech(false)
				s.eventually(s.left, "the agent stayed on a call it had handed over")
				s.Equal([]string{introduced}, resultsOf(s.reported()))
			})
		})
	}
}

// The caller says more before any of the reply went out, which drops that reply and its tools.
func (s *AgentSuite) TestWordsBeforeAnySoundOfAReplyCancelAToolWhileThePersonGreets() {
	s.onFakeClock(func() {
		s.ringsWarm(warmTransfer)
		time.Sleep(time.Second)
		s.silencesVoice(true)
		s.isAnsweredWhileItRings()
		s.personJoins()
		cancelled := s.runsATool(false)

		s.utters(alice, 7, stt.ModeReplacement, "please forget the parcel")
		time.Sleep(100 * time.Millisecond)

		s.True(cancelled())
	})
}

// The router asks about the earlier answer, and the ruling comes when the introduction has already begun.
func (s *AgentSuite) TestALateRulingOnAnEarlierAnswerCancelsNoTool() {
	s.onFakeClock(func() {
		s.beganAnAnswer()
		s.personJoins()
		ruling := make(chan struct{})
		defer close(ruling)
		s.flow.mu.Lock()
		s.flow.holdCreate = ruling
		s.flow.mu.Unlock()
		// She never stops, so the introduction begins at its limit. Nobody is asked about a single word.
		words := "Saaa"
		for joined := time.Now(); !s.spokenText(aliceSummary); time.Sleep(200 * time.Millisecond) {
			words += "a"
			if time.Since(joined) > greetingLimit-500*time.Millisecond {
				words += "les and more"
			}
			s.mutters(human, words)
		}
		cancelled := s.runsATool(false)
		s.agent.converse.mu.Lock()
		asked := s.agent.converse.overlapping[human.ID].inflight
		s.agent.converse.mu.Unlock()
		s.Require().NotEmpty(asked, "nobody was asked about the earlier answer")

		s.agent.act(s.agent.converse.Ruled(harness.Decided{CandidateID: asked, Disposition: harness.Wait, Floor: harness.Stop}, s.agent.floor()))

		s.False(cancelled())
	})
}

func (s *AgentSuite) TestAStopOverAnIntroductionEndsARunningTool() {
	for moment, begun := range moments {
		s.Run(moment, func() {
			s.onFakeClock(func() {
				ended := make(chan struct{})
				runner := &stubToolRunner{run: func(ctx context.Context, call llm.ToolCall) ([]llm.ContentPart, error) {
					if call.Name != slowParcel.Name {
						return llm.TextParts(orderShips), nil
					}
					select {
					case <-ctx.Done():
						close(ended)
						return nil, ctx.Err()
					case <-time.After(time.Minute):
						return llm.TextParts(parcelInUtrecht), nil
					}
				}}
				s.toolPolicy = func(name string) ToolPolicy { return ToolPolicy{Cancels: name == slowParcel.Name} }
				s.asksForBoth([]string{"One moment."}, nil, "I am still here.", runner, quickLookup, slowParcel, toSales)
				time.Sleep(2 * time.Second)
				s.silencesVoice(true)
				s.personJoins()
				if begun {
					s.awaitsIntroduction()
				}
				asked := len(s.model.requests())

				s.says(alice, stopIt)
				time.Sleep(3 * time.Second)

				select {
				case <-ended:
				default:
					s.Fail("the tool went on after the caller had said stop")
				}
				s.finishesSaying(s.awaitsIntroduction())
				s.eventually(s.left, "the agent stayed on a call it had handed over")
				s.Len(s.model.requests(), asked, "the agent began a reply that its own leaving cuts")
			})
		})
	}
}

func (s *AgentSuite) TestAKeyIsAnsweredWhenTheVoiceNeverSaysThatItStopped() {
	s.onFakeClock(func() {
		s.introduces()
		s.silencesVoice(false)

		s.agent.keyPressed(human)
		s.Equal(introductionCut, s.awaitToolRan().Result)
		s.says(alice, "is anybody there")

		time.Sleep(3 * time.Second)
		s.True(s.inHistory("is anybody there"), "the caller was not answered")
		s.eventually(func() bool { return s.spokenText("I am still here.") }, "the people on the call heard only silence")
		time.Sleep(2 * time.Minute)
		s.False(s.left(), "the agent left after an introduction that was cut")
	})
}
