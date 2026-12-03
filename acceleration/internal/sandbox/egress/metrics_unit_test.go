package egress

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/suite"
)

// UpstreamSecondsSuite runs `timed` with Go's own transport, whose connection is a net.Pipe to a host that waits as a
// test says, on the fake clock: the seconds it observes are exact, and a wait on the sandbox's body is told from one on
// the host.
type UpstreamSecondsSuite struct {
	suite.Suite
	// label is the host label of this test's series, one no other test uses.
	label string
}

func TestUpstreamSecondsSuite(t *testing.T) {
	suite.Run(t, new(UpstreamSecondsSuite))
}

func (s *UpstreamSecondsSuite) SetupTest() {
	s.label = rand.Text() + ".github.test"
}

// sum is the seconds the series of this test's label has observed.
func (s *UpstreamSecondsSuite) sum() float64 {
	var metric dto.Metric
	s.Require().NoError(upstreamSeconds.WithLabelValues(s.label).(interface{ Write(*dto.Metric) error }).Write(&metric))
	return metric.GetHistogram().GetSampleSum()
}

// host is how a fake host behaves: it takes dial to accept a connection, reads the request's body to its end unless
// early, and answers answer after that.
type host struct {
	dial, answer time.Duration
	early        bool
	// seen, when set, gets how the request's length reached the host.
	seen *string
}

// transport is Go's transport, dialing a fake host that behaves as h says.
func (h host) transport() *http.Transport {
	return &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		time.Sleep(h.dial)
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			reader := bufio.NewReader(server)
			for {
				request, err := http.ReadRequest(reader)
				if err != nil {
					return
				}
				if h.seen != nil {
					*h.seen = fmt.Sprint(request.ContentLength, request.TransferEncoding)
				}
				if !h.early {
					if _, err := io.Copy(io.Discard, request.Body); err != nil {
						return
					}
				}
				time.Sleep(h.answer)
				if _, err := io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n"); err != nil {
					return
				}
			}
		}()
		return client, nil
	}}
}

// body makes a request's body inside the bubble, since a pipe made outside it holds the fake clock still, and the func
// that feeds it, which runs in a goroutine of its own that the test waits for: a bubble ends only when none is left.
type body func() (io.Reader, func())

// feeding runs feed in a goroutine of its own, and returns the func that waits for it to end.
func feeding(feed func()) (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		feed()
	}()
	return func() { <-done }
}

// endingLate is a body whose pieces come at once, and whose end, or its failure, comes after tail with no byte before it.
func endingLate(pieces int, tail time.Duration, failure error) body {
	return func() (io.Reader, func()) {
		reader, writer := io.Pipe()
		return reader, func() {
			for range pieces {
				_, _ = writer.Write([]byte("0032want "))
			}
			time.Sleep(tail)
			_ = writer.CloseWithError(failure)
		}
	}
}

// uploading is a body that the sandbox sends in len(gaps) pieces, each after its gap, then ends or, with failure,
// fails.
func uploading(gaps []time.Duration, failure error) body {
	return func() (io.Reader, func()) {
		reader, writer := io.Pipe()
		return reader, func() {
			for _, gap := range gaps {
				time.Sleep(gap)
				_, _ = writer.Write([]byte("0032want "))
			}
			_ = writer.CloseWithError(failure)
		}
	}
}

// observed runs one request of the host h with body (nil for none) and returns the seconds `timed` observed for it
// and the error the round trip gave. It runs on the fake clock.
func (s *UpstreamSecondsSuite) observed(h host, upload body) (seconds float64, err error) {
	synctest.Test(s.T(), func(t *testing.T) {
		transport := h.transport()
		defer transport.CloseIdleConnections()
		var reader io.Reader
		if upload != nil {
			var feed func()
			reader, feed = upload()
			defer feeding(feed)()
		}
		request, err2 := http.NewRequest(http.MethodPost, "http://"+s.label+"/upload", reader)
		s.Require().NoError(err2)
		response, err2 := timed{next: transport, host: s.label}.RoundTrip(request)
		err = err2
		if response != nil {
			_ = response.Body.Close()
		}
		seconds = s.sum()
	})
	return seconds, err
}

