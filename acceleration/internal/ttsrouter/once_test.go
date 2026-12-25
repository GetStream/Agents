package ttsrouter

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// lateVoice is a real voice whose events the test can delay before the session reads them.
type lateVoice struct {
	tts.TTS
	// before runs once, after the session has counted a text and before the voice has it.
	before func()
	events chan tts.Event
	// When ended is set, relay sends on it each time the voice completes an utterance. relay then holds that
	// completion back until the test sends on the read channel or closes it.
	ended, read chan struct{}
}

func heldBack() *lateVoice {
	return &lateVoice{ended: make(chan struct{}, 4), read: make(chan struct{})}
}

func (v *lateVoice) Synthesize(request tts.Request) error {
	if before := v.before; before != nil {
		v.before = nil
		before()
	}
	return v.TTS.Synthesize(request)
}

func (v *lateVoice) Events() <-chan tts.Event { return v.events }

func (v *lateVoice) Client() *websocket.Conn {
	return v.TTS.(interface{ Client() *websocket.Conn }).Client()
}

func (v *lateVoice) relay() {
	defer close(v.events)
	for event := range v.TTS.Events() {
		if _, over := event.(tts.SynthesisComplete); over && v.ended != nil {
			v.ended <- struct{}{}
			<-v.read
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

// fails ends "u1" with an error and no audio, and the connection stays open.
func (c *vendorCall) fails() {
	if c.vendor.named != "" {
		c.vendorSays(c.vendor.named)
		return
	}
	// A dialogue error names no utterance and does not end the turn.
	c.vendorSays(`{"message":"Invalid text.","error":"invalid_text"}`)
	c.vendorSays(c.vendor.finished)
}

func (c *vendorCall) speaksAndFinishes(id string) {
	c.vendorSpeaks(id)
	c.vendorSays(strings.ReplaceAll(c.vendor.finished, `"u1"`, `"`+id+`"`))
	c.suite.NotZero(next[tts.SynthesisComplete](c).AudioDurationMs)
}

// charges ends the call and returns one string for each utterance, with its id and the
// charged characters.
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

// long is the length of a text that does not fit in the buffers of a connection.
const long = 16 << 20

var helloAndLong = fmt.Sprintf("u1 %d", len("hello")+long)

// failsWhileATextIsWritten fails "u1" while the voice is still writing a long text for it. The then argument
// says what happens to that write.
func (s *TTSRouterSuite) failsWhileATextIsWritten(vendor vendor, then func(call *vendorCall)) (*vendorCall, error) {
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

	s.Equal([]string{helloAndLong, "u2 3"}, call.charges())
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

	s.Equal([]string{helloAndLong}, call.charges())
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

	s.Equal([]string{helloAndLong}, call.charges())
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterBreezeFailedIsChargedAsBefore() {
	s.longTextIsCutOff(breezeVendor)
}

func (s *TTSRouterSuite) TestALongTextCutOffAfterS2ProFailedIsChargedAsBefore() {
	s.longTextIsCutOff(s2proVendor)
}

// endsJustBeforeTheVoiceTakesAText ends the utterance after the session has counted "bye". The voice
// then says "bye" in an utterance of its own. The row of the first utterance is charged for both texts.
func (s *TTSRouterSuite) endsJustBeforeTheVoiceTakesAText(vendor vendor, end func(call *vendorCall)) {
	late := new(lateVoice)
	call := s.lateCall(vendor, late)
	late.before = func() { end(call) }
	call.say("u1", "bye")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 8", "u1 0"}, call.charges())
}

func failsFirst(call *vendorCall) {
	call.fails()
	next[tts.SynthesisComplete](call)
}

func finishesFirst(call *vendorCall) { call.speaksAndFinishes("u1") }

func (s *TTSRouterSuite) TestATextThatElevenLabsTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(elevenLabsVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(elevenLabsVendor, finishesFirst)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(dialogueVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(dialogueVendor, finishesFirst)
}

func (s *TTSRouterSuite) TestATextThatInworldTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(inworldVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatInworldTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(inworldVendor, finishesFirst)
}

func (s *TTSRouterSuite) TestATextThatCartesiaTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(cartesiaVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatCartesiaTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(cartesiaVendor, finishesFirst)
}

func (s *TTSRouterSuite) TestATextThatBreezeTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(breezeVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatBreezeTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(breezeVendor, finishesFirst)
}

func (s *TTSRouterSuite) TestATextThatS2ProTakesAsItsUtteranceFailsIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(s2proVendor, failsFirst)
}

func (s *TTSRouterSuite) TestATextThatS2ProTakesAsItsUtteranceFinishesIsChargedOnce() {
	s.endsJustBeforeTheVoiceTakesAText(s2proVendor, finishesFirst)
}

// failsAndTakesATextFirst has the voice fail "u1" and then accept "bye" under "u1". The session has not
// read the failure yet. The voice then says "bye" in an utterance of its own.
func (s *TTSRouterSuite) failsAndTakesATextFirst(vendor vendor) {
	late := heldBack()
	call := s.lateCall(vendor, late)
	call.fails()
	s.arrives(late.ended)
	call.say("u1", "bye")
	close(late.read)
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 8"}, call.charges(), "\"hello\" may have been said too")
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

var errNoCredit = errors.New("no credit")

func broken() *tts.Error { return &tts.Error{Context: "read", Err: errors.New("socket reset")} }

// hears has the voice say one more utterance of "u1" and report characters as its character count.
func (v *billedVoice) hears(provider *takingTTS, characters int64) {
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	v.ends(provider, tts.SynthesisComplete{Characters: characters, AudioDurationMs: 100})
}

// settlesOthers settles n utterances, each with an id of its own.
func (v *billedVoice) settlesOthers(n int) {
	for i := range n {
		v.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("other%d", i)})
	}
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

func (s *TTSRouterSuite) TestASentenceThatFailsAfterOneOfItsTextsWasRefusedForMoneyIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.refuse = errNoCredit
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	voice.gate.refuse = nil
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})

	s.Equal([]string{"u1 0"}, voice.charges())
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

// The voice took "bye" and "more" after it failed "hello", before the session read the failure. The session
// then sends "again", and the voice says all three texts, each in an utterance of its own.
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

	s.Equal([]string{"u1 0", "u1 17", "u1 0", "u1 0"}, voice.charges(), "each text is charged once")
}

