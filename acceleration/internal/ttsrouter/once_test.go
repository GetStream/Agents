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
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// lateVoice is a real voice whose events the test can delay before the session reads them.
type lateVoice struct {
	tts.TTS
	// before runs once, after the session has counted a text and before the voice has it.
	before func()
	events chan tts.Event
	// ended, when set, gets a value each time the voice completes an utterance. The session reads that
	// completion only after the test sends a value on read, or closes it.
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

// charges ends the call and returns one string for each utterance, with the caller's id and the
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

// failsWhileATextIsWritten fails "u1" while the voice is still writing a long text of it. The then
// function decides what happens to that write.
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

// hears has the voice say one more utterance of "u1" and report characters as its character count.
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

// The voice took "bye" and "more" after it failed "hello", but before the session read the failure. The
// session sends "again" before the voice says each of those texts in its own utterance.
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

// The voice took " bye" after it failed "hello", and trims the space.
func (s *TTSRouterSuite) TestATrimmedTextTakenAfterAFailureIsChargedForItsOwnLength() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: " bye"}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true, Failure: broken()})
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Uncounted: 1, AudioDurationMs: 100})
	voice.say("u1", "again")
	voice.hears(provider, 5)

	s.Equal([]string{"u1 0", "u1 4", "u1 5"}, voice.charges())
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
}

func (s *TTSRouterSuite) TestEachUtteranceOfAWholeSentenceVoiceWithNoTextHereIsChargedAsTheVoiceCountedIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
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
	// The voice reports 6 characters, one more than was sent, so a row with 6 would show that the session
	// forgot the sentence.
	voice.hears(provider, 6)
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: given, Characters: 6, AudioDurationMs: 100})
	voice.heard()

	s.Equal([]string{"u1 5", "u2 5", "u1 5", "u2 5"}, voice.charges())
}

// "bye" follows a barge-in, so the voice has two sentences under "u1".
func (s *TTSRouterSuite) TestASentenceBehindOneThatWasCutOffIsNotForgottenWhileManyOthersFinish() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "bye")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100, Interrupted: true})
	for i := range finishedKept + 1 {
		voice.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("other%d", i)})
	}
	// The voice reports one character more than was sent, so a row with 4 would show that the session
	// forgot the sentence.
	voice.hears(provider, 4)

	s.Equal([]string{"u1 5", "u1 3"}, voice.charges())
}

// The row of "hello" is written while the voice refuses the end of it, and it keeps its reservation.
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
	finishes := func(id string, characters int64) {
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: characters, AudioDurationMs: 100})
		voice.heard()
	}
	voice.say("u1", "hello")
	voice.say("u1", "again")
	finishes("u1", 10)
	voice.say("u1", "third")
	ids := s.saidUnder(provider)
	s.Equal([]string{"u1", "u1"}, ids[:2], "a text joins the sentence that is being said")
	random, err := uuid.Parse(ids[2])
	s.Require().NoError(err, "a caller cannot guess the id")
	s.EqualValues(4, random.Version())
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 100})

	finishes(ids[2], 5)
	voice.say("u1", "fourth")
	s.NotContains(ids, s.saidUnder(provider)[3])
	finishes(s.saidUnder(provider)[3], 6)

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

// afterAFinalTextRefusedForMoney returns the id that the voice gets for the next sentence. A final text
// refused for money is not sent, and the voice is told the end of the sentence instead. end is what the
// voice answers to that.
func (s *TTSRouterSuite) afterAFinalTextRefusedForMoney(end error) string {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.refuse = errors.New("no credit")
	provider.taking = func(tts.Request) error { return end }
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}))
	voice.gate.refuse, provider.taking = nil, nil
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 100})
	voice.say("u1", "again")
	ids := s.saidUnder(provider.stubTTS)
	return ids[len(ids)-1]
}

func (s *TTSRouterSuite) TestTheVoiceGetsANewIDAfterItWasToldTheEndOfASentenceRefusedForMoney() {
	s.NotEqual("u1", s.afterAFinalTextRefusedForMoney(nil))
}

