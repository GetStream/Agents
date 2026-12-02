package egress

import (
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
}

func (c *sendDeadline) Write(p []byte) (int, error) {
	written := 0
	for {
		c.mu.Lock()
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
