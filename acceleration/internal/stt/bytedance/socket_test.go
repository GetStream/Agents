package bytedance

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// BytedanceSocketSuite exercises the provider against a server that is answering, which is
// where the credentials, the opening request, the audio framing and the flush on close live.
type BytedanceSocketSuite struct {
	suite.Suite
	fake *fakeBytedance
}

func TestBytedanceSocketSuite(t *testing.T) {
	suite.Run(t, new(BytedanceSocketSuite))
}

type openingFrame struct {
	frame   frame
	request clientRequest
}

// fakeBytedance is a Volcengine streaming socket. It reads the opening request and then
// hands the connection to the test so the test can drive the conversation.
type fakeBytedance struct {
	server *httptest.Server

	mu       sync.Mutex
	requests chan *http.Request
	openings chan openingFrame
	conns    chan *websocket.Conn
}

func (f *fakeBytedance) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = make(chan *http.Request, 1)
	f.openings = make(chan openingFrame, 1)
	f.conns = make(chan *websocket.Conn, 1)
}

func (f *fakeBytedance) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	requests, openings, conns := f.requests, f.openings, f.conns
	f.mu.Unlock()

	requests <- r
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	_, raw, err := conn.ReadMessage()
	if err != nil {
		return
	}
	fr, err := decodeFrame(raw)
	if err != nil {
		return
	}
	var request clientRequest
	if err := json.Unmarshal(fr.payload, &request); err != nil {
		return
	}
	openings <- openingFrame{frame: fr, request: request}
	conns <- conn
}

func (s *BytedanceSocketSuite) SetupSuite() {
	s.fake = &fakeBytedance{}
	s.fake.reset()
	s.fake.server = httptest.NewServer(http.HandlerFunc(s.fake.serve))
}

func (s *BytedanceSocketSuite) SetupTest() {
	s.fake.reset()
}

func (f *fakeBytedance) endpoint() string {
	return "ws://" + strings.TrimPrefix(f.server.URL, "http://")
}

// build returns an unstarted provider pointed at the fake.
func (s *BytedanceSocketSuite) build(options Options) *STT {
	options.URL = s.fake.endpoint()
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	if options.AppKey == "" {
		options.AppKey = "test-app"
	}
	// The fake answers at once when it answers at all, so no test should pay the wait a
	// real call allows for the tail.
	if options.FlushTimeout == 0 {
		options.FlushTimeout = 200 * time.Millisecond
	}
	provider, err := New(options)
	s.Require().NoError(err)
	return provider
}

func (s *BytedanceSocketSuite) connect(options Options) (*STT, *websocket.Conn) {
	provider := s.build(options)
	s.Require().NoError(provider.Start(s.ctx()))

	select {
	case conn := <-s.fake.conns:
		return provider, conn
	case <-time.After(5 * time.Second):
		s.FailNow("the provider never connected")
		return nil, nil
	}
}

func (s *BytedanceSocketSuite) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	s.T().Cleanup(cancel)
	return ctx
}

// speak sends one chunk of audio.
func (s *BytedanceSocketSuite) speak(provider *STT, samples []int16) {
	pcm := stt.PcmData{Samples: samples, SampleRate: stt.SampleRate, Channels: 1}
	s.Require().NoError(provider.ProcessAudio(pcm, stt.Participant{ID: "alice", UserID: "alice"}))
}

// nextFrame reads the next message the provider sent upstream.
func (s *BytedanceSocketSuite) nextFrame(conn *websocket.Conn) frame {
	s.Require().NoError(conn.SetReadDeadline(time.Now().Add(5 * time.Second)))
	_, raw, err := conn.ReadMessage()
	s.Require().NoError(err)
	fr, err := decodeFrame(raw)
	s.Require().NoError(err)
	return fr
}

// say sends one JSON response inside a binary frame.
func (s *BytedanceSocketSuite) say(conn *websocket.Conn, messageType, flags int, sequence *int32, payload any) {
	body, err := json.Marshal(payload)
	s.Require().NoError(err)
	s.Require().NoError(conn.SetWriteDeadline(time.Now().Add(5 * time.Second)))
	s.Require().NoError(conn.WriteMessage(websocket.BinaryMessage, encodeFrame(messageType, flags, sequence, body)))
}