// The caller barges in while "bye" is on its way to the voice. The voice cuts "hello" and then takes
// "bye". After that, "again" joins the sentence of "bye".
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

// "hello" is still being reserved when the caller barges in, so the voice never gets it.
func (s *TTSRouterSuite) TestAWholeSentenceReservedDuringABargeInIsNotSent() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.stalls()
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Interrupt())
	close(voice.gate.release)

	s.Require().ErrorIs(s.returned(sent), ErrInterrupted)
	s.Empty(provider.said)
	s.Empty(voice.charges())
}

func (s *TTSRouterSuite) TestABargeInEndsTheSentencesOfEveryID() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	ids := []string{"u1", "u2"}
	ends := func(characters int64) {
		for _, id := range ids {
			provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: characters, AudioDurationMs: 100})
			voice.heard()
		}
	}
	for _, id := range ids {
		s.Require().NoError(voice.Synthesize(tts.Request{ID: id, Text: "hello"}))
	}
	s.Require().NoError(voice.Interrupt())
	for _, id := range ids {
		voice.say(id, "bye")
	}
	ends(5)
	ends(3)

	s.Equal([]string{"u1 5", "u2 5", "u1 3", "u2 3"}, voice.charges())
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

// "more" comes from another goroutine and joins the sentence of "bye" before "bye" is refused for money.
func (s *TTSRouterSuite) TestTextThatJoinedARefusedOneIsStillCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.hears(provider, 5)
	voice.gate.hold, voice.gate.refuse = true, errNoCredit
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	voice.gate.mu.Lock()
	voice.gate.refuse = nil
	voice.gate.mu.Unlock()
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more"}))
	close(voice.gate.release)
	s.Require().Error(s.returned(sent))
	s.Contains(slices.Collect(maps.Values(voice.gate.held())), int64(200), "4 characters stay reserved")
	voice.hears(provider, 4)

	s.Equal([]string{"u1 5", "u1 4"}, voice.charges())
}

// The adapter counted 2 of the 5 characters of "hello" when it failed.
func (s *TTSRouterSuite) TestAWholeSentenceThatFailedIsChargedWhenItsIDIsHeard() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 2, Interrupted: true, Failure: broken()})
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 10"}, voice.charges())
}

// wholeSentenceStaysOpen: the final text "bye" is refused, and the voice is not told that the sentence of
// "hello" ended. The caller then ends it with "again".
func (s *TTSRouterSuite) wholeSentenceStaysOpen(refuse func(voice *billedVoice, provider *takingTTS) (accept func())) {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	accept := refuse(voice, provider)
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}))
	accept()
	voice.say("u1", "again")
	voice.hears(provider, 10)

	s.Equal([]string{"u1 10"}, voice.charges())
}

