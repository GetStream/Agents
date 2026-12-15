package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
)

// shortTimeout is the send and body timeout these tests give the router in place of its 60 s.
const shortTimeout = 300 * time.Millisecond

// TestEveryListenerClosesTheConnectionOfAClientThatReadsNothing: a client sends requests on the API, peer, pprof and
// metrics listeners and reads none of the answers. Once they fill the buffers, a write waits shortTimeout with no
// byte taken, and the server must close the connection, which fails the client's next write. On base 477f66396 the
// server waited in that write for as long as the client kept the connection, and the client's write timed out.
func (s *ListenerTimeoutsSuite) TestEveryListenerClosesTheConnectionOfAClientThatReadsNothing() {
	s.shorten(&sendTimeout, shortTimeout)
	listeners, stopped := s.startRouter()

	for _, listener := range listeners {
		s.Run(listener.name, func() {
			s.requireCutOffWhenNotRead(s.dialWhenListening(*listener.setting), listener.path)
		})
	}

	s.requireRunning(stopped)
}

// TestEveryListenerAnswersARequestWhoseUnreadBodyStopsArriving: a request announces a body of 100 bytes and sends 3.
// The handler does not read it, and the server must answer, and close the connection once it has waited shortTimeout
// for the rest. On base 477f66396 the server waited for the body with no limit, and the client got no answer.
func (s *ListenerTimeoutsSuite) TestEveryListenerAnswersARequestWhoseUnreadBodyStopsArriving() {
	s.shorten(&bodyTimeout, shortTimeout)
	listeners, stopped := s.startRouter()

	for _, listener := range listeners {
		s.Run(listener.name, func() {
			s.requireAnsweredWhenBodyStalls(s.dialWhenListening(*listener.setting), listener.path)
		})
	}

	s.requireRunning(stopped)
}

// TestTheWorkerHealthListenerLimitsAClientThatStalls: the async worker serves its health checks on a listener of its
// own, with the same limits as the router's.
func (s *ListenerTimeoutsSuite) TestTheWorkerHealthListenerLimitsAClientThatStalls() {
	s.shorten(&sendTimeout, shortTimeout)
	s.shorten(&bodyTimeout, shortTimeout)
	address := fmt.Sprintf("127.0.0.1:%d", s.freePort(20000+(os.Getpid()%2000)*6))
	// Its runtime is read only by the health handler, and the requests below ask for a path that is not one.
	server, done, err := serveWorkerHealth(address, nil, config.Defaults(), slog.New(slog.DiscardHandler))
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_ = server.Close()
		<-done
	})

	s.Run("reads nothing", func() { s.requireCutOffWhenNotRead(s.dialWhenListening(address), "/none") })
	s.Run("body stalls", func() { s.requireAnsweredWhenBodyStalls(s.dialWhenListening(address), "/none") })
}

// TestAnAnswerThatStartsLaterThanTheSendTimeoutGetsThroughAsOnBase is the control, the value of base 477f66396: a CPU
// profile writes nothing for its second, three times shortTimeout, and then the whole profile, which must arrive.
func (s *ListenerTimeoutsSuite) TestAnAnswerThatStartsLaterThanTheSendTimeoutGetsThroughAsOnBase() {
	s.shorten(&sendTimeout, shortTimeout)
	listeners, stopped := s.startRouter()
	pprof := listeners[2]
	s.Require().Equal("pprof", pprof.name)
	conn := s.dialWhenListening(*pprof.setting)
	defer conn.Close() //nolint:errcheck // the test is ending
	s.Require().NoError(conn.SetDeadline(time.Now().Add(20 * time.Second)))

	_, err := io.WriteString(conn, "GET /debug/pprof/profile?seconds=1 HTTP/1.1\r\nHost: x\r\n\r\n")
	s.Require().NoError(err)

	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, response.StatusCode)
	profile, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	s.NotEmpty(profile)
	s.requireRunning(stopped)
}

