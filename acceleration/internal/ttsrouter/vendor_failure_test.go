package ttsrouter

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/breeze"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/cartesia"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/elevenlabs"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/fish"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/gemini"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/inworld"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/s2pro"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/speechify"
)

// vendor describes one provider that speaks over a socket: how to open it on a local server, and
// the frames that server sends.
type vendor struct {
	open func(url string) (tts.TTS, error)
	// ready answers the first frame of a connection, for a provider that waits for it.
	ready string
	// audio wraps sound in a frame for utterance id. When it is nil, the sound is sent as a binary message.
	audio func(id, sound string) string
	// refusal is the frame that refuses the key on an open connection, and refusedCode is the error
	// code on the row of an utterance that the refusal ended.
	refusal, refusedCode string
	// unnamed is an error frame that names no utterance and leaves the connection open.
	unnamed string
	// named is an error frame that ends "u1" on a connection that goes on.
	named string
	// finished is the frame that ends "u1" the normal way.
	finished string
	// undecodable is a chunk of "u1" whose audio cannot be decoded.
	undecodable string
}

// ElevenLabs sends these frames on both of its sockets just before it closes the connection.
const (
	elevenLabsRefusedKey = `{"message":"API key is invalid.","error":"invalid_api_key","code":1008}`
	elevenLabsOutOfQuota = `{"message":"Out of credits.","error":"quota_exceeded","code":1008}`
)

var elevenLabsVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return elevenlabs.New(elevenlabs.Options{APIKey: "test-key", BaseURL: url, CloseTimeout: 50 * time.Millisecond})
	},
	audio:       func(id, sound string) string { return `{"contextId":"` + id + `","audio":"` + sound + `"}` },
	refusal:     elevenLabsRefusedKey,
	refusedCode: "server",
	unnamed:     `{"message":"Invalid message.","error":"invalid_message"}`,
	named:       `{"contextId":"u1","error":"Invalid text."}`,
	finished:    `{"contextId":"u1","isFinal":true}`,
	undecodable: `{"contextId":"u1","audio":"%"}`,
}

var dialogueVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return elevenlabs.NewDialogue(elevenlabs.Options{APIKey: "test-key", BaseURL: url, CloseTimeout: 50 * time.Millisecond})
	},
	audio:       func(_, sound string) string { return `{"audio":"` + sound + `"}` },
	refusal:     elevenLabsRefusedKey,
	refusedCode: "provider_fatal",
	finished:    `{"is_final_audio_for_turn":true}`,
}

var inworldVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return inworld.New(inworld.Options{APIKey: "test-key", BaseURL: url})
	},
	audio: func(id, sound string) string {
		return `{"result":{"contextId":"` + id + `","audioChunk":{"audioContent":"` + sound + `"}}}`
	},
	refusal:     `{"error":{"code":7,"message":"API key does not exist or was deleted","details":[]}}`,
	refusedCode: "server",
	unnamed:     `{"error":{"code":3,"message":"Invalid context","details":[]}}`,
	named:       `{"result":{"contextId":"u1","status":{"code":3,"message":"Invalid text"}}}`,
	finished:    `{"result":{"contextId":"u1","contextClosed":{}}}`,
	undecodable: `{"result":{"contextId":"u1","audioChunk":{"audioContent":"%"}}}`,
}

var cartesiaVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return cartesia.New(cartesia.Options{APIKey: "test-key", BaseURL: url})
	},
	audio: func(id, sound string) string {
		return `{"type":"chunk","context_id":"` + id + `","data":"` + sound + `"}`
	},
	unnamed:     `{"type":"error","message":"Invalid message."}`,
	named:       `{"type":"error","context_id":"u1","message":"Invalid text."}`,
	finished:    `{"type":"done","context_id":"u1"}`,
	undecodable: `{"type":"chunk","context_id":"u1","data":"%"}`,
}

var breezeVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return breeze.New(breeze.Options{APIKey: "test-key", URL: url, DrainTimeout: 50 * time.Millisecond})
	},
	ready:    `{"type":"ready"}`,
	named:    `{"type":"error","id":"u1","error":"Invalid text."}`,
	finished: `{"type":"final","id":"u1"}`,
}

var s2proVendor = vendor{
	open: func(url string) (tts.TTS, error) {
		return s2pro.New(s2pro.Options{APIKey: "test-key", URL: url, DrainTimeout: 50 * time.Millisecond})
	},
	ready:    `{"type":"ready"}`,
	named:    `{"type":"error","id":"u1","error":"Invalid text."}`,
	finished: `{"type":"final","id":"u1"}`,
}

// vendorCall is a billed voice over a real adapter, and the vendor's side of its connection.
type vendorCall struct {
	*billedVoice
	vendor   vendor
	provider tts.TTS
	conns    chan *websocket.Conn
	conn     *websocket.Conn
	// down makes the vendor refuse each new connection.
	down atomic.Bool
}