func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDWhenItRefusesTheEndOfASentenceRefusedForMoney() {
	s.Equal("u1", s.afterAFinalTextRefusedForMoney(errors.New("refused")))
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

// getsANewID: the caller uses the id of a reply that the voice said to its end. The voice may trim the
// spaces of the reply, and its count is then lower than the session's.
func (s *TTSRouterSuite) getsANewID(vendor vendor) {
	call := s.call(vendor)
	s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "This"}))
	call.say("u1", " is")
	call.speaksAndFinishes("u1")
	call.say("u1", "bye")
	s.NotEqual("u1", call.asked("u1"))
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 7", "u1 3"}, call.charges())
}

func (s *TTSRouterSuite) TestElevenLabsGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProGetsANewIDForTheIDOfAFinishedReply() {
	s.getsANewID(s2proVendor)
}

func (s *TTSRouterSuite) TestTheVoiceGetsANewIDAfterATextThatWasReservedAsItsSentenceSettled() {
	provider := newStubTTS()
	voice := s.textWhileSettling(provider, func(voice *billedVoice) {
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 500})
		voice.heard()
	})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 3, AudioDurationMs: 300})
	voice.heard()
	voice.say("u1", "more")

	s.NotEqual("u1", s.saidUnder(provider)[2])
}

func (s *TTSRouterSuite) TestTheVoiceGetsANewIDAfterASentenceThatHadARefusedText() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error { return errors.New("refused") }
	s.Require().Error(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	provider.taking = nil
	voice.say("u1", "more")
	voice.hears(provider, 9)
	voice.say("u1", "again")

	s.NotEqual("u1", s.saidUnder(provider.stubTTS)[2])
}

func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDOfASentenceThatHasNoTextYet() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "")
	voice.say("u1", "hello")
	voice.hears(provider, 5)

	s.Equal([]string{"u1", "u1"}, s.saidUnder(provider.stubTTS))
	s.Equal([]string{"u1 5"}, voice.charges())
}

// The voice reports more than it was sent, so nobody can tell whether it is done with the id.
func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDOfASentenceThatItCountedTooMuchFor() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 6)
	voice.say("u1", "again")

	s.Equal([]string{"u1", "u1"}, s.saidUnder(provider.stubTTS))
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

	s.NotContains(call.readUntilMore(), "bye")
}

// textAfterARefusedOne: the voice cannot send "bad", and the connection of "u1" fails after that. "bye"
// is sent as "u1" before the session has read the failure.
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

	s.Equal([]string{"u1 0", "u1 3"}, call.charges())
}

func (s *TTSRouterSuite) TestATextThatInworldSaysAfterOneItCouldNotSendIsChargedInFull() {
	s.chargedAfterARefusedText(inworldVendor)
}

func (s *TTSRouterSuite) TestATextThatCartesiaSaysAfterOneItCouldNotSendIsChargedInFull() {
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

// refusedAfterARefusedText: these voices do not open a lost connection again.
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

// flushFails has the voice send "bad" and then fail to send its flush. The read loop does not report the
// close until you call seen.
func (c *vendorCall) flushFails() (seen func()) {
	client := c.provider.(interface{ Client() *websocket.Conn }).Client()
	raw := client.NetConn().(*net.TCPConn)
	// Buffers of a fixed size do not grow later.
	c.suite.Require().NoError(raw.SetWriteBuffer(64 << 10))
	c.suite.Require().NoError(c.conn.NetConn().(*net.TCPConn).SetReadBuffer(64 << 10))
	// The buffers are full after this, so the voice waits as it sends "bad".
	for written := 1; written > 0; {
		c.suite.Require().NoError(raw.SetWriteDeadline(time.Now().Add(50 * time.Millisecond)))
		written, _ = raw.Write(make([]byte, 64<<10))
	}
	c.suite.Require().NoError(raw.SetWriteDeadline(time.Time{}))
	sent := make(chan error, 1)
	go func() { sent <- c.Synthesize(tts.Request{ID: "u1", Text: "bad", Final: true}) }()
	c.suite.waitsIn("IO wait", "websocket.(*Conn).WriteMessage")
	// The answer to this close is the next frame after "bad", and no frame can follow it.
	reading, release := make(chan struct{}), make(chan struct{})
	client.SetCloseHandler(func(code int, _ string) error {
		close(reading)
		_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(10*time.Second))
		<-release
		return nil
	})
	c.vendorCloses(websocket.CloseInternalServerErr)
	c.suite.arrives(reading)
	c.suite.waitsIn("select", "websocket.(*Conn).WriteControl")
	conn := c.conn.NetConn()
	go func() { _, _ = io.Copy(io.Discard, conn) }()
	c.suite.Require().Error(c.suite.returned(sent))
	seen = sync.OnceFunc(func() { close(release) })
	c.suite.T().Cleanup(seen)
	return seen
}

