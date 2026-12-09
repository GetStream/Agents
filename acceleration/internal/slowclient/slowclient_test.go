package slowclient

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// timeout is the send timeout the tests on the fake clock give the listener.
const timeout = time.Minute

// wait is the body timeout the tests on the real clock give UnreadBodies: long enough for a loaded CI runner to send a
// body that is not stalled, short enough for a test.
const wait = 500 * time.Millisecond

type SlowClientSuite struct {
	suite.Suite
}

func TestSlowClientSuite(t *testing.T) {
	suite.Run(t, new(SlowClientSuite))
}

// onFakeClock runs test in a synctest bubble with a server's connection, accepted by Listener, and its client's end. A
// pipe holds no bytes, so a write waits until the client reads them.
func (s *SlowClientSuite) onFakeClock(test func(t *testing.T, server, client net.Conn)) {
	synctest.Test(s.T(), func(t *testing.T) {
		client, end := net.Pipe()
		accepted := make(chan net.Conn, 1)
		accepted <- end
		server, err := Listener(pipeListener(accepted), timeout).Accept()
		require.NoError(t, err)
		defer server.Close() //nolint:errcheck // the test is ending
		defer client.Close() //nolint:errcheck // the test is ending
		test(t, server, client)
	})
}

// pipeListener hands out the connections sent on it.
type pipeListener chan net.Conn

func (l pipeListener) Accept() (net.Conn, error) { return <-l, nil }
func (l pipeListener) Close() error              { return nil }
func (l pipeListener) Addr() net.Addr            { return &net.UnixAddr{Name: "pipe", Net: "unix"} }

// requireWriteFailsAfter writes to server, whose client reads nothing, and requires the write to fail after want.
func requireWriteFailsAfter(t *testing.T, server net.Conn, want time.Duration) {
	t.Helper()
	started := time.Now()
	n, err := server.Write([]byte("answer"))
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	require.Zero(t, n)
	require.Equal(t, want, time.Since(started))
}

func (s *SlowClientSuite) TestAWriteTheClientTakesNothingOfFailsAfterTheTimeout() {
	s.onFakeClock(func(t *testing.T, server, _ net.Conn) {
		requireWriteFailsAfter(t, server, timeout)
	})
}

// TestAClientThatTakesAByteNowAndThenGetsTheWholeAnswer: the client takes one byte every two thirds of the timeout, so
// the write of ten bytes lasts more than six timeouts and must still succeed. A plain connection would write them all
// too.
func (s *SlowClientSuite) TestAClientThatTakesAByteNowAndThenGetsTheWholeAnswer() {
	s.onFakeClock(func(t *testing.T, server, client net.Conn) {
		go func() {
			one := make([]byte, 1)
			for range 10 {
				time.Sleep(timeout * 2 / 3)
				_, _ = client.Read(one)
			}
		}()
		started := time.Now()

		n, err := server.Write([]byte("0123456789"))

		require.NoError(t, err)
		require.Equal(t, 10, n)
		require.Equal(t, 10*timeout*2/3, time.Since(started))
	})
}

// TestAConnectionIdleLongerThanTheTimeoutStillWrites: an SSE stream between two events and an idle WebSocket write
// nothing for minutes, and the timeout must start only with the next write.
func (s *SlowClientSuite) TestAConnectionIdleLongerThanTheTimeoutStillWrites() {
	s.onFakeClock(func(t *testing.T, server, client net.Conn) {
		go func() { _, _ = io.Copy(io.Discard, client) }()
		_, err := server.Write([]byte("first event"))
		require.NoError(t, err)

		time.Sleep(3 * timeout)
		_, err = server.Write([]byte("second event"))

		require.NoError(t, err)
	})
}

// TestADeadlineTheHandlerSetsThatIsEarlierStillApplies: a WebSocket gives each message 10 s, which must still end a
// write the client does not take.
func (s *SlowClientSuite) TestADeadlineTheHandlerSetsThatIsEarlierStillApplies() {
	s.onFakeClock(func(t *testing.T, server, _ net.Conn) {
		require.NoError(t, server.SetWriteDeadline(time.Now().Add(timeout/4)))
		requireWriteFailsAfter(t, server, timeout/4)
	})
}

