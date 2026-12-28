package egress

import (
	"bytes"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type SendDeadlineSuite struct {
	suite.Suite
	sandbox net.Conn
	conn    *sendDeadline
	stalls  int
}

func TestSendDeadlineSuite(t *testing.T) {
	suite.Run(t, new(SendDeadlineSuite))
}

// SetupTest makes a tunnel end whose writes wait 200 ms at most, over a net.Pipe, which holds no byte: a write waits
// until the sandbox's end reads it.
func (s *SendDeadlineSuite) SetupTest() {
	server, sandbox := net.Pipe()
	s.sandbox, s.stalls = sandbox, 0
	s.conn = &sendDeadline{Conn: server, timeout: 200 * time.Millisecond, stalled: func() { s.stalls++ }}
	s.T().Cleanup(func() { _ = server.Close(); _ = sandbox.Close() })
}

// write is how long a write of one byte the sandbox never reads waits, and its error.
func (s *SendDeadlineSuite) write() (time.Duration, error) {
	started := time.Now()
	_, err := s.conn.Write([]byte("x"))
	return time.Since(started), err
}

// TestAWriteTheSandboxDoesNotTakeFailsAtTheTimeout: a write the sandbox never reads fails once it has waited the
// timeout, and the stall is reported once, however many writes fail after it.
func (s *SendDeadlineSuite) TestAWriteTheSandboxDoesNotTakeFailsAtTheTimeout() {
	waited, err := s.write()
	s.ErrorIs(err, os.ErrDeadlineExceeded)
	s.GreaterOrEqual(waited, 200*time.Millisecond)
	s.Less(waited, 2*time.Second)

	_, err = s.write()
	s.ErrorIs(err, os.ErrDeadlineExceeded)
	s.Equal(1, s.stalls)
}

// TestASandboxThatKeepsReadingIsNeverCut: each write gets the timeout anew, so a sandbox that reads a byte every
// 100 ms takes ten of them, five times the timeout in all.
func (s *SendDeadlineSuite) TestASandboxThatKeepsReadingIsNeverCut() {
	go func() {
		one := make([]byte, 1)
		for i := 0; i < 10; i++ {
			time.Sleep(100 * time.Millisecond)
			if _, err := io.ReadFull(s.sandbox, one); err != nil {
				return
			}
		}
	}()
	started := time.Now()
	for i := 0; i < 10; i++ {
		_, err := s.conn.Write([]byte("x"))
		s.Require().NoError(err, "write %d", i)
	}
	s.GreaterOrEqual(time.Since(started), 5*200*time.Millisecond)
	s.Zero(s.stalls)
}

// TestASandboxThatTakesOneLongWriteSlowlyButSteadilyGetsIt: a single write longer than the sandbox reads within one
// timeout goes through when the sandbox keeps reading, 256 bytes every 50 ms, since each byte it takes is progress.
// TLS writes a record of up to 16 KiB in one write, so a sandbox that reads below a record per timeout needs this.
func (s *SendDeadlineSuite) TestASandboxThatTakesOneLongWriteSlowlyButSteadilyGetsIt() {
	sent := make([]byte, 4<<10)
	for i := range sent {
		sent[i] = byte(i % 251)
	}
	sandbox, read := s.sandbox, make(chan struct{})
	var got []byte
	go func() {
		defer close(read)
		piece := make([]byte, 256)
		for i := 0; i < 16; i++ {
			time.Sleep(50 * time.Millisecond)
			if _, err := io.ReadFull(sandbox, piece); err != nil {
				return
			}
			got = append(got, piece...)
		}
	}()

	n, err := s.conn.Write(sent)
	_ = s.conn.Close()
	<-read

	s.NoError(err)
	s.Equal(len(sent), n)
	s.True(bytes.Equal(sent, got), "the sandbox must read the bytes in the order sent, each once")
	s.Zero(s.stalls)
}

// TestAnEarlierDeadlineTheServerSetIsKept: a write deadline the server sets that comes before the timeout, such as
// the handshake's, still ends the write, and it is not reported as the sandbox's stall.
func (s *SendDeadlineSuite) TestAnEarlierDeadlineTheServerSetIsKept() {
	for _, deadline := range []string{"write", "both"} {
		s.SetupTest()
		s.conn.timeout = 10 * time.Second
		set := s.conn.SetWriteDeadline
		if deadline == "both" {
			set = s.conn.SetDeadline
		}
		s.Require().NoError(set(time.Now().Add(50 * time.Millisecond)))

		waited, err := s.write()

		s.ErrorIs(err, os.ErrDeadlineExceeded)
		s.Less(waited, 2*time.Second)
		s.Zero(s.stalls)
	}
}

// TestALaterDeadlineTheServerSetDoesNotLengthenTheWait: a write deadline later than the timeout, or one the server
// cleared, leaves the write the timeout.
func (s *SendDeadlineSuite) TestALaterDeadlineTheServerSetDoesNotLengthenTheWait() {
	for _, deadline := range []time.Time{time.Now().Add(time.Minute), {}} {
		s.SetupTest()
		s.Require().NoError(s.conn.SetWriteDeadline(deadline))

		waited, err := s.write()

		s.ErrorIs(err, os.ErrDeadlineExceeded)
		s.Less(waited, 2*time.Second)
		s.Equal(1, s.stalls)
	}
}

// TestADeadlineTheServerSetsReachesTheConnection: a deadline the server sets during a write ends that write, as
// crypto/tls's Close does to send its close_notify, and one set on both directions also times reads, as the
// handshake's does.
func (s *SendDeadlineSuite) TestADeadlineTheServerSetsReachesTheConnection() {
	s.conn.timeout = 10 * time.Second
	failed := make(chan error, 1)
	go func() {
		_, err := s.conn.Write([]byte("x"))
		failed <- err
	}()
	time.Sleep(50 * time.Millisecond)
	s.Require().NoError(s.conn.SetWriteDeadline(time.Now()))
	select {
	case err := <-failed:
		s.ErrorIs(err, os.ErrDeadlineExceeded)
	case <-time.After(2 * time.Second):
		s.Fail("the write went on past the deadline the server set")
	}

	s.Require().NoError(s.conn.SetDeadline(time.Now().Add(50 * time.Millisecond)))
	_, err := s.conn.Read(make([]byte, 1))
	s.ErrorIs(err, os.ErrDeadlineExceeded)
}

// TestAWriteToAClosedTunnelIsNoStall: a write that fails because the sandbox closed its end is not reported as an
// answer it stopped reading.
func (s *SendDeadlineSuite) TestAWriteToAClosedTunnelIsNoStall() {
	s.Require().NoError(s.sandbox.Close())

	_, err := s.write()

	s.Error(err)
	s.Zero(s.stalls)
}
