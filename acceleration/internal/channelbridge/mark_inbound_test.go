//go:build integration

package channelbridge

import (
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// A message no agent answers moves the last inbound time of its own WhatsApp thread only. Defects
// caught: a thread of another customer or provider unit with the same key, or another thread of
// the line, moved, a thread linked for a message that had none, a connector without a reply
// window written to, and a batch of messages moving only its first thread.
func (s *InboundSuite) TestMarkInboundMovesOnlyTheWhatsAppThreadTheMessageIsOn() {
	key := uuid.NewString()
	line := s.linkAt(s.customer, store.WhatsAppConnector, "unit-1", key)
	second := s.linkAt(s.customer, store.WhatsAppConnector, "unit-2", uuid.NewString())
	otherKey := s.linkAt(s.customer, store.WhatsAppConnector, "unit-1", uuid.NewString())
	otherUnit := s.linkAt(s.customer, store.WhatsAppConnector, "unit-2", key)
	otherCustomer := s.linkAt("customer-"+uuid.NewString(), store.WhatsAppConnector, "unit-1", key)
	slack := s.linkAt(s.customer, "slack_bot", "unit-1", key)
	unlinked := uuid.NewString()

	s.Require().NoError(s.newBridge(nil).markInbound(s.ctx, store.ConnectorOAuthClient{CustomerID: s.customer}, []core.InboundMessage{
		{ConnectorID: store.WhatsAppConnector, ProviderUnitID: "unit-1", ThreadKey: key},
		{ConnectorID: "slack_bot", ProviderUnitID: "unit-1", ThreadKey: key},
		{ConnectorID: store.WhatsAppConnector, ProviderUnitID: "unit-1", ThreadKey: unlinked},
		{ConnectorID: store.WhatsAppConnector, ProviderUnitID: "unit-2", ThreadKey: s.keyOf(second)},
	}))

	s.WithinDuration(time.Now(), s.lastInbound(line), time.Hour)
	s.WithinDuration(time.Now(), s.lastInbound(second), time.Hour)
	for _, untouched := range []string{otherKey, otherUnit, otherCustomer, slack} {
		s.True(s.lastInbound(untouched).Before(time.Now().Add(-24*time.Hour)), untouched)
	}
	linked, err := s.store.ChannelThreads.Linked(s.ctx, s.customer, store.WhatsAppConnector, "unit-1", unlinked)
	s.Require().NoError(err)
	s.False(linked)
}

// A zero provider app, the one of a connector's own route, moves no thread, even a row stored with
// an empty customer (Link refuses one, so the row is written by hand). Defect caught: the mark
// running for a message no customer owns, as take refuses it.
func (s *InboundSuite) TestMarkInboundForAZeroProviderAppMovesNothing() {
	key := uuid.NewString()
	line := s.linkAt(s.customer, store.WhatsAppConnector, "unit-1", key)
	_, err := s.store.GlobalDB().NewUpdate().Model((*store.ChannelThread)(nil)).
		Set("customer_id = ''").Where("channel_id = ?", line).Exec(s.ctx)
	s.Require().NoError(err)

	s.Require().NoError(s.newBridge(nil).markInbound(s.ctx, store.ConnectorOAuthClient{}, []core.InboundMessage{
		{ConnectorID: store.WhatsAppConnector, ProviderUnitID: "unit-1", ThreadKey: key},
	}))

	s.True(s.lastInbound(line).Before(time.Now().Add(-24 * time.Hour)))
}

// keyOf is the thread key of a thread channel.
func (s *InboundSuite) keyOf(channelID string) string {
	thread, err := s.store.ChannelThreads.Get(s.ctx, channelID)
	s.Require().NoError(err)
	return thread.ThreadKey
}

// linkAt links a thread channel whose person last wrote 25 hours ago, and returns its id.
func (s *InboundSuite) linkAt(customer, connector, unit, key string) string {
	thread := store.ChannelThread{
		ChannelID: threadChannelPrefix + uuid.NewString(), CustomerID: customer, ConnectorID: connector,
		ProviderUnitID: unit, ThreadKey: key, ConnectionID: "connection-1",
	}
	_, err := s.store.ChannelThreads.Link(s.ctx, &thread)
	s.Require().NoError(err)
	_, err = s.store.GlobalDB().NewUpdate().Model((*store.ChannelThread)(nil)).
		Set("last_inbound_at = now() - interval '25 hours'").Where("channel_id = ?", thread.ChannelID).Exec(s.ctx)
	s.Require().NoError(err)
	return thread.ChannelID
}

// lastInbound is when the person of a thread channel last wrote, as stored.
func (s *InboundSuite) lastInbound(channelID string) time.Time {
	thread, err := s.store.ChannelThreads.Get(s.ctx, channelID)
	s.Require().NoError(err)
	return thread.LastInboundAt
}