func (s *SlowClientSuite) TestADeadlineTheHandlerSetsThatIsLaterDoesNotLiftTheTimeout() {
	s.onFakeClock(func(t *testing.T, server, _ net.Conn) {
		require.NoError(t, server.SetWriteDeadline(time.Now().Add(10*timeout)))
		requireWriteFailsAfter(t, server, timeout)
	})
}

// TestAHijackedConnectionKeepsTheTimeout: net/http clears the deadlines of a connection a handler hijacks
// (SetDeadline with a zero time). A deadline set that way applies while it is set, and once it is cleared the timeout
// must stay.
func (s *SlowClientSuite) TestAHijackedConnectionKeepsTheTimeout() {
	s.onFakeClock(func(t *testing.T, server, _ net.Conn) {
		require.NoError(t, server.SetDeadline(time.Now().Add(timeout/4)))
		requireWriteFailsAfter(t, server, timeout/4)

		require.NoError(t, server.SetDeadline(time.Time{}))
		requireWriteFailsAfter(t, server, timeout)
	})
}

// TestCloseWriteHalfClosesTheConnection: net/http half-closes a connection it closes after an answer, so the client
// reads the answer before the close resets the connection.
func (s *SlowClientSuite) TestCloseWriteHalfClosesTheConnection() {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	defer listener.Close() //nolint:errcheck // the test is ending
	client, err := net.Dial("tcp", listener.Addr().String())
	s.Require().NoError(err)
	defer client.Close() //nolint:errcheck // the test is ending
	server, err := Listener(listener, timeout).Accept()
	s.Require().NoError(err)
	defer server.Close() //nolint:errcheck // the test is ending

	s.Require().NoError(server.(interface{ CloseWrite() error }).CloseWrite())

	s.Require().NoError(client.SetReadDeadline(time.Now().Add(5 * time.Second)))
	_, err = client.Read(make([]byte, 1))
	s.Require().ErrorIs(err, io.EOF)
	_, err = client.Write([]byte("x"))
	s.Require().NoError(err)
	_, err = server.Read(make([]byte, 1))
	s.Require().NoError(err, "the server closed its end for reading too")
}

// serveBodies serves handler behind UnreadBodies and gives a client's connection to it.
func (s *SlowClientSuite) serveBodies(handler http.HandlerFunc) (conn net.Conn, answers *bufio.Reader) {
	server := httptest.NewServer(UnreadBodies(handler, wait))
	s.T().Cleanup(server.Close)
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = conn.Close() })
	// Far longer than wait, so a server that waits for the body with no limit fails the test rather than hangs it.
	s.Require().NoError(conn.SetDeadline(time.Now().Add(10 * time.Second)))
	return conn, bufio.NewReader(conn)
}

func refuse(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusUnauthorized)
}

// requireAnsweredThenClosed sends request on a connection to a server that refuses it, and requires the answer, and
// then the connection closed once the server has waited wait for the rest of the body. The body the request announces
// never arrives in full, and on base 477f66396 the server waited for it with no limit: the client got no answer.
func (s *SlowClientSuite) requireAnsweredThenClosed(handler http.HandlerFunc, request string) {
	conn, answers := s.serveBodies(handler)
	started := time.Now()

	_, err := io.WriteString(conn, request)
	s.Require().NoError(err)

	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err, "the server did not answer a request whose body stopped arriving")
	s.Equal(http.StatusUnauthorized, response.StatusCode)
	_, err = io.Copy(io.Discard, response.Body)
	s.Require().NoError(err)
	_, err = answers.ReadByte()
	s.ErrorIs(err, io.EOF, "the server kept a connection whose body stopped arriving")
	s.GreaterOrEqual(time.Since(started), wait)
}

