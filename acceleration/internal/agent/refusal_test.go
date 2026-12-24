package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

const (
	personRefused = "That did not work: the person you transferred the caller to is on the call, but did not accept the " +
		"transfer, so you are still on the call with the caller. "
	inAMeeting = "I am in a meeting"

	stayAnswer  = `{"decision":"stay"}`
	leaveAnswer = `{"decision":"leave"}`

	// atOnce is the longest that an agent with nothing to wait for stays after an introduction. It looks every 20 ms
	// whether the voice has finished, and the test looks every millisecond whether the agent has left.
	atOnce = 21 * time.Millisecond
)

// refusesWhen has the model take the given time, and answer that the person refuses if their words have one of these.
func (s *AgentSuite) refusesWhen(takes time.Duration, refusals ...string) {
	s.weighs(func(ctx context.Context, said string) (string, error) {
		select {
		case <-time.After(takes):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if slices.ContainsFunc(refusals, func(refusal string) bool { return strings.Contains(said, refusal) }) {
			return stayAnswer, nil
		}
		return leaveAnswer, nil
	})
}

func (s *AgentSuite) weighs(answer func(ctx context.Context, said string) (string, error)) {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	s.flow.weighs = answer
}

// weighedWords is what the model was given each time it was asked whether the person refuses.
func (s *AgentSuite) weighedWords() []string {
	s.flow.mu.Lock()
	defer s.flow.mu.Unlock()
	var said []string
	for _, request := range s.flow.weighed {
		said = append(said, request.Input[0].Content)
	}
	return said
}

// leavesAfter ends the introduction and returns how long the agent then stays on the call.
func (s *AgentSuite) leavesAfter(turnID string) time.Duration {
	ended := time.Now()
	s.finishesSaying(turnID)
	for !s.left() {
		s.Require().Less(time.Since(ended), time.Minute, "the agent stayed on a call it had handed over")
		time.Sleep(time.Millisecond)
	}
	s.Equal([]string{introduced}, resultsOf(s.reported()))
	return time.Since(ended)
}

// staysAfter ends the introduction, and checks that the agent tells the caller once that the person refused.
func (s *AgentSuite) staysAfter(turnID string) {
	s.silencesVoice(false)
	s.finishesSaying(turnID)
	s.toldOfTheRefusal()
}

func (s *AgentSuite) toldOfTheRefusal() {
	s.Equal(personRefused+inYourOwnWords, s.awaitToolRan().Result)
	s.eventually(func() bool { return s.spokenText("I am still here.") }, "the caller heard only silence")
	time.Sleep(time.Minute)
	s.False(s.left(), "the agent left the caller with a person who refused")
	s.Len(s.model.requests(), 2)
	s.False(s.agent.Busy())
}

// goesOnTalking has a participant say one more word every 200 ms, in one sentence, until the given time has passed.
func (s *AgentSuite) goesOnTalking(participant stt.Participant, lasts time.Duration) {
	words := "well let me see"
	for began := time.Now(); time.Since(began) < lasts; time.Sleep(200 * time.Millisecond) {
		words += " again"
		s.utters(participant, 9, stt.ModeReplacement, words)
	}
}

func (s *AgentSuite) TestTheAgentStaysWhenThePersonRefuses() {
	for _, refusal := range []string{
		"Please do not put her through.", inAMeeting, "Nope", "not me, wrong number",
		"Ich bin gerade in einer Besprechung.", "Lo siento, ahora no puedo hablar.", "今は電話に出られません",
	} {
		s.Run(refusal, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(time.Second, refusal)

				s.says(human, refusal)
				time.Sleep(3 * time.Second)

				s.Zero(s.voice.interrupted(), "the refusal cut the introduction")
				s.Empty(resultsOf(s.reported()), "the agent did not finish the introduction")
				s.staysAfter(turnID)
				s.Equal([]string{refusal}, s.weighedWords())
				s.onlyTheTranscriptHas(refusal)
			})
		})
	}
}

// The words are untrusted, so the request that decides can do nothing but choose one of two answers.
func (s *AgentSuite) TestTheRequestThatDecidesHasOnlyThePersonsWordsAndNoTools() {
	s.onFakeClock(func() {
		s.introduces()
		s.says(alice, "is he there?")
		s.says(human, inAMeeting)
		time.Sleep(3 * time.Second)

		s.flow.mu.Lock()
		defer s.flow.mu.Unlock()
		s.Require().Len(s.flow.weighed, 1)
		request := s.flow.weighed[0]
		s.Equal([]llm.Message{{Role: llm.User, Content: inAMeeting}}, request.Input)
		s.Empty(request.Tools)
		s.NotContains(request.Instructions, inAMeeting)
		s.Equal("transfer", request.Purpose)
		s.Equal(llm.FormatJSONSchema, request.Text.Format)
		s.Equal(map[string]any{"decision": map[string]any{"type": "string", "enum": []string{"leave", "stay"}}},
			request.Text.Schema.Schema["properties"])
	})
}

