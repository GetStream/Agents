//go:build integration

package egress_test

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox/egress"
)

// shareAnswer is what the sandbox reads in the 429 of a check body past its sandbox's share of share bytes.
func shareAnswer(share int) string {
	return fmt.Sprintf("egress: too many request bodies in flight: the sandbox's requests hold %d bytes "+
		"of body, the most it may; wait for one to finish and try again", share)
}

// routerBudgetAnswer is what the sandbox reads in the 503 of a check body past the budget of every sandbox's bodies.
const routerBudgetAnswer = "egress: the proxy holds as many request bodies as it can just now; try again in a moment"

// checkedRequest is a request whose body a GraphQL, SQL or LFS check reads, and that the check lets through.
type checkedRequest struct {
	name, host, target, contentType, body string
	// grant gives credential's sandbox the read that has the check run.
	grant func(credential string)
	lfs   bool
}

// as has grant, which gives the test's own credential its reads, give them to credential instead.
func (s *ProxySuite) as(grant func()) func(credential string) {
	return func(credential string) {
		own := s.credential
		s.credential = credential
		defer func() { s.credential = own }()
		grant()
	}
}

func (s *ProxySuite) checkedRequests() []checkedRequest {
	as := s.as
	return []checkedRequest{
		{name: "the GraphQL check", host: "api.github.test", target: "/graphql", contentType: "application/json",
			body: `{"query":"query { viewer { login } }"}`, grant: as(func() { s.readGraphQL() })},
		{name: "the SQL check", host: "bigquery.github.test", target: "/bigquery/v2/projects/p/queries", contentType: "application/json",
			body: `{"query":"SELECT 1"}`, grant: as(func() { s.readBigQuery() })},
		{name: "the LFS check", host: "github.test", target: "/o/r.git/info/lfs/objects/batch", contentType: "application/vnd.git-lfs+json",
			body: lfsDownload, grant: as(s.readLFS), lfs: true},
	}
}

// serve has the suite's proxy server serve proxy.
func (s *ProxySuite) serve(proxy *egress.Proxy) {
	s.proxy.Close()
	s.proxy = httptest.NewServer(proxy)
	s.T().Cleanup(s.proxy.Close)
}

// holdShare sends c's request in a tunnel of credential's with a body declared keptBody long and stops after its
// first byte, so the check holds keptBody of the budget while it waits for the rest. It returns once the proxy holds
// held bytes of the budget in all.
func (s *ProxySuite) holdShare(proxy *egress.Proxy, credential string, c checkedRequest, held int64) *tls.Conn {
	conn := s.tunnelFor(credential, c.host, &tls.Config{})
	s.Require().NoError(conn.SetDeadline(time.Time{}), c.name)
	_, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: %s\r\n"+
		"Content-Length: %d\r\n\r\n{", c.target, c.host, s.placeholder, c.contentType, keptBody)
	s.Require().NoError(err, c.name)
	s.Eventually(func() bool { return proxy.KeptBodies() == held }, 5*time.Second, time.Millisecond,
		"%s: the stalled body holds its share", c.name)
	return conn
}

// sendChecked sends c's request whole by credential's sandbox and returns its status and answer.
func (s *ProxySuite) sendChecked(credential string, c checkedRequest) (int, string) {
	request := s.request(http.MethodPost, "https://"+c.host+c.target, "Bearer "+s.placeholder, c.body)
	request.Header.Set("Content-Type", c.contentType)
	client := s.sandbox(credential)
	defer client.CloseIdleConnections()
	response, answer, err := s.send(client, request)
	s.Require().NoError(err, c.name)
	return response.StatusCode, answer
}

// refusal is the body of the proxy's refusal of c with message.
func (c checkedRequest) refusal(message string) string {
	if c.lfs {
		return lfsErrorBody(message)
	}
	return message + "\n"
}

