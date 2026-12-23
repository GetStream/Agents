package ttsrouter

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// lateVoice is a real voice whose events the test can keep from the session.
type lateVoice struct {
	tts.TTS
	// before runs once, after the session has counted a text and before the voice has it.
	before func()
	events chan tts.Event
	// ended, when set, gets a value once the voice has completed its first utterance. The session
	// reads that completion only after the test sends a value on read.
	ended, read chan struct{}
}

func (v *lateVoice) Synthesize(request tts.Request) error {
	if before := v.before; before != nil {
		v.before = nil
		before()
	}
	return v.TTS.Synthesize(request)
}

func (v *lateVoice) Events() <-chan tts.Event { return v.events }

func (v *lateVoice) relay() {
	defer close(v.events)
	for event := range v.TTS.Events() {
		if _, over := event.(tts.SynthesisComplete); over && v.ended != nil {
			v.ended <- struct{}{}
			<-v.read
			v.ended = nil
		}
		v.events <- event
	}
}

// lateCall is a call whose session has sent "hello" as "u1".
func (s *TTSRouterSuite) lateCall(vendor vendor, late *lateVoice) *vendorCall {
	open := vendor.open
	vendor.open = func(url string) (tts.TTS, error) {
		provider, err := open(url)
		late.TTS, late.events = provider, make(chan tts.Event)
		go late.relay()
		return late, err
	}
	call := s.call(vendor)
	// Breeze and S2 Pro complete an utterance only after they were told its end.
	s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: vendor.ready != ""}))
	return call
}

// fails ends "u1" with an error and no audio, on a connection that goes on.
func (c *vendorCall) fails() {
	if c.vendor.named != "" {
		c.vendorSays(c.again(c.vendor.named))
		return
	}
	// A dialogue error names no utterance and does not end the turn.
	c.vendorSays(`{"message":"Invalid text.","error":"invalid_text"}`)
	c.vendorSays(c.vendor.finished)
}

func (c *vendorCall) speaksAndFinishes(id string) {
	c.vendorSpeaks(c.asked(id))
	c.vendorSays(strings.ReplaceAll(c.vendor.finished, `"u1"`, `"`+c.asked(id)+`"`))
	c.suite.NotZero(next[tts.SynthesisComplete](c).AudioDurationMs)
}

// charges ends the call and returns the caller's id and the characters charged of each utterance.
func (v *billedVoice) charges() (charged []string) {
	rows := v.billed()
	v.heldFor(rows)
	for _, row := range rows {
		if row.OperationID != "" {
			charged = append(charged, fmt.Sprintf("%s %d", row.OperationID, row.Characters))
		}
	}
	return charged
}

func (s *TTSRouterSuite) returned(sent <-chan error) error {
	select {
	case err := <-sent:
		return err
	case <-time.After(10 * time.Second):
		s.FailNow("the text was never taken")
		return nil
	}
}

// failsWhileATextIsWritten: "u1" fails while a long text of it is still being written. then is what
// happens to that write.
func (s *TTSRouterSuite) failsWhileATextIsWritten(vendor vendor, then func(call *vendorCall)) (*vendorCall, error) {
	const long = 16 << 20
	call := s.lateCall(vendor, new(lateVoice))
	sent := make(chan error, 1)
	go func() { sent <- call.Synthesize(tts.Request{ID: "u1", Text: strings.Repeat("v", long), Final: true}) }()
	// "hello" is much shorter than 64 KB, so this read shows that the voice is writing the long text.
	_, err := io.ReadFull(call.conn.NetConn(), make([]byte, 64<<10))
	s.Require().NoError(err)
	call.fails()
	next[tts.SynthesisComplete](call)
	s.Require().Empty(sent, "the text is still being written")
	then(call)
	return call, s.returned(sent)
}