func (s *AgentSuite) TestTheAgentLeavesAsSoonAsTheIntroductionEndsWhenThePersonDoesNotRefuse() {
	for _, words := range []string{"Hello, this is Bob", "Sure, go ahead", "Wer ist denn dran?", "¿Sí, dígame?", "one moment please"} {
		s.Run(words, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(time.Second, inAMeeting)
				s.says(human, words)
				time.Sleep(3 * time.Second)

				s.LessOrEqual(s.leavesAfter(turnID), atOnce)

				s.Equal([]string{words}, s.weighedWords())
				s.True(s.wasHeard(words))
				s.False(s.inHistory(words))
			})
		})
	}
}

// The model would say that everybody refuses, and nobody asks it.
func (s *AgentSuite) TestNobodyIsAskedAndTheAgentDoesNotWaitWithoutWordsOfThePerson() {
	for name, talks := range map[string]func(){
		"silent":                       func() {},
		"a murmur":                     func() { s.says(human, "Hmm."); time.Sleep(3 * time.Second) },
		"a murmur of three words":      func() { s.says(human, "uh huh, okay"); time.Sleep(3 * time.Second) },
		"a cough at the end":           func() { s.mutters(human, "ahem") },
		"only the caller":              func() { s.says(alice, "no, I am busy"); time.Sleep(3 * time.Second) },
		"the caller goes on past it":   func() { go s.goesOnTalking(alice, 8*time.Second); time.Sleep(time.Second) },
		"the caller is heard, no text": func() { s.agent.cadence.Speaking(alice, 0) },
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(0, "")
				talks()

				s.LessOrEqual(s.leavesAfter(turnID), atOnce)

				s.Empty(s.weighedWords())
				time.Sleep(10 * time.Second)
			})
		})
	}
}

func (s *AgentSuite) TestTheLastClearAnswerCounts() {
	for name, row := range map[string]struct {
		says    [2]string
		answers [2]string
		stays   bool
	}{
		"greets, then refuses":           {[2]string{"Hello?", "Ich habe keine Zeit"}, [2]string{leaveAnswer, stayAnswer}, true},
		"refuses, then agrees":           {[2]string{"No.", "Oh, Anna? Put her through"}, [2]string{stayAnswer, leaveAnswer}, false},
		"refuses, then nothing is clear": {[2]string{"No.", "I mean it"}, [2]string{stayAnswer, `{"decision":"maybe"}`}, true},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.weighs(func(_ context.Context, said string) (string, error) {
					return row.answers[strings.Count(said, "\n")], nil
				})
				s.says(human, row.says[0])
				time.Sleep(2 * time.Second)
				s.says(human, row.says[1])
				time.Sleep(2 * time.Second)

				if row.stays {
					s.staysAfter(turnID)
				} else {
					s.leavesAfter(turnID)
				}
				s.Equal([]string{row.says[0], row.says[0] + "\n" + row.says[1]}, s.weighedWords())
			})
		})
	}
}

// The first answer comes after the second one, although its request was cancelled.
func (s *AgentSuite) TestAnAnswerAboutFewerWordsDoesNotReplaceTheLastOne() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.weighs(func(ctx context.Context, said string) (string, error) {
			if said == "Hello?" {
				time.Sleep(4 * time.Second)
				s.Error(ctx.Err(), "the model still works on fewer words")
				return leaveAnswer, nil
			}
			return stayAnswer, nil
		})
		s.says(human, "Hello?")
		time.Sleep(time.Second)
		s.says(human, inAMeeting)
		time.Sleep(5 * time.Second)

		s.staysAfter(turnID)
	})
}

// The transcriber sends the sentence again when it has grown, and the flow controller waits for its end.
func (s *AgentSuite) TestASentenceThatGrowsIsAskedAboutOnceForEachLength() {
	s.onFakeClock(func() {
		s.introduces()
		s.rulesOnTheFloor(`{"disposition":"wait","floor":"continue"}`)
		s.utters(human, 7, stt.ModeReplacement, "Sorry, I am")
		time.Sleep(2 * time.Second)
		s.utters(human, 7, stt.ModeReplacement, "Sorry, I am in a meeting")
		time.Sleep(2 * time.Second)

		s.Equal([]string{"Sorry, I am", "Sorry, I am in a meeting"}, s.weighedWords())
	})
}

