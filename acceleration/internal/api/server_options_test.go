package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/eventforward"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

func TestServerOptionsSuite(t *testing.T) {
	suite.Run(t, new(ServerOptionsSuite))
}

type ServerOptionsSuite struct {
	suite.Suite
}

// A forwarder the events route cannot reach would accept destinations and never forward.
func (s *ServerOptionsSuite) TestAServerWithAForwarderButNoConnectorEventsPublisherIsRefused() {
	_, err := NewServer(Options{
		Routers:        map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		EventForwarder: &eventforward.Forwarder{},
	})
	s.Require().ErrorContains(err, "must be set together")
}

func (s *ServerOptionsSuite) TestAServerWithAConnectorEventsPublisherButNoForwarderIsRefused() {
	_, err := NewServer(Options{
		Routers:         map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		ConnectorEvents: &eventforward.Forwarder{},
	})
	s.Require().ErrorContains(err, "must be set together")
}

func (s *ServerOptionsSuite) TestAServerWithBothOrNeitherForwarderStarts() {
	forwarder := &eventforward.Forwarder{}
	_, err := NewServer(Options{Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		EventForwarder: forwarder, ConnectorEvents: forwarder})
	s.Require().NoError(err)
	_, err = NewServer(Options{Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}}})
	s.Require().NoError(err)
}
