//go:build integration

package store

import (
	"time"
)

// whatsAppThread links a WhatsApp chat of a customer with the number whose digits are from, as
// the channel bridge links one, and returns its thread channel id.
func (s *StoreSuite) whatsAppThread(customerID, from string) string {
	linked := &ChannelThread{
		ChannelID: "thread-" + newID(), CustomerID: customerID, ConnectorID: "whatsapp", ProviderUnitID: "unit-1",
		ThreadKey: from, ConnectionID: "connection-one", ThreadParts: map[string]string{"from": from}, StreamAppPK: 4242,
	}
	_, err := s.store.ChannelThreads.Link(s.ctx, linked)
	s.Require().NoError(err)
	return linked.ChannelID
}

// bridged gives a thread channel what the bridge records of its chat: a claimed message, a
// member, and an episode on the contact map row of number.
func (s *StoreSuite) bridged(customerID, channelID, number string) string {
	_, err := s.store.ChannelThreadMessages.Claim(s.ctx, channelID, ClaimInbound, "wamid."+newID())
	s.Require().NoError(err)
	s.Require().NoError(s.store.ChannelThreadMembers.Insert(s.ctx, channelID, number))
	row := contact(number, "agent:omni-"+newID())
	row.CustomerID = customerID
	s.made(row)
	episode := &Episode{CustomerID: customerID, ContactID: row.ID, Source: EpisodeWhatsApp, ThreadChannel: "agent:" + channelID, StartedAt: s.base}
	_, err = s.store.Episodes.Open(s.ctx, episode)
	s.Require().NoError(err)
	return episode.ID
}

// wroteTo records number's message on a line, and a code it texted that claimed no link.
func (s *StoreSuite) wroteTo(account ChannelAccount, number string) {
	_, err := s.store.ChannelDeliveries.Claim(s.ctx, account.ID, "wamid."+newID(), number)
	s.Require().NoError(err)
	window := time.Now().UTC().Truncate(time.Hour)
	reserved, err := s.store.ChannelLinkFailures.Reserve(s.ctx, account.ID, number, window, window.Add(-time.Hour), 5, 50)
	s.Require().NoError(err)
	s.Require().True(reserved)
}

// bridgeRowsOf counts the rows of the bridge and the lines that name a thread channel or a number.
func (s *StoreSuite) bridgeRowsOf(channelID, number string) int {
	return s.countOf("channel_threads WHERE channel_id = ?", channelID) +
		s.countOf("channel_thread_messages WHERE channel_id = ?", channelID) +
		s.countOf("channel_thread_members WHERE channel_id = ? OR member = ?", channelID, number) +
		s.countOf("episodes WHERE thread_channel = ?", "agent:"+channelID) +
		s.countOf("channel_deliveries WHERE from_address = ?", number) +
		s.countOf("channel_link_failures WHERE from_address = ?", number)
}

func (s *StoreSuite) TestForgettingABridgedPersonDeletesTheirChatAndTheirNumbersRowsButNotTheirOptOut() {
	s.agentConfigs()
	account := s.line("acme-app", "+15559990000")
	channel := s.whatsAppThread("acme-app", "15550100")
	s.bridged("acme-app", channel, "+15550100")
	s.wroteTo(account, "+15550100")
	s.Require().NoError(s.store.OptOuts.Insert(s.ctx, &OptOut{CustomerID: "acme-app", Recipient: "+15550100", Channel: "whatsapp", Source: "keyword"}))
	// Someone else on the same line, and the same number writing to another app.
	other := s.whatsAppThread("acme-app", "15550101")
	s.bridged("acme-app", other, "+15550101")
	s.wroteTo(account, "+15550101")
	elsewhere := s.whatsAppThread("other-app", "15550100")
	// The user the person writes as in the thread channel, which a Chat user delete names.
	person := ChannelAuthorUserID("acme-app", "whatsapp", "unit-1", "15550100")

	counts := s.forgetUser("acme-app", person)

	s.Zero(s.bridgeRowsOf(channel, "+15550100"), "no row ties the person to their number")
	s.EqualValues(1, counts.Threads)
	s.EqualValues(1, counts.Episodes)
	s.EqualValues(1, counts.Deliveries)
	s.EqualValues(1, counts.LinkFailures)
	optedOut, err := s.store.OptOuts.OptedOut(s.ctx, "acme-app", "+15550100", "whatsapp")
	s.Require().NoError(err)
	s.True(optedOut, "a number that said STOP is not messaged again")
	s.Equal(6, s.bridgeRowsOf(other, "+15550101"), "another person's chat stays")
	s.Equal(1, s.countOf("channel_threads WHERE channel_id = ?", elsewhere), "the same number in another app is another person")

	again := s.forgetUser("acme-app", person)
	s.Zero(again.Threads+again.Episodes+again.ThreadMembers+again.Deliveries+again.LinkFailures, "a second run deletes nothing")
}

func (s *StoreSuite) TestForgettingALinkedUserDeletesTheChatsOfTheirNumber() {
	s.agentConfigs()
	account := s.line("acme-app", "+15559990000")
	s.Require().NoError(s.link("anya", "+15550100"))
	channel := s.whatsAppThread("acme-app", "15550100")
	s.bridged("acme-app", channel, "+15550100")
	s.wroteTo(account, "+15550100")
	// A group chat the number wrote in, whose thread is someone else's.
	group := s.whatsAppThread("acme-app", "group-1")
	s.Require().NoError(s.store.ChannelThreadMembers.Insert(s.ctx, group, "+15550100"))
	s.Require().NoError(s.store.ChannelThreadMembers.Insert(s.ctx, group, "+15550102"))

	counts := s.forgetUser("acme-app", "anya")

	s.Zero(s.bridgeRowsOf(channel, "+15550100"))
	s.EqualValues(1, counts.Threads)
	s.EqualValues(2, counts.ThreadMembers, "their membership of their own chat and of the group goes")
	s.Equal(1, s.countOf("channel_threads WHERE channel_id = ?", group), "the group stays")
	s.Equal(1, s.countOf("channel_thread_members WHERE channel_id = ? AND member = '+15550102'", group), "its other member stays")
}