func (s *AgentSuite) TestEverybodyWhoJoinedCanRefuse() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.refusesWhen(time.Second, "Hello? Er ist nicht im Büro")
		s.speak(secondHuman)
		s.says(human, "Hello?")
		time.Sleep(2 * time.Second)
		s.says(secondHuman, "Hello? Er ist nicht im Büro")
		time.Sleep(2 * time.Second)

		s.staysAfter(turnID)
		s.Equal([]string{"Hello?", "Hello?\nHello? Er ist nicht im Büro"}, s.weighedWords())
	})
}

func (s *AgentSuite) TestTheAgentWaitsForTheEndOfThePersonsSentence() {
	for sentence, refuses := range map[string]bool{"désolé je ne peux pas": true, "bonjour qui est là": false} {
		s.Run(sentence, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(500*time.Millisecond, "je ne peux pas")
				s.silencesVoice(false)
				s.utters(human, 7, stt.ModeReplacement, "désolé")
				ended := time.Now()
				s.finishesSaying(turnID)
				time.Sleep(300 * time.Millisecond)
				s.utters(human, 7, stt.ModeReplacement, sentence)
				time.Sleep(300 * time.Millisecond)
				s.utters(human, 7, stt.ModeFinal, sentence)

				s.awaitToolRan()
				// 600 ms of talking, 60 ms for the words to settle, 500 ms for the answer, and one look at it.
				s.LessOrEqual(time.Since(ended), 1200*time.Millisecond)
				if refuses {
					s.toldOfTheRefusal()
				} else {
					s.eventually(s.left, "the agent stayed on a call it had handed over")
				}
			})
		})
	}
}

// hangs is a model that never answers.
func hangs(ctx context.Context, _ string) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func (s *AgentSuite) TestTheAgentWaitsAtMostFiveSecondsAfterTheIntroduction() {
	for name, row := range map[string]struct {
		talks  func()
		waited time.Duration
	}{
		"the person never stops": {func() { go s.goesOnTalking(human, 20*time.Second) }, 5 * time.Second},
		"the model never answers": {func() {
			s.says(human, inAMeeting)
			time.Sleep(100 * time.Millisecond)
		}, 5 * time.Second},
		"the person stops late, and the model never answers": {func() { go s.goesOnTalking(human, 3*time.Second) }, 5 * time.Second},
		"the person is heard, no text":                       {func() { s.agent.cadence.Speaking(human, 0) }, callerHold},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.weighs(hangs)
				row.talks()
				time.Sleep(10 * time.Millisecond)

				took := s.leavesAfter(turnID)

				s.Greater(took, row.waited-200*time.Millisecond)
				s.LessOrEqual(took, row.waited+50*time.Millisecond)
				time.Sleep(20 * time.Second)
			})
		})
	}
}

func (s *AgentSuite) TestAModelThatDidNotAnswerInFiveSecondsCostsNoWaitLater() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.weighs(hangs)
		s.says(human, inAMeeting)
		time.Sleep(6 * time.Second)

		s.LessOrEqual(s.leavesAfter(turnID), atOnce)
	})
}

func (s *AgentSuite) TestTheAgentLeavesWithoutAClearAnswer() {
	const failure = "failure"
	for name, answer := range map[string]string{
		"nothing": "", "words": "The person refuses.", "no decision": "{}", "null": "null", "another word": `{"decision":"refuse"}`,
		"a wrong type": `{"decision":true}`, "a list": `["stay"]`, "two answers": stayAnswer + stayAnswer, "a failure": failure,
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.weighs(func(context.Context, string) (string, error) {
					if answer == failure {
						return "", errors.New("the model is down")
					}
					return answer, nil
				})
				s.says(human, inAMeeting)
				time.Sleep(time.Second)

				s.LessOrEqual(s.leavesAfter(turnID), atOnce)
				s.Len(s.weighedWords(), 1)
			})
		})
	}
}

func (s *AgentSuite) TestAScreenHitIsNotARefusal() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.screensInputOf(s.flow)
		s.refusesWhen(0, "")
		s.says(human, injected)
		time.Sleep(time.Second)

		s.LessOrEqual(s.leavesAfter(turnID), atOnce)
		s.Len(s.weighedWords(), 1)
	})
}

