package oauth2code_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing/iotest"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
)

// registerPath is the registration endpoint of the metadata servers of these tests.
const registerPath = "/register"

// answer is what a request for one path gets from answersAt.
type answer int

const (
	// emptyOK is a 200 with no body. net/http hands one over when the server's handler returns
	// because the client closed the connection at its deadline.
	emptyOK answer = iota
	// unreadableOK is a 200 whose body fails to read.
	unreadableOK
	// requestCut is no answer at all: the request goes out only once the context has ended.
	requestCut
)

// unreadableAsTheDeadlineFires is the log line of an unreadableOK answer that comes late, with a
// deadline.
const unreadableAsTheDeadlineFires = "context deadline exceeded: the router cannot read the answer of the provider: unexpected EOF"

func (a answer) String() string { return [...]string{"empty", "unreadable", "cut"}[a] }

// endings are the two ways a caller's context ends, 100 ms after the request starts.
var endings = []struct {
	name string
	want error
	make func(context.Context) (context.Context, context.CancelFunc)
}{
	{"deadline", context.DeadlineExceeded, func(parent context.Context) (context.Context, context.CancelFunc) {
		return context.WithTimeout(parent, 100*time.Millisecond)
	}},
	{"canceled", context.Canceled, func(parent context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(parent)
		time.AfterFunc(100*time.Millisecond, cancel)
		return ctx, cancel
	}},
}

// answersAt is base with each request for path answered as what says, once armed is set. With
// late, the answer comes after the request's context has ended, as net/http hands over an answer
// that races the caller's deadline.
func answersAt(base *http.Client, path string, what answer, late bool) (*http.Client, *atomic.Bool) {
	var armed atomic.Bool
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != path || !armed.Load() {
			return base.Transport.RoundTrip(r)
		}
		if late || what == requestCut {
			<-r.Context().Done()
		}
		if what == requestCut {
			return base.Transport.RoundTrip(r)
		}
		body := io.NopCloser(strings.NewReader(""))
		if what == unreadableOK {
			body = io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: body, Request: r}, nil
	})}, &armed
}

// requireEndedBy checks that err says the caller's context ended, once.
func (s *OAuth2CodeSuite) requireEndedBy(err, want error, label string) {
	s.Require().ErrorIs(err, want, label)
	s.Equal(1, strings.Count(err.Error(), want.Error()), "%s: %v", label, err)
}

// eachEnding runs check for each answer and each ending of the context.
func (s *OAuth2CodeSuite) eachEnding(answers []answer, check func(what answer, ctx context.Context, want error, label string)) {
	for _, what := range answers {
		for _, ending := range endings {
			ctx, cancel := ending.make(s.ctx)
			check(what, ctx, ending.want, ending.name+" "+what.String())
			cancel()
		}
	}
}

// A registration answer that fails as the caller's context ends is the same failure as a
// registration the context cuts before any answer: ErrRegistration for a request that did not
// get through, which the API answers as a network failure and not as the provider's refusal.
func (s *OAuth2CodeSuite) TestARegistrationAnswerThatFailsAsTheContextEndsIsTheFailureOfACutRequest() {
	s.eachEnding([]answer{emptyOK, unreadableOK, requestCut}, func(what answer, ctx context.Context, want error, label string) {
		srv, _ := s.registrar(http.StatusCreated, `{"client_id":"registered-client","token_endpoint_auth_method":"none"}`)
		client, armed := answersAt(srv.Client(), registerPath, what, true)
		scheme := s.scheme(client, oauth2code.Config{})
		armed.Store(true)

		_, err := scheme.Begin(ctx, core.BeginInput{Ref: s.ref, Manifest: s.registering(srv), RedirectURI: fakeprovider.RedirectURI})

		s.Require().ErrorIs(err, oauth2code.ErrRegistration, label)
		s.requireEndedBy(err, want, label)
		s.Equal(`the provider did not register an OAuth client: Post "`+srv.URL+registerPath+`": `+want.Error(), err.Error(), label)
		_, network := errors.AsType[net.Error](err)
		s.True(network, "%s: the API answers a request that did not get through as a network failure: %v", label, err)
	})
}

