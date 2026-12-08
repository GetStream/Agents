package channelbridge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/metagraph"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TemplateAnswersSuite is how the bridge reads Meta's answers about templates: what the model and
// the log are told of an error answer, and of a check that holds a template back, and how a photo
// download fails. The requests to Graph and its paging are metagraph's (ClientSuite). Sending a
// template end to end is WhatsAppChannelSuite's in internal/api.
type TemplateAnswersSuite struct {
	suite.Suite
}

func TestTemplateAnswersSuite(t *testing.T) {
	suite.Run(t, new(TemplateAnswersSuite))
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

// A template read and a template send ask Meta for the same URLs, headers and bodies as before
// the requests moved to metagraph: the expected lines are those the bridge of b346b8757 sent for
// the same answers. Defect caught: a moved request that asks another version or path, keeps the
// token in the next page, or posts without the JSON Content-Type.
func (s *TemplateAnswersSuite) TestAReadAndASendAskMetaWhatTheyAskedBefore() {
	meta := &graphAnswers{answers: []string{
		`{"data": [{"name": "order_update_x", "language": "en_US"}], "paging": {"next": "https://graph.facebook.com/v25.0/100000000000001/message_templates?access_token=synthetic&after=QVFI&name=order_update&language=en_US"}}`,
		`{"data": [{"name": "order_update", "language": "en_US", "status": "APPROVED", "category": "UTILITY", "components": [{"type": "BODY", "text": "Hi {{1}}"}]}]}`,
		`{"messages": [{"id": "wamid.synthetic"}]}`,
	}}
	line := graph{meta: metagraph.New(&http.Client{Transport: meta}, time.Minute)}
	bridge := &Bridge{}

	template, err := bridge.readTemplate(s.T().Context(), line, store.ChannelThread{}, "100000000000001", "order_update", "en_US", false)
	s.Require().NoError(err)
	id, err := bridge.postTemplate(s.T().Context(), line, store.ChannelThread{}, "https://graph.facebook.com/v25.0/200000000000001/messages", []byte(`{"to":"x"}`))
	s.Require().NoError(err)

	s.Equal("order_update", template.Name)
	s.Equal("wamid.synthetic", id)
	s.Equal([]string{
		`GET https://graph.facebook.com/v25.0/100000000000001/message_templates?fields=name%2Clanguage%2Cstatus%2Ccategory%2Ccomponents&language=en_US&name=order_update content-type="" content-length=0 body=`,
		`GET https://graph.facebook.com/v25.0/100000000000001/message_templates?after=QVFI&language=en_US&name=order_update content-type="" content-length=0 body=`,
		`POST https://graph.facebook.com/v25.0/200000000000001/messages content-type="application/json" content-length=10 body={"to":"x"}`,
	}, meta.asked)
}

// A read that reaches the page bound says which template it was looking for. Defect caught: the log
// line of a read that hit the bound lost the template's name and language, which tell an operator
// what the model asked for, so only "Meta has more than 10 pages" was left.
func (s *TemplateAnswersSuite) TestAReadThatHitsThePageBoundNamesTheTemplate() {
	page := `{"data": [{"name": "order_update_x", "language": "en_US"}], "paging": {"next": "https://graph.facebook.com/v25.0/100000000000001/message_templates?after=QVFI"}}`
	meta := &graphAnswers{answers: slices.Repeat([]string{page}, metagraph.MaxPages)}
	line := graph{meta: metagraph.New(&http.Client{Transport: meta}, time.Minute)}

	_, err := (&Bridge{}).readTemplate(s.T().Context(), line, store.ChannelThread{}, "100000000000001", "order_update", "en_US", false)

	s.ErrorContains(err, `template "order_update" in "en_US" is not in the first 10 pages of the account's templates`)
	s.ErrorIs(err, metagraph.ErrMorePages)
	s.Len(meta.asked, metagraph.MaxPages)
}

// A send Meta answers with an empty message id is not confirmed. Defect caught: an id of "" taken
// as Meta's, so the run counts as delivered with no message behind it.
func (s *TemplateAnswersSuite) TestASendAnsweredWithAnEmptyMessageIDIsNotConfirmed() {
	meta := &graphAnswers{answers: []string{`{"messages": [{"id": ""}]}`}}
	line := graph{meta: metagraph.New(&http.Client{Transport: meta}, time.Minute)}

	_, err := (&Bridge{}).postTemplate(s.T().Context(), line, store.ChannelThread{}, "https://graph.facebook.com/v25.0/200000000000001/messages", []byte(`{}`))

	s.ErrorContains(err, "no message id")
}

// A send that Meta does not answer ends at sendTimeout, and the router reports it as a failure. This
// pins the bound graphOf gives metagraph, which is a second bound behind the connection client's
// 10 s timeout in the router (cmd/router connectorHTTPTimeout). The test's client has no such
// timeout, so this bound is the only one that can end the send. Defect caught: graphOf passing
// a longer bound, such as an hour, so that nothing here stops a send that waits for Meta.
func (s *TemplateAnswersSuite) TestASendMetaDoesNotAnswerEndsAtTheSendTimeout() {
	synctest.Test(s.T(), func(t *testing.T) {
		line, held := s.lineWhereMetaDoesNotAnswer()
		started := time.Now()

		_, err := (&Bridge{}).postTemplate(t.Context(), line, store.ChannelThread{},
			"https://graph.facebook.com/v25.0/200000000000001/messages", []byte(`{}`))

		s.Require().ErrorIs(err, context.DeadlineExceeded)
		s.Equal(sendTimeout, time.Since(started))
		s.Equal(1, held.asked, "the request reached Meta and was held there")
	})
}

// The read a send makes before it posts has the same bound. Defect caught: the same as the send's:
// graphOf passing a longer bound, so that nothing here stops a template read that waits for Meta.
func (s *TemplateAnswersSuite) TestTheReadASendMakesEndsAtTheSendTimeoutWhenMetaDoesNotAnswer() {
	synctest.Test(s.T(), func(t *testing.T) {
		line, held := s.lineWhereMetaDoesNotAnswer()
		started := time.Now()

		_, err := (&Bridge{}).readTemplate(t.Context(), line, store.ChannelThread{}, "100000000000001", "order_update", "en_US", false)

		s.Require().ErrorIs(err, context.DeadlineExceeded)
		s.Equal(sendTimeout, time.Since(started))
		s.Equal(1, held.asked, "the request reached Meta and was held there")
	})
}

// lineWhereMetaDoesNotAnswer is the graph SendTemplate builds with graphOf, on a client whose requests
// Meta holds until their context ends. It needs no socket, so it runs in a synctest bubble, where the
// timeout runs out at once; a loopback server would keep the fake clock from moving.
func (s *TemplateAnswersSuite) lineWhereMetaDoesNotAnswer() (graph, *heldRequests) {
	held := &heldRequests{}
	transports, err := core.NewTransports(core.TransportsConfig{Resolver: stubResolver{},
		// The client has no Timeout on purpose: the router's 10 s would end the request first and hide sendTimeout.
		NewClient: func(_ time.Duration, _ func(http.RoundTripper) http.RoundTripper) *http.Client {
			return &http.Client{Transport: held}
		}})
	s.Require().NoError(err)
	bridge := &Bridge{transports: transports}
	return bridge.graphOf(store.ConnectorConnection{ID: "connection-1", CustomerID: "app-1"}, stubScheme{}), held
}

// heldRequests is a Graph API that takes each request and answers none, until the request's context
// ends.
type heldRequests struct {
	asked int
}

func (h *heldRequests) RoundTrip(request *http.Request) (*http.Response, error) {
	h.asked++
	<-request.Context().Done()
	return nil, request.Context().Err()
}

// graphAnswers answers each request to Graph with the next of answers, and keeps a line for each
// request: the method, the URL, the Content-Type, the length and the body.
type graphAnswers struct {
	answers []string
	asked   []string
}

func (g *graphAnswers) RoundTrip(request *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	g.asked = append(g.asked, fmt.Sprintf("%s %s content-type=%q content-length=%d body=%s", request.Method, request.URL,
		request.Header.Get("Content-Type"), request.ContentLength, body))
	answer := g.answers[0]
	g.answers = g.answers[1:]
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(answer)), Request: request}, nil
}