func (s *TTSRouterSuite) TestATextThatInworldSaysAfterAFailedFlushIsChargedInFull() {
	late := heldBack()
	call := s.lateCall(inworldVendor, late)
	call.flushFails()()
	s.arrives(late.ended)
	call.say("u1", "more")
	call.conn = call.accepted()
	close(late.read)
	next[tts.SynthesisComplete](call)
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 4"}, call.charges())
}

// Dialogue opens a lost connection again only after a barge-in.
func (s *TTSRouterSuite) TestATextThatElevenLabsDialogueSaysAfterAFailedFlushIsChargedInFull() {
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
	completed := next[tts.SynthesisComplete](call)
	s.EqualValues(5, completed.Characters+completed.Uncounted, "\"bad\" was refused")
	call.speaksAndFinishes("u1")

	s.Equal([]string{"u1 0", "u1 4"}, call.charges())
}

func (s *TTSRouterSuite) TestElevenLabsDoesNotReportATextWhoseFlushFailedAsTaken() {
	call := s.lateCall(elevenLabsVendor, new(lateVoice))
	call.flushFails()

	completed := next[tts.SynthesisComplete](call)
	s.EqualValues(5, completed.Characters+completed.Uncounted, "\"bad\" was refused")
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

	s.Equal([]string{"u1 0", "u1 12"}, call.charges())
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAReplyOfElevenLabsDialogueAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(dialogueVendor)
}

func (s *TTSRouterSuite) TestAReplyOfInworldAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(inworldVendor)
}

func (s *TTSRouterSuite) TestAReplyOfCartesiaAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(cartesiaVendor)
}

func (s *TTSRouterSuite) TestAReplyOfBreezeAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(breezeVendor)
}

func (s *TTSRouterSuite) TestAReplyOfS2ProAfterDeltasThatFailedIsChargedForItsOwnLength() {
	s.chargedAfterDeltasThatFail(s2proVendor)
}

// aLaterTextIsDropped: ElevenLabs says "bye" in a second utterance of "u1", and end cuts that one off.
// "late" is sent as "u1" before the session has read the end of "bye".
func (s *TTSRouterSuite) aLaterTextIsDropped(end func(call *vendorCall, readFirst func())) {
	late := heldBack()
	call := s.lateCall(elevenLabsVendor, late)
	call.vendorSpeaks("u1")
	call.vendorSays(elevenLabsVendor.finished)
	s.arrives(late.ended)
	call.say("u1", "bye")
	end(call, func() {
		late.read <- struct{}{}
		next[tts.SynthesisComplete](call)
	})
	s.arrives(late.ended)
	call.say("u1", "late")
	close(late.read)
	next[tts.SynthesisComplete](call)

	s.NotContains(call.readUntilMore(), "late")
}

// readUntilMore says "more" as "u2" and returns what the vendor gets up to it.
func (c *vendorCall) readUntilMore() (frames string) {
	c.say("u2", "more")
	if c.conn == nil {
		c.conn = c.accepted()
	}
	for !strings.Contains(frames, "more") {
		_, frame, err := c.conn.ReadMessage()
		c.suite.Require().NoError(err)
		frames += string(frame)
	}
	return frames
}