func (s *TTSRouterSuite) longTextIsChargedOnce(vendor vendor) {
	call, err := s.failsWhileATextIsWritten(vendor, func(call *vendorCall) {
		go func() { _, _ = io.Copy(io.Discard, call.conn.NetConn()) }()
	})
	s.Require().NoError(err)
	call.say("u2", "bye")
	call.speaksAndFinishes("u2")

	s.Equal([]string{"u1 16777221", "u2 3"}, call.charges())
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenElevenLabsFailsAsItIsWritten() {
	s.longTextIsChargedOnce(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenElevenLabsDialogueFailsAsItIsWritten() {
	s.longTextIsChargedOnce(dialogueVendor)
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenInworldFailsAsItIsWritten() {
	s.longTextIsChargedOnce(inworldVendor)
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenCartesiaFailsAsItIsWritten() {
	s.longTextIsChargedOnce(cartesiaVendor)
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenBreezeFailsAsItIsWritten() {
	s.longTextIsChargedOnce(breezeVendor)
}

func (s *TTSRouterSuite) TestALongTextIsChargedOnceWhenS2ProFailsAsItIsWritten() {
	s.longTextIsChargedOnce(s2proVendor)
}

func (s *TTSRouterSuite) longTextIsCutOff(vendor vendor) {
	call, err := s.failsWhileATextIsWritten(vendor, func(call *vendorCall) { _ = call.conn.NetConn().Close() })
	s.Error(err)

	s.Equal([]string{"u1 16777221"}, call.charges())
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterElevenLabsFailedIsChargedAsBefore() {
	s.longTextIsCutOff(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterElevenLabsDialogueFailedIsChargedAsBefore() {
	s.longTextIsCutOff(dialogueVendor)
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterInworldFailedIsChargedAsBefore() {
	s.longTextIsCutOff(inworldVendor)
}

// Cartesia opens a new connection and writes the text again there.
func (s *TTSRouterSuite) TestALongTextThatCartesiaWritesAgainAfterItFailedIsChargedAsBefore() {
	call, err := s.failsWhileATextIsWritten(cartesiaVendor, func(call *vendorCall) {
		_ = call.conn.NetConn().Close()
		call.conn = call.accepted()
		go func() { _, _ = io.Copy(io.Discard, call.conn.NetConn()) }()
	})
	s.Require().NoError(err)

	s.Equal([]string{"u1 16777221"}, call.charges())
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterBreezeFailedIsChargedAsBefore() {
	s.longTextIsCutOff(breezeVendor)
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterS2ProFailedIsChargedAsBefore() {
	s.longTextIsCutOff(s2proVendor)
}

// endsJustBeforeTheVoiceTakesAText: the utterance ends once the session has counted "bye", and the
// voice then says "bye" in an utterance of its own. The first row is charged for both texts.
func (s *TTSRouterSuite) endsJustBeforeTheVoiceTakesAText(vendor vendor) {
	for _, end := range []func(call *vendorCall){
		func(call *vendorCall) { call.fails(); next[tts.SynthesisComplete](call) },
		func(call *vendorCall) { call.speaksAndFinishes("u1") },
	} {
		late := new(lateVoice)
		call := s.lateCall(vendor, late)
		late.before = func() { end(call) }
		call.say("u1", "bye")
		call.speaksAndFinishes("u1")

		s.Equal([]string{"u1 8", "u1 0"}, call.charges())
	}
}

func (s *TTSRouterSuite) TestATextThatElevenLabsTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(dialogueVendor)
}

func (s *TTSRouterSuite) TestATextThatInworldTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(inworldVendor)
}

func (s *TTSRouterSuite) TestATextThatCartesiaTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(cartesiaVendor)
}

func (s *TTSRouterSuite) TestATextThatBreezeTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(breezeVendor)
}

func (s *TTSRouterSuite) TestATextThatS2ProTakesAsItsUtteranceEndsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(s2proVendor)
}

// failsAndTakesATextFirst: the voice fails "u1" and takes "bye" for it before the session has read
// the failure. The voice then says "bye" in an utterance of its own.
func (s *TTSRouterSuite) failsAndTakesATextFirst(vendor vendor) {
	late := &lateVoice{ended: make(chan struct{}), read: make(chan struct{})}
	call := s.lateCall(vendor, late)
	call.fails()
	s.arrives(late.ended)
	call.say("u1", "bye")
	late.read <- struct{}{}
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 3"}, call.charges())
}

func (s *TTSRouterSuite) TestATextThatElevenLabsTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(dialogueVendor)
}

func (s *TTSRouterSuite) TestATextThatInworldTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(inworldVendor)
}

func (s *TTSRouterSuite) TestATextThatCartesiaTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(cartesiaVendor)
}

func (s *TTSRouterSuite) TestATextThatBreezeTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(breezeVendor)
}

func (s *TTSRouterSuite) TestATextThatS2ProTookBeforeItsFailureWasReadIsChargedWhenItIsHeard() {
	s.failsAndTakesATextFirst(s2proVendor)
}

func broken() *tts.Error { return &tts.Error{Context: "read", Err: errors.New("socket reset")} }

// hears has the voice say one more utterance of "u1", which it counts as that many characters.
func (v *billedVoice) hears(provider *takingTTS, characters int64) {
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	v.ends(provider, tts.SynthesisComplete{Characters: characters, AudioDurationMs: 100})
}

func (s *TTSRouterSuite) TestASentenceIsChargedWhenOneOfItsTwoTextsIsStillOnItsWayToTheVoice() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	taking, takeMore := make(chan struct{}), make(chan struct{})
	provider.taking = func(request tts.Request) error {
		if request.Text == "more" {
			close(taking)
			<-takeMore
		}
		return nil
	}
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "more"}) }()
	s.arrives(taking)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Interrupted: true, Failure: broken()})
	close(takeMore)
	s.Require().NoError(s.returned(sent))

	s.Equal([]string{"u1 7"}, voice.charges())
}