func (s *SlowClientSuite) TestARefusedRequestWhoseBodyStopsArrivingIsAnsweredAfterTheWait() {
	s.requireAnsweredThenClosed(refuse, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc")
}

func (s *SlowClientSuite) TestARefusedRequestWhoseChunkedBodyStopsArrivingIsAnsweredAfterTheWait() {
	s.requireAnsweredThenClosed(refuse, "POST / HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n")
}

// TestARequestRefusedAfterPartOfItsBodyWasReadIsAnsweredAfterTheWait: a handler that reads the start of a body, such
// as a decoder that finds it is not JSON, stops before the end.
func (s *SlowClientSuite) TestARequestRefusedAfterPartOfItsBodyWasReadIsAnsweredAfterTheWait() {
	readSome := func(w http.ResponseWriter, r *http.Request) {
		_, _ = r.Body.Read(make([]byte, 3))
		refuse(w, r)
	}
	s.requireAnsweredThenClosed(readSome, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc")
}

// TestARequestWhoseLargeAnswerGoesOutBeforeTheHandlerReturnsIsAnsweredAfterTheWait: an answer larger than net/http's
// 4 KiB buffer is sent while the handler runs, and net/http would read the rest of the body then, before the deadline
// is set.
func (s *SlowClientSuite) TestARequestWhoseLargeAnswerGoesOutBeforeTheHandlerReturnsIsAnsweredAfterTheWait() {
	refuseAtLength := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, strings.Repeat("x", 64<<10))
	}
	s.requireAnsweredThenClosed(refuseAtLength, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc")
}

// TestARefusedRequestWithABodyTooLongToReadIsClosedAtOnceAsOnBase is the control, the values of base 477f66396: a body
// longer than the 256 KiB net/http would read (maxPostHandlerReadBytes) is not read at all, and the answer says the
// connection closes.
func (s *SlowClientSuite) TestARefusedRequestWithABodyTooLongToReadIsClosedAtOnceAsOnBase() {
	conn, answers := s.serveBodies(refuse)

	_, err := io.WriteString(conn, fmt.Sprintf("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\nabc", 256<<10+1))
	s.Require().NoError(err)

	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusUnauthorized, response.StatusCode)
	s.True(response.Close)
}

// TestARefusedRequestWhoseBodyArrivesKeepsItsConnectionAsOnBase is the control, the values of base 477f66396: the body
// is thrown away, and the connection serves the next request.
func (s *SlowClientSuite) TestARefusedRequestWhoseBodyArrivesKeepsItsConnectionAsOnBase() {
	conn, answers := s.serveBodies(refuse)
	const request = "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nabc"

	for range 2 {
		_, err := io.WriteString(conn, request)
		s.Require().NoError(err)
		response, err := http.ReadResponse(answers, nil)
		s.Require().NoError(err)
		s.Equal(http.StatusUnauthorized, response.StatusCode)
		s.False(response.Close)
	}
}

// TestAnUploadThatLastsLongerThanTheWaitIsReadWholeAsOnBase is the control, the values of base 477f66396: the handler
// reads a body that arrives in five parts over more than twice the wait, and answers with its length.
func (s *SlowClientSuite) TestAnUploadThatLastsLongerThanTheWaitIsReadWholeAsOnBase() {
	conn, answers := s.serveBodies(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = fmt.Fprint(w, len(body))
	})

	_, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 15\r\n\r\n")
	s.Require().NoError(err)
	for range 5 {
		time.Sleep(wait / 2)
		_, err = io.WriteString(conn, "abc")
		s.Require().NoError(err)
	}

	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	s.Require().NoError(err)
	s.Equal("15", string(body))
}

// gatedListener holds every write of the connections it accepts while the gate it was given is shut.
type gatedListener struct {
	net.Listener
	gate *atomic.Pointer[chan struct{}]
}

func (l gatedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return gatedConn{Conn: conn, gate: l.gate}, nil
}

type gatedConn struct {
	net.Conn
	gate *atomic.Pointer[chan struct{}]
}

func (c gatedConn) Write(p []byte) (int, error) {
	if shut := c.gate.Load(); shut != nil {
		<-*shut
	}
	return c.Conn.Write(p)
}

