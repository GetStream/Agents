package egress

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"weak"

	"github.com/stretchr/testify/suite"
)

type KeptBodySuite struct {
	suite.Suite
}

func TestKeptBodySuite(t *testing.T) {
	suite.Run(t, new(KeptBodySuite))
}

// roundTrip is a transport that reads the request's body to its end, closes it, and sends it again from its GetBody,
// as Go's does after a GOAWAY. It leaves that second copy open for the caller to close, as a transport may close a
// body after its round trip returns.
type roundTrip struct {
	read  []string
	again io.ReadCloser
}

func (t *roundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	first, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	_ = request.Body.Close()
	t.again, err = request.GetBody()
	if err != nil {
		return nil, err
	}
	second, err := io.ReadAll(t.again)
	if err != nil {
		return nil, err
	}
	t.read = append(t.read, string(first), string(second))
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

// inMemory says whether the bytes weakly pointed to are still in memory after a collection.
func inMemory(bytes weak.Pointer[byte]) bool {
	runtime.GC()
	runtime.GC()
	return bytes.Value() != nil
}

// TestAKeptBodyLetsGoOfItsBytesOnceItsRequestWentToTheHost: a kept body hands its bytes out again within the round
// trip, and keeps them while the transport still holds a copy open. Once the round trip has returned and every copy is
// closed, its budget share is given back, once, and its bytes go, though the request that held them is still in use,
// as a handler writing a long answer keeps it.
func (s *KeptBodySuite) TestAKeptBodyLetsGoOfItsBytesOnceItsRequestWentToTheHost() {
	body := []byte(strings.Repeat("x", 1<<20))
	bytes := weak.Make(&body[0])
	request := httptest.NewRequest(http.MethodPost, "https://api.github.test/o/r.git/git-upload-pack", nil)
	released := 0
	keep(request, body, func() { released++ })
	body = nil
	transport := &roundTrip{}

	_, err := givesKeptBack{next: transport}.RoundTrip(request)

	s.Require().NoError(err)
	s.Equal([]string{strings.Repeat("x", 1<<20), strings.Repeat("x", 1<<20)}, transport.read)
	s.True(inMemory(bytes), "a copy is still open")
	s.Zero(released)
	s.Require().NoError(transport.again.Close())
	s.Equal(1, released)
	s.False(inMemory(bytes), "the bytes are let go")
	s.Require().NoError(transport.again.Close())
	s.Require().NoError(request.Body.Close())
	s.Equal(1, released, "the share is given back once")
	_, err = request.GetBody()
	s.ErrorIs(err, errGivenBack)
	_, err = request.Body.Read(make([]byte, 1))
	s.ErrorIs(err, http.ErrBodyReadAfterClose)
	runtime.KeepAlive(request)
}

// TestAKeptBodyWhoseRoundTripHasNotReturnedKeepsItsBytes: every copy closed is not enough, since a retry within the
// round trip asks for the bytes again after it closed the first one.
func (s *KeptBodySuite) TestAKeptBodyWhoseRoundTripHasNotReturnedKeepsItsBytes() {
	body := []byte(strings.Repeat("x", 1<<20))
	bytes := weak.Make(&body[0])
	request := httptest.NewRequest(http.MethodPost, "https://api.github.test/o/r.git/git-upload-pack", nil)
	released := 0
	keep(request, body, func() { released++ })
	body = nil

	_, err := io.ReadAll(request.Body)
	s.Require().NoError(err)
	s.Require().NoError(request.Body.Close())

	s.True(inMemory(bytes))
	s.Zero(released)
	again, err := request.GetBody()
	s.Require().NoError(err)
	read, err := io.ReadAll(again)
	s.Require().NoError(err)
	s.Equal(strings.Repeat("x", 1<<20), string(read))
	runtime.KeepAlive(request)
}

// TestACheckedBodyLetsGoOfItsBytesToo: a body a check kept lets go of its bytes the same way.
func (s *KeptBodySuite) TestACheckedBodyLetsGoOfItsBytesToo() {
	body := []byte(strings.Repeat("x", 1<<20))
	bytes := weak.Make(&body[0])
	request := httptest.NewRequest(http.MethodPost, "https://api.github.test/graphql", nil)
	keep(request, body, func() {})
	body = nil
	transport := &roundTrip{}

	_, err := givesKeptBack{next: transport}.RoundTrip(request)
	s.Require().NoError(err)
	s.Require().NoError(transport.again.Close())

	s.False(inMemory(bytes))
	runtime.KeepAlive(request)
}

// TestABodyACheckReadGoesOnceItsRequestWentToTheHost: the body the GraphQL, SQL and LFS checks read and keep for the
// host is a kept body, so it goes too once its request has gone to the host, its share of the budget goes back once,
// and its GetBody then has no bytes to give.
func (s *KeptBodySuite) TestABodyACheckReadGoesOnceItsRequestWentToTheHost() {
	checks := []struct {
		name, target, contentType, body string
		check                           func(*http.Request, func()) error
	}{
		{"the GraphQL check", "https://api.github.test/graphql", "application/json", `{"query":"query { viewer { login } }"}`, onlyQueries},
		{"the SQL check", "https://bigquery.github.test/bigquery/v2/projects/p/queries", "application/json", `{"query":"SELECT 1"}`,
			func(r *http.Request, release func()) error {
				_, err := onlyOneQuery(r, release)
				return err
			}},
		{"the LFS check", "https://github.test/o/r.git/info/lfs/objects/batch", "application/vnd.git-lfs+json",
			`{"operation":"download","objects":[{"oid":"fb6fd6c3893c67503897449a27d66246623e8de42a498f7f81f72c3ecad16f9c","size":872}]}`,
			onlyDownloads},
	}
	for _, c := range checks {
		s.Require().True(json.Valid([]byte(c.body)), c.name)
		request := httptest.NewRequest(http.MethodPost, c.target, strings.NewReader(c.body))
		request.Header.Set("Content-Type", c.contentType)
		released := 0
		s.Require().NoError(c.check(request, func() { released++ }), c.name)
		s.Zero(released, "%s: the share is held until the request has gone to the host", c.name)
		transport := &roundTrip{}

		_, err := givesKeptBack{next: transport}.RoundTrip(request)
		s.Require().NoError(err, c.name)
		s.Require().NoError(transport.again.Close(), c.name)

		s.Equal(1, released, "%s: the share is given back once", c.name)
		s.Equal([]string{c.body, c.body}, transport.read, c.name)
		_, err = request.GetBody()
		s.ErrorIs(err, errGivenBack, c.name)
	}
}

// TestALargeBodyGivesItsShareBackOnceTheTransportClosesIt: a chunked body longer than the proxy keeps takes the most
// a body may of the budget, and streams with no GetBody. Once the transport has closed it, which it does once the
// body has gone to the host, the share is given back, once, and its first bytes are no longer read.
func (s *KeptBodySuite) TestALargeBodyGivesItsShareBackOnceTheTransportClosesIt() {
	proxy := &Proxy{bodies: newKeptBudget(maxKeptBodies, maxSandboxKeptBodies)}
	body := strings.Repeat("x", maxResentBody+1<<10)
	request := httptest.NewRequest(http.MethodPost, "https://api.github.test/o/r.git/git-upload-pack", strings.NewReader(body))
	request.ContentLength = -1

	release := proxy.resendable(request, "sandbox-a")

	s.Nil(request.GetBody)
	s.Equal(int64(maxResentBody), proxy.KeptBodies())
	read, err := io.ReadAll(request.Body)
	s.Require().NoError(err)
	s.Equal(body, string(read))
	s.Equal(int64(maxResentBody), proxy.KeptBodies(), "a body read to its end is not closed yet")
	s.Require().NoError(request.Body.Close())
	s.Zero(proxy.KeptBodies())
	_, err = request.Body.Read(make([]byte, 1))
	s.ErrorIs(err, http.ErrBodyReadAfterClose)
	release()
	s.Zero(proxy.KeptBodies(), "the share is given back once")
}