// nextFinal returns the text of the next settled turn.
func (s *BytedanceSocketSuite) nextFinal(provider *STT) string {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, open := <-provider.Events():
			if !open {
				s.FailNow("the session ended before the turn settled")
				return ""
			}
			if transcript, ok := event.(stt.Transcript); ok && transcript.Final() {
				return transcript.Text
			}
		case <-deadline:
			s.FailNow("timed out waiting for a settled turn")
			return ""
		}
	}
}

// nextTranscript returns the next transcript event.
func (s *BytedanceSocketSuite) nextTranscript(provider *STT) stt.Transcript {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, open := <-provider.Events():
			if !open {
				s.FailNow("the session ended before a transcript arrived")
				return stt.Transcript{}
			}
			if transcript, ok := event.(stt.Transcript); ok {
				return transcript
			}
		case <-deadline:
			s.FailNow("timed out waiting for a transcript")
			return stt.Transcript{}
		}
	}
}

// finalText is the text of the last settled turn among everything the session emitted.
// Close has already run, so the channel is closed and reading it to the end terminates.
func (s *BytedanceSocketSuite) finalText(provider *STT) string {
	var settled string
	for event := range provider.Events() {
		if transcript, ok := event.(stt.Transcript); ok && transcript.Final() {
			settled = transcript.Text
		}
	}
	return settled
}

func seq(n int32) *int32 { return &n }

func (s *BytedanceSocketSuite) TestTheCredentialsAndResourceGoInTheHeaders() {
	provider, _ := s.connect(Options{APIKey: "secret", AppKey: "app-key"})
	defer func() { _ = provider.Close() }()

	opened := <-s.fake.requests
	s.Equal("/api/v3/sauc/bigmodel", opened.URL.Path)
	s.Equal("app-key", opened.Header.Get("X-Api-App-Key"))
	s.Equal("secret", opened.Header.Get("X-Api-Access-Key"))
	s.Equal(DefaultModel, opened.Header.Get("X-Api-Resource-Id"))
	s.NotEmpty(opened.Header.Get("X-Api-Connect-Id"))
}

func (s *BytedanceSocketSuite) TestTheOpeningFrameDescribesTheAudioAndAsksForUtterances() {
	provider, _ := s.connect(Options{Model: "volc.seedasr.auc"})
	defer func() { _ = provider.Close() }()

	opening := <-s.fake.openings
	s.Equal(messageFullClientRequest, opening.frame.messageType)
	s.Equal(flagNoSequence, opening.frame.flags)
	s.Equal("pcm", opening.request.Audio.Format)
	s.Equal("raw", opening.request.Audio.Codec)
	s.Equal(stt.SampleRate, opening.request.Audio.Rate)
	s.Equal(16, opening.request.Audio.Bits)
	s.Equal(1, opening.request.Audio.Channel)
	s.Equal("volc.seedasr.auc", opening.request.Request.ModelName)
	s.True(opening.request.Request.EnableITN)
	s.True(opening.request.Request.EnablePunc)
	s.True(opening.request.Request.ShowUtterances)
}

func (s *BytedanceSocketSuite) TestAudioArrivesAsBinaryFramesWithSequences() {
	provider, conn := s.connect(Options{})
	defer func() { _ = provider.Close() }()

	samples := []int16{1, -2, 3, -4}
	s.speak(provider, samples)

	first := s.nextFrame(conn)
	s.Equal(messageAudioOnlyRequest, first.messageType)
	s.Equal(flagPositiveSequence, first.flags)
	s.Equal(int32(1), first.sequence)
	s.False(first.last)
	want := stt.PcmData{Samples: samples, SampleRate: stt.SampleRate, Channels: 1}
	s.Equal(want.Bytes(), first.payload)

	s.speak(provider, []int16{5, 6})
	second := s.nextFrame(conn)
	s.Equal(int32(2), second.sequence)
	s.Equal([]byte{5, 0, 6, 0}, second.payload)
}