func (s *TTSRouterSuite) call(vendor vendor) *vendorCall {
	call := &vendorCall{vendor: vendor, conns: make(chan *websocket.Conn, 4)}
	over := make(chan struct{})
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if call.down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		if vendor.ready != "" {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(vendor.ready))
		}
		call.conns <- conn
		<-over
	}))
	s.T().Cleanup(server.Close)
	s.T().Cleanup(func() { close(over) })
	provider, err := vendor.open("ws" + strings.TrimPrefix(server.URL, "http"))
	s.Require().NoError(err)
	s.Require().NoError(provider.Start(s.ctx))
	call.provider, call.billedVoice = provider, s.billedVoice(provider)
	call.conn = call.accepted()
	return call
}

func (c *vendorCall) accepted() *websocket.Conn {
	select {
	case conn := <-c.conns:
		return conn
	case <-time.After(5 * time.Second):
		c.suite.FailNow("the voice never connected")
		return nil
	}
}

func (c *vendorCall) vendorSays(frame string) {
	c.suite.Require().NoError(c.conn.WriteMessage(websocket.TextMessage, []byte(frame)))
}

func (c *vendorCall) vendorSpeaks(id string) {
	sound := make([]byte, 4800)
	if c.vendor.audio == nil {
		c.suite.Require().NoError(c.conn.WriteMessage(websocket.BinaryMessage, sound))
		return
	}
	c.vendorSays(c.vendor.audio(id, base64.StdEncoding.EncodeToString(sound)))
}

// writesFail makes every later write to the vendor fail.
func (c *vendorCall) writesFail() {
	client := c.provider.(interface{ Client() *websocket.Conn }).Client()
	c.suite.Require().NoError(client.SetWriteDeadline(time.Now().Add(-time.Second)))
}

func (c *vendorCall) vendorCloses(code int) {
	c.suite.Require().NoError(c.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second)))
}

// next reads the session's events up to the first of one kind.
func next[T tts.Event](c *vendorCall) T {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, open := <-c.Events():
			if typed, ok := event.(T); ok {
				return typed
			}
			if !open {
				c.suite.FailNow("the session ended first")
			}
		case <-deadline:
			c.suite.FailNow("timed out waiting for an event")
		}
	}
}

// synthesis closes the session and returns the one row of an utterance.
func (c *vendorCall) synthesis(id string) store.Request {
	return c.syntheses(id)[id]
}

func (c *vendorCall) syntheses(ids ...string) map[string]store.Request {
	rows := map[string]store.Request{}
	for _, row := range c.billed() {
		if row.OperationID != "" {
			c.suite.NotContains(rows, row.OperationID)
			rows[row.OperationID] = row
		}
	}
	for _, id := range ids {
		c.suite.Require().Contains(rows, id)
	}
	return rows
}

// droppedWithNoAudio: the connection ends with no close frame while two utterances wait for
// their first sound.
func (s *TTSRouterSuite) droppedWithNoAudio(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	s.Require().NoError(call.conn.NetConn().Close())
	next[tts.SynthesisComplete](call)
	next[tts.SynthesisComplete](call)

	rows := call.syntheses("u1", "u2")
	s.free(rows["u1"], "u1", "provider_fatal")
	s.free(rows["u2"], "u2", "provider_fatal")
}

func (s *TTSRouterSuite) TestElevenLabsDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProDroppingBeforeAudioIsNotCharged() {
	s.droppedWithNoAudio(s2proVendor)
}

// droppedAfterAudio: the connection ends the same way once the caller has heard something.
func (s *TTSRouterSuite) droppedAfterAudio(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)
	s.Require().NoError(call.conn.NetConn().Close())
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestElevenLabsDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProDroppingAfterAudioIsCharged() {
	s.droppedAfterAudio(s2proVendor)
}

