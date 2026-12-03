package channelbridge

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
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
	next, err := nextPage([]byte(`{"paging": {"next": "https://graph.facebook.com/v25.0/1/message_templates?after=MjQZD&name=a"}}`))

	s.Require().NoError(err)
	s.Equal("https://graph.facebook.com/v25.0/1/message_templates?after=MjQZD&name=a", next)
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

// Meta's error answer is told to the model by its code, in whatsapptemplate's words, and its
// own message and details go only to the log.
func (s *TemplateAnswersSuite) TestMetasErrorIsToldByItsCode() {
	var logged bytes.Buffer
	bridge := &Bridge{logger: slog.New(slog.NewTextHandler(&logged, nil))}

	err := bridge.metaRefusal(store.ChannelThread{}, "send", &http.Response{StatusCode: http.StatusBadRequest},
		[]byte(`{"error": {"message": "synthetic meta text", "code": 132001, "error_data": {"details": "synthetic details"}}}`))

	s.True(errors.Is(err, harness.ErrCorrectable))
	s.Equal("the template does not exist on WhatsApp in this language or is not approved: use another template", err.Error())
	s.Contains(logged.String(), "synthetic meta text")
	s.Contains(logged.String(), "synthetic details")
	s.Contains(logged.String(), "code=132001")
}

// An answer with no error code, such as a gateway's 502 page, an empty body or an error with
// code 0, is the router's failure: the model is told only that the tool failed.
func (s *TemplateAnswersSuite) TestAnAnswerWithNoErrorCodeIsNotTheModels() {
	bridge := &Bridge{logger: slog.New(slog.DiscardHandler)}
	for _, answer := range []string{`<html>Bad Gateway</html>`, ``, `{"error": {"message": "x", "code": 0}}`, `{"error": "x"}`} {
		err := bridge.metaRefusal(store.ChannelThread{}, "read", &http.Response{StatusCode: http.StatusBadGateway}, []byte(answer))

		s.Error(err, answer)
		s.False(errors.Is(err, harness.ErrCorrectable), answer)
	}
}