func (s *BytedanceSocketSuite) TestClosingFlushesTheTailAndSettlesIt() {
	provider, conn := s.connect(Options{FlushTimeout: 5 * time.Second})

	// The server holds the tail until the last audio marker arrives, which is the case
	// Close exists for: a caller cut off mid-sentence never paused.
	served := make(chan frame, 1)
	go func() {
		for {
			if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return
			}
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			fr, err := decodeFrame(raw)
			if err != nil || fr.messageType != messageAudioOnlyRequest || !fr.last {
				continue
			}
			served <- fr
			payload, err := json.Marshal(serverMessage{
				AudioInfo: audioInfo{Duration: 4000},
				Result: result{
					Text: "In a quiet village.",
					Utterances: []utterance{{
						Text: "In a quiet village.", Definite: true, StartTime: 0, EndTime: 4000,
					}},
				},
			})
			if err != nil {
				return
			}
			_ = conn.WriteMessage(websocket.BinaryMessage,
				encodeFrame(messageFullServerResponse, flagNegativeWithSequence, seq(-1), payload))
			return
		}
	}()

	s.speak(provider, []int16{1, 2, 3})
	s.Require().NoError(provider.Close())
	last := <-served

	s.Less(last.sequence, int32(0), "the last audio frame carries a negative sequence")
	s.True(last.last)
	s.Empty(last.payload)
	s.Equal("In a quiet village.", s.finalText(provider),
		"closing should not cut off the words that had not been transcribed yet")
}

func (s *BytedanceSocketSuite) TestClosingGivesUpOnAServerThatNeverAnswers() {
	provider, conn := s.connect(Options{FlushTimeout: 200 * time.Millisecond})

	s.say(conn, messageFullServerResponse, flagPositiveSequence, seq(1), serverMessage{
		AudioInfo: audioInfo{Duration: 1000},
		Result: result{
			Text:       "in progress",
			Utterances: []utterance{{Text: "in progress", Definite: false}},
		},
	})
	heard := s.nextTranscript(provider)
	s.Equal(stt.ModeReplacement, heard.Mode)

	s.speak(provider, []int16{1, 2, 3})
	closing := time.Now()
	s.Require().NoError(provider.Close())

	s.Less(time.Since(closing), 3*time.Second, "a silent server should not hold up a hangup")
	s.Equal("in progress", s.finalText(provider), "what was heard is still settled on hangup")
}

func (s *BytedanceSocketSuite) TestAServerErrorFrameIsReportedAsFatal() {
	provider, conn := s.connect(Options{})
	defer func() { _ = provider.Close() }()

	s.say(conn, messageServerError, flagNoSequence, nil, map[string]any{
		"error": map[string]any{"message": "invalid resource id"},
	})

	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-provider.Events():
			if failure, ok := event.(stt.Error); ok {
				s.True(failure.Fatal)
				s.Equal("server", failure.Context)
				s.ErrorContains(failure, "invalid resource id")
				return
			}
		case <-deadline:
			s.FailNow("timed out waiting for the fatal server error")
		}
	}
}

func (s *BytedanceSocketSuite) TestACompressedServerResponseIsRead() {
	provider, conn := s.connect(Options{})
	defer func() { _ = provider.Close() }()

	payload, err := json.Marshal(serverMessage{
		AudioInfo: audioInfo{Duration: 1200},
		Result: result{
			Text:       "Hello there",
			Utterances: []utterance{{Text: "Hello there", Definite: false}},
		},
	})
	s.Require().NoError(err)
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	_, err = zw.Write(payload)
	s.Require().NoError(err)
	s.Require().NoError(zw.Close())

	fr := make([]byte, 0, 12+compressed.Len())
	fr = append(fr,
		byte(protocolVersion<<4|headerSizeWords),
		byte(messageFullServerResponse<<4|flagPositiveSequence),
		byte(serializationJSON<<4|compressionGzip),
		0,
	)
	fr = binary.BigEndian.AppendUint32(fr, uint32(int32(1)))
	fr = binary.BigEndian.AppendUint32(fr, uint32(compressed.Len()))
	fr = append(fr, compressed.Bytes()...)
	s.Require().NoError(conn.WriteMessage(websocket.BinaryMessage, fr))

	heard := s.nextTranscript(provider)
	s.Equal("Hello there", heard.Text)
	s.Equal(stt.ModeReplacement, heard.Mode)
}