func (s *TTSRouterSuite) TestAWholeSentenceStaysOpenWhenTheVoiceRefusesItsFinalText() {
	s.wholeSentenceStaysOpen(func(_ *billedVoice, provider *takingTTS) func() {
		provider.refuse = errors.New("refused")
		return func() { provider.refuse = nil }
	})
}

func (s *TTSRouterSuite) TestAWholeSentenceStaysOpenWhenItsFinalTextIsRefusedForMoneyAndTheVoiceRefusesItsEnd() {
	s.wholeSentenceStaysOpen(func(voice *billedVoice, provider *takingTTS) func() {
		voice.gate.refuse, provider.refuse = errNoCredit, errors.New("refused")
		return func() { voice.gate.refuse, provider.refuse = nil, nil }
	})
}

func (s *TTSRouterSuite) TestAWholeSentenceThatFailsUnderAUsedIDIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	for range 2 {
		voice.say("u1", "bye")
		voice.ends(provider, tts.SynthesisComplete{Interrupted: true, Failure: broken()})
	}

	s.Equal([]string{"u1 5", "u1 0", "u1 0"}, voice.charges())
}

// The request of a whole sentence can fail before Synthesize returns.
func (s *TTSRouterSuite) TestAWholeSentenceThatFailsAsItIsHandedOverIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Interrupted: true, Failure: broken()})
		return nil
	}
	voice.say("u1", "hello")

	s.Equal([]string{"u1 0"}, voice.charges())
}

// The failure is about "hello" only. The voice still says "bye", which was also sent as "u1".
func (s *TTSRouterSuite) hearsTheSecondTextAfterTheFirstIsRefused(vendor vendor) {
	call := s.lateCall(vendor, new(lateVoice))
	call.say("u1", "bye")
	call.fails()
	s.Zero(next[tts.SynthesisComplete](call).AudioDurationMs)
	call.say("u1", "more")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 12"}, call.charges())
}

func (s *TTSRouterSuite) TestATextThatElevenLabsSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(dialogueVendor)
}

func (s *TTSRouterSuite) TestATextThatInworldSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(inworldVendor)
}

func (s *TTSRouterSuite) TestATextThatCartesiaSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(cartesiaVendor)
}

func (s *TTSRouterSuite) TestATextThatBreezeSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(breezeVendor)
}

func (s *TTSRouterSuite) TestATextThatS2ProSaysAfterItRefusedAnotherOfItsSentenceIsCharged() {
	s.hearsTheSecondTextAfterTheFirstIsRefused(s2proVendor)
}

// opensOthers settles finishedKept utterances and has the voice start each one again, so the session
// cannot forget any of them.
func (v *billedVoice) opensOthers() {
	v.settlesOthers(finishedKept)
	for i := range finishedKept {
		v.observe(tts.SynthesisStarted{SynthesisID: fmt.Sprintf("other%d", i), At: time.Now()})
	}
}

func (s *TTSRouterSuite) TestATextThatFailedUnderAUsedIDIsChargedWhenHeardWhileManyOtherIDsAreOpen() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.opensOthers()
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	voice.hears(provider, 3)

	s.Equal([]string{"u1 5", "u1 0", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestALateTextIsChargedWhenHeardWhileManyOtherIDsAreOpen() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.opensOthers()
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	voice.settle(tts.SynthesisComplete{SynthesisID: "one more"})
	voice.say("u1", "more")
	voice.hears(provider, 7)

	s.Equal([]string{"u1 0", "u1 12"}, voice.charges())
}

// replies sends "one", "three" and "seventh" as "u1", each after the voice ended the one before. The
// failed argument lists the texts that the voice fails with no audio.
func (s *TTSRouterSuite) replies(failed ...string) []string {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, text := range []string{"one", "three", "seventh"} {
		voice.say("u1", text)
		if slices.Contains(failed, text) {
			voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
			continue
		}
		voice.hears(provider, int64(len(text)))
	}
	return voice.charges()
}

func (s *TTSRouterSuite) TestAReplyWhosePartsAllFailIsNotCharged() {
	s.Equal([]string{"u1 0", "u1 0", "u1 0"}, s.replies("one", "three", "seventh"))
}

func (s *TTSRouterSuite) TestAReplyWhoseFirstPartFailsIsChargedInFull() {
	s.Equal([]string{"u1 0", "u1 8", "u1 7"}, s.replies("one"))
}

func (s *TTSRouterSuite) TestAReplyWhoseLastPartFailsIsChargedForWhatWasHeard() {
	s.Equal([]string{"u1 3", "u1 5", "u1 0"}, s.replies("seventh"))
}

// The session is still reserving the money for "hello" again when "bye" fails and is heard, so it has not
// reserved "bye" again yet.
func (s *TTSRouterSuite) TestATextThatFailedTwiceIsChargedOnceWhenItsIDIsHeard() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.stalls()
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	s.arrives(voice.gate.in)
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	voice.hears(provider, 8)
	voice.hears(provider, 8)
	close(voice.gate.release)

	s.Equal([]string{"u1 0", "u1 0", "u1 8", "u1 0"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnUnpaidTextIsNotReportedAsAMistakeInTheCountOfTheVoice() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	// The warning is logged once in a process, and another test may have caused it.
	miscounted.Delete(voice.config.Name())
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Failure: broken()})
	voice.say("u1", "bye")
	voice.hears(provider, 3)
	voice.hears(provider, 3)

	s.Equal([]string{"u1 0", "u1 8", "u1 0"}, voice.charges())
	s.NotContains(voice.logs.String(), "the voice counted characters")
}

