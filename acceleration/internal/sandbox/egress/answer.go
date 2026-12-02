package egress

import (
	"errors"
	"net"
	"os"
	"sync"
	"time"
)

// sendDeadline is the sandbox's end of a grant's tunnel. Each write to it waits at most timeout for the sandbox to
// take its bytes, so a sandbox that stops reading an answer cannot hold the tunnel, the request's kept body and its
// budget share for as long as it keeps the connection open. A write past the deadline fails, and TLS then fails every
// later write (crypto/tls, Conn.SetWriteDeadline), so the server closes the tunnel and cancels the request to the host
// (net/http, checkConnErrorWriter).
type sendDeadline struct {
	net.Conn
	timeout time.Duration
	// stalled runs once, when a write fails at this deadline.
	stalled func()
	once    sync.Once
	mu      sync.Mutex
	// set is the write deadline the server gave the connection, such as the handshake's; zero is none. A write waits
	// for the earlier of it and timeout from now.
	set time.Time
}

func (c *sendDeadline) Write(p []byte) (int, error) {
	c.mu.Lock()
	deadline, own := time.Now().Add(c.timeout), true
	if !c.set.IsZero() && c.set.Before(deadline) {
		deadline, own = c.set, false
	}
	_ = c.Conn.SetWriteDeadline(deadline)
	c.mu.Unlock()
	n, err := c.Conn.Write(p)
	if own && errors.Is(err, os.ErrDeadlineExceeded) {
		c.once.Do(c.stalled)
	}
	return n, err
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
