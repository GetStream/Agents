package ttsrouter

import (
	"errors"
	"maps"
	"slices"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// sends has the voice send an event that is not a completion, and waits until the session has read it.
func (v *billedVoice) sends(provider *takingTTS, event tts.Event) {
	provider.emitter.Send(event)
	<-v.Events()
}

func (v *billedVoice) starts(provider *takingTTS) {
	v.sends(provider, tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
}

// fails sends text as "u1", and the voice then fails it with no audio.
func (v *billedVoice) fails(provider *takingTTS, text string) {
	v.say("u1", text)
	v.ends(provider, tts.SynthesisComplete{Characters: int64(len(text)), Failure: broken()})
}

// amounts is what each reservation of the session holds. A character costs 50 micros.
func (v *billedVoice) amounts() []int64 {
	return slices.Sorted(maps.Values(v.gate.held()))
}

// reserves waits until the reservations of the session are want. The session reserves the money for unpaid
// text on another goroutine.
func (v *billedVoice) reserves(want ...int64) {
	v.suite.Eventually(func() bool { return slices.Equal(want, v.amounts()) }, 5*time.Second, time.Millisecond,
		"the reservations are not %v", want)
}

// stalls makes the next reservation wait until the test closes release.
func (v *billedVoice) stalls() {
	v.gate.mu.Lock()
	defer v.gate.mu.Unlock()
	v.gate.hold = true
}

// failedThenSpeaks: "hello" failed with no audio, and then the voice said "bye" under the same id. The end
// argument is how "bye" ended.
func (s *TTSRouterSuite) failedThenSpeaks(end tts.SynthesisComplete) *billedVoice {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.say("u1", "bye")
	voice.ends(provider, end)
	return voice
}

func (s *TTSRouterSuite) TestAnUnpaidTextIsChargedWhenTheConnectionIsLostAfterSomeSound() {
	voice := s.failedThenSpeaks(tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100, Interrupted: true, Failure: broken()})

	s.Equal([]string{"u1 0", "u1 8"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnUnpaidTextIsChargedWhenTheCallerBargesInAfterSomeSound() {
	voice := s.failedThenSpeaks(tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100, Interrupted: true})

	s.Equal([]string{"u1 0", "u1 8"}, voice.charges())
	s.EqualValues(8, s.synthesisLines(&voice.logs)[1]["characters"])
}

// The session never saw this utterance start, and its connection is lost after some of its sound.
func (s *TTSRouterSuite) TestAnUnpaidTextIsChargedWhenSoundWithNoStartIsCutOff() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100, Interrupted: true, Failure: broken()})

	s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestSoundWithNoUtterancePaysOnlyForItsOwnID() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for id, text := range map[string]string{"u1": "hello", "u2": "bye"} {
		voice.say(id, text)
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Failure: broken()})
		voice.heard()
	}
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u2"})
	voice.reserves(250)

	s.ElementsMatch([]string{"u1 0", "u2 0", "u2 3"}, voice.charges())
}

// The caller barges in on "hello" and sends "bye". The end of "hello" is read after the start of "bye", so no
// utterance is open when the sound of "bye" comes.
func (s *TTSRouterSuite) TestAnUnpaidWholeSentenceIsChargedForSoundWithNoOpenUtterance() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.starts(provider)
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "bye")
	voice.starts(provider)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u1"})
	voice.reserves(150)
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100})

	s.Equal([]string{"u1 0", "u1 5", "u1 3"}, voice.charges())
}

// The barge-in ended the sentence of "hello". "bye" is a sentence of its own, and it is on its way to the
// voice when "hello" fails.
func (s *TTSRouterSuite) TestAFailureIsFreeWhileATextOfTheNextSentenceIsOnItsWay() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Interrupt())
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
		return nil
	}
	voice.say("u1", "bye")
	voice.hears(provider, 3)

	s.Equal([]string{"u1 0", "u1 8"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnUtteranceOfChargedTextThatFailsWithNoAudioHasAFailedRow() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.starts(provider)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[1], "u1", "read")
}

// The voice says "hello" again in two more utterances. The connection is lost after some sound of the first one,
// and the voice counted no characters for the second one.
func (s *TTSRouterSuite) TestAnUtteranceOfChargedTextThatIsCutOffIsNotChargedAgain() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.starts(provider)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100, Interrupted: true, Failure: broken()})
	voice.hears(provider, 0)

	s.Equal([]string{"u1 5", "u1 0", "u1 0"}, voice.charges())
	s.Zero(voice.missingUsage() - before)
}

// The voice says "bye" in a second utterance, and the session reads the failure of the first one only after
// that sound.
func (s *TTSRouterSuite) TestATextHeardBeforeTheFailureOfItsIDIsReadIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.starts(provider)
	voice.say("u1", "bye")
	voice.starts(provider)
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u1"})
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100})

	s.Equal([]string{"u1 0", "u1 8"}, voice.charges())
}