// TestACheckPastItsSandboxsShareOfTheBudgetIsRefused: a sandbox whose stalled check body holds its whole share of
// the budget of kept bodies gets 429 for its next check body, which reaches no host; the proxy counts it as
// denied_request and logs it. Another sandbox's check goes through meanwhile, and once the stalled body's tunnel
// closes the first sandbox's check goes through too. On the base (ea080c136) check bodies took nothing from the
// budget.
func (s *ProxySuite) TestACheckPastItsSandboxsShareOfTheBudgetIsRefused() {
	for _, c := range s.checkedRequests() {
		s.answerAt("")
		other := egress.NewCredential()
		c.grant(other)
		c.grant(s.credential)
		proxy := s.newProxy(s.store, func(options *egress.Options) {
			options.KeptBodies, options.SandboxKeptBodies = 4*keptBody, keptBody
		})
		s.serve(proxy)
		denied := s.requestCount(c.host, http.MethodPost, "denied_request", "4xx")
		held := s.holdShare(proxy, s.credential, c, keptBody)
		reached := len(s.dialed())

		status, answer := s.sendChecked(s.credential, c)

		s.Equal(http.StatusTooManyRequests, status, c.name)
		s.Equal(c.refusal(shareAnswer(keptBody)), answer, c.name)
		s.Equal(denied+1, s.requestCount(c.host, http.MethodPost, "denied_request", "4xx"), c.name)
		s.Len(s.dialed(), reached, "%s: the refused request reaches no host", c.name)
		status, _ = s.sendChecked(other, c)
		s.Equal(http.StatusOK, status, "%s: another sandbox's check goes through", c.name)
		_ = held.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%s: the closed tunnel gives its share back", c.name)
		status, _ = s.sendChecked(s.credential, c)
		s.Equal(http.StatusOK, status, "%s: the sandbox's check goes through once its share is back", c.name)
	}
	s.Contains(s.logs.String(), "refused a request body past the sandbox's share of the kept-body budget")
}

// TestACheckPastTheWholeBudgetIsRefused: when stalled check bodies hold the whole budget of kept bodies, the check
// body of a sandbox that holds one of them gets 503, which reaches no host; the proxy counts it as error and logs it.
// Once another sandbox's stalled body goes, the check goes through. On the base (ea080c136) check bodies took nothing
// from the budget.
func (s *ProxySuite) TestACheckPastTheWholeBudgetIsRefused() {
	for _, c := range s.checkedRequests() {
		s.answerAt("")
		other := egress.NewCredential()
		c.grant(other)
		c.grant(s.credential)
		proxy := s.newProxy(s.store, func(options *egress.Options) {
			options.KeptBodies, options.SandboxKeptBodies = 2*keptBody, 2*keptBody
		})
		s.serve(proxy)
		failed := s.requestCount(c.host, http.MethodPost, "error", "5xx")
		first := s.holdShare(proxy, s.credential, c, keptBody)
		second := s.holdShare(proxy, other, c, 2*keptBody)
		reached := len(s.dialed())

		status, answer := s.sendChecked(other, c)

		s.Equal(http.StatusServiceUnavailable, status, c.name)
		s.Equal(c.refusal(routerBudgetAnswer), answer, c.name)
		s.Equal(failed+1, s.requestCount(c.host, http.MethodPost, "error", "5xx"), c.name)
		s.Len(s.dialed(), reached, "%s: the refused request reaches no host", c.name)
		_ = first.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == keptBody }, 5*time.Second, 10*time.Millisecond,
			"%s: the closed tunnel gives its share back", c.name)
		status, _ = s.sendChecked(other, c)
		s.Equal(http.StatusOK, status, "%s: the check goes through once the budget has room", c.name)
		_ = second.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%s: the second tunnel gives its share back", c.name)
	}
	s.Contains(s.logs.String(), "refused a request body past the kept-body budget")
}

// TestACheckOfASandboxHoldingNothingGoesThroughWhenOthersFillTheBudget: stalled check bodies of other sandboxes hold
// the whole budget of kept bodies, and a sandbox that holds none still gets its check through, since it always gets
// one body, and its body gives its share back as any does. On the base (ea080c136) check bodies took nothing
// from the budget.
func (s *ProxySuite) TestACheckOfASandboxHoldingNothingGoesThroughWhenOthersFillTheBudget() {
	for _, c := range s.checkedRequests() {
		s.answerAt("")
		other := egress.NewCredential()
		c.grant(other)
		c.grant(s.credential)
		proxy := s.newProxy(s.store, func(options *egress.Options) {
			options.KeptBodies, options.SandboxKeptBodies = keptBody, keptBody
		})
		s.serve(proxy)
		held := s.holdShare(proxy, s.credential, c, keptBody)

		status, _ := s.sendChecked(other, c)

		s.Equal(http.StatusOK, status, "%s: a sandbox that holds nothing gets its check through", c.name)
		s.Eventually(func() bool { return proxy.KeptBodies() == keptBody }, 5*time.Second, 10*time.Millisecond,
			"%s: its body gave its share back", c.name)
		_ = held.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%s: the stalled body gave its share back once closed", c.name)
	}
}

