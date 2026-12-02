//go:build integration

package egress_test

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox/egress"
)

// sendWait is the proxy's send timeout in these tests, so an answer the sandbox stops reading is cut off quickly.
const sendWait = 300 * time.Millisecond

// answerRequest is one request whose answer the sandbox reads, or stops reading: with the token or without it, and
// with a body a check or resendable keeps, or none.
type answerRequest struct {
	name, method, target, contentType, authorization, body string
	grant                                                  func()
}

func (s *ProxySuite) answerRequests() []answerRequest {
	token := "Authorization: Bearer " + s.placeholder + "\r\n"
	query := `{"query":"query { viewer { login } }"}`
	return []answerRequest{
		{name: "a GET with the token", method: http.MethodGet, target: "/repos/o/r", authorization: token, grant: func() {}},
		{name: "a GET without the token", method: http.MethodGet, target: "/repos/o/r", grant: func() {}},
		{name: "a body kept to send again, with the token", method: http.MethodPost, target: "/o/r.git/git-upload-pack",
			authorization: token, body: strings.Repeat("0032want ", (64<<10)/9), grant: s.readsUploadPack},
		{name: "a body kept to send again, without the token", method: http.MethodPost, target: "/o/r.git/git-upload-pack",
			body: strings.Repeat("0032want ", (64<<10)/9), grant: s.readsUploadPack},
		{name: "a body the GraphQL check kept", method: http.MethodPost, target: "/graphql", contentType: "application/json",
			authorization: token, body: query, grant: func() { s.readGraphQL() }},
	}
}

// write sends c's request on conn.
func (s *ProxySuite) write(conn net.Conn, c answerRequest) {
	head := fmt.Sprintf("%s %s HTTP/1.1\r\nHost: api.github.test\r\n%s", c.method, c.target, c.authorization)
	if c.contentType != "" {
		head += "Content-Type: " + c.contentType + "\r\n"
	}
	if c.body != "" {
		head += fmt.Sprintf("Content-Length: %d\r\n", len(c.body))
	}
	_, err := io.WriteString(conn, head+"\r\n"+c.body)
	s.Require().NoError(err, c.name)
}

// TestAnAnswerTheSandboxStopsReadingClosesItsTunnel: a sandbox that sends a request and never reads its long answer,
// with the token or without it, with a body kept to send again, one the GraphQL check kept, or none, has its tunnel
// closed once a write of the answer has waited the send timeout, and the tunnel and the body's share of the budget of
// kept bodies are given back. The proxy logs it. On the base (09e7f0084) the tunnel stayed held as long as the
// sandbox kept the connection open, and the next CONNECT got 429.
func (s *ProxySuite) TestAnAnswerTheSandboxStopsReadingClosesItsTunnel() {
	piece := strings.Repeat("y", 64<<10)
	s.answering(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		for {
			if _, err := io.WriteString(w, piece); err != nil {
				return
			}
		}
	})
	for _, c := range s.answerRequests() {
		c.grant()
		proxy := s.newProxy(s.store, oneTunnel, func(options *egress.Options) { options.SendTimeout = sendWait })
		s.proxy.Close()
		s.proxy = httptest.NewServer(proxy)
		s.T().Cleanup(s.proxy.Close)

		conn := s.tunnelFor(s.credential, "api.github.test", &tls.Config{})
		s.Require().NoError(conn.SetDeadline(time.Time{}), c.name)
		s.write(conn, c)
		stopped := time.Now()

		s.Equal(http.StatusTooManyRequests, s.connects(s.credential, "api.github.test"), "%s: the answer holds its tunnel", c.name)
		s.givenBack("api.github.test", c.name)
		s.GreaterOrEqual(time.Since(stopped), sendWait, c.name)
		s.Zero(proxy.KeptBodies(), "%s: the body's share of the budget is given back", c.name)
	}
	var logged []string
	for _, line := range strings.Split(s.logs.String(), "\n") {
		if strings.Contains(line, "closed a tunnel whose answer the sandbox stopped reading") {
			logged = append(logged, line)
		}
	}
	s.Len(logged, len(s.answerRequests()), "one line for each tunnel closed")
	for _, line := range logged {
		s.Contains(line, "session="+s.session)
		s.Contains(line, "host=api.github.test")
	}
}

// TestASandboxThatReadsALongAnswerSlowlyGetsAllOfIt is the control: a sandbox that reads a 256 KiB answer 16 KiB at a
// time, 100 ms apart, five times the send timeout in all, with the token or without it, with a body or none, gets the
// whole answer, as on the base (09e7f0084, probe of this test without the send timeout there). The tunnel is a
// net.Pipe, which holds no byte: each write of the answer waits for the sandbox's read.
func (s *ProxySuite) TestASandboxThatReadsALongAnswerSlowlyGetsAllOfIt() {
	answer := strings.Repeat("0123456789abcdef", (256<<10)/16)
	s.answering(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, answer)
	})
	for _, c := range s.answerRequests() {
		c.grant()
		proxy := s.newProxy(s.store, func(options *egress.Options) { options.SendTimeout = sendWait })
		server, client := net.Pipe()
		go proxy.ServeTunnel(server, s.credential, "api.github.test", "api.github.test")
		conn := tls.Client(client, &tls.Config{ServerName: "api.github.test", RootCAs: s.trusted})
		s.T().Cleanup(func() { _ = conn.Close() })
		s.Require().NoError(conn.SetDeadline(time.Now().Add(20*time.Second)), c.name)
		s.write(conn, c)
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		s.Require().NoError(err, c.name)
		started := time.Now()

		var read strings.Builder
		piece := make([]byte, 16<<10)
		for {
			n, err := io.ReadFull(response.Body, piece)
			read.Write(piece[:n])
			if err != nil {
				break
			}
			time.Sleep(sendWait / 3)
		}

		s.Equal(http.StatusOK, response.StatusCode, c.name)
		s.Equal(digest([]byte(answer)), digest([]byte(read.String())), c.name)
		s.GreaterOrEqual(time.Since(started), 3*sendWait, "%s: the answer took longer than the timeout", c.name)
	}
}