// The voice reports the end of "hello" twice, first as a failure.
func (s *TTSRouterSuite) TestAWholeSentenceReportedAgainWithSoundIsChargedOnce() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	for range 2 {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	}

	s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestARepeatedSilentEndOfAnUnpaidTextHasNoRow() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5})

	s.Equal([]string{"u1 0"}, voice.charges())
}

func (s *TTSRouterSuite) TestARepeatedEndHasNoRowWhileATextOfAnotherIDIsUnpaid() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u2", "hello")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", Characters: 5, Failure: broken()})
	voice.heard()
	voice.say("u1", "bye")
	for range 2 {
		voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100})
	}

	s.Equal([]string{"u2 0", "u1 3"}, voice.charges())
}

// The caller hears "hello" and barges in. The request of "x" fails before the cut request of "hello" ends.
func (s *TTSRouterSuite) TestAWholeSentenceHeardBeforeTheNextOneFailedIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.starts(provider)
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u1"})
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "x")
	voice.starts(provider)
	voice.ends(provider, tts.SynthesisComplete{Characters: 1, Failure: broken()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})

	s.Equal([]string{"u1 0", "u1 6"}, voice.charges())
}

// The connection of "x" is lost, so "hello" and "more" go out on a new one. A barge-in follows each text.
// The session reads the end of "hello", which was heard, before the failure of "x".
func (s *TTSRouterSuite) TestEverySentenceThatWaitedWhileItsIDWasHeardIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, text := range []string{"x", "hello", "more"} {
		voice.say("u1", text)
		s.Require().NoError(voice.Interrupt())
	}
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	voice.ends(provider, tts.SynthesisComplete{Characters: 1, Failure: broken()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 4, Failure: broken()})

	s.Equal([]string{"u1 1", "u1 5", "u1 4"}, voice.charges())
}

// "more" waits while two other texts of its id are heard.
func (s *TTSRouterSuite) TestATextThatWaitedWhileTwoOthersWereHeardIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, text := range []string{"x", "hello", "more"} {
		voice.say("u1", text)
		s.Require().NoError(voice.Interrupt())
	}
	voice.ends(provider, tts.SynthesisComplete{Characters: 1, AudioDurationMs: 100})
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	voice.ends(provider, tts.SynthesisComplete{Characters: 4, Failure: broken()})

	s.Equal([]string{"u1 1", "u1 5", "u1 4"}, voice.charges())
}

// "x" is unpaid. The connection of "hello" is lost in the middle of its sound, and the session reads the
// failure of "bye" after that. The voice counted no characters.
func (s *TTSRouterSuite) TestATextThatWaitedWhileItsIDWasHeardAndThenLostIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "x")
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{AudioDurationMs: 100, Failure: broken()})
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})

	s.Equal([]string{"u1 0", "u1 6", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestAWholeSentenceThatWaitedWhileItsIDWasHeardIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "bye")
	voice.hears(provider, 5)
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Failure: broken()})

	s.Equal([]string{"u1 5", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestASentenceThatWaitedWhileItsIDEndedInSilenceIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "x")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 1, Interrupted: true})
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})

	s.Equal([]string{"u1 1", "u1 0"}, voice.charges())
}

// "bye" is still being reserved when the voice ends "hello", so the sound cannot be "bye".
func (s *TTSRouterSuite) TestATextSentAfterItsIDWasHeardIsNotChargedWhenItFails() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	voice.hears(provider, 5)
	close(voice.gate.release)
	s.Require().NoError(s.returned(sent))
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Failure: broken()})

	s.Equal([]string{"u1 5", "u1 0"}, voice.charges())
}

func (s *TTSRouterSuite) TestUnpaidTextsStayReservedUntilARowChargesForThem() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.fails(provider, "bye")
	voice.reserves(150, 250)

	voice.say("u1", "x")
	voice.hears(provider, 1)
	voice.reserves(50)
	s.Equal([]string{"u1 0", "u1 0", "u1 9"}, voice.charges())
}

func (s *TTSRouterSuite) TestUnpaidTextsAreNoLongerReservedAfterTheSessionCloses() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, id := range []string{"u1", "u2"} {
		for range 2 {
			voice.say(id, "hello")
			provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: 5, Failure: broken()})
			voice.heard()
		}
	}
	voice.reserves(250, 250, 250, 250)

	voice.heldFor(voice.billed())
}