// TestAClientThatReadsSlowlyButSteadilyGetsEveryAnswerAsOnBase is the control, the values of base 477f66396: a client
// asks the metrics listener for its page 1000 times at once, about 45 MB, more than the buffers of both ends hold, and
// reads 256 KiB every 10 ms, so the transfer lasts several times shortTimeout. Every answer must arrive.
//
// Linux wakes a writer blocked on a full send buffer only once much of its queue has been taken, and the server's send
// buffer grows to 4 MB. At 64 KiB every 20 ms one such wait measured 450-500 ms, longer than shortTimeout: a write got
// through only when its next attempt found space at once, and the server cut the client when it found none
// (AI-4865). At this pace no write waited more than 10 ms, so this test does not reach the retry of a write that took
// some bytes before its deadline: TestAClientThatTakesAByteNowAndThenGetsTheWholeAnswer in internal/slowclient does.
func (s *ListenerTimeoutsSuite) TestAClientThatReadsSlowlyButSteadilyGetsEveryAnswerAsOnBase() {
	s.shorten(&sendTimeout, shortTimeout)
	listeners, stopped := s.startRouter()
	metrics := listeners[3]
	s.Require().Equal("metrics", metrics.name)
	conn := s.dialWhenListening(*metrics.setting)
	defer conn.Close() //nolint:errcheck // the test is ending
	// Cap the client receive buffer. A write waits on the server's send queue, not on this buffer (see
	// slowclient.Listener), but without the cap the server's waits measured longer: 132 ms against under 100 ms at
	// 256 KiB every 20 ms (AI-4865).
	if tcp, ok := conn.(*net.TCPConn); ok {
		s.Require().NoError(tcp.SetReadBuffer(256 << 10))
	}
	s.Require().NoError(conn.SetDeadline(time.Now().Add(60 * time.Second)))
	const asked = 1000
	go func() { _, _ = io.WriteString(conn, strings.Repeat("GET /metrics HTTP/1.1\r\nHost: x\r\n\r\n", asked)) }()
	pace := &pacedReader{conn: conn, step: 256 << 10, every: 10 * time.Millisecond}
	answers := bufio.NewReaderSize(pace, pace.step)
	started := time.Now()

	for i := range asked {
		response, err := http.ReadResponse(answers, nil)
		s.Require().NoError(err, "answer %d", i)
		s.Require().Equal(http.StatusOK, response.StatusCode)
		_, err = io.Copy(io.Discard, response.Body)
		s.Require().NoError(err, "answer %d", i)
	}

	s.Greater(time.Since(started), 3*shortTimeout)
	s.requireRunning(stopped)
}

// pacedReader reads at most step bytes every interval of every.
type pacedReader struct {
	conn  net.Conn
	step  int
	every time.Duration
}

func (r *pacedReader) Read(p []byte) (int, error) {
	time.Sleep(r.every)
	return r.conn.Read(p[:min(len(p), r.step)])
}

// requireCutOffWhenNotRead sends requests for path on conn until a write fails, and reads none of the answers. The
// server must close the connection well before the client's own 30 s deadline.
func (s *ListenerTimeoutsSuite) requireCutOffWhenNotRead(conn net.Conn, path string) {
	defer conn.Close() //nolint:errcheck // the test is ending
	s.Require().NoError(conn.SetWriteDeadline(time.Now().Add(30 * time.Second)))
	requests := strings.Repeat(fmt.Sprintf("GET %s HTTP/1.1\r\nHost: x\r\n\r\n", path), 1000)
	var err error
	for err == nil {
		_, err = io.WriteString(conn, requests)
	}
	s.False(errors.Is(err, os.ErrDeadlineExceeded), "the server held the connection of a client that reads nothing")
}

// requireAnsweredWhenBodyStalls sends a request for path whose body stops arriving, and requires the answer, and then
// the connection closed.
func (s *ListenerTimeoutsSuite) requireAnsweredWhenBodyStalls(conn net.Conn, path string) {
	defer conn.Close() //nolint:errcheck // the test is ending
	s.Require().NoError(conn.SetDeadline(time.Now().Add(20 * time.Second)))
	_, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc", path)
	s.Require().NoError(err)
	answers := bufio.NewReader(conn)

	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err, "the server did not answer a request whose body stopped arriving")
	_, err = io.Copy(io.Discard, response.Body)
	s.Require().NoError(err)
	_, err = answers.ReadByte()
	s.ErrorIs(err, io.EOF, "the server kept a connection whose body stopped arriving")
}
