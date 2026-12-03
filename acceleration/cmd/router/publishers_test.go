package main

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

// PublishersSuite covers the receivers of the router's outbound events.
type PublishersSuite struct {
	suite.Suite
}

func TestPublishersSuite(t *testing.T) {
	suite.Run(t, new(PublishersSuite))
}

// A nil pointer inside a non-nil interface would pass every nil check and panic on its first
// event. Compared with ==, as testify's Nil also passes for a typed nil.
func (s *PublishersSuite) TestADeploymentWithoutAReceiverGetsANilInterface() {
	s.True(limitHitPublisher(nil) == nil, "limit hits")
	s.True(agentLogPublisher(nil) == nil, "agent log")
	s.True(balanceNoticeEnqueuer(nil, nil, nil) == nil, "balance notices")
	s.True(unhandledConnectorEvents(nil) == nil, "unhandled connector events")
}