// isLost ends the connection, and the next text opens another.
func (c *vendorCall) isLost() {
	c.suite.Require().NoError(c.conn.NetConn().Close())
	c.conn = nil
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextUnderTheIDOfASentenceWhoseConnectionWasLost() {
	call := s.call(elevenLabsVendor)
	call.say("u1", "hello")
	call.isLost()
	next[tts.SynthesisComplete](call)
	call.say("u1", "late")

	s.NotContains(call.readUntilMore(), "late")
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextAfterABargeInWhoseUtteranceTheSessionKnows() {
	s.aLaterTextIsDropped(func(call *vendorCall, readFirst func()) {
		readFirst()
		s.Require().NoError(call.Interrupt())
	})
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextAfterABargeInWhoseUtteranceTheSessionDoesNotKnowYet() {
	s.aLaterTextIsDropped(func(call *vendorCall, readFirst func()) {
		s.Require().NoError(call.Interrupt())
		readFirst()
	})
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextAfterALostConnectionWhoseUtteranceTheSessionKnows() {
	s.aLaterTextIsDropped(func(call *vendorCall, readFirst func()) {
		readFirst()
		call.isLost()
	})
}

func (s *TTSRouterSuite) TestElevenLabsDropsTextAfterALostConnectionWhoseUtteranceTheSessionDoesNotKnowYet() {
	s.aLaterTextIsDropped(func(call *vendorCall, readFirst func()) {
		call.isLost()
		readFirst()
	})
}

// An empty final text opens an utterance with nothing to say, which a barge-in cuts off too.
func (s *TTSRouterSuite) TestTheVoiceKeepsTheIDAfterABargeInDuringAnUtteranceWithNoText() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for _, id := range []string{"u1", "u2"} {
		s.Require().NoError(voice.Synthesize(tts.Request{ID: id, Text: "hello"}))
		voice.say(id, "")
	}
	s.Require().NoError(voice.Interrupt())
	for _, id := range []string{"u1", "u2"} {
		voice.completes(provider, id, 5)
		voice.say(id, "late")
	}

	s.Equal([]string{"u1", "u1", "u2", "u2", "u1", "u2"}, s.saidUnder(provider.stubTTS))
}

// "hello" is still being reserved when the caller barges in, so it is not sent. "bb" joins its sentence
// after the voice was cut off, and "cccc" comes later.
func (s *TTSRouterSuite) TestTextThatJoinsATextRefusedByABargeInIsChargedWithTheNext() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.cut = func() { s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bb"})) }
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}) }()
	s.arrives(voice.gate.in)
	voice.gate.mu.Lock()
	voice.gate.hold = false
	voice.gate.mu.Unlock()
	s.Require().NoError(voice.Interrupt())
	close(voice.gate.release)
	s.Require().ErrorIs(s.returned(sent), ErrInterrupted)
	voice.say("u1", "cccc")
	voice.hears(provider, 6)

	s.Equal([]string{"u1 6"}, voice.charges())
}

// ElevenLabs drops "bye", which was on its way during the barge-in, and "more".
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

func (s *TTSRouterSuite) TestAnEndThatTheVoiceRefusesNamesTheCallersID() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	voice.gate.refuse = errors.New("no credit")
	provider.taking = func(request tts.Request) error { return fmt.Errorf("the utterance %q is gone", request.ID) }

	s.ErrorContains(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}), `the utterance "u1" is gone`)
}

func (s *TTSRouterSuite) TestAFailureThatOnlyTheCompletionTellsIsLoggedWithTheCallersID() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "again")
	given := s.saidUnder(provider.stubTTS)[1]
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: given, Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: fmt.Errorf("context %s: reset", given)}})
	voice.heard()

	s.Equal([]string{"u1 5", "u1 0"}, voice.charges())
	s.Contains(voice.logs.String(), "context u1: reset")
}

// namedByTheCaller: the voice was given an id of its own for "again", and the caller names that id for
// "others". then is what happens to "again" before that.
func (s *TTSRouterSuite) namedByTheCaller(then func(voice *billedVoice, provider *takingTTS, given string)) (voice *billedVoice, provider *takingTTS, given, own string) {
	provider = &takingTTS{stubTTS: newStubTTS()}
	voice = s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "again"}))
	given = s.saidUnder(provider.stubTTS)[1]
	then(voice, provider, given)
	voice.say(given, "others")
	own = s.saidUnder(provider.stubTTS)[2]
	s.NotContains([]string{"u1", given}, own)
	return voice, provider, given, own
}

// completes ends an utterance by the id that the voice has for it, and returns the id that the caller sees.
func (v *billedVoice) completes(provider *takingTTS, id string, characters int64) string {
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: characters, AudioDurationMs: 100})
	select {
	case event := <-v.Events():
		return event.(tts.SynthesisComplete).SynthesisID
	case <-time.After(5 * time.Second):
		v.suite.FailNow("no synthesis completed")
		return ""
	}
}