// refusesAsItIsReservedAgain: the request of text fails. The voice refuses the text while the session reserves
// the money for it again. The caller must be on the fake clock.
func (s *TTSRouterSuite) refusesAsItIsReservedAgain(voice *billedVoice, provider *takingTTS, text string) {
	provider.taking = func(tts.Request) error {
		voice.stalls()
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		s.arrives(voice.gate.in)
		return errors.New("refused")
	}
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: text, Final: true}))
	close(voice.gate.release)
	provider.taking = nil
	synctest.Wait()
}

func (s *TTSRouterSuite) TestOnlyTheTextThatAWholeSentenceStillHasIsReserved() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		provider.perSentence = true
		voice := s.billedVoice(provider)
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		s.refusesAsItIsReservedAgain(voice, provider, "bye")

		s.Equal([]int64{250}, voice.amounts())
	})
}

func (s *TTSRouterSuite) TestAWholeSentenceThatFailsAndIsThenRefusedIsNotReserved() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		provider.perSentence = true
		voice := s.billedVoice(provider)
		s.refusesAsItIsReservedAgain(voice, provider, "hello")

		s.Empty(voice.amounts())
		voice.say("u1", "bye")
		voice.hears(provider, 3)
		s.Equal([]string{"u1 0", "u1 3"}, voice.charges())
	})
}

func (s *TTSRouterSuite) TestUnpaidTextsStayReservedInALongSession() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		voice.fails(provider, "hello")
		voice.fails(provider, "bye")
		voice.say("u2", "more")
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", Characters: 4, Failure: broken()})
		voice.heard()
		for range 60 {
			time.Sleep(10*time.Second + time.Millisecond)
			s.Require().Equal([]int64{150, 200, 250}, voice.amounts())
		}
		s.settled(voice.Session)
		synctest.Wait()

		s.Empty(voice.amounts())
	})
}

func (s *TTSRouterSuite) TestAnUnpaidWholeSentenceStaysReservedInALongSession() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		provider.perSentence = true
		voice := s.billedVoice(provider)
		voice.fails(provider, "hello")
		time.Sleep(5 * time.Minute)

		s.Equal([]int64{250}, voice.amounts())
	})
}

func (s *TTSRouterSuite) TestTheFreeRowOfAWholeSentenceLeavesItsTextReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	held := voice.gate.held()
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})

	s.Len(held, 1)
	for usageID := range held {
		s.NotContains(voice.gate.released, usageID)
	}
}

// "hello" was reserved 100 seconds before it failed, and a reservation lasts 2 minutes.
func (s *TTSRouterSuite) TestATextThatFailsLateStaysReserved() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		time.Sleep(30 * time.Second)
		voice.say("u1", "hello")
		time.Sleep(100 * time.Second)
		s.Equal([]int64{250}, voice.amounts())
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		time.Sleep(40 * time.Second)

		s.Equal([]int64{250}, voice.amounts())
	})
}

func (s *TTSRouterSuite) TestNoTextIsReservedAgainAfterTheVoiceIsGone() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		voice.fails(provider, "hello")
		provider.emitter.Close()
		s.drain(voice.Session)
		time.Sleep(5 * time.Minute)

		s.Empty(voice.amounts())
	})
}

// reservedAgainAs runs the then argument while the session reserves the money for the unpaid "hello" again.
// That is just after the failure, or a minute later. The caller must be on the fake clock.
func (s *TTSRouterSuite) reservedAgainAs(aMinuteLater bool, then func(voice *billedVoice, provider *takingTTS)) *billedVoice {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	if aMinuteLater {
		voice.fails(provider, "hello")
		synctest.Wait()
		voice.stalls()
		time.Sleep(time.Minute + time.Second)
	} else {
		voice.say("u1", "hello")
		voice.stalls()
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	}
	s.arrives(voice.gate.in)
	then(voice, provider)
	close(voice.gate.release)
	synctest.Wait()
	return voice
}

func (s *TTSRouterSuite) chargedWhileItIsReservedAgain(aMinuteLater bool) {
	s.onFakeClock(func() {
		voice := s.reservedAgainAs(aMinuteLater, func(voice *billedVoice, provider *takingTTS) { voice.hears(provider, 5) })

		s.Empty(voice.amounts(), "the row has a usage id of its own")
		s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
	})
}

func (s *TTSRouterSuite) TestATextChargedJustAfterItFailedIsNotLeftReserved() {
	s.chargedWhileItIsReservedAgain(false)
}

func (s *TTSRouterSuite) TestATextChargedWhileItIsReservedAgainIsNotLeftReserved() {
	s.chargedWhileItIsReservedAgain(true)
}

func (s *TTSRouterSuite) closesWhileATextIsReservedAgain(aMinuteLater bool) {
	s.onFakeClock(func() {
		voice := s.reservedAgainAs(aMinuteLater, func(voice *billedVoice, _ *takingTTS) {
			s.settled(voice.Session)
			synctest.Wait()
		})

		s.Empty(voice.amounts())
	})
}

