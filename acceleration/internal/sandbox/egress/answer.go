package egress

import (
	"crypto/tls"
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

// sendDeadline limits how long a write to the sandbox may wait for the sandbox to take its bytes, so a sandbox that
// stops reading cannot hold its tunnel open, and with it the request to the host. A write waits at most timeout for
// the sandbox to take some of its bytes, and another timeout each time it does. A write that waits a whole timeout
// with no byte taken fails. A reader that frees space only in large steps (a TLS client, some TCP stacks) can be cut
// sooner, even while it reads, since the write sees progress only when space opens.
// After a failed write TLS fails every later write (crypto/tls, Conn.SetWriteDeadline), so the server closes the tunnel
// and cancels the request to the host (net/http, checkConnErrorWriter).
type sendDeadline struct {
	net.Conn
	timeout time.Duration
	// stalled is called once, the first time a write fails because it waited a whole timeout with no byte taken.
	stalled func()
	once    sync.Once
	mu      sync.Mutex
	// set is the write deadline the server gave the connection, such as the handshake's; zero is none. A write waits
	// for the earlier of it and timeout from now.
	set time.Time
	// off is whether the deadline was switched off (untime): Write then sets none, so the connection keeps the last
	// write deadline it was given until a tunnel sets its own through SetWriteDeadline or SetDeadline. No path writes
	// to it in between.
	off bool
}

func (c *sendDeadline) Write(p []byte) (int, error) {
	written := 0
	for {
		c.mu.Lock()
		if c.off {
			c.mu.Unlock()
			n, err := c.Conn.Write(p[written:])
			return written + n, err
		}
		deadline, own := time.Now().Add(c.timeout), true
		if !c.set.IsZero() && c.set.Before(deadline) {
			deadline, own = c.set, false
		}
		_ = c.Conn.SetWriteDeadline(deadline)
		c.mu.Unlock()
		n, err := c.Conn.Write(p[written:])
		written += n
		if own && n > 0 && errors.Is(err, os.ErrDeadlineExceeded) {
			continue
		}
		if own && errors.Is(err, os.ErrDeadlineExceeded) {
			c.once.Do(c.stalled)
		}
		return written, err
	}
}

func (c *sendDeadline) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.set = t
	return c.Conn.SetWriteDeadline(t)
}

func (c *sendDeadline) SetDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.set = t
	return c.Conn.SetDeadline(t)
}

// CloseWrite half-closes the connection under it, when it can: net/http half-closes a connection it closes after an
// answer, so the client reads the answer before the close resets the connection (net/http, closeWriteAndWait).
func (c *sendDeadline) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

// NetConn is the connection under the deadline, as tls.Conn's NetConn is.
func (c *sendDeadline) NetConn() net.Conn {
	return c.Conn
}

// Listener gives each connection listener accepts the send timeout: a write to the sandbox fails once it has waited
// that long with no byte taken, as in a grant's tunnel (sendDeadline). The router's listener writes refusals, and the
// "200 Connection established" of a tunnel, so a client that does not read them does not hold its connection. The
// deadline sits below TLS, so it also times what TLS writes on its own, such as its answer to a key update. A blind
// tunnel (an allowed domain) switches it off once its 200 is written, and keeps only its own limits. A grant's tunnel
// leaves it on: its own TLS runs over the connection, and the listener's TLS under it still writes on its own.
func (p *Proxy) Listener(listener net.Listener) net.Listener {
	return timedListener{Listener: listener, timeout: p.sendTimeout}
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
	return &sendDeadline{Conn: conn, timeout: l.timeout, stalled: func() {}}, nil
}

// untime switches off the send timeout Listener gave conn, a connection the server handed over for a blind tunnel, over
// TLS or not. A connection Listener did not accept is left as it is. The tunnel sets the deadline its writes get from
// then on (idleTunnel.touch).
func untime(conn net.Conn) {
	if secure, ok := conn.(*tls.Conn); ok {
		conn = secure.NetConn()
	}
	if timed, ok := conn.(*sendDeadline); ok {
		timed.mu.Lock()
		timed.off = true
		timed.mu.Unlock()
	}
}
