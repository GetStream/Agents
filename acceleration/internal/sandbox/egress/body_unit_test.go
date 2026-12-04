package egress

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"
)

type TimedBodySuite struct {
	suite.Suite
}

func TestTimedBodySuite(t *testing.T) {
	suite.Run(t, new(TimedBodySuite))
}

// tunnelDeadline is a tunnel's read deadline, as a body sets it.
type tunnelDeadline struct {
	at time.Time
}

func (d *tunnelDeadline) set(at time.Time) error {
	d.at = at
	return nil
}

func (s *TimedBodySuite) body(deadline *tunnelDeadline) *timedBody {
	return &timedBody{ReadCloser: io.NopCloser(strings.NewReader("body")), timeout: time.Minute, rate: bodyRate, deadline: deadline.set}
}

// TestABodyReadToItsEndLeavesTheTunnelsDeadlineToTheServer: a read of the body puts the tunnel under its deadline,
// and once the body has ended no read does: the server's background read of the tunnel, which it starts at the
// body's end with no deadline (net/http, connReader.startBackgroundRead), lasts as long as the host's answer.
func (s *TimedBodySuite) TestABodyReadToItsEndLeavesTheTunnelsDeadlineToTheServer() {
	deadline := &tunnelDeadline{}
	body := s.body(deadline)

	_, err := io.ReadAll(body)
	s.Require().NoError(err)
	s.False(deadline.at.IsZero(), "a read of the body sets the tunnel's deadline")
	deadline.at = time.Time{}
	_, err = body.Read(make([]byte, 1))

	s.ErrorIs(err, io.EOF)
	s.True(deadline.at.IsZero(), "a read after the end set the tunnel's deadline: %v", deadline.at)
}

// TestTheRestOfABodyGetsOneTimeoutOnceItsHandlerReturns: a body not read to its end gets one timeout for the server's
// drain of its rest when the handler returns, and a read of it the transport still makes sets no other deadline.
func (s *TimedBodySuite) TestTheRestOfABodyGetsOneTimeoutOnceItsHandlerReturns() {
	deadline := &tunnelDeadline{}
	body := s.body(deadline)
	before := time.Now()

	body.stop()
	drain := deadline.at
	n, err := body.Read(make([]byte, 2))

	s.Require().NoError(err)
	s.Equal(2, n)
	s.WithinRange(drain, before.Add(time.Minute), time.Now().Add(time.Minute))
	s.Equal(drain, deadline.at, "a read after the handler returned set the tunnel's deadline")
}

// TestABodyReadToItsEndSetsNoDeadlineWhenItsHandlerReturns: the server's background read of the tunnel, which it
// starts at the body's end, is not put under a deadline when the handler returns.
func (s *TimedBodySuite) TestABodyReadToItsEndSetsNoDeadlineWhenItsHandlerReturns() {
	deadline := &tunnelDeadline{}
	body := s.body(deadline)
	_, err := io.ReadAll(body)
	s.Require().NoError(err)
	deadline.at = time.Time{}

	body.stop()

	s.True(deadline.at.IsZero(), "the handler's return set the tunnel's deadline: %v", deadline.at)
}

// TestACutOffBodyKeepsItsPassedDeadlineWhenItsHandlerReturns: a body cut off leaves the tunnel's deadline passed, so
// the server's drain of its rest fails at once and the tunnel closes.
func (s *TimedBodySuite) TestACutOffBodyKeepsItsPassedDeadlineWhenItsHandlerReturns() {
	deadline := &tunnelDeadline{}
	body := &timedBody{ReadCloser: io.NopCloser(stalledReader{}), timeout: time.Minute, rate: bodyRate, deadline: deadline.set}
	_, err := body.Read(make([]byte, 1))
	s.Require().ErrorIs(err, errBodyStalled)
	passed := time.Unix(1, 0)
	deadline.at = passed

	body.stop()

	cut, _ := body.cut()
	s.True(cut)
	s.Equal(passed, deadline.at)
}

// stalledReader is a tunnel whose read deadline has passed.
type stalledReader struct{}

func (stalledReader) Read([]byte) (int, error) { return 0, os.ErrDeadlineExceeded }

// deadlineWriter is a ResponseWriter whose tunnel's read deadline a test reads.
type deadlineWriter struct {
	http.ResponseWriter
	deadline tunnelDeadline
}

func (w *deadlineWriter) SetReadDeadline(at time.Time) error { return w.deadline.set(at) }

// TestARequestWithNoBodySetsNoDeadlineWhenItsHandlerReturns (probe R1.1): the server's background read of the
// tunnel runs from before the handler of a request with no body, and its handler's return puts it under no deadline.
func (s *TimedBodySuite) TestARequestWithNoBodySetsNoDeadlineWhenItsHandlerReturns() {
	for _, body := range []io.ReadCloser{http.NoBody, nil} {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		r := httptest.NewRequest(http.MethodGet, "https://api.github.test/user", nil)
		r.Body = body

		(&Proxy{bodyTimeout: time.Minute}).timeBody(w, r).stop()

		s.True(w.deadline.at.IsZero(), "the handler's return set the tunnel's deadline: %v", w.deadline.at)
	}
}

// step is one read of a body a sandbox sends: the read waits pause, then gets bytes, or fails with err.
type step struct {
	pause time.Duration
	bytes int
	err   error
}

// sender is a body that a sandbox sends in steps.
type sender struct {
	steps []step
}

func (b *sender) Read(p []byte) (int, error) {
	if len(b.steps) == 0 {
		return 0, io.EOF
	}
	next := b.steps[0]
	b.steps = b.steps[1:]
	time.Sleep(next.pause)
	if next.err != nil {
		return 0, next.err
	}
	return min(next.bytes, len(p)), nil
}