func (s *TTSRouterSuite) TestATextThatFailedJustBeforeTheSessionClosesIsNotLeftReserved() {
	s.closesWhileATextIsReservedAgain(false)
}

func (s *TTSRouterSuite) TestATextReservedAgainAsTheSessionClosesIsNotLeftReserved() {
	s.closesWhileATextIsReservedAgain(true)
}

func (s *TTSRouterSuite) TestATextIsChargedAfterItCouldNotBeReservedAgain() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		voice.fails(provider, "hello")
		voice.gate.mu.Lock()
		voice.gate.refuse = errNoCredit
		voice.gate.mu.Unlock()
		time.Sleep(5 * time.Minute)
		s.Empty(voice.amounts())
		voice.hears(provider, 5)

		s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
	})
}

// missingUsage is how many rows of the voice were reported as work with no usage. The tests of this suite run
// one at a time.
func (v *billedVoice) missingUsage() (reported float64) {
	families, err := prometheus.DefaultGatherer.Gather()
	v.suite.Require().NoError(err)
	for _, family := range families {
		if family.GetName() != "router_usage_missing_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			reported += metric.GetCounter().GetValue()
		}
	}
	return reported
}

func (s *TTSRouterSuite) TestAnUtteranceOfChargedTextIsNotReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.hears(provider, 5)

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.Zero(rows[1].Characters)
	s.Equal(map[string]string{routing.AttributeMeasuredBy: routing.MeasuredByRouter}, rows[1].Attributes)
	s.Zero(voice.missingUsage() - before)
}

func (s *TTSRouterSuite) TestAnUtteranceThatTheVoiceDidNotCountIsReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.hears(provider, 0)

	s.Equal([]string{"u1 0"}, voice.charges())
	s.EqualValues(1, voice.missingUsage()-before)
}

// The voice says "hello" again in a second utterance, which ends while "bye" is being reserved.
func (s *TTSRouterSuite) TestAnUtteranceOfChargedTextIsNotReportedAsMissingUsageWhileTheNextTextIsReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}) }()
	s.arrives(voice.gate.in)
	voice.hears(provider, 5)
	close(voice.gate.release)
	s.Require().NoError(s.returned(sent))
	voice.hears(provider, 3)

	s.Equal([]string{"u1 5", "u1 0", "u1 3"}, voice.charges())
	s.Zero(voice.missingUsage() - before)
}

func (s *TTSRouterSuite) TestAnEmptyUtteranceOfANewIDIsReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "")
	voice.hears(provider, 0)

	s.Equal([]string{"u1 0"}, voice.charges())
	s.EqualValues(1, voice.missingUsage()-before)
}

func (s *TTSRouterSuite) TestAnEmptyWholeSentenceOfAChargedIDIsReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "")
	voice.hears(provider, 0)

	s.Equal([]string{"u1 5", "u1 0"}, voice.charges())
	s.EqualValues(1, voice.missingUsage()-before)
}

// The barge-in ends the empty utterance, so "bye" is a sentence of its own that waits behind it.
func (s *TTSRouterSuite) TestAnEmptyUtteranceOfAChargedIDIsReportedAsMissingUsageWhileAnotherTextWaits() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Interrupted: true})
	voice.hears(provider, 3)

	s.Equal([]string{"u1 5", "u1 0", "u1 3"}, voice.charges())
	s.EqualValues(1, voice.missingUsage()-before)
}

// The voice says "hello" again in the utterance of the empty text, and the connection is lost after some sound.
func (s *TTSRouterSuite) TestAnEmptyUtteranceOfAChargedIDThatIsCutOffIsNotReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "")
	voice.ends(provider, tts.SynthesisComplete{AudioDurationMs: 100, Failure: broken()})

	s.Equal([]string{"u1 5", "u1 0"}, voice.charges())
	s.Zero(voice.missingUsage() - before)
}

// "hello" is unpaid. The next utterance of its id has no text, and nobody hears it.
func (s *TTSRouterSuite) TestAnEmptyUtteranceOfAnUnpaidIDIsNotReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.fails(provider, "hello")
	voice.say("u1", "")
	voice.ends(provider, tts.SynthesisComplete{Interrupted: true})

	s.Equal([]string{"u1 0", "u1 0"}, voice.charges())
	s.Zero(voice.missingUsage() - before)
}

// The voice starts "hello" again after its failure, and the caller barges in before any sound.
func (s *TTSRouterSuite) TestAnUnpaidTextCutOffBeforeItsSoundIsNotReportedAsMissingUsage() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	before := voice.missingUsage()
	voice.fails(provider, "hello")
	voice.starts(provider)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true})

	s.Equal([]string{"u1 0", "u1 0"}, voice.charges())
	s.Zero(voice.missingUsage() - before)
}

