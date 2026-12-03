//go:build integration

package store

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"sync/atomic"
)

// An agent config's instructions can be as large as an import line (64 MiB). The import checks
// the row and then writes it, so the row has to go to Postgres twice and come back once. Each
// extra copy costs as much again, and the whole write has to finish within the store's write
// timeout.
func (s *DataMoveSuite) TestALargeImportedConfigGoesToPostgresOnlyForItsCheckAndItsWrite() {
	const size = 8 << 20
	from, to := "large-"+newID(), "moved-"+newID()
	id := s.seedAgentConfig(s.source, from, "greeter")
	_, err := s.source.GlobalDB().ExecContext(s.ctx,
		"UPDATE agent_configs SET instructions = repeat('x', ?) WHERE id = ?", size, id)
	s.Require().NoError(err)
	row, err := json.Marshal(s.export(from).of("agent_configs")[0])
	s.Require().NoError(err)
	proxy, dsn := s.countingProxy(elsewhere(os.Getenv(DSNEnvVar), "moved"))
	destination, err := OpenShards(Options{DSN: dsn})
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.NoError(destination.Close()) })

	for _, attempt := range []string{"the first import", "an import over the row it wrote"} {
		sent, received := proxy.sent.Load(), proxy.received.Load()
		s.Require().NoError(destination.ImportRow(s.ctx, to, "agent_configs", row), attempt)

		s.Less(proxy.sent.Load()-sent, int64(size*5/2), "%s sends the row once to check it and once to write it", attempt)
		s.Less(proxy.received.Load()-received, int64(size*3/2), "%s reads the row back only to check it", attempt)
	}
	config, err := destination.AgentConfigs.Get(s.ctx, to, id)
	s.Require().NoError(err)
	s.Len(config.Instructions, size)
}

// wireCount is how many bytes went each way through a countingProxy.
type wireCount struct {
	sent     atomic.Int64
	received atomic.Int64
}

// countingProxy starts a proxy in front of the database of dsn that counts the bytes each way. It
// returns the counts and a DSN that connects through the proxy.
func (s *DataMoveSuite) countingProxy(dsn string) (*wireCount, string) {
	target, err := url.Parse(dsn)
	s.Require().NoError(err)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = listener.Close() })
	count, server := &wireCount{}, target.Host
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			upstream, err := net.Dial("tcp", server)
			if err != nil {
				_ = conn.Close()
				continue
			}
			go pass(conn, upstream, &count.sent)
			go pass(upstream, conn, &count.received)
		}
	}()
	target.Host = listener.Addr().String()
	return count, target.String()
}

// pass copies from one end of a proxied connection to the other until either closes, and then
// closes the other, so the copy the other way ends too.
func pass(from, to net.Conn, counted *atomic.Int64) {
	defer func() { _ = to.Close() }()
	buffer := make([]byte, 64<<10)
	for {
		n, err := from.Read(buffer)
		if n > 0 {
			counted.Add(int64(n))
			if _, err := to.Write(buffer[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