// TestASlowUploadIsNotTheHostsTime: a sandbox that sends its body in three pieces, ten seconds apart, to a host that
// answers two seconds after the body's end, is timed two seconds. On the base the three gaps were counted too.
func (s *UpstreamSecondsSuite) TestASlowUploadIsNotTheHostsTime() {
	upload := uploading([]time.Duration{10 * time.Second, 10 * time.Second, 10 * time.Second}, nil)

	seconds, err := s.observed(host{answer: 2 * time.Second}, upload)

	s.Require().NoError(err)
	s.Equal(2.0, seconds)
}

// TestABodyWhoseEndComesLateIsNotTheHostsTime: a body that sends its piece at once and ends ten seconds later, as a
// chunked body does when its last chunk is late, is timed the two seconds the host took after the end.
func (s *UpstreamSecondsSuite) TestABodyWhoseEndComesLateIsNotTheHostsTime() {
	seconds, err := s.observed(host{answer: 2 * time.Second}, endingLate(1, 10*time.Second, nil))

	s.Require().NoError(err)
	s.Equal(2.0, seconds)
}

// TestABodyThatStoppedArrivingIsNotTheHostsTime: a body that fails after 60 seconds with no byte at all, as the proxy's
// body timeout cuts one off, ends the round trip with that error and is timed nothing.
func (s *UpstreamSecondsSuite) TestABodyThatStoppedArrivingIsNotTheHostsTime() {
	seconds, err := s.observed(host{answer: 2 * time.Second}, endingLate(0, 60*time.Second, errBodyStalled))

	s.Require().ErrorIs(err, errBodyStalled)
	s.Zero(seconds)
}

// TestAnAnswerBeforeTheBodysEndIsTimedWithoutTheReadInFlight: a host that answers three seconds in, while the transport
// still waits for the sandbox's first byte, is timed nothing: the wait for that byte is not the host's, though the
// read has not returned yet.
func (s *UpstreamSecondsSuite) TestAnAnswerBeforeTheBodysEndIsTimedWithoutTheReadInFlight() {
	upload := uploading([]time.Duration{time.Minute}, nil)

	seconds, err := s.observed(host{answer: 3 * time.Second, early: true}, upload)

	s.Require().NoError(err)
	s.Zero(seconds)
}

// TestTheHostsTimeBeforeAndAroundAStreamedBodyStaysIn: the host's dial, which comes before the body is read, and its
// answer after it are timed whole when the body streams from the sandbox with no wait: three seconds, as on the base
// (probe of this test on 698f88fd0).
func (s *UpstreamSecondsSuite) TestTheHostsTimeBeforeAndAroundAStreamedBodyStaysIn() {
	seconds, err := s.observed(host{dial: time.Second, answer: 2 * time.Second}, uploading([]time.Duration{0}, nil))

	s.Require().NoError(err)
	s.Equal(3.0, seconds)
}

// TestTheHostsTimeBeforeAndAroundABodyHeldInMemoryStaysIn is the same for a body held in memory: three seconds, as on
// the base.
func (s *UpstreamSecondsSuite) TestTheHostsTimeBeforeAndAroundABodyHeldInMemoryStaysIn() {
	seconds, err := s.observed(host{dial: time.Second, answer: 2 * time.Second}, func() (io.Reader, func()) {
		return strings.NewReader("0032want "), func() {}
	})

	s.Require().NoError(err)
	s.Equal(3.0, seconds)
}

// TestARequestWithNoBodyIsTimedWhole is the control of a request that has no body, a GET: it is timed whole, three
// seconds, as on the base (probe of this test on 698f88fd0).
func (s *UpstreamSecondsSuite) TestARequestWithNoBodyIsTimedWhole() {
	seconds, err := s.observed(host{dial: time.Second, answer: 2 * time.Second}, nil)

	s.Require().NoError(err)
	s.Equal(3.0, seconds)
}

// TestTheRequestAndItsBodyAreTheCallersStill: the caller's request keeps its own body after the round trip, which
// closes it, since a round tripper must not change the request it is given and must close its body.
func (s *UpstreamSecondsSuite) TestTheRequestAndItsBodyAreTheCallersStill() {
	synctest.Test(s.T(), func(t *testing.T) {
		transport := host{}.transport()
		defer transport.CloseIdleConnections()
		body := &closed{Reader: strings.NewReader("0032want ")}
		request, err := http.NewRequest(http.MethodPost, "http://"+s.label+"/upload", body)
		s.Require().NoError(err)

		response, err := timed{next: transport, host: s.label}.RoundTrip(request)

		s.Require().NoError(err)
		_ = response.Body.Close()
		s.Same(body, request.Body)
		s.True(body.closed, "the transport closed the caller's body")
	})
}