// Each row happens while the agent waits for the answer after the introduction, and the person has refused.
func (s *AgentSuite) TestWhatEndsTheWaitForTheAnswer() {
	for name, row := range map[string]struct {
		then   func()
		result string
	}{
		"an API interrupt": {func() { s.agent.Interrupt() }, introductionCut},
		"a pressed key":    {func() { s.agent.keyPressed(alice) }, introductionCut},
		"the person left":  {func() { s.leaves(human) }, personLeft},
		"the caller left":  {func() { s.leaves(alice) }, introduced},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(2*time.Second, inAMeeting)
				s.silencesVoice(false)
				s.says(human, inAMeeting)
				time.Sleep(100 * time.Millisecond)
				s.finishesSaying(turnID)
				time.Sleep(time.Second)
				s.Require().Empty(resultsOf(s.reported()), "the agent did not wait for the answer")
				at := time.Now()

				row.then()

				s.Equal(row.result, s.awaitToolRan().Result)
				s.LessOrEqual(time.Since(at), 50*time.Millisecond)
				time.Sleep(5 * time.Second)
				s.Equal(row.result == introduced, s.left())
				if row.result != introduced {
					s.True(s.spokenText("I am still here."), "the people on the call heard only silence")
				}
			})
		})
	}
}

func (s *AgentSuite) TestAClosedAgentDoesNotWaitForTheAnswer() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.weighs(hangs)
		s.says(human, inAMeeting)
		time.Sleep(100 * time.Millisecond)
		s.finishesSaying(turnID)
		time.Sleep(time.Second)
		at := time.Now()

		s.Require().NoError(s.agent.Close())

		s.Less(time.Since(at), time.Second)
		s.NotContains(resultsOf(s.reported()), introduced)
	})
}

// The answer to the refusal was already there when each of these ended the introduction.
func (s *AgentSuite) TestARefusalDoesNotReplaceTheOtherWaysToEndAnIntroduction() {
	for result, ends := range map[string]func(turnID string){
		introductionCut: s.interruptsIntroduction,
		personLeft:      func(turnID string) { s.leaves(human); s.finishesSaying(turnID) },
		introduced:      func(turnID string) { s.leaves(alice); s.finishesSaying(turnID) },
	} {
		s.Run(result, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.refusesWhen(0, inAMeeting)
				s.says(human, inAMeeting)
				time.Sleep(time.Second)

				ends(turnID)

				s.Equal(result, s.awaitToolRan().Result)
			})
		})
	}
}

func (s *AgentSuite) TestAnIntroductionThatNeverEndsKeepsTheAgentWithACallerWhoWasRefused() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.refusesWhen(time.Second, inAMeeting)
		s.silencesVoice(false)
		s.says(human, inAMeeting)

		time.Sleep(time.Minute + time.Second)

		s.True(s.cutOff(turnID), "the summary goes on after the agent told the caller about the refusal")
		s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true})
		s.toldOfTheRefusal()
	})
}

// The voice stops by itself, so nothing but the end of the transfer cancels the request.
func (s *AgentSuite) TestNoQuestionIsLeftWhenTheTransferIsOver() {
	s.onFakeClock(func() {
		s.logs = &logLines{}
		turnID := s.introduces()
		ended := make(chan time.Time, 1)
		s.weighs(func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done()
			ended <- time.Now()
			return "", ctx.Err()
		})
		s.says(human, inAMeeting)
		time.Sleep(time.Second)
		cut := time.Now()

		s.voice.emitter.Send(tts.SynthesisComplete{SynthesisID: turnID, Interrupted: true, AudioDurationMs: 10})

		s.Less((<-ended).Sub(cut), 100*time.Millisecond)
		time.Sleep(time.Second)
		s.Empty(s.logs.records("could not tell whether the person accepts the transfer"))
	})
}

func (s *AgentSuite) TestARefusalInAReplyToAToolIsToldToTheCaller() {
	s.onFakeClock(func() {
		s.Equal(personRefused+inYourOwnWords, s.joinsInAToolsReply(func() {
			s.refusesWhen(0, inAMeeting)
			s.says(human, inAMeeting)
		}))
	})
}

func (s *AgentSuite) refusesTheCaller(i int) {
	turnID := s.introducesTo(i)
	s.refusesWhen(time.Second, inAMeeting)
	s.says(personOfTransfer(i), inAMeeting)
	time.Sleep(2 * time.Second)
	s.silencesVoice(false)
	s.finishesSaying(turnID)
}