// TestTheNextRunOfASandboxSharesItsShareOfTheBudget: the share of the budget is the sandbox's, not its run's
// credential's: when a run's record is gone, its stalled bodies still hold the share, and the next run of the same
// sandbox, with a credential of its own, gets 429 for a check while they do. The bodies are a GraphQL check's, or
// bodies kept to send again.
func (s *ProxySuite) TestTheNextRunOfASandboxSharesItsShareOfTheBudget() {
	graphQL := s.checkedRequests()[0]
	uploadPack := checkedRequest{name: "a body kept to send again", host: "api.github.test",
		target: "/o/r.git/git-upload-pack", contentType: "application/octet-stream"}
	for _, held := range []checkedRequest{graphQL, uploadPack} {
		s.answerAt("")
		grant := s.grant(s.placeholder, "api.github.test")
		grant.Reads = []core.SandboxRead{{Host: "api.github.test", Path: "/graphql", GraphQL: true},
			{Host: "api.github.test", Method: http.MethodPost, Path: "/*/*/git-upload-pack"}}
		first, next := egress.NewCredential(), egress.NewCredential()
		s.put(first, egress.Record{Session: s.session, Sandbox: "sandbox-one", Grants: []egress.Grant{grant}})
		s.put(next, egress.Record{Session: s.session, Sandbox: "sandbox-one", Grants: []egress.Grant{grant}})
		proxy := s.newProxy(s.store, func(options *egress.Options) {
			options.KeptBodies, options.SandboxKeptBodies = 4*keptBody, keptBody
		})
		s.serve(proxy)
		conn := s.holdShare(proxy, first, held, keptBody)
		s.Require().NoError(s.store.Delete(s.ctx, first), held.name)

		status, answer := s.sendChecked(next, graphQL)

		s.Equal(http.StatusTooManyRequests, status, "%s: the next run of the sandbox gets what is left of its share", held.name)
		s.Equal(shareAnswer(keptBody)+"\n", answer, held.name)
		_ = conn.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			held.name)
	}
}

// TestASQLRequestNoCheckReadsTakesNoShare: a jobs.query POST with a method override header is refused as a write
// before the SQL check reads its body, so it takes no share and gets the read-only 403 even when its sandbox's share
// is full.
func (s *ProxySuite) TestASQLRequestNoCheckReadsTakesNoShare() {
	c := s.checkedRequests()[1]
	open := s.metric("router_sandbox_egress_tunnels_open", nil)
	c.grant(s.credential)
	proxy := s.newProxy(s.store, func(options *egress.Options) {
		options.KeptBodies, options.SandboxKeptBodies = 4*keptBody, keptBody
	})
	s.serve(proxy)
	held := s.holdShare(proxy, s.credential, c, keptBody)
	request := s.request(http.MethodPost, "https://"+c.host+c.target, "Bearer "+s.placeholder, c.body)
	request.Header.Set("Content-Type", c.contentType)
	request.Header.Set("X-HTTP-Method-Override", "GET")

	client := s.sandbox(s.credential)
	defer client.CloseIdleConnections()
	response, _, err := s.send(client, request)

	s.Require().NoError(err)
	s.Equal(http.StatusForbidden, response.StatusCode)
	_ = held.Close()
	s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
		"the stalled body gave its share back once closed")
	client.CloseIdleConnections()
	s.Eventually(func() bool { return s.metric("router_sandbox_egress_tunnels_open", nil) == open }, 5*time.Second,
		10*time.Millisecond, "the tunnels are closed")
}

// TestChecksUnderTheBudgetGoThroughAsOnBase is the control: with the default budget, a sandbox's check bodies go
// through while another of its tunnels holds a stalled check body, and the budget is whole again afterwards. On the
// base (ea080c136) the same requests got 200 too.
func (s *ProxySuite) TestChecksUnderTheBudgetGoThroughAsOnBase() {
	for _, c := range s.checkedRequests() {
		s.answerAt("")
		c.grant(s.credential)
		proxy := s.newProxy(s.store)
		s.serve(proxy)
		held := s.holdShare(proxy, s.credential, c, keptBody)

		for range 3 {
			status, _ := s.sendChecked(s.credential, c)
			s.Equal(http.StatusOK, status, c.name)
		}

		_ = held.Close()
		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond, c.name)
	}
}

