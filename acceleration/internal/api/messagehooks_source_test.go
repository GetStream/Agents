package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"
)

// MessageSourceSuite reads the router's mark on a message.new as Stream delivers it, with the
// message's custom fields at the top level: a message that has the mark is the router's own,
// and any other is somebody writing to the agent.
type MessageSourceSuite struct {
	suite.Suite
}

func TestMessageSourceSuite(t *testing.T) {
	suite.Run(t, new(MessageSourceSuite))
}

// sent is a message.new with text in an agent channel, its custom fields given as raw JSON
// members of the message.
func (s *MessageSourceSuite) sent(custom string) messageEvent {
	var event messageEvent
	s.Require().NoError(json.Unmarshal([]byte(fmt.Sprintf(
		`{"channel_type":"agent","channel_id":"chat-1","message":{"id":"m","text":"Where is my order?","user":{"id":"sam"}%s}}`,
		custom)), &event))
	return event
}

func (s *MessageSourceSuite) TestAMessageWithNoCustomFieldsIsAddressed() {
	s.True(addressed(s.sent("")))
}

func (s *MessageSourceSuite) TestAMessageWithTheCustomersOwnSourceIsAddressed() {
	s.True(addressed(s.sent(`,"source":"crm"`)))
}

func (s *MessageSourceSuite) TestAMessageWithTheCustomersOwnSourceOfAgentIsAddressed() {
	s.True(addressed(s.sent(`,"source":"agent"`)))
}

func (s *MessageSourceSuite) TestAMessageTheRouterWroteIsNotAddressed() {
	s.False(addressed(s.sent(`,"stream_agents_source":"agent","source":"agent"`)))
}

func (s *MessageSourceSuite) TestAMessageWithOnlyTheRoutersMarkIsNotAddressed() {
	s.False(addressed(s.sent(`,"stream_agents_source":"speech"`)))
}

func (s *MessageSourceSuite) TestAnEmptyMarkIsStillTheRouters() {
	s.False(addressed(s.sent(`,"stream_agents_source":""`)))
}

func (s *MessageSourceSuite) TestANullMarkIsStillTheRouters() {
	s.False(addressed(s.sent(`,"stream_agents_source":null`)))
}

func (s *MessageSourceSuite) TestAMarkOfAnotherTypeIsStillTheRouters() {
	s.False(addressed(s.sent(`,"stream_agents_source":{"kind":"agent"}`)))
}