func (s *TTSRouterSuite) TestAnUnpaidTextIsNotChargedWhenItsIDEndsInSilence() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Characters: 3})

	s.Equal([]string{"u1 0", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestAFailureOfOneMoreTextIsChargedWhenTooManyAreUnpaid() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	ends := func(id string, complete tts.SynthesisComplete) {
		complete.SynthesisID = id
		provider.emitter.Send(complete)
		voice.heard()
	}
	var want []string
	fails := func(id string, charged int) {
		voice.say(id, "hello")
		ends(id, tts.SynthesisComplete{Failure: broken()})
		want = append(want, fmt.Sprintf("%s %d", id, charged))
	}
	for i := 1; i <= 256; i++ {
		fails(fmt.Sprintf("u%d", i), 0)
	}
	fails("u257", 5)
	fails("u256", 5)
	fails("u1", 5)
	for _, id := range []string{"u1", "u256"} {
		voice.say(id, "bye")
		ends(id, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 100})
		want = append(want, id+" 8")
	}
	fails("u258", 0)
	fails("u259", 0)
	fails("u260", 5)

	s.Equal(want, voice.charges())
}

func (s *TTSRouterSuite) TestAFailureIsChargedWhenTooManyTextsOfItsOwnIDAreUnpaid() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	want := slices.Repeat([]string{"u1 0"}, 256)
	for range 257 {
		voice.say("u1", "hello")
		voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	}

	s.Equal(append(want, "u1 5"), voice.charges())
}

func (s *TTSRouterSuite) TestSoundWithNoUnpaidTextLeavesTheLimitOfUnpaidTexts() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	for range 257 {
		voice.fails(provider, "hello")
	}

	s.Equal(append(append([]string{"u1 5"}, slices.Repeat([]string{"u1 0"}, 256)...), "u1 5"), voice.charges())
}

func (s *TTSRouterSuite) TestTwoTextsPaidByOneRowAreBothTakenOffTheLimit() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.fails(provider, "hello")
	voice.fails(provider, "hello")
	voice.ends(provider, tts.SynthesisComplete{AudioDurationMs: 100})
	for range 257 {
		voice.fails(provider, "hello")
	}

	s.Equal(append(append([]string{"u1 0", "u1 0", "u1 10"}, slices.Repeat([]string{"u1 0"}, 256)...), "u1 5"), voice.charges())
}

func (s *TTSRouterSuite) TestAFailureOfAWholeSentenceIsChargedWhenTooManyAreUnpaid() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	for range 257 {
		voice.fails(provider, "hello")
	}

	s.Equal(append(slices.Repeat([]string{"u1 0"}, 256), "u1 5"), voice.charges())
}

// Each connection is lost, so each failure also says that its sentence was cut off.
func (s *TTSRouterSuite) TestSoundTakesAnUnpaidWholeSentenceOffTheLimit() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	fails := func() {
		voice.say("u1", "hello")
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
	}
	fails()
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	for range 257 {
		fails()
	}

	s.Equal(append(append([]string{"u1 0", "u1 5"}, slices.Repeat([]string{"u1 0"}, 256)...), "u1 5"), voice.charges())
}

