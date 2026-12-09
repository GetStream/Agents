package sttrouter

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type SessionUnitSuite struct {
	suite.Suite
}

func TestSessionUnitSuite(t *testing.T) {
	suite.Run(t, new(SessionUnitSuite))
}

type stubSTT struct {
	emitter *stt.Emitter
}

func (s *stubSTT) Start(context.Context) error                    { return nil }
func (s *stubSTT) ProcessAudio(stt.PcmData, stt.Participant) error { return nil }
func (s *stubSTT) Events() <-chan stt.Event                       { return s.emitter.Events() }
func (s *stubSTT) Close() error                                   { s.emitter.Close(); return nil }
func (s *stubSTT) Provider() string                               { return "stub" }
func (s *stubSTT) Model() string                                  { return "live" }

func (s *SessionUnitSuite) TestReopenPanicDoesNotHangForward() {
	provider := &stubSTT{emitter: stt.NewEmitter(8)}
	recorder := routing.NewRecorder(routing.STT, nil, nil, nil, slog.Default())
	defer recorder.Close()

	reopen := func([]string) (stt.STT, routing.ProviderConfig, error) {
		panic("boom")
	}
	session := newSession(
		context.Background(),
		provider,
		routing.ProviderConfig{Provider: "stub", Model: "live"},
		routing.Owner{CustomerID: "c1"},
		recorder,
		reopen,
		nil,
	)

	fatal := stt.Error{Err: errors.New("refused"), Context: "server", Fatal: true}
	provider.emitter.Send(fatal)

	select {
	case ev := <-session.Events():
		got, ok := ev.(stt.Error)
		s.Require().True(ok, "forward must pass the original fatal error when reopen panics")
		s.EqualError(got, "refused")
	case <-time.After(3 * time.Second):
		s.FailNow("forward hung permanently after reopen panicked under goroutine.Go")
	}
	s.Require().NoError(session.Close())
}

func (s *SessionUnitSuite) TestSecondFatalErrorFromSameProviderDoesNotRetryFailover() {
	provider := &stubSTT{emitter: stt.NewEmitter(8)}
	recorder := routing.NewRecorder(routing.STT, nil, nil, nil, slog.Default())
	defer recorder.Close()

	var attempts atomic.Int32
	reopen := func([]string) (stt.STT, routing.ProviderConfig, error) {
		attempts.Add(1)
		return nil, routing.ProviderConfig{}, errors.New("no backup available")
	}
	session := newSession(
		context.Background(),
		provider,
		routing.ProviderConfig{Provider: "stub", Model: "live"},
		routing.Owner{CustomerID: "c1"},
		recorder,
		reopen,
		nil,
	)

	provider.emitter.Send(stt.Error{Err: errors.New("refused 1"), Context: "server", Fatal: true})
	provider.emitter.Send(stt.Error{Err: errors.New("refused 2"), Context: "server", Fatal: true})

	for range 2 {
		select {
		case ev := <-session.Events():
			s.IsType(stt.Error{}, ev)
		case <-time.After(3 * time.Second):
			s.FailNow("timed out waiting for fatal errors")
		}
	}
	s.Equal(int32(1), attempts.Load(), "failover must be attempted at most once per refusing provider")
	s.Require().NoError(session.Close())
}