func (s *TTSRouterSuite) TestASentenceThatFailsAsItsEmptyFinalTextIsOnItsWayIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
		return nil
	}
	voice.say("u1", "")

	s.Equal([]string{"u1 0"}, voice.charges())
}

// The voice failed "hello" and took "bye" and "more" after it, before the session read the failure.
// It says each of them on its own, and "again" is sent in between.
func (s *TTSRouterSuite) TestEveryTextTakenAfterAFailureIsChargedWhenItIsHeard() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, text := range []string{"hello", "bye", "more"} {
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: text}))
	}
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	voice.hears(provider, 3)
	voice.hears(provider, 4)
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 8", "u1 4", "u1 0"}, voice.charges(), "12 characters were heard")
}

func (s *TTSRouterSuite) TestATextTakenAfterAFailureThatFailsTooIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more"}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Interrupted: true, Failure: broken()})
	voice.hears(provider, 4)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 0", "u1 4", "u1 5"}, voice.charges())
}

// The voice counts a text before it sends it, so its count can be higher than what the session handed over.
func (s *TTSRouterSuite) TestAVoiceThatCountedTooMuchForAFailureOwesNothingLater() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 9, Interrupted: true, Failure: broken()})
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
}

// "bye" is on its way to the voice as the caller barges in. The voice cuts "hello", takes "bye" after
// that, and "again" joins it.
func (s *TTSRouterSuite) TestATextOnItsWayToTheVoiceDuringABargeInIsChargedOnce() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		s.Require().NoError(voice.Interrupt())
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500, Interrupted: true})
		return nil
	}
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	provider.taking = nil
	voice.say("u1", "again")
	voice.hears(provider, 8)

	s.Equal([]string{"u1 8", "u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestTextThatJoinsATextSentDuringABargeInIsChargedWithIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error { return voice.Interrupt() }
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = nil
	voice.say("u1", "again")
	voice.hears(provider, 10)

	s.Equal([]string{"u1 10"}, voice.charges())
}

// "bye" is refused for money only after "more", from another goroutine, joined its sentence.
func (s *TTSRouterSuite) TestTextThatJoinedARefusedOneIsStillCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.hears(provider, 5)
	voice.gate.hold, voice.gate.refuse = true, errors.New("no credit")
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	voice.gate.mu.Lock()
	voice.gate.hold, voice.gate.refuse = false, nil
	voice.gate.mu.Unlock()
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more"}))
	close(voice.gate.release)
	s.Require().Error(s.returned(sent))
	s.Contains(slices.Collect(maps.Values(voice.gate.reserved)), int64(200), "4 characters stay reserved")
	voice.hears(provider, 4)

	s.Equal([]string{"u1 5", "u1 4"}, voice.charges())
}

