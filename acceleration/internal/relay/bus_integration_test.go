//go:build integration

package relay

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/rueidis"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv/redisready"
)

const clusterAddressVar = "ROUTER_TEST_REDIS_CLUSTER_ADDR"

type BusIntegrationSuite struct {
	suite.Suite
}

func TestBusIntegrationSuite(t *testing.T) {
	suite.Run(t, new(BusIntegrationSuite))
}

func (s *BusIntegrationSuite) TestMessagesArriveInOrderOnARedisCluster() {
	address := os.Getenv(clusterAddressVar)
	if address == "" {
		s.T().Skipf("%s not set", clusterAddressVar)
	}

	publisherClient, err := redisready.NewClient(rueidis.ClientOption{
		InitAddress:  []string{address},
		DisableCache: true,
	})
	s.Require().NoError(err)
	s.T().Cleanup(publisherClient.Close)

	subscriberClient, err := redisready.NewClient(rueidis.ClientOption{
		InitAddress:  []string{address},
		DisableCache: true,
	})
	s.Require().NoError(err)
	s.T().Cleanup(subscriberClient.Close)

	prefix := "relay-cluster-test:" + uuid.NewString()
	publisher, err := New(Options{Redis: publisherClient, Prefix: prefix})
	s.Require().NoError(err)
	subscriber, err := New(Options{Redis: subscriberClient, Prefix: prefix})
	s.Require().NoError(err)

	const total = 500
	received := make(chan int, total)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stopped, err := subscriber.Subscribe(ctx, subscriber.EventChannel(), func(payload []byte) {
		var seq int
		if err := json.Unmarshal(payload, &seq); err == nil {
			received <- seq
		}
	})
	s.Require().NoError(err)
	defer func() {
		cancel()
		<-stopped
	}()

	for i := range total {
		s.Require().NoError(publisher.Publish(ctx, publisher.EventChannel(), i))
	}

	deadline := time.After(10 * time.Second)
	for i := range total {
		select {
		case seq := <-received:
			s.Require().Equal(i, seq, "message %d arrived out of order on cluster", i)
		case <-deadline:
			s.FailNowf("timed out waiting for relayed messages", "got %d of %d", i, total)
		}
	}
}
