// Package metagraph sends requests to Meta's Graph API (https://developers.facebook.com/docs/graph-api/overview)
// with an HTTP client its caller gives it. It knows Graph's host and version, follows Graph's paging and
// reads Meta's error answer. It does not decide what a request means, such as a WhatsApp template: the caller does.
package metagraph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// host is Graph's host. The token goes with every request, so a paging link on any other host is
// not followed.
const host = "graph.facebook.com"

// version is the Graph API version the router calls. whatsapp.yaml's reply URL posts to the same
// one, v25.0, so the reads and the sends of a line use one version.
const version = "v25.0"

// tokenParameter is the query parameter Graph reads an access token from: «GET
// https://graph.facebook.com/me?access_token=ACCESS-TOKEN» (https://developers.facebook.com/docs/graph-api/overview).
const tokenParameter = "access_token"

// MaxPages bounds how many pages one read follows, since every page is another request with the
// token. The bound of 10 is our choice.
const MaxPages = 10

// ErrMorePages is the error of a read that reached MaxPages while Meta still named a next page.
var ErrMorePages = fmt.Errorf("metagraph: Meta has more than %d pages for this read", MaxPages)

// errUnshownFailure stands for an error of client.Do whose text can hold a URL.
var errUnshownFailure = errors.New("the request failed, and its error text is left out because it can contain a URL")

// Client sends requests to Graph for one connection.
type Client struct {
	http    *http.Client
	timeout time.Duration
}

// New returns a Client that sends each request with client, within timeout. client must be the
// connection's own (core.Transports.Client), because it puts the token on each request and checks
// where the request goes. This package builds no client of its own.
func New(client *http.Client, timeout time.Duration) Client {
	return Client{http: client, timeout: timeout}
}

// Answer is Meta's answer to one request. Body holds at most core.MaxAnswerBytes of it, and the body of
// Response is closed.
type Answer struct {
	Response *http.Response
	Body     []byte
}

// OK is whether Meta took the request: any 2xx status.
func (a Answer) OK() bool {
	return a.Response.StatusCode >= 200 && a.Response.StatusCode <= 299
}

// Pages reads path (such as "<waba_id>/message_templates") with query, then each page after it
// (paging.next, https://developers.facebook.com/docs/graph-api/results). It stops after the last
// page, after an answer that is not OK, and after an error. When Meta still names a next page
// after MaxPages pages, the last value is ErrMorePages. path is put in the URL as it is, so the
// caller escapes each id in it.
func (c Client) Pages(ctx context.Context, path string, query url.Values) iter.Seq2[Answer, error] {
	return func(yield func(Answer, error) bool) {
		target := "https://" + host + "/" + version + "/" + path + "?" + query.Encode()
		for range MaxPages {
			answer, err := c.do(ctx, http.MethodGet, target, nil)
			if !yield(answer, err) || err != nil || !answer.OK() {
				return
			}
			target, err = nextPage(answer.Body)
			if err != nil {
				yield(Answer{}, err)
				return
			}
			if target == "" {
				return
			}
		}
		yield(Answer{}, stack.Wrap(ErrMorePages))
	}
}

// Post posts body, which is JSON, to target. target is a whole URL, such as the reply URL of the
// connection's manifest.
func (c Client) Post(ctx context.Context, target string, body []byte) (Answer, error) {
	return c.do(ctx, http.MethodPost, target, body)
}

// Refusal is what Meta's error answer says, without its message: {"error": {"message", "type",
// "code", "error_subcode", "fbtrace_id", "error_data": {"details"}}}
// (https://developers.facebook.com/documentation/business-messaging/whatsapp/support/error-codes).
// Meta's message and details are left out because they can hold a person's text or a URL with a
// token.
type Refusal struct {
	Code    int
	Subcode int
	// TraceID is Meta's fbtrace_id, which Meta's support asks for.
	TraceID string
	// Message is Meta's message of the error, such as "(#131030) Recipient phone number not in
	// allowed list". It may quote the request, so it is never logged.
	Message string
}

// ReadRefusal reads Meta's error answer from body. It is false when body is not one or has no
// code (or code 0), such as a gateway's error page.
func ReadRefusal(body []byte) (Refusal, bool) {
	var refused struct {
		Error struct {
			Code      int    `json:"code"`
			Subcode   int    `json:"error_subcode"`
			FbtraceID string `json:"fbtrace_id"`
			Message   string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &refused) != nil || refused.Error.Code == 0 {
		return Refusal{}, false
	}
	return Refusal{Code: refused.Error.Code, Subcode: refused.Error.Subcode, TraceID: refused.Error.FbtraceID, Message: refused.Error.Message}, true
}

// nextPage is the URL of the page after answer, or "" on the last page.
// Meta writes it as a whole URL and the client sends its token to it, so only Graph's own host
// over HTTPS is followed, and a link with user info before the host is refused.
// Graph's paging links repeat the request's query (https://developers.facebook.com/docs/graph-api/results),
// and Graph's own examples put the token in it as access_token. The client sends the token in the
// Authorization header, so Meta's links should hold none.
// An access_token in a link is dropped anyway, and a query that cannot be read is refused, so no
// error or log line that names the URL can hold a token.
func nextPage(answer []byte) (string, error) {
	var page struct {
		Paging struct {
			Next string `json:"next"`
		} `json:"paging"`
	}
	if err := json.Unmarshal(answer, &page); err != nil {
		return "", stack.Wrap(fmt.Errorf("metagraph: read paging: %w", err))
	}
	if page.Paging.Next == "" {
		return "", nil
	}
	link, err := url.Parse(page.Paging.Next)
	if err != nil || link.Scheme != "https" || link.Host != host || link.User != nil {
		return "", stack.Wrap(errors.New("metagraph: paging.next is not a Graph API URL"))
	}
	// Query() silently drops a pair it cannot read, such as one split by a semicolon, and that
	// pair could be the token: a query that does not parse is refused instead.
	query, err := url.ParseQuery(link.RawQuery)
	if err != nil {
		return "", stack.Wrap(errors.New("metagraph: paging.next has a query that cannot be read"))
	}
	if query.Has(tokenParameter) {
		query.Del(tokenParameter)
		link.RawQuery = query.Encode()
	}
	return link.String(), nil
}

// do sends one request to Meta and reads its answer, up to core.MaxAnswerBytes. A failed request's
// error names the host alone: from the second page on, the URL is the paging.next Meta wrote, and
// a token can be in it.
func (c Client) do(ctx context.Context, method, target string, body []byte) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return Answer{}, stack.Wrap(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return Answer{}, stack.Wrap(fmt.Errorf("metagraph: %s on %s: %w", method, request.URL.Host, requestFailure(err)))
	}
	defer response.Body.Close() //nolint:errcheck // the answer has been read
	answer, err := io.ReadAll(io.LimitReader(response.Body, core.MaxAnswerBytes))
	if err != nil {
		return Answer{}, stack.Wrap(err)
	}
	return Answer{Response: response, Body: answer}, nil
}

// requestFailure returns err without the URL that a *url.Error names. It keeps only a cancelled
// context or a net.Error, which name a host at most. It replaces every other error, because net/http
// can quote an unparsable redirect Location header in its text, and the provider writes that header.
func requestFailure(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		err = failed.Err
	}
	// A transport that makes a request of its own, such as a token refresh, can return its
	// *url.Error inside this one, and a *url.Error is a net.Error too.
	if errors.As(err, &failed) {
		return errUnshownFailure
	}
	var network net.Error
	if errors.Is(err, context.Canceled) || errors.As(err, &network) {
		return err
	}
	return errUnshownFailure
}