// closed is a body that says whether it was closed.
type closed struct {
	io.Reader
	closed bool
}

func (c *closed) Close() error {
	c.closed = true
	return nil
}

// TestAFailureThatComesBeforeTheBodyIsTimedWhole: a host that cannot be dialed fails the request after the time
// the dial took, which is the host's, whatever the sandbox's body would have taken.
func (s *UpstreamSecondsSuite) TestAFailureThatComesBeforeTheBodyIsTimedWhole() {
	failing := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		time.Sleep(5 * time.Second)
		return nil, errors.New("no route")
	}}
	synctest.Test(s.T(), func(t *testing.T) {
		reader, feed := uploading([]time.Duration{time.Minute}, nil)()
		defer feeding(feed)()
		request, err := http.NewRequest(http.MethodPost, "http://"+s.label+"/upload", reader)
		s.Require().NoError(err)

		_, err = timed{next: failing, host: s.label}.RoundTrip(request)

		s.Require().Error(err)
		s.Equal(5.0, s.sum())
	})
}

// TestARequestWithNoBodyReachesTheHostWithoutOne: a POST whose body is http.NoBody, which is what a round tripper
// gets for a request of length zero, reaches the host with a length of zero and no chunking, as on the base (probe of
// this test on 698f88fd0), and is timed whole.
func (s *UpstreamSecondsSuite) TestARequestWithNoBodyReachesTheHostWithoutOne() {
	var seen string
	synctest.Test(s.T(), func(t *testing.T) {
		h := host{answer: 2 * time.Second, seen: &seen}
		transport := h.transport()
		defer transport.CloseIdleConnections()
		request, err := http.NewRequest(http.MethodPost, "http://"+s.label+"/upload", http.NoBody)
		s.Require().NoError(err)

		response, err := timed{next: transport, host: s.label}.RoundTrip(request)

		s.Require().NoError(err)
		_ = response.Body.Close()
		s.Equal(2.0, s.sum())
	})
	s.Equal("0 []", seen)
}

// writeCounted is a connection that counts its writes.
type writeCounted struct {
	net.Conn
	writes *atomic.Int32
}

func (c writeCounted) Write(p []byte) (int, error) {
	c.writes.Add(1)
	return c.Conn.Write(p)
}

// TestABodyHeldInMemoryReachesTheHostInOneWrite: a body held in memory, such as the BigQuery dry run's, goes out with
// its headers in one write, as on the base. net/http does that only for a body type it recognises, so a wrapped body
// would send the headers on their own first.
func (s *UpstreamSecondsSuite) TestABodyHeldInMemoryReachesTheHostInOneWrite() {
	var writes atomic.Int32
	synctest.Test(s.T(), func(t *testing.T) {
		dial := host{}.transport().DialContext
		transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dial(ctx, network, address)
			return writeCounted{Conn: conn, writes: &writes}, err
		}}
		defer transport.CloseIdleConnections()
		request, err := http.NewRequest(http.MethodPost, "http://"+s.label+"/q", bytes.NewReader([]byte(`{"query":"SELECT 1","dryRun":true}`)))
		s.Require().NoError(err)

		response, err := timed{next: transport, host: s.label}.RoundTrip(request)

		s.Require().NoError(err)
		_ = response.Body.Close()
	})
	s.Equal(int32(1), writes.Load())
}

// TestTwoReadsAtOnceAddUpTheirOwnWaits: two reads of one body that overlap, which Go's transport does not do, add up
// the wait of each from its own start, twenty and ten milliseconds, not a wait counted from the zero time.
func (s *UpstreamSecondsSuite) TestTwoReadsAtOnceAddUpTheirOwnWaits() {
	synctest.Test(s.T(), func(t *testing.T) {
		gate := make(chan struct{})
		body := &waitedBody{ReadCloser: io.NopCloser(readerFunc(func([]byte) (int, error) {
			<-gate
			return 0, io.EOF
		}))}
		first := feeding(func() { _, _ = body.Read(nil) })
		time.Sleep(10 * time.Millisecond)
		second := feeding(func() { _, _ = body.Read(nil) })
		time.Sleep(10 * time.Millisecond)

		close(gate)
		first()
		second()

		s.Equal(30*time.Millisecond, body.waited)
	})
}

// readerFunc is a reader made of a func.
type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }
