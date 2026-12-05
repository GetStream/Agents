package channelbridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TemplateAnswersSuite is how the bridge reads Meta's answers about templates: the page after
// one, and an error answer. Sending a template end to end is WhatsAppChannelSuite's in
// internal/api.
type TemplateAnswersSuite struct {
	suite.Suite
}

func TestTemplateAnswersSuite(t *testing.T) {
	suite.Run(t, new(TemplateAnswersSuite))
}

// The last page has no paging.next, or no paging at all.
func (s *TemplateAnswersSuite) TestTheLastPageHasNoNext() {
	for _, answer := range []string{`{"data": []}`, `{"data": [], "paging": {"cursors": {"before": "a", "after": "b"}}}`} {
		next, err := nextPage([]byte(answer))

		s.NoError(err, answer)
		s.Empty(next, answer)
	}
}

// A next page on Graph's own host over HTTPS is followed as Meta wrote it.
func (s *TemplateAnswersSuite) TestANextPageOnGraphIsFollowed() {
	next, err := nextPage([]byte(`{"paging": {"next": "https://graph.facebook.com/v25.0/1/message_templates?name=a&after=MjQZD%3D"}}`))

	s.Require().NoError(err)
	s.Equal("https://graph.facebook.com/v25.0/1/message_templates?name=a&after=MjQZD%3D", next)
}

// A token in a next page's query is dropped, since the client sends its own in a header and an
// error that names the URL would hold it. Defect caught: page 2 times out and the error, the log
// and the model's tool result hold the line's token.
func (s *TemplateAnswersSuite) TestATokenInANextPageIsDropped() {
	next, err := nextPage([]byte(`{"paging": {"next": "https://graph.facebook.com/v25.0/1/message_templates?access_token=synthetic-token&after=MjQZD"}}`))

	s.Require().NoError(err)
	s.Equal("https://graph.facebook.com/v25.0/1/message_templates?after=MjQZD", next)
}

// A next page whose query cannot be read is refused, since the pair the reader would drop could
// be the token, and the URL would then reach Meta, the error and the log with it. Defect caught:
// the query is read with Query(), which drops an unreadable pair, so «access_token=...;x=1» keeps
// the token.
func (s *TemplateAnswersSuite) TestANextPageWhoseQueryCannotBeReadIsRefused() {
	for _, query := range []string{"access_token=synthetic-token;x=1&after=b", "after=b&access_token=synthetic-token%zz", "after=b;access_token=synthetic-token"} {
		next, err := nextPage([]byte(`{"paging": {"next": "https://graph.facebook.com/v25.0/1/message_templates?` + query + `"}}`))

		s.Require().Error(err, query)
		s.NotContains(err.Error(), "synthetic-token", query)
		s.Empty(next, query)
	}
}

// A request that fails names the host alone, whatever net/http says about the failure. Defect
// caught: a redirect to a Location header that cannot be parsed, which net/http quotes in its
// error, reaches the error, the log and the model's tool result.
func (s *TemplateAnswersSuite) TestARequestThatFailsNamesOnlyTheHost() {
	badLocation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://other.example/%zz?marker=synthetic-marker")
		w.WriteHeader(http.StatusFound)
	}))
	defer badLocation.Close()

	_, _, err := (&Bridge{}).metaRequest(s.T().Context(), http.DefaultClient, http.MethodGet, badLocation.URL+"/page?after=b", nil)

	s.Require().Error(err)
	s.NotContains(err.Error(), "synthetic-marker")
	s.NotContains(err.Error(), "other.example")
	s.Contains(err.Error(), strings.TrimPrefix(badLocation.URL, "http://"))
}

// A media download that fails keeps the error that says why, such as a server that closed the
// connection. Defect caught: the template reads' replacement of such an error by a fixed text also
// used for a photo download, so its warn line no longer says why the photo is missing.
func (s *TemplateAnswersSuite) TestAMediaDownloadThatFailsKeepsItsCause() {
	hangsUp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, _, err := w.(http.Hijacker).Hijack()
		s.Require().NoError(err)
		s.Require().NoError(connection.Close())
	}))
	defer hangsUp.Close()

	_, err := get(s.T().Context(), http.DefaultClient, hangsUp.URL+"/media?hash=b", 1024)

	s.Require().ErrorIs(err, io.EOF)
	s.Contains(err.Error(), strings.TrimPrefix(hangsUp.URL, "http://"))
}

// A request whose transport fails with a *url.Error of a request of its own, such as a token
// refresh, does not name that request's URL. Defect caught: the inner *url.Error kept as a
// net.Error, with a URL that can hold a token.
func (s *TemplateAnswersSuite) TestARequestThatFailsInsideItsTransportNamesNoURL() {
	inner := &url.Error{Op: "Post", URL: "https://token.example/refresh?access_token=synthetic-secret", Err: errors.New("synthetic failure")}
	client := &http.Client{Transport: failingTransport{err: fmt.Errorf("refresh the token: %w", inner)}}

	_, _, err := (&Bridge{}).metaRequest(s.T().Context(), client, http.MethodGet, "https://graph.example/page", nil)

	s.Require().ErrorIs(err, errUnshownFailure)
	s.Contains(err.Error(), "the request failed, and its error text is left out because it can contain a URL")
	s.NotContains(err.Error(), "synthetic-secret")
	s.NotContains(err.Error(), "token.example")
	s.Contains(err.Error(), "graph.example")
}

// failingTransport fails every request with err, as a transport whose own request failed.
type failingTransport struct{ err error }

func (t failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, t.err }

// A request that fails to connect, or whose context was cancelled, keeps that error, since it
// names no URL. Defect caught: every failure replaced by one fixed text, so the log no longer says
// whether Meta refused the connection or the session ended.
func (s *TemplateAnswersSuite) TestARequestKeepsAConnectionOrContextError() {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	_, _, err := (&Bridge{}).metaRequest(s.T().Context(), http.DefaultClient, http.MethodGet, closed.URL+"/page?after=b", nil)
	var network net.Error
	s.Require().ErrorAs(err, &network)
	s.NotErrorIs(err, errUnshownFailure)

	ctx, cancel := context.WithCancel(s.T().Context())
	cancel()
	_, _, err = (&Bridge{}).metaRequest(ctx, http.DefaultClient, http.MethodGet, closed.URL+"/page?after=b", nil)
	s.ErrorIs(err, context.Canceled)
}

// Meta's refusals of the reads for the tool's description are logged once a minute for an app,
// and every refusal of a send, or of the read a send makes, is logged. The model is told each one.
// Defect caught: a warn on every session of a line whose token lacks a permission; a refused send
// left out of the log, with its fbtrace_id, because another was logged; or a throttle keyed by
// connection, whose map gains a key for every connection that was ever refused.
func (s *TemplateAnswersSuite) TestOnlyTheDescriptionsRefusalsAreLoggedOnceAMinute() {
	var logged bytes.Buffer
	bridge := &Bridge{logger: slog.New(slog.NewTextHandler(&logged, nil)), templateCache: newTemplateCache()}
	refused := []byte(`{"error": {"message": "synthetic", "code": 200}}`)
	refuse := func(app, connection, step string, described bool) {
		thread := store.ChannelThread{CustomerID: app, ConnectionID: connection}
		err := bridge.metaRefusal(thread, step, described, &http.Response{StatusCode: http.StatusForbidden}, refused)
		s.ErrorIs(err, harness.ErrCorrectable)
	}

	refuse("app-a", "c1", "read", true)
	refuse("app-a", "c1", "read", true)
	refuse("app-a", "c2", "read", true)
	s.Equal(1, strings.Count(logged.String(), "step=read"), "three description reads of one app")
	refuse("app-b", "c3", "read", true)
	s.Equal(2, strings.Count(logged.String(), "step=read"), "a description read of another app")

	refuse("app-a", "c1", "read", false)
	refuse("app-a", "c1", "send", false)
	refuse("app-a", "c1", "send", false)
	s.Equal(3, strings.Count(logged.String(), "step=read"), "a send's read after a description read")
	s.Equal(2, strings.Count(logged.String(), "step=send"), "two sends")
}

// The line's token goes with the next page, so a next page anywhere but Graph over HTTPS is
// refused: plain HTTP, another host, a host that only starts with Graph's, and a URL whose
// Graph part is a user name.
func (s *TemplateAnswersSuite) TestANextPageAnywhereElseIsRefused() {
	for _, next := range []string{
		"http://graph.facebook.com/v25.0/1/message_templates?after=b",
		"https://example.com/v25.0/1/message_templates?after=b",
		"https://graph.facebook.com.example/v25.0/1/message_templates?after=b",
		"https://graph.facebook.com@example.com/v25.0/1/message_templates?after=b",
		"/v25.0/1/message_templates?after=b",
	} {
		_, err := nextPage([]byte(`{"paging": {"next": "` + next + `"}}`))

		s.Error(err, next)
	}
}

