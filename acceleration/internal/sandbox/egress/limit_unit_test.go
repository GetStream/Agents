package egress

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/suite"
)

type SandboxTunnelsSuite struct {
	suite.Suite
}

func TestSandboxTunnelsSuite(t *testing.T) {
	suite.Run(t, new(SandboxTunnelsSuite))
}

// TestASandboxWithNoTunnelOpenLeavesTheMap: a router serves sandboxes for as long as it runs, so a
// count of none is no entry, and the map holds the sandboxes with a tunnel open alone.
func (s *SandboxTunnelsSuite) TestASandboxWithNoTunnelOpenLeavesTheMap() {
	tunnels := sandboxTunnels{max: 2, open: map[string]int{}}
	s.Require().True(tunnels.hold("first"))
	s.Require().True(tunnels.hold("first"))
	s.Require().True(tunnels.hold("second"))

	tunnels.release("first")
	s.Equal(map[string]int{"first": 1, "second": 1}, tunnels.open)
	tunnels.release("first")
	s.Equal(map[string]int{"second": 1}, tunnels.open)
	tunnels.release("second")

	s.Empty(tunnels.open)
}

// TestConcurrentHoldsOfOneSandboxTakeItsLimitAlone: CONNECTs of one sandbox arrive at once; run
// with -race.
func (s *SandboxTunnelsSuite) TestConcurrentHoldsOfOneSandboxTakeItsLimitAlone() {
	tunnels := sandboxTunnels{max: 10, open: map[string]int{}}
	var held atomic.Int32
	var group sync.WaitGroup
	for range 50 {
		group.Go(func() {
			if tunnels.hold("sandbox") {
				held.Add(1)
			}
		})
	}
	group.Wait()

	s.Equal(int32(10), held.Load())
	s.Equal(map[string]int{"sandbox": 10}, tunnels.open)
}

// TestATunnelClosedTwiceGivesBackOnePlace: net/http and crypto/tls may close a tunnel's
// connection more than once; only its own place comes back.
func (s *SandboxTunnelsSuite) TestATunnelClosedTwiceGivesBackOnePlace() {
	tunnels := sandboxTunnels{max: 2, open: map[string]int{}}
	s.Require().True(tunnels.hold("sandbox"))
	s.Require().True(tunnels.hold("sandbox"))
	ours, theirs := net.Pipe()
	defer theirs.Close()
	conn := tunnels.held(ours, "sandbox")

	_ = conn.Close()
	_ = conn.Close()

	s.Equal(map[string]int{"sandbox": 1}, tunnels.open)
}

// placesAtClose is a connection that notes how many places its sandbox holds at the moment it closes.
type placesAtClose struct {
	net.Conn
	tunnels *sandboxTunnels
	owner   string
	held    int
}

func (c *placesAtClose) Close() error {
	c.tunnels.mu.Lock()
	c.held = c.tunnels.open[c.owner]
	c.tunnels.mu.Unlock()
	return c.Conn.Close()
}

// TestATunnelsPlaceIsBackBeforeItsPeerSeesTheClose: a sandbox that reads the close and connects again at once
// must find its place free, so the place comes back before the connection closes.
func (s *SandboxTunnelsSuite) TestATunnelsPlaceIsBackBeforeItsPeerSeesTheClose() {
	tunnels := sandboxTunnels{max: 1, open: map[string]int{}}
	s.Require().True(tunnels.hold("sandbox"))
	ours, theirs := net.Pipe()
	defer theirs.Close()
	underneath := &placesAtClose{Conn: ours, tunnels: &tunnels, owner: "sandbox"}

	s.Require().NoError(tunnels.held(underneath, "sandbox").Close())

	s.Equal(0, underneath.held, "places the sandbox held when the connection closed")
	s.Empty(tunnels.open)
}