// sent is a body of steps, timed by a proxy with the default timeout, grace and rate, whose tunnel deadline w holds.
func (s *TimedBodySuite) sent(w *deadlineWriter, steps ...step) *timedBody {
	r := httptest.NewRequest(http.MethodPost, "https://api.github.test/graphql", nil)
	r.Body = io.NopCloser(&sender{steps: steps})
	return (&Proxy{bodyTimeout: bodyTimeout, bodyGrace: bodyGrace, bodyRate: bodyRate}).timeBody(w, r)
}

// onFakeClock runs test in a synctest bubble, where a read's pause takes no real time and the clock is exact.
func (s *TimedBodySuite) onFakeClock(test func()) {
	outer := s.T()
	synctest.Test(outer, func(t *testing.T) {
		s.SetT(t)
		defer s.SetT(outer)
		test()
	})
}

// read is one read of body into a buffer larger than any step, and the deadline it set on the tunnel, from now.
func (s *TimedBodySuite) read(body *timedBody, w *deadlineWriter) (time.Duration, error) {
	began := time.Now()
	_, err := body.Read(make([]byte, 64<<10))
	return w.deadline.at.Sub(began), err
}

// TestABodysFirstReadWaitsTheGraceAtMost: a body's first read may wait 5 s for a byte, not the 60 s of the body
// timeout, so a body that never starts is cut off after the grace.
func (s *TimedBodySuite) TestABodysFirstReadWaitsTheGraceAtMost() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		body := s.sent(w, step{bytes: 1})

		wait, err := s.read(body, w)

		s.Require().NoError(err)
		s.Equal(5*time.Second, wait)
	})
}

// TestBytesAheadOfTheRateLetTheNextReadWaitLonger: 2400 bytes that come at once, ten seconds' worth at 240 bytes a
// second, let the next read wait the grace and ten seconds more.
func (s *TimedBodySuite) TestBytesAheadOfTheRateLetTheNextReadWaitLonger() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		body := s.sent(w, step{bytes: 2400}, step{bytes: 1})
		_, err := s.read(body, w)
		s.Require().NoError(err)

		wait, err := s.read(body, w)

		s.Require().NoError(err)
		s.Equal(15*time.Second, wait)
	})
}

// TestTheTimeAReadWaitsComesOffTheNextReadsWait: a read that waits 3 s for 240 bytes, one second's worth, leaves the
// next read 5 - 3 + 1 = 3 s.
func (s *TimedBodySuite) TestTheTimeAReadWaitsComesOffTheNextReadsWait() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		body := s.sent(w, step{pause: 3 * time.Second, bytes: 240}, step{bytes: 1})
		_, err := s.read(body, w)
		s.Require().NoError(err)

		wait, err := s.read(body, w)

		s.Require().NoError(err)
		s.Equal(3*time.Second, wait)
	})
}

// TestTheTimeBetweenReadsDoesNotCount: while the proxy does not read the body, such as while the host takes it
// slowly, the sandbox cannot send, so that time leaves the next read's wait as it was.
func (s *TimedBodySuite) TestTheTimeBetweenReadsDoesNotCount() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		body := s.sent(w, step{bytes: 240}, step{bytes: 1})
		_, err := s.read(body, w)
		s.Require().NoError(err)
		time.Sleep(30 * time.Second)

		wait, err := s.read(body, w)

		s.Require().NoError(err)
		s.Equal(6*time.Second, wait)
	})
}

// TestABodyThatRanAheadMayPauseForTheBodyTimeoutAndNoLonger: a body that sent two minutes' worth at once may pause
// 60 s, the body timeout, and not two minutes. After a 59 s pause for one byte it has 1 s and that byte's share
// left, so it cannot go on with one byte a minute.
func (s *TimedBodySuite) TestABodyThatRanAheadMayPauseForTheBodyTimeoutAndNoLonger() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		body := s.sent(w, step{bytes: 240 * 120}, step{pause: 59 * time.Second, bytes: 1}, step{bytes: 1})
		_, err := s.read(body, w)
		s.Require().NoError(err)

		paused, err := s.read(body, w)
		s.Require().NoError(err)
		wait, err := s.read(body, w)

		s.Require().NoError(err)
		s.Equal(time.Minute, paused)
		s.Equal(time.Second+time.Second/240, wait)
	})
}

// TestABodyThatFallsBehindTheRateIsCutOffAsTooSlow: a read that waits out the spare time is a body cut off for its
// rate, and one that waits out the full body timeout is a body that stopped arriving.
func (s *TimedBodySuite) TestABodyThatFallsBehindTheRateIsCutOffAsTooSlow() {
	s.onFakeClock(func() {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		slow := s.sent(w, step{bytes: 240}, step{pause: 6 * time.Second, err: os.ErrDeadlineExceeded})
		_, err := s.read(slow, w)
		s.Require().NoError(err)
		_, err = s.read(slow, w)
		s.Require().ErrorIs(err, errBodyStalled)
		stopped := s.sent(w, step{bytes: 240 * 60}, step{pause: time.Minute, err: os.ErrDeadlineExceeded})
		_, err = s.read(stopped, w)
		s.Require().NoError(err)
		_, err = s.read(stopped, w)
		s.Require().ErrorIs(err, errBodyStalled)

		cut, tooSlow := slow.cut()
		s.True(cut)
		s.True(tooSlow, "a body behind the rate")
		cut, tooSlow = stopped.cut()
		s.True(cut)
		s.False(tooSlow, "a body that had the whole body timeout to wait")
	})
}