// The log line of a registration the deadline cuts keeps the registration URL to its host, and
// names the deadline and what was wrong with the answer.
func (s *OAuth2CodeSuite) TestARegistrationTheDeadlineCutsLogsItsHostAndWhatWasWrongWithTheAnswer() {
	const query = "query-only-the-endpoint-holds"
	path := "/r/" + deadlineSegment + registerPath
	srv := s.metadataServer(func(base string) map[string]any {
		metadata := asMetadata(base, base+"/authorize")
		metadata["registration_endpoint"] = base + path + "?tok=" + query
		return map[string]any{"/.well-known/oauth-authorization-server": metadata}
	})
	cut := `the provider did not register an OAuth client: Post "` + srv.URL + `": context deadline exceeded`
	for what, logged := range map[answer]string{
		emptyOK:      cut + ": the answer of the provider is not valid JSON",
		unreadableOK: cut + ": the router cannot read the answer of the provider: unexpected EOF",
		requestCut:   cut,
	} {
		client, armed := answersAt(srv.Client(), path, what, true)
		scheme := s.scheme(client, oauth2code.Config{})
		armed.Store(true)
		ctx, cancel := endings[0].make(s.ctx)

		_, err := scheme.Begin(ctx, core.BeginInput{Ref: s.ref, Manifest: s.registering(srv), RedirectURI: fakeprovider.RedirectURI})
		cancel()

		s.Require().ErrorIs(err, oauth2code.ErrRegistration, what.String())
		s.Contains(err.Error(), path+"?tok="+query, what.String())
		s.Equal(logged, core.LoggedError(err), what.String())
	}
}

// The log line of a discovery whose answer is unreadable as the deadline fires names the
// deadline and the read error.
func (s *OAuth2CodeSuite) TestAnUnreadableAnswerAsTheDeadlineFiresAtDiscoveryLogsTheDeadlineAndTheReadError() {
	err := s.beginWithADeadline(resourceAtThePath, unreadableOK, true)

	s.Equal(unreadableAsTheDeadlineFires, core.LoggedError(err))
}

// The log line of a code exchange whose answer is unreadable as the deadline fires names the
// deadline and the read error.
func (s *OAuth2CodeSuite) TestAnUnreadableTokenAnswerAsTheDeadlineFiresLogsTheDeadlineAndTheReadError() {
	srv := fakeprovider.New(s.T())
	resolved := s.preregistered(srv)
	client, armed := answersAt(srv.Client(), fakeprovider.PathToken, unreadableOK, true)
	scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
	out, callback := s.consent(srv, scheme, resolved)
	armed.Store(true)
	ctx, cancel := endings[0].make(s.ctx)
	defer cancel()

	_, _, err := scheme.Complete(ctx, core.CompleteInput{Ref: s.ref, Manifest: resolved, State: out.State, Query: callback})

	s.Equal(unreadableAsTheDeadlineFires, core.LoggedError(err))
	s.ErrorIs(err, io.ErrUnexpectedEOF, "the error still holds the read error")
}

// A registration answer that fails with its context live is the provider's fault, as before.
func (s *OAuth2CodeSuite) TestARegistrationAnswerThatFailsInTimeKeepsItsRefusal() {
	for what, text := range map[answer]string{
		emptyOK:      "the provider did not register an OAuth client: the answer of the provider is not valid JSON",
		unreadableOK: "the provider did not register an OAuth client: the router cannot read the answer of the provider",
	} {
		srv, _ := s.registrar(http.StatusCreated, `{}`)
		client, armed := answersAt(srv.Client(), registerPath, what, false)
		scheme := s.scheme(client, oauth2code.Config{})
		armed.Store(true)

		_, err := scheme.Begin(s.ctx, core.BeginInput{Ref: s.ref, Manifest: s.registering(srv), RedirectURI: fakeprovider.RedirectURI})

		s.Require().ErrorIs(err, oauth2code.ErrRegistration, what.String())
		s.Equal(text, err.Error())
		_, network := errors.AsType[net.Error](err)
		s.False(network, what.String())
	}
}

// A code exchange whose answer fails as the caller's context ends reports the context's error, as
// an exchange the context cuts does.
func (s *OAuth2CodeSuite) TestATokenAnswerThatFailsAsTheContextEndsNamesTheContextAtTheCodeExchange() {
	s.eachEnding([]answer{emptyOK, unreadableOK, requestCut}, func(what answer, ctx context.Context, want error, label string) {
		srv := fakeprovider.New(s.T())
		resolved := s.preregistered(srv)
		client, armed := answersAt(srv.Client(), fakeprovider.PathToken, what, true)
		scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
		out, callback := s.consent(srv, scheme, resolved)
		armed.Store(true)

		_, _, err := scheme.Complete(ctx, core.CompleteInput{Ref: s.ref, Manifest: resolved, State: out.State, Query: callback})

		s.requireEndedBy(err, want, label)
	})
}