func (s *TTSRouterSuite) TestEmptyUtterancesThatFailAreNotCountedAsUnpaidTexts() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	want := slices.Repeat([]string{"u1 0"}, 257)
	for range 256 {
		voice.say("u1", "")
		voice.ends(provider, tts.SynthesisComplete{Failure: broken()})
	}
	voice.say("u1", "hello")
	voice.ends(provider, tts.SynthesisComplete{Failure: broken()})

	s.Equal(want, voice.charges())
}

// The voice drops "again", as ElevenLabs does after a barge-in, so only the empty utterance completes.
func (s *TTSRouterSuite) TestATextDroppedAfterABargeInOnAnEmptyUtteranceIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "again")
	voice.ends(provider, tts.SynthesisComplete{Interrupted: true})
	s.settled(voice.Session)

	lines := s.synthesisLines(&voice.logs)
	s.Require().Len(lines, 2)
	s.EqualValues(0, lines[0]["cost_micros"])
	s.Equal("closed", lines[1]["error_code"], "\"again\" has no row")
}

// The voice takes the empty text after the cut, so it says "again" in the same utterance.
func (s *TTSRouterSuite) TestATextAfterAnEmptyOneSentDuringABargeInIsCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error { return voice.Interrupt() }
	voice.say("u1", "")
	provider.taking = nil
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 5"}, voice.charges())
}

// The voice cuts "hello" and "late" together, since "late" reached it before the cut.
func (s *TTSRouterSuite) TestATextThatReachesTheVoiceBeforeItIsCutOffIsChargedWithItsSentence() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.cut = func() { voice.say("u1", "late") }
	s.Require().NoError(voice.Interrupt())
	voice.ends(provider, tts.SynthesisComplete{Characters: 9, AudioDurationMs: 100, Interrupted: true})

	s.Equal([]string{"u1 9"}, voice.charges())
}

func (s *TTSRouterSuite) TestASecondBargeInEndsTheSecondSentenceOfAnID() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, text := range []string{"hello", "bye"} {
		s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: text}))
		s.Require().NoError(voice.Interrupt())
	}
	voice.say("u1", "more")
	for _, characters := range []int64{5, 3, 4} {
		voice.ends(provider, tts.SynthesisComplete{Characters: characters, AudioDurationMs: 100})
	}

	s.Equal([]string{"u1 5", "u1 3", "u1 4"}, voice.charges())
}

// errUnchecked is what a reservation gets when the balance cannot be read at that moment.
var errUnchecked = policy.Refusal(policy.Code(policy.ErrNoCredits), true)

// bargedInAsATextIsSent returns a session that the caller interrupted while "hello" was on its way to the
// voice. The balance cannot be checked after that.
func (s *TTSRouterSuite) bargedInAsATextIsSent() *billedVoice {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error { return voice.Interrupt() }
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = nil
	voice.gate.refuse = errUnchecked
	return voice
}

func (s *TTSRouterSuite) TestTheFirstTextAfterABargeInIsRefusedWhenTheBalanceCannotBeChecked() {
	voice := s.bargedInAsATextIsSent()

	for range 2 {
		s.ErrorIs(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}), errUnchecked)
	}
}

func (s *TTSRouterSuite) TestTheSecondTextAfterABargeInIsSentWhenTheBalanceCannotBeChecked() {
	voice := s.bargedInAsATextIsSent()
	voice.gate.refuse = nil
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	voice.gate.refuse = errUnchecked

	s.NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more"}))
}

func (s *TTSRouterSuite) TestATextIsSentWithAnUncheckedBalanceWhileTheFirstOneAfterABargeInIsReserved() {
	voice := s.billedVoice(newStubTTS())
	s.Require().NoError(voice.Interrupt())
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}) }()
	s.arrives(voice.gate.in)
	voice.gate.mu.Lock()
	voice.gate.refuse = errUnchecked
	voice.gate.mu.Unlock()

	s.NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	close(voice.gate.release)
	s.NoError(s.returned(sent))
}

func (s *TTSRouterSuite) TestTheFirstTextOfAnUtteranceIsRefusedWhenTheBalanceCannotBeChecked() {
	voice := s.billedVoice(newStubTTS())
	voice.gate.refuse = errUnchecked

	s.ErrorIs(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}), errUnchecked)
}

func (s *TTSRouterSuite) TestATextOfAnUtteranceUnderWayIsSentWhenTheBalanceCannotBeChecked() {
	voice := s.billedVoice(newStubTTS())
	s.Require().NoError(voice.Interrupt())
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.refuse = errUnchecked

	s.NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
}