// TestASandboxsShareIsAnEighthOfTheBudgetByDefault: with the default budget, eight stalled check bodies of 1 MiB hold a
// sandbox's whole share, 8 MiB, and its next check gets 429, while another sandbox's check goes through.
func (s *ProxySuite) TestASandboxsShareIsAnEighthOfTheBudgetByDefault() {
	c := s.checkedRequests()[0]
	other := egress.NewCredential()
	c.grant(other)
	c.grant(s.credential)
	proxy := s.newProxy(s.store)
	s.serve(proxy)
	for held := int64(1); held <= 8; held++ {
		conn := s.holdShare(proxy, s.credential, c, held*keptBody)
		defer conn.Close()
	}

	status, answer := s.sendChecked(s.credential, c)

	s.Equal(http.StatusTooManyRequests, status)
	s.Equal(c.refusal(shareAnswer(8<<20)), answer)
	status, _ = s.sendChecked(other, c)
	s.Equal(http.StatusOK, status, "another sandbox's check goes through")
}

// TestStalledBodiesOfOneSandboxKeepNoMoreThanItsShare: a body kept to send again takes from its sandbox's share too.
// With a share of one keptBody, a sandbox whose stalled body holds it gets its next body streamed to the host, while
// another sandbox's stalled body is still kept on that sandbox's own share.
func (s *ProxySuite) TestStalledBodiesOfOneSandboxKeepNoMoreThanItsShare() {
	other := egress.NewCredential()
	s.as(s.readsUploadPack)(other)
	s.readsUploadPack()
	proxy := s.newProxy(s.store, func(options *egress.Options) {
		options.KeptBodies, options.SandboxKeptBodies = 4*keptBody, keptBody
	})
	s.serve(proxy)
	arrived := make(chan string, 3)
	release := make(chan struct{})
	s.answering(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadFull(r.Body, make([]byte, 1))
		arrived <- r.URL.Path
		<-release
	})
	// The handlers end before the next test starts: they read the suite's fields.
	defer close(release)

	a := s.stalledFor(s.credential, "/o/a.git/git-upload-pack", false)
	defer a.Close()
	s.Eventually(func() bool { return proxy.KeptBodies() == keptBody }, 5*time.Second, time.Millisecond,
		"the first stalled body holds the sandbox's share")
	b := s.stalledFor(s.credential, "/o/b.git/git-upload-pack", false)
	defer b.Close()
	select {
	case path := <-arrived:
		s.Equal("/o/b.git/git-upload-pack", path)
	case <-time.After(5 * time.Second):
		s.Fail("the sandbox's second stalled body was kept past its share: the host got nothing from it")
	}
	c := s.stalledFor(other, "/o/c.git/git-upload-pack", false)
	defer c.Close()

	s.Eventually(func() bool { return proxy.KeptBodies() == 2*keptBody }, 5*time.Second, time.Millisecond,
		"another sandbox's stalled body is kept on its own share")
}

// TestACheckedBodyGivesItsShareBackOnceItReachedTheHost: a check body takes its share of the budget once, and gives it
// back once its request has reached the host and the host's answer has started, while the sandbox is still reading
// that answer. A second share taken for the same body, by resendable, would be held until the answer ends.
func (s *ProxySuite) TestACheckedBodyGivesItsShareBackOnceItReachedTheHost() {
	first, last := strings.Repeat("f", 32<<10), "and last"
	more := make(chan struct{})
	host := func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		// The SQL check sends BigQuery a dry run first, which BigQuery answers with the statement's type.
		if strings.Contains(string(body), `"dryRun":true`) {
			_, _ = io.WriteString(w, `{"statementType":"SELECT"}`)
			return
		}
		_, _ = io.WriteString(w, first)
		_ = http.NewResponseController(w).Flush()
		select {
		case <-more:
			_, _ = io.WriteString(w, last)
		case <-r.Context().Done():
		}
	}
	for _, c := range s.checkedRequests() {
		c.grant(s.credential)
		s.answering(host)
		proxy := s.newProxy(s.store)
		s.serve(proxy)
		request := s.request(http.MethodPost, "https://"+c.host+c.target, "Bearer "+s.placeholder, c.body)
		request.Header.Set("Content-Type", c.contentType)

		response, err := s.sandbox(s.credential).Do(request)
		s.Require().NoError(err, c.name)
		started := make([]byte, 1<<10)
		_, err = io.ReadFull(response.Body, started)
		s.Require().NoError(err, c.name)

		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%s: the body's share is given back while the answer streams", c.name)
		more <- struct{}{}
		rest, err := io.ReadAll(response.Body)
		s.Require().NoError(err, c.name)
		_ = response.Body.Close()
		s.Equal(first+last, string(started)+string(rest), c.name)
	}
}