// A refresh whose answer fails as the caller's context ends reports the context's error, and is
// still Uncertain: the provider may have rotated the refresh token.
func (s *OAuth2CodeSuite) TestATokenAnswerThatFailsAsTheContextEndsNamesTheContextAtTheRefresh() {
	s.eachEnding([]answer{emptyOK, unreadableOK}, func(what answer, ctx context.Context, want error, label string) {
		srv := fakeprovider.New(s.T())
		resolved := s.preregistered(srv)
		client, armed := answersAt(srv.Client(), fakeprovider.PathToken, what, true)
		scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
		stored, _, err := s.connect(srv, scheme, resolved)
		s.Require().NoError(err, label)
		armed.Store(true)

		s.now = s.now.Add(fakeprovider.AccessTTL)
		_, _, err = scheme.Retrieve(ctx, stored, resolved, core.RetrieveOptions{})

		s.requireEndedBy(err, want, label)
		s.Equal(core.OutcomeUncertain, s.outcome(err).Kind, label)
	})
}

// With its context live, an answer that fails at a token endpoint says what the provider did, and
// names no context.
func (s *OAuth2CodeSuite) TestATokenAnswerThatFailsInTimeNamesNoContext() {
	for what, text := range map[answer]string{emptyOK: "oauth2code: token: HTTP 200: not a JSON object: EOF", unreadableOK: "oauth2code: token: the router cannot read the answer of the provider"} {
		srv := fakeprovider.New(s.T())
		resolved := s.preregistered(srv)
		client, armed := answersAt(srv.Client(), fakeprovider.PathToken, what, false)
		scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
		out, callback := s.consent(srv, scheme, resolved)
		armed.Store(true)

		_, _, err := scheme.Complete(s.ctx, core.CompleteInput{Ref: s.ref, Manifest: resolved, State: out.State, Query: callback})

		s.Require().Error(err, what.String())
		s.Equal(text, err.Error(), what.String())
		s.NotErrorIs(err, context.DeadlineExceeded, what.String())
		s.NotErrorIs(err, context.Canceled, what.String())
	}
}

// A refresh whose answer fails while its context is live is Uncertain, and its error says what
// the provider did and does not mention a context.
func (s *OAuth2CodeSuite) TestARefreshAnswerThatFailsInTimeNamesNoContext() {
	for what, text := range map[answer]string{
		emptyOK:      "uncertain: oauth2code: refresh: HTTP 200 without a readable token",
		unreadableOK: "uncertain: oauth2code: refresh: the router cannot read the answer of the provider",
	} {
		srv := fakeprovider.New(s.T())
		resolved := s.preregistered(srv)
		client, armed := answersAt(srv.Client(), fakeprovider.PathToken, what, false)
		scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
		stored, _, err := s.connect(srv, scheme, resolved)
		s.Require().NoError(err, what.String())
		armed.Store(true)

		s.now = s.now.Add(fakeprovider.AccessTTL)
		_, _, err = scheme.Retrieve(s.ctx, stored, resolved, core.RetrieveOptions{})

		s.Equal(core.OutcomeUncertain, s.outcome(err).Kind, what.String())
		s.Equal(text, err.Error(), what.String())
		s.NotErrorIs(err, context.DeadlineExceeded, what.String())
		s.NotErrorIs(err, context.Canceled, what.String())
	}
}

// A revocation whose answer is unreadable as the context ends reports the context's error. A
// 200 with no body is the provider's answer, and RFC 7009 section 2.2 has no body in it, so it
// still revokes.
func (s *OAuth2CodeSuite) TestATokenAnswerThatFailsAsTheContextEndsNamesTheContextAtTheRevocation() {
	s.eachEnding([]answer{unreadableOK}, func(what answer, ctx context.Context, want error, label string) {
		srv := fakeprovider.New(s.T())
		resolved := s.preregistered(srv)
		resolved.Endpoints["revoke"] = srv.URL + fakeprovider.PathRevoke
		client, armed := answersAt(srv.Client(), fakeprovider.PathRevoke, what, true)
		scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
		stored, _, err := s.connect(srv, scheme, resolved)
		s.Require().NoError(err, label)
		armed.Store(true)

		err = scheme.Revoke(ctx, stored, resolved)

		s.requireEndedBy(err, want, label)
	})
	srv := fakeprovider.New(s.T())
	resolved := s.preregistered(srv)
	resolved.Endpoints["revoke"] = srv.URL + fakeprovider.PathRevoke
	client, armed := answersAt(srv.Client(), fakeprovider.PathRevoke, emptyOK, true)
	scheme := s.scheme(client, oauth2code.Config{Clients: s.operator(srv), Now: s.clock})
	stored, _, err := s.connect(srv, scheme, resolved)
	s.Require().NoError(err)
	armed.Store(true)
	ctx, cancel := endings[0].make(s.ctx)
	defer cancel()

	s.NoError(scheme.Revoke(ctx, stored, resolved))
}
