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

// Listener gives each connection it accepts a send timeout. A write fails once it has waited timeout and the client
// took none of its bytes, and the server then closes the connection. The clock restarts each time the client takes
// some bytes, so a client that keeps reading gets the whole answer unless it frees buffer space less often than once
// per timeout: a client that stops reading for that long is cut, and so is one slow enough that its buffer opens only
// in large steps (about 6-10 KB/s at 60 s on Linux with a 6 MB receive buffer, see sendTimeout in cmd/router). A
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

// sendTimeout wraps a connection so that a write fails once it has waited timeout with no byte taken. A client that
// frees buffer space only in large steps (a TLS client, some TCP stacks) can be cut early even while it reads, since a
// write sees progress only when space opens.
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
