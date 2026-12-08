package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/rueidis"
	"github.com/stretchr/testify/suite"
)

type BusSuite struct {
	suite.Suite
}

func TestBusSuite(t *testing.T) {
	suite.Run(t, new(BusSuite))
}

// Defect (AI-4896): classic PUBLISH and SUBSCRIBE carry no hash slot, so rueidis picks a
// random cluster node per PUBLISH. On a cluster with a replica, messages published to the
// subscriber's node arrive immediately while messages published to the peer take an async
// cluster-bus hop, allowing later frames to overtake earlier ones.
//
// Sharded pub/sub (SPUBLISH/SSUBSCRIBE) hashes the channel name to a slot so both sides pin
// to the single primary node owning that slot and preserve FIFO order.
func (s *BusSuite) TestClusterPublishAndSubscribePinToTheSlotPrimaryInOrder() {
	cluster := newTestCluster(s.T())

	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress:  []string{cluster.primary.addr},
		DisableCache: true,
	})
	s.Require().NoError(err)
	s.T().Cleanup(client.Close)

	bus, err := New(Options{Redis: client, Prefix: "test-relay"})
	s.Require().NoError(err)

	const total = 200
	received := make(chan int, total)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stopped, err := bus.Subscribe(ctx, bus.EventChannel(), func(payload []byte) {
		var seq int
		if err := json.Unmarshal(payload, &seq); err == nil {
			received <- seq
		}
	})
	s.Require().NoError(err)
	defer func() {
		cancel()
		<-stopped
	}()

	for i := range total {
		s.Require().NoError(bus.Publish(ctx, bus.EventChannel(), i))
	}

	got := make([]int, 0, total)
	deadline := time.After(5 * time.Second)
	for len(got) < total {
		select {
		case seq := <-received:
			got = append(got, seq)
		case <-deadline:
			s.FailNowf("timed out waiting for relayed messages", "got %d of %d", len(got), total)
		}
	}

	// Every publish and subscription must have used sharded pub/sub on the slot's primary
	// node rather than hitting the replica via slotless PUBLISH/SUBSCRIBE.
	s.Equal(total, cluster.primary.spublishCount(), "all publishes must route via SPUBLISH to the slot primary")
	s.Zero(cluster.replica.spublishCount(), "no SPUBLISH should land on the replica")
	s.Zero(cluster.primary.publishCount(), "classic slotless PUBLISH must not be used")
	s.Zero(cluster.replica.publishCount(), "classic slotless PUBLISH must not be used")
	s.Equal(1, cluster.primary.ssubscribeCount(), "subscription must route via SSUBSCRIBE to the slot primary")
	s.Zero(cluster.replica.ssubscribeCount(), "no SSUBSCRIBE should land on the replica")
	s.Zero(cluster.primary.subscribeCount(), "classic slotless SUBSCRIBE must not be used")
	s.Zero(cluster.replica.subscribeCount(), "classic slotless SUBSCRIBE must not be used")

	for i, seq := range got {
		s.Require().Equal(i, seq, "message %d arrived out of order", i)
	}
}

// testCluster simulates a single-shard, two-node (primary + replica) RESP3 Redis/Valkey
// cluster — the same topology as multi-zone Memorystore for Valkey.
type testCluster struct {
	primary *testClusterNode
	replica *testClusterNode
}

func newTestCluster(t *testing.T) *testCluster {
	t.Helper()
	c := &testCluster{}
	c.primary = newTestClusterNode(t, c)
	c.replica = newTestClusterNode(t, c)
	c.primary.start()
	c.replica.start()
	return c
}

type testClusterNode struct {
	cluster  *testCluster
	listener net.Listener
	addr     string
	host     string
	port     int

	mu          sync.Mutex
	ssubs       map[string][]*respConn
	subs        map[string][]*respConn
	conns       map[*respConn]struct{}
	spublishes  int
	publishes   int
	ssubscribes int
	subscribes  int
}

type respConn struct {
	conn net.Conn
	mu   sync.Mutex
}

func (rc *respConn) write(data string) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	_, _ = io.WriteString(rc.conn, data)
}

func newTestClusterNode(t *testing.T, cluster *testCluster) *testClusterNode {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	node := &testClusterNode{
		cluster:  cluster,
		listener: ln,
		addr:     ln.Addr().String(),
		host:     tcpAddr.IP.String(),
		port:     tcpAddr.Port,
		ssubs:    map[string][]*respConn{},
		subs:     map[string][]*respConn{},
		conns:    map[*respConn]struct{}{},
	}
	t.Cleanup(func() {
		_ = ln.Close()
		node.mu.Lock()
		for rc := range node.conns {
			_ = rc.conn.Close()
		}
		node.mu.Unlock()
	})
	return node
}

func (n *testClusterNode) start() {
	go func() {
		for {
			conn, err := n.listener.Accept()
			if err != nil {
				return
			}
			rc := &respConn{conn: conn}
			n.mu.Lock()
			n.conns[rc] = struct{}{}
			n.mu.Unlock()
			go n.serve(rc)
		}
	}()
}

