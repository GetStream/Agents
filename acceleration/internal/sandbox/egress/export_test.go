package egress

import "net"

// ServeTunnel is tunnel, for tests that serve a tunnel over a conn of their own (net.Pipe, whose writes wait for a read).
func (p *Proxy) ServeTunnel(conn net.Conn, credential, host, label string) {
	p.tunnel(conn, tunnel{credential: credential, owner: credential, host: host, label: label})
}

// KeptBodies is how many bytes of the kept-body budget the proxy has taken now, for tests that wait until a request
// holds its share.
func (p *Proxy) KeptBodies() int64 { return p.bodies.taken() }

// OpenTunnels is how many tunnels the proxy holds open now, for tests that wait for their tunnels
// to finish before another test reuses the same suite worker.
func (p *Proxy) OpenTunnels() int {
	p.tunnels.mu.Lock()
	defer p.tunnels.mu.Unlock()
	total := 0
	for _, n := range p.tunnels.open {
		total += n
	}
	return total
}