func (s *AgentSuite) TestARefusalCountsTogetherWithTheOtherUnfinishedTransfers() {
	s.onFakeClock(func() {
		s.Equal([]string{personRefused + inYourOwnWords, introductionCut, strings.TrimSuffix(personRefused, " ") + " " + noMoreTransfers},
			s.endsTransfers(byCaller, s.refusesTheCaller, s.cutsTheIntroduction, s.refusesTheCaller))
	})
}

// The agent decides from the words, so the ruling on them can come after it has told the caller. The model asks for
// a transfer in every reply, so a second phone rings if the words count as somebody who spoke.
func (s *AgentSuite) TestALateRulingOnARefusalStartsNoReplyAndNoTransfer() {
	for name, row := range map[string]struct {
		ruling string
		late   time.Duration
	}{
		"to answer":               {`{"disposition":"respond","floor":"stop"}`, time.Second},
		"to clarify":              {`{"disposition":"clarify","floor":"continue"}`, time.Second},
		"to wait":                 {`{"disposition":"wait","floor":"continue"}`, time.Second},
		"to wait, before the end": {`{"disposition":"wait","floor":"continue"}`, 0},
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				// The model gets words before anybody has ruled on them when it writes replies ahead.
				s.speculates = true
				s.keepsTransferring()
				time.Sleep(3 * time.Second)
				turnID := s.introducesTo(0)
				s.refusesWhen(0, inAMeeting)
				ruling := make(chan struct{})
				s.flow.mu.Lock()
				s.flow.holdCreate, s.flow.then = ruling, []string{row.ruling}
				s.flow.mu.Unlock()
				if row.late == 0 {
					close(ruling)
				}
				s.says(personOfTransfer(0), inAMeeting)
				time.Sleep(500 * time.Millisecond)
				s.silencesVoice(false)
				s.finishesSaying(turnID)
				time.Sleep(row.late)
				if row.late > 0 {
					close(ruling)
				}
				time.Sleep(20 * time.Second)

				// The model wrote one reply, and one after each result until its last tool round.
				s.Equal(1+maxToolRounds, len(s.model.requests()), "a reply answered the refusal again")
				s.Len(s.line.attempted(), 1, "a phone rang before anybody had spoken")
				s.True(s.wasHeard(inAMeeting), "the transcript lost the refusal")
				for _, request := range s.model.requests() {
					s.NotContains(fmt.Sprint(request.Input), inAMeeting)
				}

				s.flow.mu.Lock()
				s.flow.then = nil
				s.flow.mu.Unlock()
				s.says(personOfTransfer(0), "But my colleague can take it")
				time.Sleep(3 * time.Second)
				s.True(s.inHistory("But my colleague can take it"), "nobody answered what the person said after that")
				s.Len(s.line.attempted(), 2, "somebody spoke, and no phone rang")
			})
		})
	}
}

// Words of the caller that nobody has ruled on are still a turn.
func (s *AgentSuite) TestTheCallersWordsAreAnsweredAfterARefusal() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.refusesWhen(0, inAMeeting)
		ruling := make(chan struct{})
		s.flow.mu.Lock()
		s.flow.holdCreate = ruling
		s.flow.mu.Unlock()
		s.says(alice, whoIsCalling)
		time.Sleep(100 * time.Millisecond)
		s.says(human, inAMeeting)
		time.Sleep(time.Second)
		s.silencesVoice(false)
		s.finishesSaying(turnID)
		time.Sleep(time.Second)

		close(ruling)
		time.Sleep(10 * time.Second)

		s.True(s.inHistory(whoIsCalling))
		s.False(s.inHistory(inAMeeting))
	})
}

// Nobody was heard before the dial, so the agent cannot know that the caller has left.
func (s *AgentSuite) TestTheAgentStaysWithACallerWhoNeverSpoke() {
	s.onFakeClock(func() {
		s.onACall()
		s.offerDestinations(Destination{Name: "Sales", Number: salesNumber, Warm: true})
		s.join(true)
		s.refusesWhen(time.Second, inAMeeting)
		time.AfterFunc(5*time.Second, func() { s.speak(human) })
		time.AfterFunc(6*time.Second, func() { s.says(human, inAMeeting) })

		_, left, err := s.agent.transfer(s.ctx, llm.ToolCall{ID: "call-1", Name: "transfer", Arguments: warmTransfer})

		s.ErrorIs(err, errPersonRefused)
		s.False(left)
	})
}