// TestAKeptBodyGivesItsBudgetBackOnceItReachedTheHost: a body that holds the whole budget of kept bodies gives its
// share back once its request has reached the host and the host's answer has started, with the token or without it,
// while the sandbox is still reading that answer. On the base (09e7f0084) it held its share until the whole answer
// was sent.
func (s *ProxySuite) TestAKeptBodyGivesItsBudgetBackOnceItReachedTheHost() {
	s.readsUploadPack()
	// The rewrite of an answer to a request with the token holds back a token's length of it, so the first piece is
	// longer than that.
	first, last := strings.Repeat("f", 32<<10), "and last"
	more := make(chan struct{})
	s.answering(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, first)
		_ = http.NewResponseController(w).Flush()
		select {
		case <-more:
			_, _ = io.WriteString(w, last)
		case <-r.Context().Done():
		}
	})
	for _, authorization := range []string{"Bearer " + s.placeholder, ""} {
		proxy := s.newProxy(s.store, func(options *egress.Options) { options.KeptBodies = keptBody })
		s.proxy.Close()
		s.proxy = httptest.NewServer(proxy)
		s.T().Cleanup(s.proxy.Close)
		body := strings.Repeat("x", keptBody)

		response, err := s.sandbox(s.credential).Do(s.request(http.MethodPost, "https://api.github.test/o/r.git/git-upload-pack",
			authorization, body))
		s.Require().NoError(err, authorization)
		started := make([]byte, 1<<10)
		_, err = io.ReadFull(response.Body, started)
		s.Require().NoError(err, authorization)

		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%q: the body's share is given back while the answer streams", authorization)
		more <- struct{}{}
		rest, err := io.ReadAll(response.Body)
		s.Require().NoError(err, authorization)
		_ = response.Body.Close()
		s.Equal(first+last, string(started)+string(rest), authorization)
		s.Zero(proxy.KeptBodies(), authorization)
	}
}

// TestALargeChunkedBodyGivesItsBudgetBackOnceItReachedTheHost: a chunked body longer than the proxy keeps takes 1 MiB
// of the budget of kept bodies before it is read, then streams to the host with no GetBody. It gives its share back
// once it has reached the host, with the token or without it, while the sandbox is still reading the answer, and the
// host gets all of it. On the base (09e7f0084) it held its share until the whole answer was sent.
func (s *ProxySuite) TestALargeChunkedBodyGivesItsBudgetBackOnceItReachedTheHost() {
	s.readsUploadPack()
	body := strings.Repeat("x", keptBody+1024)
	// The first piece is longer than a token, which the rewrite of an answer to a request with the token holds back.
	pad, last := strings.Repeat("f", 32<<10), "and last"
	more := make(chan struct{})
	s.answering(func(w http.ResponseWriter, r *http.Request) {
		got, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, digest(got)+pad)
		_ = http.NewResponseController(w).Flush()
		select {
		case <-more:
			_, _ = io.WriteString(w, last)
		case <-r.Context().Done():
		}
	})
	for _, authorization := range []string{"Bearer " + s.placeholder, ""} {
		proxy := s.newProxy(s.store, func(options *egress.Options) { options.KeptBodies = keptBody })
		s.proxy.Close()
		s.proxy = httptest.NewServer(proxy)
		s.T().Cleanup(s.proxy.Close)
		request, err := http.NewRequestWithContext(s.ctx, http.MethodPost, "https://api.github.test/o/r.git/git-upload-pack",
			unsized{strings.NewReader(body)})
		s.Require().NoError(err)
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}

		response, err := s.sandbox(s.credential).Do(request)
		s.Require().NoError(err, authorization)
		started := make([]byte, 1<<10)
		_, err = io.ReadFull(response.Body, started)
		s.Require().NoError(err, authorization)

		s.Eventually(func() bool { return proxy.KeptBodies() == 0 }, 5*time.Second, 10*time.Millisecond,
			"%q: the body's share is given back while the answer streams", authorization)
		more <- struct{}{}
		rest, err := io.ReadAll(response.Body)
		s.Require().NoError(err, authorization)
		_ = response.Body.Close()
		s.Equal(digest([]byte(body))+pad+last, string(started)+string(rest), "%q: the host got the whole body", authorization)
		s.Zero(proxy.KeptBodies(), authorization)
	}
}
