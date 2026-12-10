package gnani

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type incoming struct {
	conn    *websocket.Conn
	request *http.Request
}

type PrismaSocketSuite struct {
	suite.Suite
	server      *httptest.Server
	hello       chan message
	connections chan incoming
}

func TestPrismaSocketSuite(t *testing.T) { suite.Run(t, new(PrismaSocketSuite)) }

func (s *PrismaSocketSuite) SetupSuite() {
	s.hello = make(chan message, 1)
	s.connections = make(chan incoming, 1)
	upgrader := websocket.Upgrader{}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		if err := conn.WriteJSON(<-s.hello); err != nil {
			_ = conn.Close()
			return
		}
		s.connections <- incoming{conn, r}
	}))
	s.T().Cleanup(s.server.Close)
}

func (s *PrismaSocketSuite) provider(opts Options) *STT {
	opts.BaseURL, opts.APIKey = s.server.URL, "test-key"
	p, err := New(opts)
	s.Require().NoError(err)
	return p
}

func (s *PrismaSocketSuite) connect(opts Options) (*STT, incoming) {
	p := s.provider(opts)
	s.hello <- message{Type: "connected"}
	s.Require().NoError(p.Start(s.T().Context()))
	s.IsType(stt.Connected{}, <-p.Events())
	server := <-s.connections
	s.Require().NoError(server.conn.SetReadDeadline(time.Now().Add(5 * time.Second)))
	return p, server
}

func (s *PrismaSocketSuite) TestTheUpgradeSendsTheModelAndNormalisedLanguageHints() {
	p, server := s.connect(Options{LanguageHints: []string{"hi", "en-IN"}})
	defer server.conn.Close()
	s.Equal("/stt/v3/stream", server.request.URL.Path)
	s.Equal("test-key", server.request.Header.Get("X-API-Key-ID"))
	s.Equal("prisma-v3.0", server.request.Header.Get("model"))
	s.Equal("hi-IN,en-IN", server.request.Header.Get("language_code"))
	s.Equal("16000", server.request.Header.Get("x-sample-rate"))
	s.NoError(p.Close())
}

func (s *PrismaSocketSuite) TestAutomaticLanguageDetectionIsSentToPrisma30() {
	p, server := s.connect(Options{DetectLanguage: true})
	defer server.conn.Close()
	s.Equal("indic-auto", server.request.Header.Get("language_code"))
	s.NoError(p.Close())
}

func (s *PrismaSocketSuite) TestARefusedConfigurationNeverOpensTheSession() {
	p := s.provider(Options{})
	s.hello <- message{Type: "error", Message: "invalid language"}
	s.ErrorContains(p.Start(s.T().Context()), "invalid language")
	server := <-s.connections
	defer server.conn.Close()
	s.Empty(p.Events())
	s.NoError(p.Close())
}

func (s *PrismaSocketSuite) TestAudioSurvivesFrameBoundariesAndTheTailPrecedesCommit() {
	p, server := s.connect(Options{Model: previousModel})
	defer server.conn.Close()
	s.Equal("prisma-v2.5", server.request.Header.Get("model"))
	s.Equal("en-IN", server.request.Header.Get("language_code"))
	speaker := stt.Participant{ID: "a", UserID: "alice"}
	pcm := stt.PcmData{SampleRate: stt.SampleRate, Channels: 1, Samples: make([]int16, 515)}
	pcm.Samples[0], pcm.Samples[509], pcm.Samples[511], pcm.Samples[512], pcm.Samples[514] = 1, 513, 32767, -1, -9
	first := pcm
	first.Samples = pcm.Samples[:510]
	s.Require().NoError(p.ProcessAudio(first, speaker))
	second := pcm
	second.Samples = pcm.Samples[510:]
	s.Require().NoError(p.ProcessAudio(second, speaker))
	s.Require().NoError(p.Finalize())

	kind, frame, err := server.conn.ReadMessage()
	s.Require().NoError(err)
	s.Equal(websocket.BinaryMessage, kind)
	s.Equal(pcm.Bytes()[:1024], frame)
	kind, frame, err = server.conn.ReadMessage()
	s.Require().NoError(err)
	s.Equal(websocket.BinaryMessage, kind)
	expected := make([]byte, 1024)
	copy(expected, pcm.Bytes()[1024:])
	s.Equal(expected, frame)
	var control message
	s.Require().NoError(server.conn.ReadJSON(&control))
	s.Equal("commit", control.Type)
	s.Require().NoError(server.conn.WriteMessage(websocket.TextMessage, transcriptJSON))
	select {
	case event := <-p.Events():
		s.Equal(speaker, event.(stt.Transcript).Participant)
	case <-time.After(5 * time.Second):
		s.FailNow("the committed utterance did not settle")
	}
	s.NoError(p.Close())
}

func (s *PrismaSocketSuite) TestDroppingTheSocketIsFatal() {
	p, server := s.connect(Options{})
	s.Require().NoError(server.conn.Close())
	ctx, cancel := context.WithTimeout(s.T().Context(), 5*time.Second)
	defer cancel()
	select {
	case event := <-p.Events():
		s.True(event.(stt.Error).Fatal)
	case <-ctx.Done():
		s.FailNow("the dead connection did not report a failure")
	}
	_ = p.Close()
}

func (s *PrismaSocketSuite) TestClosingWaitsForBothCommittedUtterances() {
	p, server := s.connect(Options{})
	defer server.conn.Close()
	for range 2 {
		s.Require().NoError(p.ProcessAudio(stt.PcmData{Samples: []int16{1024}, SampleRate: stt.SampleRate, Channels: 1}, stt.Participant{}))
		s.Require().NoError(p.Finalize())
		_, _, err := server.conn.ReadMessage()
		s.Require().NoError(err)
		var commit message
		s.Require().NoError(server.conn.ReadJSON(&commit))
		s.Equal("commit", commit.Type)
	}
	s.Require().NoError(server.conn.WriteJSON(message{Type: "transcript", Text: "first"}))
	s.Equal("first", (<-p.Events()).(stt.Transcript).Text)

	closed := make(chan error, 1)
	go func() { closed <- p.Close() }()
	var lastCommit message
	s.Require().NoError(server.conn.ReadJSON(&lastCommit))
	s.Equal("commit", lastCommit.Type)
	s.Require().NoError(server.conn.WriteJSON(message{Type: "transcript", Text: "second"}))
	s.Require().NoError(<-closed)
	last, ok := <-p.Events()
	s.Require().True(ok, "the second utterance was lost on hangup")
	s.Equal("second", last.(stt.Transcript).Text)
}
