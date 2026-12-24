package ttsrouter

import (
	"errors"
	"maps"
	"slices"
	"testing/synctest"
	"time"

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

func (s *TTSRouterSuite) TestSoundWithNoUtterancePaysOnlyForItsOwnID() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for id, text := range map[string]string{"u1": "hello", "u2": "bye"} {
		voice.say(id, text)
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Failure: broken()})
		voice.heard()
	}
	voice.sends(provider, tts.AudioChunk{SynthesisID: "u2"})
	s.Equal([]int64{250}, voice.amounts(), "only \"u1\" is still unpaid")

	s.ElementsMatch([]string{"u1 0", "u2 0", "u2 3"}, voice.charges())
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

// The connection of "x" is lost, and "hello" and "more" are sent on a new one after a barge-in each. The
// failure of "x" is read after the end of "hello", which was heard.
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
	s.Equal([]int64{150, 250}, voice.amounts())

	voice.say("u1", "x")
	voice.hears(provider, 1)
	s.Equal([]int64{50}, voice.amounts(), "only the reservation of the row is left")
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
	s.Equal([]int64{250, 250, 250, 250}, voice.amounts())

	voice.heldFor(voice.billed())
}

// The request of "hello" fails, and then the voice refuses the text.
func (s *TTSRouterSuite) TestAWholeSentenceThatFailsAndIsThenRefusedIsNotReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
		return errors.New("refused")
	}
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}))

	s.Empty(voice.amounts())
	provider.taking = nil
	voice.say("u1", "bye")
	voice.hears(provider, 3)
	s.Equal([]string{"u1 0", "u1 3"}, voice.charges())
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

// reservedAgainAs runs then while the session reserves the money for the unpaid "hello" once more. The caller
// must be on the fake clock.
func (s *TTSRouterSuite) reservedAgainAs(then func(voice *billedVoice, provider *takingTTS)) *billedVoice {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.gate.mu.Lock()
	voice.gate.hold = true
	voice.gate.mu.Unlock()
	time.Sleep(time.Minute + time.Second)
	s.arrives(voice.gate.in)
	then(voice, provider)
	close(voice.gate.release)
	synctest.Wait()
	return voice
}

func (s *TTSRouterSuite) TestATextChargedWhileItIsReservedAgainIsNotLeftReserved() {
	s.onFakeClock(func() {
		voice := s.reservedAgainAs(func(voice *billedVoice, provider *takingTTS) { voice.hears(provider, 5) })

		s.Empty(voice.amounts(), "the row has a usage id of its own")
		s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
	})
}

func (s *TTSRouterSuite) TestATextReservedAgainAsTheSessionClosesIsNotLeftReserved() {
	s.onFakeClock(func() {
		voice := s.reservedAgainAs(func(voice *billedVoice, _ *takingTTS) {
			s.settled(voice.Session)
			synctest.Wait()
		})

		s.Empty(voice.amounts())
	})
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

// whileReserved: one goroutine sends "hello" as "u1". The meanwhile argument runs while the session reserves
// the money for it. The voice says "hello" last.
func (s *TTSRouterSuite) whileReserved(perSentence bool, meanwhile func(voice *billedVoice, provider *takingTTS)) []string {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = perSentence
	voice := s.billedVoice(provider)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
	s.arrives(voice.gate.in)
	meanwhile(voice, provider)
	close(voice.gate.release)
	s.Require().NoError(s.returned(sent))
	voice.hears(provider, 5)
	return voice.charges()
}

func (s *TTSRouterSuite) TestAWholeSentenceHeardWhileAnotherOfItsIDIsReservedIsCharged() {
	s.Equal([]string{"u1 3", "u1 5"}, s.whileReserved(true, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "bye")
		voice.hears(provider, 3)
	}))
}

func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnotherOfItsIDFailedWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 8"}, s.whileReserved(true, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "bye")
		voice.ends(provider, tts.SynthesisComplete{Characters: 3, Failure: broken()})
	}))
}

// A voice that takes whole sentences refuses one with no text.
func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnEmptyOneIsRefusedWhileItIsReserved() {
	s.Equal([]string{"u1 5"}, s.whileReserved(true, func(voice *billedVoice, provider *takingTTS) {
		provider.taking = func(tts.Request) error { return errors.New("nothing to say") }
		s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Final: true}))
		provider.taking = nil
	}))
}

func (s *TTSRouterSuite) TestAnUtteranceIsChargedAfterAnEmptyTextEndedWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 5"}, s.whileReserved(false, func(voice *billedVoice, provider *takingTTS) {
		voice.say("u1", "")
		voice.ends(provider, tts.SynthesisComplete{})
	}))
}

// The voice has neither sentence yet when it reports an end for their id.
func (s *TTSRouterSuite) TestAWholeSentenceIsChargedAfterAnEndThatCameWhileItWasReserved() {
	s.Equal([]string{"u1 0", "u1 5"}, s.whileReserved(true, func(voice *billedVoice, provider *takingTTS) {
		voice.ends(provider, tts.SynthesisComplete{})
	}))
}

func (s *TTSRouterSuite) TestAWholeSentenceIsChargedWhenTheVoiceRefusesAnotherOneThatWasReserved() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
	s.arrives(voice.gate.in)
	voice.say("u1", "bye")
	voice.hears(provider, 3)
	provider.refuse = errors.New("refused")
	close(voice.gate.release)
	s.Require().Error(s.returned(sent))

	s.Equal([]string{"u1 3"}, voice.charges())
}