// closedCleanly: the vendor closes with 1000 before any audio.
func (s *TTSRouterSuite) closedCleanly(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorCloses(websocket.CloseNormalClosure)
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestElevenLabsClosingCleanlyIsCharged() {
	s.closedCleanly(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueClosingCleanlyIsCharged() {
	s.closedCleanly(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldClosingCleanlyIsCharged() {
	s.closedCleanly(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaClosingCleanlyIsCharged() {
	s.closedCleanly(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeClosingCleanlyIsCharged() {
	s.closedCleanly(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProClosingCleanlyIsCharged() {
	s.closedCleanly(s2proVendor)
}

// finishedSilently: the vendor ends the utterance the normal way and never sent audio for it.
func (s *TTSRouterSuite) finishedSilently(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSays(vendor.finished)
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestElevenLabsFinishingWithNoAudioIsCharged() {
	s.finishedSilently(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueFinishingWithNoAudioIsCharged() {
	s.finishedSilently(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldFinishingWithNoAudioIsCharged() {
	s.finishedSilently(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaFinishingWithNoAudioIsCharged() {
	s.finishedSilently(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeFinishingWithNoAudioIsCharged() {
	s.finishedSilently(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProFinishingWithNoAudioIsCharged() {
	s.finishedSilently(s2proVendor)
}

// undecodable: the vendor sends a chunk that cannot be decoded, which does not end the utterance.
func (s *TTSRouterSuite) undecodable(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSays(vendor.undecodable)
	call.vendorSays(vendor.finished)
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "audio", 5)
}

func (s *TTSRouterSuite) TestAChunkOfElevenLabsThatCannotBeDecodedIsCharged() {
	s.undecodable(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAChunkOfInworldThatCannotBeDecodedIsCharged() {
	s.undecodable(inworldVendor)
}

func (s *TTSRouterSuite) TestAChunkOfCartesiaThatCannotBeDecodedIsCharged() {
	s.undecodable(cartesiaVendor)
}

// hungUp: the caller leaves before any audio, on a connection that works.
func (s *TTSRouterSuite) hungUp(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestHangingUpOnElevenLabsIsCharged() { s.hungUp(elevenLabsVendor) }

func (s *TTSRouterSuite) TestHangingUpOnElevenLabsDialogueIsCharged() { s.hungUp(dialogueVendor) }

func (s *TTSRouterSuite) TestHangingUpOnInworldIsCharged() { s.hungUp(inworldVendor) }

func (s *TTSRouterSuite) TestHangingUpOnCartesiaIsCharged() { s.hungUp(cartesiaVendor) }

func (s *TTSRouterSuite) TestHangingUpOnBreezeIsCharged() { s.hungUp(breezeVendor) }

func (s *TTSRouterSuite) TestHangingUpOnS2ProIsCharged() { s.hungUp(s2proVendor) }

// hungUpWhileATextIsStuck: the caller leaves while the vendor has stopped reading, so our own
// close is what makes the write of the next text fail.
func (s *TTSRouterSuite) hungUpWhileATextIsStuck(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	sent := make(chan error, 1)
	go func() {
		sent <- call.Synthesize(tts.Request{ID: "u2", Text: strings.Repeat("v", 16<<20), Final: true})
	}()
	// The earlier frames are much shorter than 64 KB, so this read shows that the vendor has received
	// the start of this text.
	_, err := io.ReadFull(call.conn.NetConn(), make([]byte, 64<<10))
	s.Require().NoError(err)
	// After Close begins, the write of the remaining text has no deadline and can block. The timer
	// below closes the vendor's side to end that write.
	defer time.AfterFunc(2*time.Second, func() { _ = call.conn.NetConn().Close() }).Stop()

	s.Require().NoError(call.Close())
	select {
	case err := <-sent:
		s.Error(err)
	case <-time.After(5 * time.Second):
		s.FailNow("the text is still being written")
	}
	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToElevenLabsIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToElevenLabsDialogueIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(dialogueVendor)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToInworldIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(inworldVendor)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToCartesiaIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(cartesiaVendor)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToBreezeIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(breezeVendor)
}

func (s *TTSRouterSuite) TestHangingUpWhileATextToS2ProIsStuckIsCharged() {
	s.hungUpWhileATextIsStuck(s2proVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueDroppingAsTheCallerHangsUpIsCharged() {
	call := s.call(dialogueVendor)
	call.say("u1", "hello")
	go func() {
		for {
			_, frame, err := call.conn.ReadMessage()
			if err != nil || strings.Contains(string(frame), "close_socket") {
				_ = call.conn.NetConn().Close()
				return
			}
		}
	}()

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

// interrupted: the caller speaks over text that has no audio yet, on a connection that works.
// The text is not final, so every vendor settles it at once.
func (s *TTSRouterSuite) interrupted(vendor vendor) {
	call := s.call(vendor)
	s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(call.Interrupt())
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsIsCharged() { s.interrupted(elevenLabsVendor) }

func (s *TTSRouterSuite) TestInterruptingElevenLabsDialogueIsCharged() {
	s.interrupted(dialogueVendor)
}

func (s *TTSRouterSuite) TestInterruptingInworldIsCharged() { s.interrupted(inworldVendor) }

func (s *TTSRouterSuite) TestInterruptingCartesiaIsCharged() { s.interrupted(cartesiaVendor) }

func (s *TTSRouterSuite) TestInterruptingBreezeIsCharged() { s.interrupted(breezeVendor) }

func (s *TTSRouterSuite) TestInterruptingS2ProIsCharged() { s.interrupted(s2proVendor) }

// unwritable: a write to the connection fails, which does not say why, and nothing said on it
// before is ever heard.
func (s *TTSRouterSuite) unwritable(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.writesFail()
	// The adapter may or may not send u2 again on a new connection.
	_ = call.Synthesize(tts.Request{ID: "u2", Text: "bye", Final: true})

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestAFailedWriteToElevenLabsIsCharged() {
	s.unwritable(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAFailedWriteToElevenLabsDialogueIsCharged() {
	s.unwritable(dialogueVendor)
}

func (s *TTSRouterSuite) TestAFailedWriteToInworldIsCharged() {
	s.unwritable(inworldVendor)
}

func (s *TTSRouterSuite) TestAFailedWriteToCartesiaIsCharged() {
	s.unwritable(cartesiaVendor)
}

func (s *TTSRouterSuite) TestAFailedWriteToBreezeIsCharged() {
	s.unwritable(breezeVendor)
}

func (s *TTSRouterSuite) TestAFailedWriteToS2ProIsCharged() {
	s.unwritable(s2proVendor)
}

// unwritableThenDropped: the connection drops once a write to it has failed, on a voice that
// leaves it to the read loop to settle what was said before.
func (s *TTSRouterSuite) unwritableThenDropped(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.writesFail()
	s.Error(call.Synthesize(tts.Request{ID: "u2", Text: "bye", Final: true}))
	s.Require().NoError(call.conn.NetConn().Close())
	next[tts.SynthesisComplete](call)

	s.free(call.synthesis("u1"), "u1", "provider_fatal")
}

func (s *TTSRouterSuite) TestElevenLabsDialogueDroppingAfterAFailedWriteIsNotCharged() {
	s.unwritableThenDropped(dialogueVendor)
}

func (s *TTSRouterSuite) TestBreezeDroppingAfterAFailedWriteIsNotCharged() {
	s.unwritableThenDropped(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProDroppingAfterAFailedWriteIsNotCharged() {
	s.unwritableThenDropped(s2proVendor)
}

// interruptedAfterAFailedWrite: the caller speaks over an utterance once a write has failed.
func (s *TTSRouterSuite) interruptedAfterAFailedWrite(vendor vendor) {
	call := s.call(vendor)
	s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	call.writesFail()
	// Most voices write a cancel frame here, and that write fails.
	_ = call.Interrupt()
	next[tts.SynthesisComplete](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsDialogueAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(dialogueVendor)
}

func (s *TTSRouterSuite) TestInterruptingInworldAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(inworldVendor)
}

func (s *TTSRouterSuite) TestInterruptingCartesiaAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(cartesiaVendor)
}

func (s *TTSRouterSuite) TestInterruptingBreezeAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(breezeVendor)
}

func (s *TTSRouterSuite) TestInterruptingS2ProAfterAFailedWriteIsCharged() {
	s.interruptedAfterAFailedWrite(s2proVendor)
}

// closedUnseen has the vendor close the connection with code, after which it takes no more writes.
// The read loop does not report the close until you call seen.
func (c *vendorCall) closedUnseen(code int) (seen func()) {
	client := c.provider.(interface{ Client() *websocket.Conn }).Client()
	reading, release := make(chan struct{}), make(chan struct{})
	client.SetCloseHandler(func(code int, text string) error {
		_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
		close(reading)
		<-release
		return nil
	})
	c.vendorCloses(code)
	c.suite.arrives(reading)
	seen = sync.OnceFunc(func() { close(release) })
	c.suite.T().Cleanup(seen)
	return seen
}

// closedAsATextGoesOut: a text finds the connection closed before the read loop reports why.
func (s *TTSRouterSuite) closedAsATextGoesOut(vendor vendor, code int) store.Request {
	call := s.call(vendor)
	call.say("u1", "hello")
	seen := call.closedUnseen(code)
	_ = call.Synthesize(tts.Request{ID: "u2", Text: "bye", Final: true})
	seen()
	// ElevenLabs also completes u2 when the connection ends, before or after u1, so read until u1.
	for next[tts.SynthesisComplete](call).SynthesisID != "u1" {
	}
	return call.synthesis("u1")
}

func (s *TTSRouterSuite) closedCleanlyAsATextGoesOut(vendor vendor) {
	s.charged(s.closedAsATextGoesOut(vendor, websocket.CloseNormalClosure), "u1", "", 5)
}

func (s *TTSRouterSuite) TestElevenLabsClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProClosingCleanlyAsATextGoesOutIsCharged() {
	s.closedCleanlyAsATextGoesOut(s2proVendor)
}

// ElevenLabs, Inworld and Cartesia settle u1 as soon as they replace the connection. The read loop
// has not reported the failure by then, so u1 is charged.
func (s *TTSRouterSuite) failedAsATextGoesOut(vendor vendor) {
	s.charged(s.closedAsATextGoesOut(vendor, websocket.ClosePolicyViolation), "u1", "", 5)
	s.charged(s.closedAsATextGoesOut(vendor, websocket.CloseInternalServerErr), "u1", "", 5)
}

func (s *TTSRouterSuite) TestElevenLabsClosingWithAnErrorAsATextGoesOutIsCharged() {
	s.failedAsATextGoesOut(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestInworldClosingWithAnErrorAsATextGoesOutIsCharged() {
	s.failedAsATextGoesOut(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaClosingWithAnErrorAsATextGoesOutIsCharged() {
	s.failedAsATextGoesOut(cartesiaVendor)
}

// The other three leave it to the read loop, which reads that the vendor failed.
func (s *TTSRouterSuite) failedAsATextIsRefused(vendor vendor) {
	s.free(s.closedAsATextGoesOut(vendor, websocket.ClosePolicyViolation), "u1", "provider_fatal")
	s.free(s.closedAsATextGoesOut(vendor, websocket.CloseInternalServerErr), "u1", "provider_fatal")
}

func (s *TTSRouterSuite) TestElevenLabsDialogueClosingWithAnErrorAsATextGoesOutIsNotCharged() {
	s.failedAsATextIsRefused(dialogueVendor)
}

func (s *TTSRouterSuite) TestBreezeClosingWithAnErrorAsATextGoesOutIsNotCharged() {
	s.failedAsATextIsRefused(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProClosingWithAnErrorAsATextGoesOutIsNotCharged() {
	s.failedAsATextIsRefused(s2proVendor)
}

// closedAsTheCallerInterrupts: a barge-in finds the connection closed before the read loop
// reports why, and settles the utterance at once. It is charged whatever the reason is.
func (s *TTSRouterSuite) closedAsTheCallerInterrupts(vendor vendor) {
	for _, code := range []int{websocket.CloseNormalClosure, websocket.ClosePolicyViolation} {
		call := s.call(vendor)
		s.Require().NoError(call.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
		seen := call.closedUnseen(code)
		_ = call.Interrupt()
		next[tts.SynthesisComplete](call)
		seen()

		s.charged(call.synthesis("u1"), "u1", "", 5)
	}
}

func (s *TTSRouterSuite) TestElevenLabsClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(inworldVendor)
}

func (s *TTSRouterSuite) TestCartesiaClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(cartesiaVendor)
}

func (s *TTSRouterSuite) TestBreezeClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(breezeVendor)
}

func (s *TTSRouterSuite) TestS2ProClosingAsTheCallerInterruptsIsCharged() {
	s.closedAsTheCallerInterrupts(s2proVendor)
}

// replacedInOrder: a text replaces a connection that fails writes, after the caller has heard u1.
func (s *TTSRouterSuite) replacedInOrder(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)
	call.writesFail()
	call.say("u2", "bye")

	var order []string
	for len(order) < 2 {
		switch event := (<-call.Events()).(type) {
		case tts.SynthesisComplete:
			s.True(event.Interrupted)
			order = append(order, "completed "+event.SynthesisID)
		case tts.SynthesisStarted:
			order = append(order, "started "+event.SynthesisID)
		}
	}
	s.Equal([]string{"completed u1", "started u2"}, order)
	rows := call.syntheses("u1", "u2")
	s.charged(rows["u1"], "u1", "", 5)
	s.EqualValues(100, rows["u1"].AudioMs)
	s.charged(rows["u2"], "u2", "", 3)
}

func (s *TTSRouterSuite) TestAnUtteranceOfInworldOnAReplacedConnectionSettlesBeforeTheNextStarts() {
	s.replacedInOrder(inworldVendor)
}

func (s *TTSRouterSuite) TestAnUtteranceOfCartesiaOnAReplacedConnectionSettlesBeforeTheNextStarts() {
	s.replacedInOrder(cartesiaVendor)
}

// saidAgain: the caller speaks over u1 on a connection that fails writes, then u1 is said again.
func (s *TTSRouterSuite) saidAgain(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.writesFail()
	s.Error(call.Interrupt())
	call.say("u1", "bye")
	call.conn = call.accepted()
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)

	// The read loop can record the end of the first connection, in a row that names no utterance.
	rows := slices.DeleteFunc(call.billed(), func(row store.Request) bool { return row.OperationID == "" })
	s.Require().Len(rows, 2)
	s.charged(rows[0], "u1", "", 5)
	s.charged(rows[1], "u1", "", 3)
	s.EqualValues(100, rows[1].AudioMs)
}

func (s *TTSRouterSuite) TestAnIDSaidAgainToInworldAfterAFailedBargeInIsHeard() {
	s.saidAgain(inworldVendor)
}

func (s *TTSRouterSuite) TestAnIDSaidAgainToCartesiaAfterAFailedBargeInIsHeard() {
	s.saidAgain(cartesiaVendor)
}

// failedByName: an error frame ends one utterance. Its completion carries the error too, since
// the frame can come before the voice has said that it started the utterance.
func (s *TTSRouterSuite) failedByName(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	call.vendorSays(vendor.named)
	completed := next[tts.SynthesisComplete](call)
	s.Equal("u1", completed.SynthesisID)
	s.Require().NotNil(completed.Failure)
	s.ErrorContains(completed.Failure.Err, "Invalid text")

	rows := call.syntheses("u1", "u2")
	s.free(rows["u1"], "u1", "server")
	s.charged(rows["u2"], "u2", "", 3)
}

func (s *TTSRouterSuite) TestAnUtteranceElevenLabsRefusesIsNotCharged() {
	s.failedByName(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestAnUtteranceInworldRefusesIsNotCharged() {
	s.failedByName(inworldVendor)
}

func (s *TTSRouterSuite) TestAnUtteranceCartesiaRefusesIsNotCharged() {
	s.failedByName(cartesiaVendor)
}

func (s *TTSRouterSuite) TestAnUtteranceBreezeRefusesIsNotCharged() {
	s.failedByName(breezeVendor)
}

func (s *TTSRouterSuite) TestAnUtteranceS2ProRefusesIsNotCharged() {
	s.failedByName(s2proVendor)
}

// refusedThen: the vendor refuses the key while two utterances wait. end is what happens next: a
// close, a barge-in, a hang-up or one more text.
func (s *TTSRouterSuite) refusedThen(vendor vendor, end func(call *vendorCall)) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	call.vendorSays(vendor.refusal)
	next[tts.Error](call)
	end(call)

	rows := call.syntheses("u1", "u2")
	s.free(rows["u1"], "u1", vendor.refusedCode)
	s.free(rows["u2"], "u2", vendor.refusedCode)
}

func closesCleanly(call *vendorCall) {
	call.vendorCloses(websocket.CloseNormalClosure)
	next[tts.SynthesisComplete](call)
	next[tts.SynthesisComplete](call)
}

func callerInterrupts(call *vendorCall) { call.suite.Require().NoError(call.Interrupt()) }

func callerHangsUp(*vendorCall) {}

func (s *TTSRouterSuite) TestElevenLabsRefusingItsKeyIsNotCharged() {
	s.refusedThen(elevenLabsVendor, closesCleanly)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueRefusingItsKeyIsNotCharged() {
	s.refusedThen(dialogueVendor, closesCleanly)
}

func (s *TTSRouterSuite) TestInworldRefusingItsKeyIsNotCharged() {
	s.refusedThen(inworldVendor, closesCleanly)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(elevenLabsVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsDialogueAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(dialogueVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestInterruptingInworldAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(inworldVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestHangingUpOnElevenLabsAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(elevenLabsVendor, callerHangsUp)
}

func (s *TTSRouterSuite) TestHangingUpOnElevenLabsDialogueAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(dialogueVendor, callerHangsUp)
}

func (s *TTSRouterSuite) TestHangingUpOnInworldAfterItRefusedTheKeyIsNotCharged() {
	s.refusedThen(inworldVendor, callerHangsUp)
}

func (s *TTSRouterSuite) TestElevenLabsRunningOutOfQuotaIsNotCharged() {
	vendor := elevenLabsVendor
	vendor.refusal = elevenLabsOutOfQuota
	s.refusedThen(vendor, closesCleanly)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueRunningOutOfQuotaIsNotCharged() {
	vendor := dialogueVendor
	vendor.refusal = elevenLabsOutOfQuota
	s.refusedThen(vendor, closesCleanly)
}

// aTextFindsItGone: the next text finds that the connection takes no more writes.
func aTextFindsItGone(call *vendorCall) {
	call.writesFail()
	_ = call.Synthesize(tts.Request{ID: "u3", Text: "more", Final: true})
}

func (s *TTSRouterSuite) TestARefusalOfElevenLabsIsKeptWhenATextFindsTheConnectionGone() {
	s.refusedThen(elevenLabsVendor, aTextFindsItGone)
}

func (s *TTSRouterSuite) TestARefusalOfElevenLabsDialogueIsKeptWhenATextFindsTheConnectionGone() {
	s.refusedThen(dialogueVendor, aTextFindsItGone)
}

func (s *TTSRouterSuite) TestARefusalOfInworldIsKeptWhenATextFindsTheConnectionGone() {
	s.refusedThen(inworldVendor, aTextFindsItGone)
}

// finishedAfterARefusal: the vendor ends u1 the normal way after it refused the key.
func (s *TTSRouterSuite) finishedAfterARefusal(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSays(vendor.refusal)
	call.vendorSays(vendor.finished)
	next[tts.SynthesisComplete](call)

	s.free(call.synthesis("u1"), "u1", vendor.refusedCode)
}

func (s *TTSRouterSuite) TestElevenLabsFinishingAfterItRefusedTheKeyIsNotCharged() {
	s.finishedAfterARefusal(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestElevenLabsDialogueFinishingAfterItRefusedTheKeyIsNotCharged() {
	s.finishedAfterARefusal(dialogueVendor)
}

func (s *TTSRouterSuite) TestInworldFinishingAfterItRefusedTheKeyIsNotCharged() {
	s.finishedAfterARefusal(inworldVendor)
}

// saidAfterARefusal: the caller says more on the connection that refused the key.
func (s *TTSRouterSuite) saidAfterARefusal(vendor vendor) {
	call := s.call(vendor)
	call.vendorSays(vendor.refusal)
	next[tts.Error](call)
	call.say("u1", "hello")

	s.free(call.synthesis("u1"), "u1", vendor.refusedCode)
}

func (s *TTSRouterSuite) TestTextSentToElevenLabsAfterItRefusedTheKeyIsNotCharged() {
	s.saidAfterARefusal(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestTextSentToElevenLabsDialogueAfterItRefusedTheKeyIsNotCharged() {
	s.saidAfterARefusal(dialogueVendor)
}

func (s *TTSRouterSuite) TestTextSentToInworldAfterItRefusedTheKeyIsNotCharged() {
	s.saidAfterARefusal(inworldVendor)
}

// saidOnTheNextConnection: a refusal is about its own connection, not the one that replaces it.
func (s *TTSRouterSuite) saidOnTheNextConnection(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.vendorSays(vendor.refusal)
	next[tts.Error](call)
	call.writesFail()
	// The dialogue voice replaces its connection here, and the others when they send the text.
	_ = call.Interrupt()
	call.say("u2", "bye")

	rows := call.syntheses("u1", "u2")
	s.free(rows["u1"], "u1", vendor.refusedCode)
	s.charged(rows["u2"], "u2", "", 3)
}

func (s *TTSRouterSuite) TestARefusalOfElevenLabsDoesNotFailWhatIsSaidOnTheNextConnection() {
	s.saidOnTheNextConnection(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestARefusalOfElevenLabsDialogueDoesNotFailWhatIsSaidOnTheNextConnection() {
	s.saidOnTheNextConnection(dialogueVendor)
}

func (s *TTSRouterSuite) TestARefusalOfInworldDoesNotFailWhatIsSaidOnTheNextConnection() {
	s.saidOnTheNextConnection(inworldVendor)
}

func (s *TTSRouterSuite) TestARefusalOfElevenLabsDialogueIsAboutEachUtteranceItFinishesAfterwards() {
	s.refusedThen(dialogueVendor, func(call *vendorCall) {
		for range 2 {
			call.vendorSays(dialogueVendor.finished)
			next[tts.SynthesisComplete](call)
		}
	})
}

func (s *TTSRouterSuite) TestAnErrorOfElevenLabsDialogueIsAboutItsOldestUtteranceOnly() {
	call := s.call(dialogueVendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	call.vendorSays(`{"message":"Invalid text.","error":"invalid_text"}`)
	next[tts.Error](call)
	s.Require().NoError(call.Interrupt())

	rows := call.syntheses("u1", "u2")
	s.free(rows["u1"], "u1", "server")
	s.charged(rows["u2"], "u2", "", 3)
}

// interruptedThenRefused: the caller has already cut the utterance off when the key is refused.
func (s *TTSRouterSuite) interruptedThenRefused(vendor vendor) {
	call := s.call(vendor)
	call.say("u1", "hello")
	s.Require().NoError(call.Interrupt())
	next[tts.SynthesisComplete](call)
	call.vendorSays(vendor.refusal)
	next[tts.Error](call)

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsBeforeItRefusedTheKeyIsCharged() {
	s.interruptedThenRefused(elevenLabsVendor)
}

func (s *TTSRouterSuite) TestInterruptingInworldBeforeItRefusedTheKeyIsCharged() {
	s.interruptedThenRefused(inworldVendor)
}

// unnamedErrorThen: an error frame that names no utterance ends none, so both utterances are
// charged as if the frame never arrived.
func (s *TTSRouterSuite) unnamedErrorThen(vendor vendor, end func(call *vendorCall)) {
	call := s.call(vendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	call.vendorSays(vendor.unnamed)
	next[tts.Error](call)
	end(call)

	rows := call.syntheses("u1", "u2")
	s.charged(rows["u1"], "u1", "", 5)
	s.charged(rows["u2"], "u2", "", 3)
}

func (s *TTSRouterSuite) TestInterruptingElevenLabsAfterAnUnnamedErrorIsCharged() {
	s.unnamedErrorThen(elevenLabsVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestInterruptingInworldAfterAnUnnamedErrorIsCharged() {
	s.unnamedErrorThen(inworldVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestInterruptingCartesiaAfterAnUnnamedErrorIsCharged() {
	s.unnamedErrorThen(cartesiaVendor, callerInterrupts)
}

func (s *TTSRouterSuite) TestInworldClosingCleanlyAfterAnUnnamedErrorIsCharged() {
	s.unnamedErrorThen(inworldVendor, closesCleanly)
}

const (
	inworldFlushed = `{"result":{"contextId":"u1","flushCompleted":{}}}`
	inworldRefused = `{"result":{"contextId":"u1","status":{"code":6,"message":"context exists"}}}`
)

func (s *TTSRouterSuite) TestInworldAudioHeardAfterAnUnnamedErrorAndTheFlushIsCharged() {
	call := s.call(inworldVendor)
	call.say("u1", "hello")
	call.vendorSays(inworldVendor.unnamed)
	call.vendorSays(inworldFlushed)
	call.vendorSpeaks("u1")
	next[tts.SynthesisComplete](call)
	s.Equal(100.0, next[tts.AudioChunk](call).Audio.DurationMs())

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

func (s *TTSRouterSuite) TestInworldAudioHeardAfterARefusedKeyAndTheFlushIsCharged() {
	call := s.call(inworldVendor)
	call.say("u1", "hello")
	call.vendorSays(inworldVendor.refusal)
	call.vendorSays(inworldFlushed)
	call.vendorSpeaks("u1")
	next[tts.SynthesisComplete](call)
	s.Equal(100.0, next[tts.AudioChunk](call).Audio.DurationMs())

	s.charged(call.synthesis("u1"), "u1", "", 5)
}

// Inworld still passes on sound for "u1" after it refused "bye", and nothing tells whose sound it is. No
// completion follows, so that sound gets a row of its own for "bye".
func (s *TTSRouterSuite) TestAnInworldIDUsedAgainAndRefusedIsChargedOnceWhenItsSoundGoesOn() {
	call := s.call(inworldVendor)
	call.say("u1", "hello")
	call.vendorSpeaks("u1")
	call.vendorSays(inworldFlushed)
	next[tts.SynthesisComplete](call)
	call.say("u1", "bye")
	call.vendorSays(inworldRefused)
	next[tts.SynthesisComplete](call)
	call.vendorSpeaks("u1")
	s.Equal(1, next[tts.AudioChunk](call).Index, "the second chunk of the first sentence, not one of the refused sentence")
	call.vendorSpeaks("u1")
	next[tts.AudioChunk](call)

	rows := call.billed()
	s.Require().Len(rows, 3)
	s.charged(rows[0], "u1", "", 5)
	s.free(rows[1], "u1", "server")
	s.charged(rows[2], "u1", "", 3)
	s.Equal("speech", rows[2].Purpose)
	s.WithinDuration(time.Now(), rows[2].StartedAt, time.Minute)
	s.EqualValues(3, s.synthesisLines(&call.logs)[2]["characters"])
}

func (s *TTSRouterSuite) TestInworldAudioHeardAfterABadChunkAndTheFlushIsCharged() {
	call := s.call(inworldVendor)
	call.say("u1", "hello")
	call.vendorSays(inworldVendor.undecodable)
	call.vendorSays(inworldFlushed)
	call.vendorSpeaks("u1")
	next[tts.SynthesisComplete](call)
	s.Equal(100.0, next[tts.AudioChunk](call).Audio.DurationMs())

	s.charged(call.synthesis("u1"), "u1", "audio", 5)
}

func (s *TTSRouterSuite) TestOnlyTheUtteranceInworldRefusesAtItsContextLimitIsNotCharged() {
	call := s.call(inworldVendor)
	call.say("u1", "hello")
	call.say("u2", "bye")
	call.say("u3", "ciao")
	call.vendorSays(`{"result":{"contextId":"u1","status":{"code":8,"message":"Max contexts limit reached"}}}`)
	for range 3 {
		next[tts.SynthesisComplete](call)
	}

	rows := call.syntheses("u1", "u2", "u3")
	s.free(rows["u1"], "u1", "server")
	s.charged(rows["u2"], "u2", "", 3)
	s.charged(rows["u3"], "u3", "", 4)
}

// overHTTP is a voice that asks for each utterance in a request of its own, answered by handler.
func (s *TTSRouterSuite) overHTTP(open func(url string) (tts.TTS, error), handler http.HandlerFunc) store.Request {
	server := httptest.NewServer(handler)
	s.T().Cleanup(server.Close)
	provider, err := open(server.URL)
	s.Require().NoError(err)
	s.Require().NoError(provider.Start(s.ctx))
	call := &vendorCall{billedVoice: s.billedVoice(provider)}
	call.say("u1", "hello")
	next[tts.SynthesisComplete](call)
	return call.synthesis("u1")
}

func refuseKey(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, `{"message":"Invalid token","status":401}`, http.StatusUnauthorized)
}

// dropAnswer starts an answer and drops the connection before any of the audio.
func dropAnswer(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "9600")
	w.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(w).Flush()
	conn, _, _ := http.NewResponseController(w).Hijack()
	_ = conn.Close()
}

func openFish(url string) (tts.TTS, error) {
	return fish.New(fish.Options{APIKey: "test-key", BaseURL: url})
}

func openGemini(url string) (tts.TTS, error) {
	return gemini.New(gemini.Options{APIKey: "test-key", BaseURL: url})
}

func openSpeechify(url string) (tts.TTS, error) {
	return speechify.New(speechify.Options{APIKey: "test-key", BaseURL: url})
}

func (s *TTSRouterSuite) TestFishRefusingItsKeyIsNotCharged() {
	s.free(s.overHTTP(openFish, refuseKey), "u1", "request")
}

func (s *TTSRouterSuite) TestGeminiRefusingItsKeyIsNotCharged() {
	s.free(s.overHTTP(openGemini, refuseKey), "u1", "request")
}

func (s *TTSRouterSuite) TestSpeechifyRefusingItsKeyIsNotCharged() {
	s.free(s.overHTTP(openSpeechify, refuseKey), "u1", "request")
}

func (s *TTSRouterSuite) TestFishDroppingBeforeAudioIsNotCharged() {
	s.free(s.overHTTP(openFish, dropAnswer), "u1", "audio")
}

func (s *TTSRouterSuite) TestGeminiDroppingBeforeAudioIsNotCharged() {
	s.free(s.overHTTP(openGemini, dropAnswer), "u1", "audio")
}

func (s *TTSRouterSuite) TestSpeechifyDroppingBeforeAudioIsNotCharged() {
	s.free(s.overHTTP(openSpeechify, dropAnswer), "u1", "audio")
}