// The adapter counted 2 of the 5 characters of "hello" when it failed.
func (s *TTSRouterSuite) TestAWholeSentenceIsChargedForItselfAfterOneThatFailed() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 2, Interrupted: true, Failure: broken()})
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnUtteranceTheSessionHasNoTextOfIsChargedAsTheVoiceCountedIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.hears(provider, 5)
	s.Equal([]string{"u1 5"}, voice.charges())

	provider = &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice = s.billedVoice(provider)
	voice.hears(provider, 5)
	voice.hears(provider, 3)
	s.Equal([]string{"u1 5", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestASentenceIsNotForgottenWhileManyOthersFinish() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.hears(provider, 5)
	voice.say("u1", "again")
	voice.say("u2", "first")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", Characters: 5, AudioDurationMs: 100})
	voice.heard()
	voice.say("u2", "later")
	given := s.saidUnder(provider.stubTTS)[3]
	for i := range finishedKept + 1 {
		voice.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("other%d", i)})
	}
	// The voice counts one character too many, so a row with its count shows a forgotten sentence.
	voice.hears(provider, 6)
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: given, Characters: 6, AudioDurationMs: 100})
	voice.heard()

	s.Equal([]string{"u1 5", "u2 5", "u1 5", "u2 5"}, voice.charges())
}

// saidUnder is the id that the voice was given with each text.
func (s *TTSRouterSuite) saidUnder(provider *stubTTS) (ids []string) {
	for _, request := range provider.said {
		ids = append(ids, request.ID)
	}
	return ids
}

func (s *TTSRouterSuite) TestTheVoiceGetsANewIDForASentenceSaidUnderTheIDOfAFinishedOne() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	finishes := func(id string) {
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: 5, AudioDurationMs: 100})
		voice.heard()
	}
	voice.say("u1", "hello")
	voice.say("u1", "again")
	finishes("u1")
	voice.say("u1", "third")
	ids := s.saidUnder(provider)
	s.Equal([]string{"u1", "u1"}, ids[:2], "a text joins the sentence that is being said")
	s.NotEqual("u1", ids[2])
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 100})

	finishes(ids[2])
	voice.say("u1", "fourth")
	s.NotContains(ids, s.saidUnder(provider)[3])
	finishes(s.saidUnder(provider)[3])

	s.Equal([]string{"u1 10", "u1 5", "u1 6"}, voice.charges())
}

// The voice may still hold the text before, so the rest of the sentence has to reach it under the same id.
func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDOfASentenceWhoseEndItWasNotTold() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 100})
	voice.heard()
	voice.say("u1", "again")
	voice.say("u1", "more")

	s.Equal([]string{"u1", "u1", "u1"}, s.saidUnder(provider))
}

func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDOfASentenceWhoseEndItRefused() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error { return errors.New("refused") }
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}))
	provider.taking = nil
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1", "u1"}, s.saidUnder(provider.stubTTS))
	s.Equal([]string{"u1 5", "u1 5"}, voice.charges())
}

// A final text refused for money is not sent, and the voice is told the end of the sentence instead.
func (s *TTSRouterSuite) TestTheVoiceGetsANewIDOnlyIfItWasToldTheEndOfASentenceRefusedForMoney() {
	for _, told := range []bool{true, false} {
		provider := &takingTTS{stubTTS: newStubTTS()}
		voice := s.billedVoice(provider)
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		voice.gate.refuse = errors.New("no credit")
		provider.taking = func(tts.Request) error {
			if told {
				return nil
			}
			return errors.New("refused")
		}
		s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}))
		voice.gate.refuse, provider.taking = nil, nil
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
		voice.say("u1", "again")

		ids := s.saidUnder(provider.stubTTS)
		s.Equal(told, ids[len(ids)-1] != "u1")
	}
}