func (s *TTSRouterSuite) TestAnUtteranceTheSessionHasNoTextOfIsChargedAsTheVoiceCountedIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.hears(provider, 5)

	s.Equal([]string{"u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestEachUtteranceOfAWholeSentenceVoiceWithNoTextHereIsChargedAsTheVoiceCountedIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.hears(provider, 5)
	voice.hears(provider, 3)

	s.Equal([]string{"u1 5", "u1 3"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnIDIsRememberedFromTheLastTimeItEnded() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.settlesOthers(finishedKept - 1)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.settle(tts.SynthesisComplete{SynthesisID: "one more"})
	voice.hears(provider, 3)

	s.Equal([]string{"u1 5", "u1 5", "u1 0"}, voice.charges(), "the third utterance says text that was charged before")
}

// The row of "hello" is written while the voice refuses the end of that sentence. The row keeps its reservation.
func (s *TTSRouterSuite) TestAnEndThatIsRefusedAsItsSentenceSettlesReleasesNothing() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
		return errors.New("refused")
	}
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Final: true}))

	s.Empty(voice.gate.released)
	s.Equal([]string{"u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestASentenceAfterOneWhoseEndTheVoiceRefusedIsChargedForItself() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error { return errors.New("refused") }
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}))
	provider.taking = nil
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 5", "u1 5"}, voice.charges())
}

// saysAnIDAgain: the caller uses the id of a finished reply again. The voice may trim the spaces of the
// finished reply, and its count for that reply is then lower than the session's.
func (s *TTSRouterSuite) saysAnIDAgain(vendor vendor) {
	call := s.call(vendor)
	s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "This"}))
	call.say("u1", " is")
	call.speaksAndFinishes("u1")
	call.say("u1", "bye")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 7", "u1 3"}, call.charges())
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsDialogueUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(dialogueVendor)
}

func (s *TTSRouterSuite) TestAReplyOfInworldUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(inworldVendor)
}

func (s *TTSRouterSuite) TestAReplyOfCartesiaUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(cartesiaVendor)
}

func (s *TTSRouterSuite) TestAReplyOfBreezeUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(breezeVendor)
}

func (s *TTSRouterSuite) TestAReplyOfS2ProUnderTheIDOfAFinishedOneIsChargedForItself() {
	s.saysAnIDAgain(s2proVendor)
}

func (s *TTSRouterSuite) TestATextAfterAnEmptyFinalOneIsChargedOnce() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "")
	voice.say("u1", "hello")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 5"}, voice.charges())
}

// textAfterARefusedOne: the vendor closes the connection of "u1", so the voice cannot send "bad". "bye" is
// sent as "u1" before the session has read the failure of the utterance.
func (s *TTSRouterSuite) textAfterARefusedOne(vendor vendor) (call *vendorCall, err error) {
	late := heldBack()
	call = s.lateCall(vendor, late)
	seen := call.closedUnseen(websocket.CloseInternalServerErr)
	call.down.Store(true)
	s.Require().Error(call.Synthesize(tts.Request{ID: "u1", Text: "bad"}))
	call.down.Store(false)
	seen()
	s.arrives(late.ended)
	err = call.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true})
	close(late.read)
	return call, err
}

func (s *TTSRouterSuite) chargedAfterARefusedText(vendor vendor) {
	call, err := s.textAfterARefusedOne(vendor)
	s.Require().NoError(err)
	call.conn = call.accepted()
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 8"}, call.charges(), "\"hello\" may have been said too")
}

func (s *TTSRouterSuite) TestATextThatInworldSaysAfterOneItCouldNotSendIsChargedWithTheOneThatFailed() {
	s.chargedAfterARefusedText(inworldVendor)
}

func (s *TTSRouterSuite) TestATextThatCartesiaSaysAfterOneItCouldNotSendIsChargedWithTheOneThatFailed() {
	s.chargedAfterARefusedText(cartesiaVendor)
}

// ElevenLabs drops "bye", since the connection of "u1" is lost. It reports no failure when a write of its
// own fails, so the sentence is charged.
func (s *TTSRouterSuite) TestATextThatElevenLabsDropsAfterOneItCouldNotSendIsChargedAsBefore() {
	call, err := s.textAfterARefusedOne(elevenLabsVendor)
	s.Require().NoError(err)
	next[tts.SynthesisComplete](call)

	s.Equal([]string{"u1 8"}, call.charges())
}

