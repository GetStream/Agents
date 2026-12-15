// Package slowclient ends the HTTP connections of clients that stall: one that stops taking the bytes of its answers,
// and one that stops sending a request body its handler did not read.
package slowclient

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Listener gives each connection it accepts a send timeout. Each attempt to write gets timeout from its start. If an
// attempt reaches its deadline after the kernel took some of its bytes into the connection's send buffer, the next
// attempt gets a fresh timeout; if it took none, the write fails and the server closes the connection. So within one
// write, a client is cut between one and nearly two timeouts after the kernel last took bytes; a handler that pauses
// between writes delays the cut by its pause. How long an attempt waits is set mainly by the server's send queue, which
// drains as the client's ACKs arrive: Linux wakes a writer blocked on a full send buffer only once about a third of the
// queue has drained. An attempt that starts with space free takes bytes at once, so a client is cut only when an
// attempt starts on a full queue and gets nothing in. A client that stops reading is cut, and one that keeps reading
// but frees less than about a third of the server's send buffer per timeout can be cut. That threshold is an estimate
// that depends on how large the send buffer has grown. On loopback it grows to about 4 MB, and a client reading 3.2
// MB/s left writes waiting 450-500 ms, which puts the risk near 25 KB/s at 60 s. On a real network the send buffer
// usually stays at tens to hundreds of KB, which by the same rule puts it around 0.1-5 KB/s (not measured), except for
// a client that read fast first and slowed down later, which keeps the larger buffer. See sendTimeout in cmd/router. A
// connection with nothing to write, such as an SSE stream between events or an idle WebSocket, is never cut. The timer
// keeps running after a handler hijacks the connection.
func Listener(listener net.Listener, timeout time.Duration) net.Listener {
	return timedListener{Listener: listener, timeout: timeout}
}

type timedListener struct {
	net.Listener
	timeout time.Duration
}

func (l timedListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &sendTimeout{Conn: conn, timeout: l.timeout}, nil
}

// sendTimeout wraps a connection so that a write fails once an attempt has waited timeout with no byte taken. An
// attempt blocked on a full send queue sees progress only when the kernel wakes it, once about a third of the queue has
// drained, so a client can be cut even while it reads (see Listener).
type sendTimeout struct {
	net.Conn
	timeout time.Duration
	mu      sync.Mutex
	// set is the write deadline the server or a handler gave the connection, such as a WebSocket's per-message one;
	// zero is none. A write waits for the earlier of it and timeout from now.
	set time.Time
}

func (c *sendTimeout) Write(p []byte) (int, error) {
	written := 0
	for {
		c.mu.Lock()
		deadline := time.Now().Add(c.timeout)
		if !c.set.IsZero() && c.set.Before(deadline) {
			deadline = c.set
		}
		_ = c.Conn.SetWriteDeadline(deadline)
		c.mu.Unlock()
		n, err := c.Conn.Write(p[written:])
		written += n
		// The client took some bytes before the deadline, so the rest of the write gets a fresh timeout. If the
		// deadline that passed was one set on the connection, the next attempt fails at once.
		if n > 0 && errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		return written, err
	}
}

func (c *sendTimeout) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.set = t
	return c.Conn.SetWriteDeadline(t)
}

func (c *sendTimeout) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.set = t
	return c.Conn.SetDeadline(t)
}

// CloseWrite half-closes the connection under it, when it can. net/http half-closes a connection it closes after an
// answer, so the client reads the answer before the close resets the connection (net/http, closeWriteAndWait).
func (c *sendTimeout) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

// UnreadBodies limits how long the server waits for the rest of a request body that its handler did not read, such as
// the body of a request it refused. net/http reads up to 256 KiB of that body so the connection can serve the next
// request, and nothing limits how long that read waits. Once the handler returns, UnreadBodies sets a read deadline of
// wait on the connection. A body that stops arriving then holds the connection for wait at most: the answer goes out
// and the connection is closed. A body that arrives within wait is read and thrown away, and the connection is kept.
// When the handler read the body to the end, UnreadBodies sets no deadline, since net/http is then watching the
// connection for the client going away, and a read deadline there would cancel the connection's context and every
// later request on it.
func UnreadBodies(next http.Handler, wait time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}
		controller := http.NewResponseController(w)
		// net/http normally reads the rest of the body when the first bytes of the answer go out, which for an answer
		// larger than its 4 KiB buffer is before the handler returns. Full duplex moves that read to after the handler
		// returns, where the deadline below applies. We turn it on only for a body of at most 256 KiB, since net/http
		// closes the connection without reading a longer one.
		if r.ContentLength <= maxUnreadBody {
			_ = controller.EnableFullDuplex()
		}
		body := &endWatcher{ReadCloser: r.Body}
		r.Body = body
		next.ServeHTTP(w, r)
		if !body.ended.Load() {
			_ = controller.SetReadDeadline(time.Now().Add(wait))
		}
	})
}

// maxUnreadBody is the most net/http reads of a body its handler left unread (maxPostHandlerReadBytes in
// net/http/server.go). It closes the connection rather than read a body that announces more.
const maxUnreadBody = 256 << 10

// endWatcher is a request body that records whether it was read to the end.
type endWatcher struct {
	io.ReadCloser
	ended atomic.Bool
}

func (b *endWatcher) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if errors.Is(err, io.EOF) {
		b.ended.Store(true)
	}
	return n, err
}
