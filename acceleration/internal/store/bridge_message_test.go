//go:build integration

package store

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

func bridgeMessage(wamid, chatMessageID string) *BridgeMessage {
	return &BridgeMessage{
		WAMID: wamid, CustomerID: "acme-app", StreamAppPK: 4242, ChatMessageID: chatMessageID,
		PhoneNumberID: "100000000000001", Recipient: "+16505550100",
	}
}

func (s *StoreSuite) TestASentMessageIsFoundByItsChatMessage() {
	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.one", "chat-1")))
	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.one", "chat-1")), "a second insert changes nothing")

	found, err := s.store.BridgeMessages.WAMID(s.ctx, "acme-app", "chat-1")
	s.Require().NoError(err)
	s.Equal("wamid.one", found)
}

// Catches a lookup that does not filter on the customer, so one app's message id finds another's.
func (s *StoreSuite) TestAnotherCustomersChatMessageHasNoWAMID() {
	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.one", "chat-1")))

	found, err := s.store.BridgeMessages.WAMID(s.ctx, "other-app", "chat-1")
	s.Require().NoError(err)
	s.Empty(found)
}

func (s *StoreSuite) TestABridgeMessageWithoutAWAMIDIsRefused() {
	s.Error(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("", "chat-1")))
}

func (s *StoreSuite) TestABridgeMessageOlderThanThirtyDaysIsPruned() {
	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.old", "chat-old")))
	_, err := s.store.GlobalDB().ExecContext(s.ctx, "UPDATE bridge_messages SET created_at = ?", time.Now().Add(-bridgeMessageKeep-time.Hour))
	s.Require().NoError(err)
	s.store.BridgeMessages.pruned.Store(0)

	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.new", "chat-new")))

	old, err := s.store.BridgeMessages.WAMID(s.ctx, "acme-app", "chat-old")
	s.Require().NoError(err)
	s.Empty(old)
}

func (s *StoreSuite) TestBridgeMessageQueryBudgets() {
	s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.one", "chat-1")))
	s.Equal(1, s.countQueries(func() {
		s.Require().NoError(s.store.BridgeMessages.Insert(s.ctx, bridgeMessage("wamid.two", "chat-2")))
	}), "Insert")
	s.Equal(1, s.countQueries(func() {
		_, err := s.store.BridgeMessages.WAMID(s.ctx, "acme-app", "chat-1")
		s.Require().NoError(err)
	}), "WAMID")
}

func (s *StoreSuite) TestAClosedThreadIsOpenAgainAfterAnUnfreeze() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	closedAt := time.Now().UTC().Truncate(time.Millisecond)

	s.Require().NoError(s.store.ChannelThreads.SetClosed(s.ctx, "thread-one", closedAt))
	closed, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Require().NoError(s.store.ChannelThreads.SetClosed(s.ctx, "thread-one", time.Time{}))
	open, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)

	s.True(closed.ClosedAt.Equal(closedAt))
	s.True(open.ClosedAt.IsZero())
}

// Catches a write that moves the newest sent time back for a message sent out of order.
func (s *StoreSuite) TestTheBridgeSentTimeOnlyMovesForward() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	newer := time.Now().UTC().Truncate(time.Millisecond)

	s.Require().NoError(s.store.ChannelThreads.SetBridgeSent(s.ctx, "thread-one", newer))
	s.Require().NoError(s.store.ChannelThreads.SetBridgeSent(s.ctx, "thread-one", newer.Add(-time.Minute)))

	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.True(found.BridgeSentAt.Equal(newer), "got %s", found.BridgeSentAt)
}

func (s *StoreSuite) TestTheLatestInboundMessageOfAThreadIsTheNewestClaimed() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	_, err = s.store.ChannelThreadMessages.Claim(s.ctx, "thread-one", ClaimInbound, "wamid.first")
	s.Require().NoError(err)
	_, err = s.store.ChannelThreadMessages.Claim(s.ctx, "thread-one", ClaimInbound, "wamid.second")
	s.Require().NoError(err)
	_, err = s.store.ChannelThreadMessages.Claim(s.ctx, "thread-one", ClaimReply, "reply-1")
	s.Require().NoError(err)

	latest, err := s.store.ChannelThreadMessages.LatestInbound(s.ctx, "thread-one")
	s.Require().NoError(err)
	none, err := s.store.ChannelThreadMessages.LatestInbound(s.ctx, "thread-two")
	s.Require().NoError(err)

	s.Equal("wamid.second", latest)
	s.Empty(none)
}

func (s *StoreSuite) TestAnInboundMessageIsFoundByTheDigestOfItsID() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	wamid := "wamid.HBgLMTY1MDM4NzQzOTkVAgASGBQzQTRBNjU5OUFFRTAzODEwMTQ0RgA="
	_, err = s.store.ChannelThreadMessages.Claim(s.ctx, "thread-one", ClaimInbound, wamid)
	s.Require().NoError(err)
	sum := sha256.Sum256([]byte(wamid))

	found, err := s.store.ChannelThreadMessages.InboundByDigest(s.ctx, "thread-one", hex.EncodeToString(sum[:]))
	s.Require().NoError(err)
	elsewhere, err := s.store.ChannelThreadMessages.InboundByDigest(s.ctx, "thread-two", hex.EncodeToString(sum[:]))
	s.Require().NoError(err)

	s.Equal(wamid, found)
	s.Empty(elsewhere)
}

// Catches a deleted message forgotten after a day, as other deliveries are, which lets its late
// MessageNew through.
func (s *StoreSuite) TestADeletedChatBridgeMessageIsSeenForThreeDays() {
	_, err := s.store.GlobalDB().ExecContext(s.ctx, "INSERT INTO deliveries_seen (scope, key, seen_at) VALUES (?, ?, ?), (?, ?, ?)",
		DeliveryScopeChatBridgeDeleted, "kept", time.Now().Add(-chatBridgeDeliveryKeptFor+time.Minute),
		DeliveryScopeChatBridgeDeleted, "expired", time.Now().Add(-chatBridgeDeliveryKeptFor-time.Minute))
	s.Require().NoError(err)
	s.store.DeliveriesSeen.pruned.Store(0)
	_, err = s.store.DeliveriesSeen.First(s.ctx, DeliveryScopeHook, "prune")
	s.Require().NoError(err)

	kept, err := s.store.DeliveriesSeen.Seen(s.ctx, DeliveryScopeChatBridgeDeleted, "kept")
	s.Require().NoError(err)
	expired, err := s.store.DeliveriesSeen.Seen(s.ctx, DeliveryScopeChatBridgeDeleted, "expired")
	s.Require().NoError(err)

	s.True(kept)
	s.False(expired)
}