// TestAHandlerThatReadItsBodyWhoseAnswerLeavesAfterTheWaitLeavesTheNextRequestAlive: the handler reads its body to the
// end and its answer goes out later than wait, so a read deadline set after it returned would time out net/http's
// background read of the connection and cancel the context of the next request on it.
func (s *SlowClientSuite) TestAHandlerThatReadItsBodyWhoseAnswerLeavesAfterTheWaitLeavesTheNextRequestAlive() {
	var gate atomic.Pointer[chan struct{}]
	shut := make(chan struct{})
	server := httptest.NewUnstartedServer(UnreadBodies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/second" {
			if r.Context().Err() != nil {
				w.WriteHeader(http.StatusInternalServerError)
			}
			return
		}
		_, err := io.ReadAll(r.Body)
		s.NoError(err)
		gate.Store(&shut)
		_, _ = io.WriteString(w, "ok")
	}), wait))
	server.Listener = gatedListener{Listener: server.Listener, gate: &gate}
	server.Start()
	s.T().Cleanup(server.Close)
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = conn.Close() })
	s.Require().NoError(conn.SetDeadline(time.Now().Add(10 * time.Second)))
	answers := bufio.NewReader(conn)

	_, err = io.WriteString(conn, "POST /first HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nabc")
	s.Require().NoError(err)
	time.Sleep(3 * wait)
	close(shut)
	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, response.StatusCode)
	_, err = io.Copy(io.Discard, response.Body)
	s.Require().NoError(err)
	gate.Store(nil)

	_, err = io.WriteString(conn, "GET /second HTTP/1.1\r\nHost: x\r\n\r\n")
	s.Require().NoError(err)
	response, err = http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, response.StatusCode, "the request on the kept connection started with a cancelled context")
}

// TestARefusedRequestWithABodyOfExactlyTheLimitKeepsItsConnectionAsOnBase is the control, the values of base 477f66396:
// net/http reads a body of 256 KiB, as long as it does not announce more, and keeps the connection.
func (s *SlowClientSuite) TestARefusedRequestWithABodyOfExactlyTheLimitKeepsItsConnectionAsOnBase() {
	conn, answers := s.serveBodies(refuse)
	body := strings.Repeat("x", 256<<10)
	sent := make(chan error, 1)

	_, err := io.WriteString(conn, fmt.Sprintf("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n", len(body)))
	s.Require().NoError(err)
	go func() {
		_, err := io.WriteString(conn, body)
		sent <- err
	}()

	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusUnauthorized, response.StatusCode)
	s.False(response.Close)
	s.Require().NoError(<-sent)
}

// TestAConnectionHijackedByARequestWithoutABodyOutlivesTheWait: a WebSocket handler may hand its connection to a
// goroutine and return, and the connection must then get no read deadline.
func (s *SlowClientSuite) TestAConnectionHijackedByARequestWithoutABodyOutlivesTheWait() {
	echoed := make(chan error, 1)
	conn, answers := s.serveBodies(func(w http.ResponseWriter, _ *http.Request) {
		hijacked, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			echoed <- err
			return
		}
		go func() {
			defer hijacked.Close() //nolint:errcheck // the socket is done
			_, err := io.WriteString(hijacked, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: echo\r\nConnection: Upgrade\r\n\r\n")
			if err == nil {
				line := make([]byte, 5)
				_, err = io.ReadFull(hijacked, line)
				if err == nil {
					_, err = hijacked.Write(line)
				}
			}
			echoed <- err
		}()
	})
	_, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\nUpgrade: echo\r\nConnection: Upgrade\r\n\r\n")
	s.Require().NoError(err)
	response, err := http.ReadResponse(answers, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusSwitchingProtocols, response.StatusCode)

	time.Sleep(3 * wait)
	_, err = io.WriteString(conn, "hello")
	s.Require().NoError(err)

	s.Require().NoError(<-echoed)
	echo, err := io.ReadAll(answers)
	s.Require().NoError(err)
	s.Equal("hello", strings.TrimSpace(string(echo)))
}