func (s *TTSRouterSuite) TestASentenceWithTextUnderAChargedIDIsNotMarkedAsMeasuredByTheRouter() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "bye")
	voice.hears(provider, 3)

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.EqualValues(3, rows[1].Characters)
	s.Empty(rows[1].Attributes)
}

// The gate stalls while the session reserves the money for "hello" again.
func (s *TTSRouterSuite) TestSoundIsNotDelayedWhileAnUnpaidTextIsReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.stalls()
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	s.arrives(voice.gate.in)
	provider.emitter.Send(tts.AudioChunk{SynthesisID: "u2"})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", AudioDurationMs: 100})
	voice.heard()
	close(voice.gate.release)
}

// Both texts were reserved 100 seconds before they failed. "bye" fails while the gate stalls for "hello".
func (s *TTSRouterSuite) TestATextThatFailsWhileAnotherOneIsReservedStaysReserved() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		time.Sleep(30 * time.Second)
		for _, text := range []string{"hello", "bye"} {
			voice.say("u1", text)
			s.Require().NoError(voice.Interrupt())
		}
		time.Sleep(100 * time.Second)
		voice.stalls()
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		s.arrives(voice.gate.in)
		voice.ends(provider, tts.SynthesisComplete{Characters: 3, Failure: broken()})
		close(voice.gate.release)
		time.Sleep(40 * time.Second)

		s.Equal([]int64{150, 250}, voice.amounts())
	})
}

func (s *TTSRouterSuite) TestAFailureDoesNotReserveTheEarlierUnpaidTextsAgain() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		voice.fails(provider, "hello")
		synctest.Wait()
		before := maps.Clone(voice.gate.expires)
		time.Sleep(time.Second)
		voice.fails(provider, "bye")
		synctest.Wait()

		s.Len(voice.gate.expires, 2)
		for usageID, expires := range before {
			s.Equal(expires, voice.gate.expires[usageID])
		}
	})
}

// closingTTS is a voice whose Close waits until the test closes release.
type closingTTS struct {
	*takingTTS
	release chan struct{}
}

func (c *closingTTS) Close() error {
	<-c.release
	return c.takingTTS.Close()
}

// releasedOnce checks that no reservation was released twice.
func (v *billedVoice) releasedOnce() {
	released := map[uuid.UUID]bool{}
	for _, usageID := range v.gate.released {
		v.suite.False(released[usageID], "released twice")
		released[usageID] = true
	}
}

// closing starts to close the session of a voice whose Close waits. The caller must be on the fake clock.
func (v *billedVoice) closing() {
	go func() { _ = v.Close() }()
	synctest.Wait()
}

func (s *TTSRouterSuite) TestUnpaidTextsAreNotReservedWhileTheVoiceCloses() {
	s.onFakeClock(func() {
		provider := &closingTTS{takingTTS: &takingTTS{stubTTS: newStubTTS()}, release: make(chan struct{})}
		voice := s.billedVoice(provider)
		voice.fails(provider.takingTTS, "hello")
		voice.fails(provider.takingTTS, "bye")
		voice.say("u2", "more")
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", Characters: 4, Failure: broken()})
		voice.heard()
		synctest.Wait()
		voice.closing()
		s.Empty(voice.amounts())
		time.Sleep(30 * time.Minute)
		s.Empty(voice.amounts())
		voice.hears(provider.takingTTS, 5)
		close(provider.release)
		s.drain(voice.Session)

		s.Equal([]string{"u1 0", "u1 0", "u2 0", "u1 8"}, voice.charges())
		voice.releasedOnce()
	})
}

// The text that fails after Close starts keeps the reservation it had, and nothing renews that.
func (s *TTSRouterSuite) TestATextThatFailsWhileTheVoiceClosesIsNotReservedAgain() {
	s.onFakeClock(func() {
		provider := &closingTTS{takingTTS: &takingTTS{stubTTS: newStubTTS()}, release: make(chan struct{})}
		voice := s.billedVoice(provider)
		voice.say("u1", "hello")
		voice.closing()
		time.Sleep(time.Minute)
		voice.ends(provider.takingTTS, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		s.Equal([]int64{250}, voice.amounts())
		time.Sleep(time.Minute)

		s.Empty(voice.amounts())
		close(provider.release)
		s.drain(voice.Session)
	})
}

// Each reservation takes half a second, and the session closes while the first of 20 texts is reserved again.
func (s *TTSRouterSuite) TestTheUnpaidTextsLeftAreNotReservedAgainOnceTheSessionCloses() {
	s.onFakeClock(func() {
		provider := &closingTTS{takingTTS: &takingTTS{stubTTS: newStubTTS()}, release: make(chan struct{})}
		voice := s.billedVoice(provider)
		for range 20 {
			voice.fails(provider.takingTTS, "hello")
		}
		synctest.Wait()
		voice.gate.mu.Lock()
		voice.gate.takes = 500 * time.Millisecond
		voice.gate.mu.Unlock()
		time.Sleep(time.Minute + time.Millisecond)
		voice.closing()
		time.Sleep(500 * time.Millisecond)

		s.Empty(voice.amounts())
		close(provider.release)
		s.drain(voice.Session)
	})
}

// "x" was sent before the barge-in, and its connection is lost. "hello" is heard while the voice still takes it.
func (s *TTSRouterSuite) TestATextHeardAsItIsHandedOverIsChargedWhenItsIDFailsLater() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "x")
	s.Require().NoError(voice.Interrupt())
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
		return nil
	}
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 1, Failure: broken()})

	s.Equal([]string{"u1 1", "u1 5"}, voice.charges())
}