// An answer that is not JSON, or whose paging is of the wrong type, has no page to follow.
func (s *TemplateAnswersSuite) TestAnAnswerItCannotReadIsAnError() {
	for _, answer := range []string{`<html>`, `{"paging": "next"}`, `{"paging": {"next": 1}}`} {
		_, err := nextPage([]byte(answer))

		s.Error(err, answer)
	}
}

// Meta's error answer is told to the model by its code, in whatsapptemplate's words. The log gets
// Meta's code, error_subcode and fbtrace_id, and never its message or details, which can hold a
// person's text or a URL with a token.
func (s *TemplateAnswersSuite) TestMetasErrorIsToldByItsCode() {
	var logged bytes.Buffer
	bridge := &Bridge{logger: slog.New(slog.NewTextHandler(&logged, nil)), templateCache: newTemplateCache()}

	err := bridge.metaRefusal(store.ChannelThread{}, "send", false, &http.Response{StatusCode: http.StatusBadRequest},
		[]byte(`{"error": {"message": "synthetic meta text https://graph.example/cb?access_token=synthetic-secret", "code": 132001, "error_subcode": 2494073, "fbtrace_id": "synthetic-trace", "error_data": {"details": "synthetic details"}}}`))

	s.True(errors.Is(err, harness.ErrCorrectable))
	s.Equal("the template does not exist on WhatsApp in this language or is not approved: use another template", err.Error())
	s.NotContains(logged.String(), "synthetic meta text")
	s.NotContains(logged.String(), "synthetic-secret")
	s.NotContains(logged.String(), "synthetic details")
	s.Contains(logged.String(), "code=132001")
	s.Contains(logged.String(), "error_subcode=2494073")
	s.Contains(logged.String(), "fbtrace_id=synthetic-trace")
}

// An answer with no error code, such as a gateway's 502 page, an empty body or an error with
// code 0, is the router's failure: the model is told only that the tool failed.
func (s *TemplateAnswersSuite) TestAnAnswerWithNoErrorCodeIsNotTheModels() {
	bridge := &Bridge{logger: slog.New(slog.DiscardHandler)}
	for _, answer := range []string{`<html>Bad Gateway</html>`, ``, `{"error": {"message": "x", "code": 0}}`, `{"error": "x"}`} {
		err := bridge.metaRefusal(store.ChannelThread{}, "read", false, &http.Response{StatusCode: http.StatusBadGateway}, []byte(answer))

		s.Error(err, answer)
		s.False(errors.Is(err, harness.ErrCorrectable), answer)
	}
}

// An organization that may not pay is held back as the sandbox holds a person back: the model is
// told not to send the template again, not that the tool failed.
func (s *TemplateAnswersSuite) TestAnUnpaidOrganizationIsToldAsHeldBack() {
	err := templateHeldBack(fmt.Errorf("%w: %w", dlc.ErrUnpaid, policy.ErrNoCredits))

	s.True(errors.Is(err, harness.ErrCorrectable), "%v", err)
	s.Contains(err.Error(), "this WhatsApp line cannot send to this person now")
}

// A store that fails while the opt-out and sandbox checks read is the router's failure: the
// model is told only that the tool failed, never the store's text.
func (s *TemplateAnswersSuite) TestAStoreThatFailsTheChecksIsNotTheModels() {
	err := templateHeldBack(stack.Wrap(errors.New("dial tcp 10.0.0.5:5432: connection refused")))

	s.False(errors.Is(err, harness.ErrCorrectable))
	s.Equal("the tool failed", harness.ToolFailure(err))
}

// An error that is not a whatsapptemplate refusal, such as an answer from Meta that is not
// JSON, stays the router's.
func (s *TemplateAnswersSuite) TestOnlyATemplateRefusalIsTheModels() {
	err := correctable(fmt.Errorf("whatsapptemplate: read message_templates: %w", errors.New("invalid character '<'")))

	s.False(errors.Is(err, harness.ErrCorrectable))
	s.Equal("the tool failed", harness.ToolFailure(err))
}