// refusedAfterARefusedText runs on the voices that do not open a lost connection again.
func (s *TTSRouterSuite) refusedAfterARefusedText(vendor vendor) {
	call, err := s.textAfterARefusedOne(vendor)
	s.Require().Error(err)
	next[tts.SynthesisComplete](call)

	s.Equal([]string{"u1 0"}, call.charges())
}

func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueRefusesAfterOneItCouldNotSendIsNotCharged() {
	s.refusedAfterARefusedText(dialogueVendor)
}

func (s *TTSRouterSuite) TestATextThatBreezeRefusesAfterOneItCouldNotSendIsNotCharged() {
	s.refusedAfterARefusedText(breezeVendor)
}

func (s *TTSRouterSuite) TestATextThatS2ProRefusesAfterOneItCouldNotSendIsNotCharged() {
	s.refusedAfterARefusedText(s2proVendor)
}

// waitsIn returns once a goroutine waits in call. state is what the runtime calls that wait.
func (s *TTSRouterSuite) waitsIn(state, call string) {
	stacks := make([]byte, 4<<20)
	s.Require().Eventually(func() bool {
		all := string(stacks[:runtime.Stack(stacks, true)])
		return slices.ContainsFunc(strings.Split(all, "\n\n"), func(goroutine string) bool {
			return strings.Contains(goroutine, "["+state) && strings.Contains(goroutine, call)
		})
	}, 10*time.Second, 5*time.Millisecond)
}

// flushFails has the vendor close the connection while "bad" is being written, so "bad" goes out and the
// flush fails. The read loop does not report the close until you call seen.
func (c *vendorCall) flushFails() (seen func()) {
	client := c.provider.(interface{ Client() *websocket.Conn }).Client()
	raw := client.NetConn().(*net.TCPConn)
	// The buffers get a fixed size, so they cannot grow and make room after the test has filled them.
	c.suite.Require().NoError(raw.SetWriteBuffer(64 << 10))
	c.suite.Require().NoError(c.conn.NetConn().(*net.TCPConn).SetReadBuffer(64 << 10))
	// This handler answers the close while "bad" is still being written. The answer goes out right after "bad",
	// and no frame can follow the answer, so the flush fails.
	reading, answer, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	client.SetCloseHandler(func(code int, _ string) error {
		close(reading)
		<-answer
		_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(10*time.Second))
		<-release
		return nil
	})
	seen = sync.OnceFunc(func() { close(release) })
	c.suite.T().Cleanup(seen)
	// The vendor closes before the buffers are full, since its frame can make room in them.
	c.vendorCloses(websocket.CloseInternalServerErr)
	c.suite.arrives(reading)
	socket, err := raw.SyscallConn()
	c.suite.Require().NoError(err)
	fills := func() (full bool) {
		c.suite.Require().NoError(socket.Write(func(fd uintptr) bool {
			_, refused := syscall.Write(int(fd), make([]byte, 64<<10))
			full = refused != nil
			return true
		}))
		return full
	}
	// This fills the buffers, so the voice waits as it sends "bad". The buffers are full once the socket refuses
	// bytes for half a second. Right after a first refusal, bytes can still move to the vendor's buffer.
	for refusals := 0; refusals < 10; time.Sleep(50 * time.Millisecond) {
		if refusals++; !fills() {
			refusals = 0
		}
	}
	sent := make(chan error, 1)
	go func() { sent <- c.Synthesize(tts.Request{ID: "u1", Text: "bad", Final: true}) }()
	c.suite.waitsIn("IO wait", "websocket.(*Conn).WriteMessage")
	close(answer)
	c.suite.waitsIn("select", "websocket.(*Conn).WriteControl")
	conn := c.conn.NetConn()
	go func() { _, _ = io.Copy(io.Discard, conn) }()
	c.suite.Require().Error(c.suite.returned(sent))
	return seen
}

func (s *TTSRouterSuite) TestATextThatInworldSaysAfterAFailedFlushIsChargedWithTheOneThatFailed() {
	late := heldBack()
	call := s.lateCall(inworldVendor, late)
	call.flushFails()()
	s.arrives(late.ended)
	call.say("u1", "more")
	call.conn = call.accepted()
	close(late.read)
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 9"}, call.charges())
}

// Dialogue opens a lost connection again only after a barge-in.
func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueSaysAfterAFailedFlushIsChargedWithTheOneThatFailed() {
	late := heldBack()
	call := s.lateCall(dialogueVendor, late)
	call.vendorSays(dialogueVendor.refusal)
	next[tts.Error](call)
	call.flushFails()
	s.Require().NoError(call.Interrupt())
	s.arrives(late.ended)
	call.say("u1", "more")
	call.conn = call.accepted()
	close(late.read)
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 9"}, call.charges())
}