// A voice may drop late words of a reply that the person cut off, and it knows them by their id.
func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDOfASentenceThatWasCutOff() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true})
	voice.heard()
	voice.say("u1", "again")

	s.Equal([]string{"u1", "u1"}, s.saidUnder(provider))
}

func (s *TTSRouterSuite) TestAVoiceThatTakesWholeSentencesKeepsTheCallersID() {
	provider := newStubTTS()
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 100})
	voice.heard()
	voice.say("u1", "again")

	s.Equal([]string{"u1", "u1"}, s.saidUnder(provider))
}

func (s *TTSRouterSuite) TestASentenceThatABargeInDroppedIsOneOfTheIDsThatCanBeForgotten() {
	provider := newStubTTS()
	provider.perSentence = true
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Interrupt())

	s.Len(voice.finished, 1)
}

func (s *TTSRouterSuite) TestTheCallerNeverSeesTheIDThatTheVoiceWasGiven() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	var given string
	refused := errors.New("refused")
	provider.refuse = refused
	s.Equal(refused, voice.Synthesize(tts.Request{ID: "u2", Text: "again"}), "an error that names no id stays as it is")
	provider.refuse = nil
	provider.taking = func(request tts.Request) error {
		given = request.ID
		return fmt.Errorf("the utterance %q: %w", request.ID, refused)
	}
	err := voice.Synthesize(tts.Request{ID: "u1", Text: "again", Final: true})
	s.Require().NotEqual("u1", given)
	s.EqualError(err, `the utterance "u1": refused`)
	s.ErrorIs(err, refused)

	provider.taking = func(request tts.Request) error { given = request.ID; return nil }
	voice.say("u1", "again")
	failure := tts.Error{SynthesisID: given, Context: "server", Err: fmt.Errorf("context %s: %w", given, refused)}
	for _, event := range []tts.Event{
		tts.SynthesisStarted{SynthesisID: given, At: time.Now()},
		tts.AudioChunk{SynthesisID: given, Audio: audio.FromBytes(make([]byte, 480), 24000, 1)},
		tts.WordTimings{SynthesisID: given},
		failure,
		tts.SynthesisComplete{SynthesisID: given, Characters: 5, AudioDurationMs: 10, Failure: &failure},
	} {
		provider.emitter.Send(event)
	}
	s.Equal("u1", (<-voice.Events()).(tts.SynthesisStarted).SynthesisID)
	s.Equal("u1", (<-voice.Events()).(tts.AudioChunk).SynthesisID)
	s.Equal("u1", (<-voice.Events()).(tts.WordTimings).SynthesisID)
	failed := (<-voice.Events()).(tts.Error)
	s.Equal("u1", failed.SynthesisID)
	s.EqualError(failed.Err, "context u1: refused")
	complete := (<-voice.Events()).(tts.SynthesisComplete)
	s.Equal("u1", complete.SynthesisID)
	s.Equal("u1", complete.Failure.SynthesisID)
	s.EqualError(complete.Failure.Err, "context u1: refused")

	s.Equal([]string{"u1 5", "u1 5"}, voice.charges())
	s.NotContains(voice.logs.String(), given)
}

func (s *TTSRouterSuite) TestElevenLabsSpeaksTextUnderTheIDOfAFinishedSentence() {
	call := s.call(elevenLabsVendor)
	call.say("u1", "hello")
	call.speaksAndFinishes("u1")
	call.say("u1", "bye")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 5", "u1 3"}, call.charges())
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextUnderTheIDOfASentenceThatWasCutOff() {
	call := s.call(elevenLabsVendor)
	call.say("u1", "hello")
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)
	s.Require().NoError(call.Interrupt())
	next[tts.SynthesisComplete](call)
	call.say("u1", "bye")
	call.say("u2", "more")
	var frames string
	for !strings.Contains(frames, "more") {
		_, frame, err := call.conn.ReadMessage()
		s.Require().NoError(err)
		frames += string(frame)
	}

	s.NotContains(frames, "bye")
}