// The voice refuses "bye". The session closes while it reserves the cost of "hello" again.
func (s *TTSRouterSuite) TestATextPutBackAsTheSessionClosesIsNotLeftReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.stalls()
		return errors.New("refused")
	}
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	s.settled(voice.Session)
	voice.reserves()
	close(voice.gate.release)
	s.Require().Error(s.returned(sent))

	s.Empty(voice.amounts())
}

func (s *TTSRouterSuite) TestABargeInAfterTheSessionClosedReleasesNothingAgain() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.settled(voice.Session)
	voice.reserves()
	s.Require().NoError(voice.Interrupt())

	s.Len(voice.gate.released, 1)
}

// putBackAsItCloses: the voice refuses "bye". While the session reserves the cost of "hello" again, "hello" fails
// and the session starts to close. The caller must be on the fake clock.
func (s *TTSRouterSuite) putBackAsItCloses(closeFirst bool) (voice *billedVoice, provider *closingTTS) {
	provider = &closingTTS{takingTTS: &takingTTS{stubTTS: newStubTTS()}, release: make(chan struct{})}
	voice = s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.stalls()
		return errors.New("refused")
	}
	go func() { _ = voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	if closeFirst {
		voice.closing()
	}
	voice.ends(provider.takingTTS, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	if !closeFirst {
		voice.closing()
	}
	return voice, provider
}

func (s *TTSRouterSuite) TestAnUnpaidTextPutBackAfterCloseStartsIsNotLeftReserved() {
	s.onFakeClock(func() {
		voice, provider := s.putBackAsItCloses(false)
		close(voice.gate.release)
		synctest.Wait()

		s.Empty(voice.amounts(), "the voice is still closing")
		close(provider.release)
		s.drain(voice.Session)
	})
}

func (s *TTSRouterSuite) TestATextThatFailsAfterCloseStartsAndIsPutBackLaterIsNotLeftReserved() {
	s.onFakeClock(func() {
		voice, provider := s.putBackAsItCloses(true)
		close(provider.release)
		s.drain(voice.Session)
		synctest.Wait()
		close(voice.gate.release)
		synctest.Wait()

		s.Empty(voice.amounts())
	})
}

// reservedAtTheRow: "hello" is unpaid, and the voice then says it. The sound argument is how that sound ends.
func (s *TTSRouterSuite) reservedAtTheRow(sound tts.Event) {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.sends(provider, sound)

	s.Equal([][]int64{{250}}, voice.gate.beside, "the money was free before the row counted it")
	voice.reserves()
}

func (s *TTSRouterSuite) TestAnUnpaidTextStaysReservedUntilTheRowOfItsUtteranceIsRecorded() {
	s.reservedAtTheRow(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 100})
}

func (s *TTSRouterSuite) TestAnUnpaidTextStaysReservedUntilTheRowOfSoundWithNoUtteranceIsRecorded() {
	s.reservedAtTheRow(tts.AudioChunk{SynthesisID: "u1"})
}

// The session starts to reserve "hello" again after its failure, and that call returns just before the row
// is counted.
func (s *TTSRouterSuite) TestAnUnpaidTextReservedAgainAsItIsChargedStaysReservedUntilItsRowIsRecorded() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		voice.say("u1", "hello")
		voice.stalls()
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		s.arrives(voice.gate.in)
		voice.gate.settling = func() {
			close(voice.gate.release)
			time.Sleep(time.Second)
		}
		voice.hears(provider, 5)

		s.Equal([][]int64{{250}}, voice.gate.beside)
		s.Empty(voice.amounts())
	})
}