// chargedAfterDeltasThatFail: the deltas of a model start with a space, which some voices trim. The voice
// fails them all with no audio.
func (s *TTSRouterSuite) chargedAfterDeltasThatFail(vendor vendor) {
	call := s.call(vendor)
	deltas := []string{"This", " is", " a", " reply"}
	for i, text := range deltas {
		// Breeze and S2 Pro complete an utterance only after they were told its end.
		final := vendor.ready != "" && i == len(deltas)-1
		s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: text, Final: final}))
	}
	call.fails()
	next[tts.SynthesisComplete](call)
	call.say("u1", "hello, again")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 27"}, call.charges(), "15 characters failed, and 12 came after them")
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsDialogueAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(dialogueVendor)
}

func (s *TTSRouterSuite) TestAReplyOfInworldAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(inworldVendor)
}

func (s *TTSRouterSuite) TestAReplyOfCartesiaAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(cartesiaVendor)
}

func (s *TTSRouterSuite) TestAReplyOfBreezeAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(breezeVendor)
}

func (s *TTSRouterSuite) TestAReplyOfS2ProAfterDeltasThatFailedIsChargedWithThem() {
	s.chargedAfterDeltasThatFail(s2proVendor)
}

// "hello" is still being reserved when the caller barges in, so it is not sent. "bb" joins its sentence
// while Interrupt runs, before the voice is cut off, and "cccc" comes later.
func (s *TTSRouterSuite) TestTextThatJoinsATextRefusedByABargeInIsChargedWithTheNext() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.cut = func() { s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bb"})) }
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Interrupt())
	close(voice.gate.release)
	s.Require().ErrorIs(s.returned(sent), ErrInterrupted)
	voice.say("u1", "cccc")
	voice.hears(provider, 6)

	s.Equal([]string{"u1 6"}, voice.charges())
}

// ElevenLabs drops "bye" and "more". "bye" was on its way to the voice during the barge-in.
func (s *TTSRouterSuite) TestTextThatElevenLabsDropsAfterABargeInDuringAHandoverIsNotAddedToTheRow() {
	late := new(lateVoice)
	call := s.lateCall(elevenLabsVendor, late)
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)
	late.before = func() { s.Require().NoError(call.Interrupt()) }
	call.say("u1", "bye")
	call.say("u1", "more")
	next[tts.SynthesisComplete](call)
	s.settled(call.Session)

	lines := s.synthesisLines(&call.logs)
	s.Require().Len(lines, 2)
	s.EqualValues(8*50, lines[0]["cost_micros"], "\"bye\" is charged as before")
	s.Equal("closed", lines[1]["error_code"], "\"more\" has no row")
}

func (s *TTSRouterSuite) TestAnErrorAboutASettledUtteranceIsAFailureOfTheSession() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("late")})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[1], "", "server")
}

// The voice starts "u1" once more after the session settled it, and many other utterances finish before
// that one does.
func (s *TTSRouterSuite) TestAnUtteranceIsNotForgottenWhileTheVoiceIsSayingIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	s.IsType(tts.SynthesisStarted{}, <-voice.Events())
	voice.settlesOthers(finishedKept + 1)
	s.Len(voice.finished, finishedKept)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})

	s.Equal([]string{"u1 5", "u1 0"}, voice.charges())
}

func (s *TTSRouterSuite) TestASessionOfWholeSentencesRemembersOnlyItsLastSettledUtterances() {
	provider := newStubTTS()
	provider.perSentence = true
	voice := s.billedVoice(provider)
	voice.settlesOthers(finishedKept + 10)

	s.Len(voice.finished, finishedKept)
}

func (s *TTSRouterSuite) TestUtterancesThatWereKeptWhileTheVoiceSaidThemAreForgottenOnceTheyComplete() {
	voice := s.billedVoice(newStubTTS())
	settleAll := func() {
		for i := range finishedKept + 10 {
			voice.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("u%d", i)})
		}
	}
	settleAll()
	for i := range finishedKept + 10 {
		voice.observe(tts.SynthesisStarted{SynthesisID: fmt.Sprintf("u%d", i), At: time.Now()})
	}
	settleAll()

	s.Len(voice.finished, finishedKept)
	s.Len(voice.finishedOrder, finishedKept)
}