func (n *testClusterNode) spublishCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.spublishes
}

func (n *testClusterNode) publishCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.publishes
}

func (n *testClusterNode) ssubscribeCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ssubscribes
}

func (n *testClusterNode) subscribeCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.subscribes
}

func (n *testClusterNode) serve(rc *respConn) {
	defer func() {
		n.removeConn(rc)
		_ = rc.conn.Close()
	}()
	reader := bufio.NewReader(rc.conn)
	for {
		args, err := readRESPCommand(reader)
		if err != nil {
			return
		}
		if len(args) == 0 {
			continue
		}
		cmd := strings.ToUpper(args[0])
		switch cmd {
		case "HELLO":
			rc.write("%2\r\n+server\r\n+redis\r\n+proto\r\n:3\r\n")
		case "CLIENT":
			rc.write("+OK\r\n")
		case "PING":
			rc.write("+PONG\r\n")
		case "QUIT":
			rc.write("+OK\r\n")
			return
		case "CLUSTER":
			if len(args) >= 2 && strings.ToUpper(args[1]) == "SLOTS" {
				p := n.cluster.primary
				r := n.cluster.replica
				reply := fmt.Sprintf(
					"*1\r\n*4\r\n:0\r\n:16383\r\n*3\r\n$%d\r\n%s\r\n:%d\r\n$7\r\nprimary\r\n*3\r\n$%d\r\n%s\r\n:%d\r\n$7\r\nreplica\r\n",
					len(p.host), p.host, p.port,
					len(r.host), r.host, r.port,
				)
				rc.write(reply)
			} else {
				rc.write("+OK\r\n")
			}
		case "SSUBSCRIBE":
			n.mu.Lock()
			n.ssubscribes++
			for i, ch := range args[1:] {
				n.ssubs[ch] = append(n.ssubs[ch], rc)
				rc.write(fmt.Sprintf(">3\r\n$10\r\nssubscribe\r\n$%d\r\n%s\r\n:%d\r\n", len(ch), ch, i+1))
			}
			n.mu.Unlock()
		case "SPUBLISH":
			if len(args) < 3 {
				rc.write("-ERR wrong number of arguments\r\n")
				continue
			}
			ch, msg := args[1], args[2]
			n.mu.Lock()
			n.spublishes++
			targets := append([]*respConn(nil), n.ssubs[ch]...)
			n.mu.Unlock()
			push := fmt.Sprintf(">3\r\n$8\r\nsmessage\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(ch), ch, len(msg), msg)
			for _, target := range targets {
				target.write(push)
			}
			rc.write(fmt.Sprintf(":%d\r\n", len(targets)))
		case "SUBSCRIBE":
			n.mu.Lock()
			n.subscribes++
			for i, ch := range args[1:] {
				n.subs[ch] = append(n.subs[ch], rc)
				rc.write(fmt.Sprintf(">3\r\n$9\r\nsubscribe\r\n$%d\r\n%s\r\n:%d\r\n", len(ch), ch, i+1))
			}
			n.mu.Unlock()
		case "PUBLISH":
			if len(args) < 3 {
				rc.write("-ERR wrong number of arguments\r\n")
				continue
			}
			ch, msg := args[1], args[2]
			n.mu.Lock()
			n.publishes++
			local := append([]*respConn(nil), n.subs[ch]...)
			n.mu.Unlock()
			push := fmt.Sprintf(">3\r\n$7\r\nmessage\r\n$%d\r\n%s\r\n$%d\r\n%s\r\n", len(ch), ch, len(msg), msg)
			for _, target := range local {
				target.write(push)
			}
			// Classic cluster PUBLISH forwards asynchronously over the cluster bus to peers.
			peer := n.cluster.replica
			if n == n.cluster.replica {
				peer = n.cluster.primary
			}
			go func() {
				time.Sleep(time.Millisecond)
				peer.mu.Lock()
				remote := append([]*respConn(nil), peer.subs[ch]...)
				peer.mu.Unlock()
				for _, target := range remote {
					target.write(push)
				}
			}()
			rc.write(fmt.Sprintf(":%d\r\n", len(local)))
		default:
			rc.write("+OK\r\n")
		}
	}
}

func (n *testClusterNode) removeConn(rc *respConn) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.conns, rc)
	for ch, list := range n.ssubs {
		n.ssubs[ch] = withoutConn(list, rc)
	}
	for ch, list := range n.subs {
		n.subs[ch] = withoutConn(list, rc)
	}
}

func withoutConn(list []*respConn, target *respConn) []*respConn {
	out := list[:0]
	for _, item := range list {
		if item != target {
			out = append(out, item)
		}
	}
	return out
}

func readRESPCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) == 0 || line[0] != '*' {
		return nil, errors.New("expected RESP array")
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for range count {
		header, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		header = strings.TrimSuffix(strings.TrimSuffix(header, "\n"), "\r")
		if len(header) == 0 || header[0] != '$' {
			return nil, errors.New("expected RESP bulk string")
		}
		size, err := strconv.Atoi(header[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}