func (s *TTSRouterSuite) TestAnIDThatTheVoiceHasForAnOpenSentenceIsAnotherSentenceWhenTheCallerNamesIt() {
	voice, provider, given, own := s.namedByTheCaller(func(*billedVoice, *takingTTS, string) {})
	s.Equal("u1", voice.completes(provider, given, 5))
	s.Equal(given, voice.completes(provider, own, 6))

	s.Equal([]string{"u1 5", "u1 5", given + " 6"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnIDThatTheVoiceHasForAFinishedSentenceIsAnotherSentenceWhenTheCallerNamesIt() {
	voice, provider, given, own := s.namedByTheCaller(func(voice *billedVoice, provider *takingTTS, given string) {
		voice.completes(provider, given, 5)
	})
	s.Equal(given, voice.completes(provider, own, 6))

	s.Equal([]string{"u1 5", "u1 5", given + " 6"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnIDThatTheVoiceHasForACutSentenceIsAnotherSentenceWhenTheCallerNamesIt() {
	voice, provider, given, own := s.namedByTheCaller(func(voice *billedVoice, _ *takingTTS, _ string) {
		s.Require().NoError(voice.Interrupt())
	})
	s.Equal("u1", voice.completes(provider, given, 5))
	s.Equal(given, voice.completes(provider, own, 6))

	s.Equal([]string{"u1 5", "u1 5", given + " 6"}, voice.charges())
}

func (s *TTSRouterSuite) TestAnErrorNamesEachUtteranceWithItsOwnIDOfTheCaller() {
	voice, provider, given, own := s.namedByTheCaller(func(*billedVoice, *takingTTS, string) {})
	provider.taking = func(tts.Request) error { return fmt.Errorf("%s after %s", own, given) }
	// The order of a map changes from one run to the next.
	for range 20 {
		s.EqualError(voice.Synthesize(tts.Request{ID: given, Text: "bye"}), given+" after u1")
	}
}

// The voice starts "u1" once more after the session settled it, and many other utterances finish before
// that one does.
func (s *TTSRouterSuite) TestAnUtteranceIsNotForgottenWhileTheVoiceIsSayingIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	voice.hears(provider, 5)
	voice.say("u1", "again")
	given := s.saidUnder(provider.stubTTS)[1]
	voice.completes(provider, given, 5)
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: given, At: time.Now()})
	s.IsType(tts.SynthesisStarted{}, <-voice.Events())
	for i := range finishedKept + 1 {
		voice.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("other%d", i)})
	}
	s.Len(voice.finished, finishedKept)
	s.Contains(voice.finished, voice.voiced[given], "it can be forgotten later")
	s.Equal("u1", voice.completes(provider, given, 5))

	s.Equal([]string{"u1 5", "u1 5", "u1 0"}, voice.charges())
}

func (s *TTSRouterSuite) TestANewSentenceIsKeptWhileTheVoiceIsStillSayingManyOthers() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	for i := range finishedKept + 10 {
		voice.observe(tts.SynthesisStarted{SynthesisID: fmt.Sprintf("other%d", i), At: time.Now()})
	}
	voice.say("u1", "hello")
	// The voice reports one character more than was sent, so a row with 6 would show that the session
	// forgot the sentence.
	voice.hears(provider, 6)

	s.Equal([]string{"u1 5"}, voice.charges())
}

func (s *TTSRouterSuite) TestUtterancesThatWereKeptWhileTheVoiceSaidThemAreForgottenOnceTheyComplete() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	for i := range finishedKept + 10 {
		voice.observe(tts.SynthesisStarted{SynthesisID: fmt.Sprintf("u%d", i), At: time.Now()})
	}
	s.Len(voice.voiced, finishedKept+10, "the voice is still saying all of them")
	for i := range finishedKept + 10 {
		voice.settle(tts.SynthesisComplete{SynthesisID: fmt.Sprintf("u%d", i)})
	}

	s.Len(voice.voiced, finishedKept)
	s.Len(voice.finished, finishedKept)
}
