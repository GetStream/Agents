package conversation

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
)

// FlushSuite writes a conversation's queued writes to Chat in memory while something else
// takes writes off the queue.
type FlushSuite struct {
	suite.Suite
	chat    *chattest.Server
	service *Service
	conv    *Conversation
	channel string
}

func TestFlushSuite(t *testing.T) {
	suite.Run(t, new(FlushSuite))
}

func (s *FlushSuite) SetupTest() {
	s.chat = chattest.NewServer(s.T())
	s.service = NewForChat(s.chat.Client)
	s.T().Cleanup(s.service.Close)
	s.channel = "flush-" + uuid.NewString()
	conv, _, _, err := s.service.CreateInApp(context.Background(), 0, "customer", "agent", "agent:"+s.channel, "", "", nil, "")
	s.Require().NoError(err)
	s.conv = conv
}

// A write dropped while the one before it is being sent is taken off once that send is
// answered, and every other write is still sent, each once.
func (s *FlushSuite) TestDroppingTheWriteBeingSentNeverDropsTheOneAfterIt() {
	waiting, release := s.chat.Hold("/message")
	receipt, err := s.conv.BeginCommand("first", "hello", "")
	s.Require().NoError(err)
	<-waiting

	dropped := make(chan struct{})
	go func() {
		s.conv.dropPending(map[string]bool{receipt.UserMessageID: true})
		close(dropped)
	}()
	select {
	case <-dropped:
		s.Fail("the drop did not wait for the write being sent")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	<-dropped

	s.Eventually(func() bool { return len(s.service.pending("customer", "agent:"+s.channel)) == 0 }, 5*time.Second, 10*time.Millisecond)
	s.Equal([]string{receipt.UserMessageID, receipt.AssistantMessageID}, s.chat.Visible(s.channel))
}

// written waits until nothing is left to write.
func (s *FlushSuite) written() {
	s.Require().Eventually(func() bool { return len(s.service.pending("customer", "agent:"+s.channel)) == 0 }, 5*time.Second, 10*time.Millisecond)
}

// creates is how many times a new message was sent to Chat.
func (s *FlushSuite) creates() int {
	sent := 0
	for _, request := range s.chat.Requests(s.chat.Key) {
		if request.Method == http.MethodPost && strings.HasSuffix(request.Path, "/message") {
			sent++
		}
	}
	return sent
}

func (s *FlushSuite) TestAQuestionTooLargeForARequestIsStoredCutAndItsReplyIsStored() {
	_, err := s.conv.BeginCommand("first", strings.Repeat("a line\n", 20000), "")
	s.Require().NoError(err)
	s.conv.Observe(agent.ResponseDelta{Text: "Done."})
	s.conv.Observe(agent.Responded{})
	s.written()

	texts := s.chat.Messages(s.channel)
	s.Require().Len(texts, 2)
	s.True(strings.HasPrefix(texts[0], "a line\n"))
	s.True(strings.HasSuffix(texts[0], textTrimmed))
	s.Equal(maxMessageText, utf8.RuneCountInString(texts[0]))
	s.Equal("Done.", texts[1])
	s.Equal(2, s.creates())
}

// Stream answers a text of too many characters with success and does not store it, so the text is
// cut even when the request is small enough.
func (s *FlushSuite) TestAQuestionOfTooManyCharactersIsStoredCut() {
	_, err := s.conv.BeginCommand("first", strings.Repeat("a", maxMessageText+1), "")
	s.Require().NoError(err)
	s.written()

	s.Equal(maxMessageText, utf8.RuneCountInString(s.chat.Messages(s.channel)[0]))
}

// The request is measured in bytes of JSON, which a character can take several of.
func (s *FlushSuite) TestAQuestionOfWideCharactersIsCutByItsBytes() {
	_, err := s.conv.BeginCommand("first", strings.Repeat("\u8a9e", 40000), "")
	s.Require().NoError(err)
	s.written()

	text := s.chat.Messages(s.channel)[0]
	s.True(strings.HasSuffix(text, textTrimmed))
	s.Greater(len(text), 90<<10)
	s.True(utf8.ValidString(text))
}

func (s *FlushSuite) TestAQuestionAtTheLimitIsStoredWhole() {
	question := strings.Repeat("a", maxMessageText)
	_, err := s.conv.BeginCommand("first", question, "")
	s.Require().NoError(err)
	s.written()

	s.Equal(question, s.chat.Messages(s.channel)[0])
}

// The answer of this reply starts past the cut. Defect caught: a stored message whose answer
// starts after its text ends, which a reopened conversation cannot read.
func (s *FlushSuite) TestAReplyTooLargeIsStoredCutAndReadBack() {
	receipt, err := s.conv.BeginCommand("first", "Write a book", "")
	s.Require().NoError(err)
	s.conv.Observe(agent.ResponseDelta{Text: strings.Repeat("word ", 30000)})
	s.conv.mu.Lock()
	s.conv.data.Current.AnswerStart = 140000
	s.conv.mu.Unlock()
	s.conv.Observe(agent.Responded{})
	s.written()

	stored := s.chat.Stored(s.channel)[1]
	s.Equal(maxMessageText, utf8.RuneCountInString(stored["text"].(string)))
	read, err := messageFromWire(receipt.AssistantMessageID, stored["text"].(string), stored["custom"].(map[string]any))
	s.Require().NoError(err)
	s.Equal("completed", read.State)
}

func (s *FlushSuite) TestAWriteRefusedForGoodIsSentOnceAndTheNextCommandIsStored() {
	s.chat.RefuseWith(http.MethodPost, "/message", chattest.Refusal{Status: http.StatusRequestEntityTooLarge, Code: 22, Message: "too large"})
	_, err := s.conv.BeginCommand("first", "hello", "")
	s.Require().NoError(err)
	s.conv.Observe(agent.ResponseDelta{Text: "Hi."})
	s.conv.Observe(agent.Responded{})
	s.written()
	s.Equal(2, s.creates(), "the question and the reply, once each")
	s.False(current(s.conv).Saved)

	s.chat.Heal(http.MethodPost, "/message")
	_, err = s.conv.BeginCommand("second", "still there?", "")
	s.Require().NoError(err)
	s.written()
	s.Equal([]string{"still there?", ""}, s.chat.Messages(s.channel))
}

// A refused credential can be replaced, so its writes are kept.
func (s *FlushSuite) TestAWriteRefusedForItsCredentialIsKeptAndSentAgain() {
	s.chat.FailWith(http.MethodPost, "/message", http.StatusUnauthorized)
	_, err := s.conv.BeginCommand("first", "hello", "")
	s.Require().NoError(err)
	s.Eventually(func() bool { return s.creates() > 0 }, 5*time.Second, 10*time.Millisecond)

	s.chat.Heal(http.MethodPost, "/message")
	s.written()
	s.Equal([]string{"hello", ""}, s.chat.Messages(s.channel))
}

// Defect caught: a template sent whose mark was given up rather than stored, which a delivery
// tried again would send a second time.
func (s *FlushSuite) TestATemplateMarkRefusedForGoodRefusesTheSend() {
	receipt, err := s.conv.BeginCommand("first", "hello", "")
	s.Require().NoError(err)
	s.written()
	reply, may := s.conv.MaySendTemplate()
	s.Require().True(may)
	s.chat.FailWith(http.MethodPut, "/"+receipt.AssistantMessageID, http.StatusBadRequest)

	s.Error(s.conv.MarkTemplateUnconfirmed(reply))

	s.chat.Heal(http.MethodPut, "/"+receipt.AssistantMessageID)
	s.NoError(s.conv.MarkTemplateUnconfirmed(reply))
}
