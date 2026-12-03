//go:build integration

package egress_test

import (
	"crypto/rand"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox/egress"
)

// upstreamSum is the seconds router_sandbox_egress_upstream_seconds has counted for host: the sum of the series'
// observations. A host no other test uses reads 0 until the test's own request.
func (s *ProxySuite) upstreamSum(host string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	s.Require().NoError(err)
	for _, family := range families {
		if family.GetName() != "router_sandbox_egress_upstream_seconds" {
			continue
		}
		for _, metric := range family.GetMetric() {
			if len(metric.GetLabel()) == 1 && metric.GetLabel()[0].GetValue() == host {
				return metric.GetHistogram().GetSampleSum()
			}
		}
	}
	return 0
}

// readsUploadPackAt grants a host of this test's own, so that its upstream series is the test's alone, with
// git-upload-pack as a read.
func (s *ProxySuite) readsUploadPackAt() string {
	host := strings.ToLower(rand.Text()) + ".github.test"
	grant := s.grant(s.placeholder, host)
	grant.Reads = []core.SandboxRead{{Host: host, Method: http.MethodPost, Path: "/*/*/git-upload-pack"}}
	s.put(s.credential, egress.Record{Session: s.session, Grants: []egress.Grant{grant}})
	return host
}

// TestASlowUploadIsNotCountedAsTheHostsTime: a sandbox that sends a body of 1.5 MiB, which streams, in six pieces 200 ms
// apart, to a host that answers at once, adds none of the second the upload took to upstream_seconds. On the base
// (698f88fd0) the series gained the whole upload, over 1 s.
func (s *ProxySuite) TestASlowUploadIsNotCountedAsTheHostsTime() {
	host := s.readsUploadPackAt()
	pieces := repeat(strings.Repeat("x", keptBody/4), 6)
	request, err := http.NewRequestWithContext(s.ctx, http.MethodPost, "https://"+host+"/o/r.git/git-upload-pack",
		&paced{pieces: pieces, gap: 200 * time.Millisecond})
	s.Require().NoError(err)
	request.ContentLength = int64(len(strings.Join(pieces, "")))
	request.Header.Set("Authorization", "Bearer "+s.placeholder)
	before := s.upstreamSum(host)
	started := time.Now()

	response, _, err := s.send(s.sandbox(s.credential), request)

	s.Require().NoError(err)
	s.Equal(http.StatusOK, response.StatusCode)
	s.GreaterOrEqual(time.Since(started), time.Second, "the upload took a second")
	s.Less(s.upstreamSum(host)-before, 0.3)
}

// TestABodyCutOffWhileItStreamsIsNotCountedAsTheHostsTime: a body that stops arriving after its first piece, and is cut
// off after the body timeout (300 ms), adds none of that wait to upstream_seconds. On the base the series gained the
// whole wait.
func (s *ProxySuite) TestABodyCutOffWhileItStreamsIsNotCountedAsTheHostsTime() {
	s.waitingForBodies()
	host := s.readsUploadPackAt()
	c := bodyRead{name: "a body that streams", host: host, target: "/o/r.git/git-upload-pack",
		sent: strings.Repeat("x", 2*keptBody), declared: 3 * keptBody, streamed: true}
	before := s.upstreamSum(host)

	s.cutOff(s.stop(s.credential, c), c)

	s.Less(s.upstreamSum(host)-before, 0.15)
}