// whileReserved: one goroutine sends "hello" as "u1". The meanwhile argument runs while the session reserves
// the money for it. The error is what the voice answers to "hello".
func (s *TTSRouterSuite) whileReserved(perSentence bool, meanwhile func(voice *billedVoice, provider *takingTTS)) (*billedVoice, *takingTTS, error) {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = perSentence
	voice := s.billedVoice(provider)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
	s.arrives(voice.gate.in)
	meanwhile(voice, provider)
	close(voice.gate.release)
	return voice, provider, s.returned(sent)
}

// heardAfter is whileReserved, and then the voice says "hello".
func (s *TTSRouterSuite) heardAfter(perSentence bool, meanwhile func(voice *billedVoice, provider *takingTTS)) []string {
	voice, provider, err := s.whileReserved(perSentence, meanwhile)
	s.Require().NoError(err)
	voice.hears(provider, 5)
	return voice.charges()
}

func (s *TTSRouterSuite) TestAWholeSentenceHeardWhileAnotherOfItsIDIsReservedIsCharged() {
	s.Equal([]string{"u1 3", "u1 5"}, s.heardAfter(true, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "bye")
		voice.hears(provider, 3)
	}))
}

// "x" is unpaid, and the voice counts no characters for "bye".
func (s *TTSRouterSuite) TestAWholeSentenceOfAnUnpaidIDHeardWhileAnotherIsReservedIsCharged() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		provider.perSentence = true
		voice := s.billedVoice(provider)
		voice.fails(provider, "x")
		// The session has now reserved "x" again, so the gate stalls for "hello".
		synctest.Wait()
		voice.stalls()
		sent := make(chan error, 1)
		go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
		s.arrives(voice.gate.in)
		voice.say("u1", "bye")
		voice.hears(provider, 0)
		close(voice.gate.release)
		s.Require().NoError(s.returned(sent))
		voice.hears(provider, 5)

		s.Equal([]string{"u1 0", "u1 4", "u1 5"}, voice.charges())
	})
}

func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnotherOfItsIDFailedWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 8"}, s.heardAfter(true, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "bye")
		voice.ends(provider, tts.SynthesisComplete{Characters: 3, Failure: broken()})
	}))
}

// A voice that takes whole sentences refuses one with no text.
func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnEmptyOneIsRefusedWhileItIsReserved() {
	s.Equal([]string{"u1 5"}, s.heardAfter(true, func(voice *billedVoice, provider *takingTTS) {
		provider.taking = func(tts.Request) error { return errors.New("nothing to say") }
		s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Final: true}))
		provider.taking = nil
	}))
}

func (s *TTSRouterSuite) TestAnUtteranceIsChargedAfterAnEmptyTextEndedWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 5"}, s.heardAfter(false, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "")
		voice.ends(provider, tts.SynthesisComplete{})
	}))
}

// The voice does not have the sentence of "hello" yet when it reports an end for "u1".
func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnEndThatCameWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 5"}, s.heardAfter(true, func(voice *billedVoice, provider *takingTTS) {
		voice.ends(provider, tts.SynthesisComplete{})
	}))
}

func (s *TTSRouterSuite) TestAWholeSentenceIsChargedWhenTheVoiceRefusesAnotherOneThatWasReserved() {
	voice, _, err := s.whileReserved(true, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "bye")
		voice.hears(provider, 3)
		provider.refuse = errors.New("refused")
	})
	s.Require().Error(err)

	s.Equal([]string{"u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestAWholeSentenceHeardAsItIsHandedOverWhileAnotherIsReservedIsCharged() {
	s.Equal([]string{"u1 3", "u1 5"}, s.heardAfter(true, func(voice *billedVoice, provider *takingTTS) {
		provider.taking = func(tts.Request) error {
			provider.taking = nil
			voice.hears(provider, 3)
			return nil
		}
		voice.say("u1", "bye")
	}))
}

// The voice refuses the text with no characters only after "hello" was sent and heard.
func (s *TTSRouterSuite) TestAWholeSentenceHeardBeforeAnEmptyOneIsRefusedIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error {
		provider.taking = nil
		s.Require().NoError(voice.Interrupt())
		voice.say("u1", "hello")
		voice.hears(provider, 5)
		return errors.New("nothing to say")
	}
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Final: true}))

	s.Equal([]string{"u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestTheOldestWholeSentenceOfAnIDIsSettledFirst() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "x")
	voice.hears(provider, 5)
	voice.hears(provider, 1)

	s.Equal([]string{"u1 5", "u1 1"}, voice.charges())
}

// "hello" fails while the session reserves the money for "bye", so "bye" is a new sentence.
func (s *TTSRouterSuite) failsWhileMoreIsReserved(perSentence, final bool) {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		provider.perSentence = perSentence
		voice := s.billedVoice(provider)
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		voice.stalls()
		sent := make(chan error, 1)
		go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: final}) }()
		s.arrives(voice.gate.in)
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		synctest.Wait()
		close(voice.gate.release)
		s.Require().NoError(s.returned(sent))

		s.Equal([]int64{150, 250}, voice.amounts())
		voice.hears(provider, 3)
		s.Equal([]string{"u1 0", "u1 8"}, voice.charges())
	})
}

func (s *TTSRouterSuite) TestATextThatIsNotFinalIsSentAgainWhenItsSentenceFailedWhileItWasReserved() {
	s.failsWhileMoreIsReserved(false, false)
}

func (s *TTSRouterSuite) TestAWholeSentenceThatFailedWhileMoreTextWasReservedKeepsOnlyItsOwnMoney() {
	s.failsWhileMoreIsReserved(true, true)
}

// "hello" fails while the session reserves the money for "bye", and then the balance runs out. The session
// cannot reserve "hello" alone again, so it must keep what it has, which still counts "bye" too.
func (s *TTSRouterSuite) TestAnUnpaidTextKeepsItsMoneyWhenTheBalanceRunsOutWhileMoreIsReserved() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		voice.stalls()
		sent := make(chan error, 1)
		go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
		s.arrives(voice.gate.in)
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		synctest.Wait()
		// The test lets the balance check of "bye" return, and then stalls the reservation that follows it.
		first := voice.gate.release
		voice.gate.release = make(chan struct{})
		voice.stalls()
		close(first)
		s.arrives(voice.gate.in)
		voice.gate.mu.Lock()
		voice.gate.refuse = errNoCredit
		voice.gate.mu.Unlock()
		close(voice.gate.release)
		s.Require().ErrorIs(s.returned(sent), errNoCredit)

		held := voice.amounts()
		s.Require().Len(held, 1)
		s.GreaterOrEqual(held[0], int64(250), `"hello" costs 250`)
		voice.hears(provider, 5)
		s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
	})
}

// "hello" fails while the session reserves the money for "bye". The voice then says "hello" before "bye" is sent.
func (s *TTSRouterSuite) TestAnUnpaidTextHeardWhileMoreIsReservedIsChargedWithoutTheNewText() {
	s.onFakeClock(func() {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		voice.stalls()
		sent := make(chan error, 1)
		go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
		s.arrives(voice.gate.in)
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		voice.hears(provider, 5)
		close(voice.gate.release)
		s.Require().NoError(s.returned(sent))
		voice.hears(provider, 3)

		s.Equal([]string{"u1 0", "u1 5", "u1 3"}, voice.charges())
	})
}

// The caller barges in while the session reserves the money for more text of an unfinished sentence, which the
// barge-in drops. "hello" of the same id still waits for its end.
func (s *TTSRouterSuite) TestASentenceDroppedWhileMoreOfItIsReservedIsNotLeftReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "by"}))
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "e"}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Interrupt())
	close(voice.gate.release)
	s.Require().ErrorIs(s.returned(sent), ErrInterrupted)

	s.Equal([]int64{250}, voice.amounts())
}

// "hello" is heard while the session reserves the money for "bye". Another goroutine sends "x" under the same id
// before "bye" is sent.
func (s *TTSRouterSuite) TestATextIsChargedWhenItsSentenceSettledAndAnotherOneWaits() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	voice.hears(provider, 5)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "x"}))
	close(voice.gate.release)
	s.Require().NoError(s.returned(sent))
	voice.hears(provider, 4)

	s.Equal([]string{"u1 5", "u1 4"}, voice.charges())
}

// No utterance is open when the sound comes, so one row pays for both texts that failed.
func (s *TTSRouterSuite) TestTwoUnpaidTextsAreChargedForSoundWithNoOpenUtterance() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.fails(provider, "bye")
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u1"})

	s.Equal([]string{"u1 0", "u1 0", "u1 8"}, voice.charges())
}

// "bye" joins the sentence of "hello" while another goroutine still reserves the money for "hello".
func (s *TTSRouterSuite) TestATextThatJoinsOneBeingReservedReservesTheMoneyForBoth() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))

	s.Equal([]int64{400}, voice.amounts())
	close(voice.gate.release)
	s.Require().NoError(s.returned(sent))
}

// "bye" joins the sentence of "hello" after "hello" was sent.
func (s *TTSRouterSuite) TestEachTextOfASentenceIsReservedOnce() {
	voice := s.billedVoice(&takingTTS{stubTTS: newStubTTS()})
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))

	s.Equal([]int64{400}, voice.amounts())
}

// "hello" was cut off, and its end is not read yet. The two texts after it are one sentence.
func (s *TTSRouterSuite) TestTheTextsSentAfterABargeInAreChargedAsOneSentence() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Interrupt())
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: " now"}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true})
	voice.hears(provider, 7)

	s.Equal([]string{"u1 5", "u1 7"}, voice.charges())
}
