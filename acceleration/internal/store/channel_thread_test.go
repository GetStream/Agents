//go:build integration

package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/uptrace/bun"
)

// thread is a link for a Slack-shaped thread of the acme-app customer, which a test changes
// one part of.
func thread(channelID, threadKey string) *ChannelThread {
	return &ChannelThread{
		ChannelID:      channelID,
		CustomerID:     "acme-app",
		ConnectorID:    "acme",
		ProviderUnitID: "T0000TEAM",
		ThreadKey:      threadKey,
		ConnectionID:   "connection-one",
		ThreadParts:    map[string]string{"channel": "C0000CHAN", "thread_ts": "1759740000.000100"},
		StreamAppPK:    4242,
	}
}

func (s *StoreSuite) TestTheFirstMessageOfAThreadLinksItsChannel() {
	linked := thread("thread-one", "C0000CHAN:1759740000.000100")

	created, err := s.store.ChannelThreads.Link(s.ctx, linked)

	s.Require().NoError(err)
	s.True(created)
	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Equal("C0000CHAN:1759740000.000100", found.ThreadKey)
	s.Equal(map[string]string{"channel": "C0000CHAN", "thread_ts": "1759740000.000100"}, found.ThreadParts)
	s.Equal(int64(4242), found.StreamAppPK)
	s.Equal("connection-one", found.ConnectionID)
}

func (s *StoreSuite) TestASecondMessageOfAThreadKeepsItsChannelAndTakesTheLatestConnection() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	again := thread("thread-two", "C0000CHAN:1")
	again.ConnectionID = "connection-two"

	created, err := s.store.ChannelThreads.Link(s.ctx, again)

	s.Require().NoError(err)
	s.False(created)
	s.Equal("thread-one", again.ChannelID, "the thread keeps the channel it was first written to")
	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Equal("connection-two", found.ConnectionID)
	_, err = s.store.ChannelThreads.Get(s.ctx, "thread-two")
	s.ErrorIs(err, ErrNoChannelThread)
}

func (s *StoreSuite) TestAnotherThreadGetsAnotherChannel() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)

	created, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-two", "C0000CHAN:2"))

	s.Require().NoError(err)
	s.True(created)
}

func (s *StoreSuite) TestTheFirstStarterOfAThreadIsTheOneKept() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	starter, err := s.store.ChannelThreads.Starter(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Empty(starter, "nobody started it yet")

	s.Require().NoError(s.store.ChannelThreads.SetStarter(s.ctx, "thread-one", "+15550100"))
	s.Require().NoError(s.store.ChannelThreads.SetStarter(s.ctx, "thread-one", "+15550199"))

	starter, err = s.store.ChannelThreads.Starter(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Equal("+15550100", starter)
}

// One Slack workspace can install two customers' apps, so the same thread is two threads.
func (s *StoreSuite) TestTheSameThreadOfAnotherCustomerIsAThreadOfItsOwn() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	other := thread("thread-two", "C0000CHAN:1")
	other.CustomerID = "other-app"

	created, err := s.store.ChannelThreads.Link(s.ctx, other)

	s.Require().NoError(err)
	s.True(created)
	s.Equal("thread-two", other.ChannelID)
}

func (s *StoreSuite) TestTwoFirstMessagesOfOneThreadAtOnceLinkOneChannel() {
	var wg sync.WaitGroup
	channels := make([]string, 8)
	for i := range channels {
		wg.Add(1)
		go func() {
			defer wg.Done()
			linked := thread("thread-"+newID(), "C0000CHAN:1")
			_, err := s.store.ChannelThreads.Link(s.ctx, linked)
			s.NoError(err)
			channels[i] = linked.ChannelID
		}()
	}
	wg.Wait()

	for _, channel := range channels {
		s.Equal(channels[0], channel)
	}
}

func (s *StoreSuite) TestAChannelNoThreadIsLinkedToIsNoThread() {
	_, err := s.store.ChannelThreads.Get(s.ctx, "plain-conversation")

	s.ErrorIs(err, ErrNoChannelThread)
}

func (s *StoreSuite) TestOnlyTheThreadThatWasLinkedIsLinked() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)

	for name, ask := range map[string][4]string{
		"the thread":            {"acme-app", "acme", "T0000TEAM", "C0000CHAN:1"},
		"another key":           {"acme-app", "acme", "T0000TEAM", "C0000CHAN:2"},
		"another customer":      {"other-app", "acme", "T0000TEAM", "C0000CHAN:1"},
		"another connector":     {"acme-app", "other", "T0000TEAM", "C0000CHAN:1"},
		"another provider unit": {"acme-app", "acme", "T0000OTHER", "C0000CHAN:1"},
	} {
		linked, err := s.store.ChannelThreads.Linked(s.ctx, ask[0], ask[1], ask[2], ask[3])
		s.Require().NoError(err, name)
		s.Equal(name == "the thread", linked, name)
	}
}

// A chat thread's person is read with the thread, replaced by the next one recorded, and
// forgotten by an empty one.
func (s *StoreSuite) TestAChatThreadsPersonIsReadWithItUntilItIsForgotten() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "chat-1"))
	s.Require().NoError(err)
	s.Empty(s.chatPerson("thread-one"), "a thread nobody recorded a person for")

	s.Require().NoError(s.store.ChannelThreads.SetChatPerson(s.ctx, "thread-one", "+12025550199"))
	s.Equal("+12025550199", s.chatPerson("thread-one"))
	s.Require().NoError(s.store.ChannelThreads.SetChatPerson(s.ctx, "thread-one", "+12025550188"))
	s.Equal("+12025550188", s.chatPerson("thread-one"))

	s.Require().NoError(s.store.ChannelThreads.SetChatPerson(s.ctx, "thread-one", ""))
	s.Empty(s.chatPerson("thread-one"))
}

// A thread linked again keeps its person: only the bridge, for a fresh message, says who it is.
func (s *StoreSuite) TestAThreadLinkedAgainKeepsItsChatPerson() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "chat-1"))
	s.Require().NoError(err)
	s.Require().NoError(s.store.ChannelThreads.SetChatPerson(s.ctx, "thread-one", "+12025550199"))

	_, err = s.store.ChannelThreads.Link(s.ctx, thread("thread-two", "chat-1"))

	s.Require().NoError(err)
	s.Equal("+12025550199", s.chatPerson("thread-one"))
}

// chatPerson is the person store.ChannelThread reads for a thread channel.
func (s *StoreSuite) chatPerson(channelID string) string {
	found, err := s.store.ChannelThreads.Get(s.ctx, channelID)
	s.Require().NoError(err)
	return found.ChatPerson
}

func (s *StoreSuite) TestChannelThreadQueryBudgets() {
	s.Equal(1, s.countQueries(func() {
		created, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
		s.Require().NoError(err)
		s.True(created)
	}), "Link")
	s.Equal(1, s.countQueries(func() {
		_, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
		s.Require().NoError(err)
	}), "Get")
	s.Equal(1, s.countQueries(func() {
		linked, err := s.store.ChannelThreads.Linked(s.ctx, "acme-app", "acme", "T0000TEAM", "C0000CHAN:1")
		s.Require().NoError(err)
		s.True(linked)
	}), "Linked")
	s.Equal(1, s.countQueries(func() { s.Require().NoError(s.store.ChannelThreads.SetChatPerson(s.ctx, "thread-one", "+12025550199")) }), "SetChatPerson")
	s.Equal(1, s.countQueries(func() { s.Require().NoError(s.store.ChannelThreads.SetStarter(s.ctx, "thread-one", "U0000ADA")) }), "SetStarter")
	s.Equal(1, s.countQueries(func() {
		s.Require().NoError(s.store.ChannelThreads.MarkInbound(s.ctx, "acme-app", []ChannelThreadKey{
			{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:1"},
			{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:2"},
			{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:3"},
		}))
	}), "MarkInbound")
	s.Equal(1, s.countQueries(func() {
		starter, err := s.store.ChannelThreads.Starter(s.ctx, "thread-one")
		s.Require().NoError(err)
		s.Equal("U0000ADA", starter)
	}), "Starter")
}

func (s *StoreSuite) TestAThreadIsFoundByItsKey() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)

	found, err := s.store.ChannelThreads.GetByKey(s.ctx, "acme-app", ChannelThreadKey{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:1"})
	s.Require().NoError(err)
	s.Equal("thread-one", found.ChannelID)
	_, err = s.store.ChannelThreads.GetByKey(s.ctx, "other-app", ChannelThreadKey{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:1"})
	s.ErrorIs(err, ErrNoChannelThread, "another customer's thread")
}

// Notices are set only on the count they were read at, so of two writers that read the same
// count, the second learns another announced first.
func (s *StoreSuite) TestNoticesAreSetOnlyOnTheCountTheyWereReadAt() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)

	set, err := s.store.ChannelThreads.SetNotices(s.ctx, "thread-one", 0, 1)
	s.Require().NoError(err)
	s.True(set)
	set, err = s.store.ChannelThreads.SetNotices(s.ctx, "thread-one", 0, 3)
	s.Require().NoError(err)
	s.False(set, "the count moved on")

	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-one")
	s.Require().NoError(err)
	s.Equal(int16(1), found.Notices)
	s.Equal(int64(1), found.NoticeSeq)
}

// A person's threads are those with their thread key on every line of the connector, not
// another connector's or another customer's.
func (s *StoreSuite) TestThreadsByThreadKeyCoverEveryLine() {
	first := thread("thread-one", "15550001")
	second := thread("thread-two", "15550001")
	second.ProviderUnitID = "T0000OTHER"
	other := thread("thread-three", "15550001")
	other.ConnectorID = "another"
	elsewhere := thread("thread-four", "15550001")
	elsewhere.CustomerID = "other-app"
	for _, linked := range []*ChannelThread{first, second, other, elsewhere} {
		_, err := s.store.ChannelThreads.Link(s.ctx, linked)
		s.Require().NoError(err)
	}

	var threads []ChannelThread
	queries := s.countQueries(func() {
		var err error
		threads, err = s.store.ChannelThreads.ByThreadKey(s.ctx, "acme-app", "acme", "15550001")
		s.Require().NoError(err)
	})

	s.Equal(1, queries)
	var channels []string
	for _, found := range threads {
		channels = append(channels, found.ChannelID)
	}
	s.ElementsMatch([]string{"thread-one", "thread-two"}, channels)
}

// A WhatsApp person's first thread is a salted user, not the one derived from their number
// alone, so a person whose threads an erasure deleted comes back as a new user.
func (s *StoreSuite) TestAWhatsAppPersonsFirstThreadIsASaltedUser() {
	first := &ChannelThread{ChannelID: "thread-first", CustomerID: "acme-app", ConnectorID: WhatsAppConnector,
		ProviderUnitID: "PNID", ThreadKey: "15550003", ConnectionID: "connection-one"}

	_, err := s.store.ChannelThreads.Link(s.ctx, first)

	s.Require().NoError(err)
	s.NotEmpty(first.PersonSalt)
	s.NotEqual(ChannelAuthorUserID("acme-app", WhatsAppConnector, "PNID", "15550003"), first.PersonUserID())
}

// Catches a WhatsApp thread linked before bridge channels orphaned by them: its channel is of
// the agent type, as the release before made it, so its next message and its staff go on in that
// channel, not a new bridge one. A new WhatsApp thread is a bridge channel.
func (s *StoreSuite) TestAWhatsAppThreadFromBeforeBridgeChannelsKeepsItsAgentChannel() {
	_, err := s.store.global.ExecContext(s.ctx, `INSERT INTO channel_threads
		(channel_id, customer_id, connector_id, provider_unit_id, thread_key, connection_id, last_inbound_at, created_at)
		VALUES ('thread-before', 'acme-app', ?, 'PNID', '15550001', 'connection-one', now(), now())`, WhatsAppConnector)
	s.Require().NoError(err)
	again := &ChannelThread{ChannelID: "thread-again", CustomerID: "acme-app", ConnectorID: WhatsAppConnector,
		ProviderUnitID: "PNID", ThreadKey: "15550001", ConnectionID: "connection-one"}
	fresh := &ChannelThread{ChannelID: "thread-fresh", CustomerID: "acme-app", ConnectorID: WhatsAppConnector,
		ProviderUnitID: "PNID", ThreadKey: "15550002", ConnectionID: "connection-one"}

	_, err = s.store.ChannelThreads.Link(s.ctx, again)
	s.Require().NoError(err)
	_, err = s.store.ChannelThreads.Link(s.ctx, fresh)
	s.Require().NoError(err)

	s.Equal("agent:thread-before", again.CID())
	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-before")
	s.Require().NoError(err)
	s.Equal("agent:thread-before", found.CID())
	stored, err := s.store.ChannelThreads.Get(s.ctx, "thread-fresh")
	s.Require().NoError(err)
	s.Equal(BridgeChannelType+":thread-fresh", stored.CID())
}

// Defect: a person writing after Chat froze or deleted their thread channel was written into
// that closed channel. Once channel_threads_thread is gone, the next link opens a second row on a
// new channel and the closed row stays, as erasure and notices need it.
func (s *StoreSuite) TestAThreadLinkedAfterItsChannelClosedGetsANewChannel() {
	_, err := s.store.ChannelThreads.Link(s.ctx, thread("thread-one", "C0000CHAN:1"))
	s.Require().NoError(err)
	s.Require().NoError(s.store.ChannelThreads.SetState(s.ctx, "thread-one", ChannelFrozen, time.Now()))

	again := thread("thread-two", "C0000CHAN:1")
	created, err := s.store.ChannelThreads.Link(s.ctx, again)

	s.Require().NoError(err)
	s.True(created)
	s.Equal("thread-two", again.ChannelID)
	s.True(again.ClosedAt.IsZero())
	threads, err := s.store.ChannelThreads.ByThreadKey(s.ctx, "acme-app", "acme", "C0000CHAN:1")
	s.Require().NoError(err)
	s.Len(threads, 2, "the closed thread is kept")
	open, err := s.store.ChannelThreads.GetByKey(s.ctx, "acme-app", ChannelThreadKey{ConnectorID: "acme", ProviderUnitID: "T0000TEAM", ThreadKey: "C0000CHAN:1"})
	s.Require().NoError(err)
	s.Equal("thread-two", open.ChannelID)
}

// orders are every order of the events 0 to n-1.
func orders(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var all [][]int
	for _, order := range orders(n - 1) {
		for i := 0; i <= len(order); i++ {
			all = append(all, slices.Concat(order[:i], []int{n - 1}, order[i:]))
		}
	}
	return all
}

// Chat freezes and unfreezes a channel in turn, the freezes at 10 s, 30 s and 50 s and the
// unfreezes at 20 s and 40 s, and the router can get them in any order. Once all have arrived, a
// message written while the channel was open is never ignored, and one written in the latest
// freeze is. One written in an earlier freeze may be sent (Ignores' shortcut).
func (s *StoreSuite) TestEveryArrivalOrderOfFreezesKeepsTheOpenStretchesAndTheLatestWindow() {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	channel := 0
	for n := 1; n <= 5; n++ {
		latest := (n - 1) &^ 1 // the index of the last freeze
		for _, order := range orders(n) {
			channel++
			id := fmt.Sprintf("window-%d-%s", channel, s.T().Name())
			_, err := s.store.ChannelThreads.Link(s.ctx, thread(id, fmt.Sprintf("window:%d", channel)))
			s.Require().NoError(err)
			for _, event := range order {
				state := ChannelFrozen
				if event%2 == 1 {
					state = ChannelOpen
				}
				s.Require().NoError(s.store.ChannelThreads.SetState(s.ctx, id, state, at((event+1)*10)))
			}
			got, err := s.store.ChannelThreads.Get(s.ctx, id)
			s.Require().NoError(err)
			for written := 5; written <= n*10+5; written += 10 {
				frozen := written > 10 && min(written/10-1, n-1)%2 == 0 // the last event before it is a freeze
				inLatest := written > (latest+1)*10 && (latest == n-1 || written < (latest+2)*10)
				switch {
				case !frozen:
					s.False(got.Ignores(at(written)), "arrival %v: a message written at %d s, while open, is sent", order, written)
				case inLatest:
					s.True(got.Ignores(at(written)), "arrival %v: a message written at %d s, in the latest freeze, is ignored", order, written)
				}
			}
		}
	}
}

// Catches thread-key lookups that scan every thread once channel_threads_thread is dropped. Three
// lookups need an index: a status of a message sent before the channel closed (GetByKey), every
// line's threads with a number (ByThreadKey), and an erasure of a thread's rows, closed ones
// included. The two by key need channel_threads_key; the erasure reads one customer's threads,
// which channel_threads_retention_idx (customer_id first) serves as well, so the planner may take
// either and the test asks only that an index narrow it to the customer.
func (s *StoreSuite) TestAThreadsRowsAreReadByTheirKeyByAnIndex() {
	for name, query := range map[string]string{
		"by key":        "SELECT * FROM channel_threads ct WHERE ct.customer_id = 'acme-app' AND ct.connector_id = 'acme' AND ct.provider_unit_id = 'T0000TEAM' AND ct.thread_key = 'C0000CHAN:1' ORDER BY ct.closed_at DESC NULLS FIRST LIMIT 1",
		"by thread key": "SELECT * FROM channel_threads ct WHERE ct.customer_id = 'acme-app' AND ct.connector_id = 'acme' AND ct.thread_key = 'C0000CHAN:1'",
		"erasure":       "SELECT * FROM channel_threads ct WHERE ct.customer_id = 'acme-app' AND ct.connector_id = 'acme'",
	} {
		var plan []string
		err := s.store.global.RunInTx(s.ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.ExecContext(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
				return err
			}
			return tx.NewRaw("EXPLAIN " + query).Scan(ctx, &plan)
		})

		s.Require().NoError(err, name)
		if name == "erasure" {
			s.True(slices.ContainsFunc(plan, func(line string) bool {
				return strings.Contains(line, "Index Cond:") && strings.Contains(line, "customer_id = 'acme-app'")
			}), "%s: %s", name, strings.Join(plan, "\n"))
			continue
		}
		s.Contains(strings.Join(plan, "\n"), "channel_threads_key", name)
	}
}

// RetireAgentThread closes only an open agent thread whose last inbound message is older than
// before, so a Link that wrote to the thread since, a bridge thread or a closed one is left as is.
func (s *StoreSuite) TestOnlyAQuietOpenAgentThreadIsRetired() {
	key := func(t *ChannelThread) ChannelThreadKey {
		return ChannelThreadKey{ConnectorID: t.ConnectorID, ProviderUnitID: t.ProviderUnitID, ThreadKey: t.ThreadKey}
	}
	agent := thread("thread-agent", "C0000CHAN:1")
	_, err := s.store.ChannelThreads.Link(s.ctx, agent)
	s.Require().NoError(err)
	bridged := thread("thread-bridge", "C0000CHAN:2")
	bridged.Type = BridgeChannelType
	_, err = s.store.ChannelThreads.Link(s.ctx, bridged)
	s.Require().NoError(err)

	retired, err := s.store.ChannelThreads.RetireAgentThread(s.ctx, agent.CustomerID, key(agent), time.Now().Add(-24*time.Hour))
	s.Require().NoError(err)
	s.False(retired, "written to inside the window")
	retired, err = s.store.ChannelThreads.RetireAgentThread(s.ctx, bridged.CustomerID, key(bridged), time.Now().Add(time.Minute))
	s.Require().NoError(err)
	s.False(retired, "a bridge thread")

	retired, err = s.store.ChannelThreads.RetireAgentThread(s.ctx, agent.CustomerID, key(agent), time.Now().Add(time.Minute))
	s.Require().NoError(err)
	s.True(retired)
	found, err := s.store.ChannelThreads.Get(s.ctx, "thread-agent")
	s.Require().NoError(err)
	s.False(found.ClosedAt.IsZero())
	retired, err = s.store.ChannelThreads.RetireAgentThread(s.ctx, agent.CustomerID, key(agent), time.Now().Add(time.Minute))
	s.Require().NoError(err)
	s.False(retired, "closed already")
}

// Defect: a thread whose channel closed got a new row with no retired salts, or only the latest
// row's, so erasing a user the person wrote as before reached the new row only if an older row
// was read first; and an SMS person lost their salt and wrote as the user they had moved away from.
func (s *StoreSuite) TestAThreadOpenedAfterAClosedOneKeepsItsPersonsSalts() {
	for _, connector := range []string{WhatsAppConnector, "telnyx"} {
		s.Run(connector, func() {
			link := func(channelID string) ChannelThread {
				thread := &ChannelThread{ChannelID: channelID, CustomerID: "acme-app", ConnectorID: connector,
					ProviderUnitID: "PNID", ThreadKey: "15550004", ConnectionID: "connection-one"}
				_, err := s.store.ChannelThreads.Link(s.ctx, thread)
				s.Require().NoError(err)
				found, err := s.store.ChannelThreads.Get(s.ctx, thread.ChannelID)
				s.Require().NoError(err)
				return found
			}
			first := link("thread-salt-" + connector + "-1")
			set, err := s.store.ChannelThreads.SetPersonSalt(s.ctx, first.ChannelID, first.PersonSalt, "moved")
			s.Require().NoError(err)
			s.Require().True(set)
			s.Require().NoError(s.store.ChannelThreads.SetState(s.ctx, first.ChannelID, ChannelFrozen, time.Now()))

			second := link("thread-salt-" + connector + "-2")

			s.NotEqual(first.ChannelID, second.ChannelID)
			s.Equal("moved", second.PersonSalt)
			s.Equal([]string{first.PersonSalt}, second.RetiredPersonSalts)

			// A row a PR 2 router linked during the rollout keeps no retired salts.
			_, err = s.store.global.ExecContext(s.ctx, "UPDATE channel_threads SET retired_person_salts = '{}' WHERE channel_id = ?", second.ChannelID)
			s.Require().NoError(err)
			s.Require().NoError(s.store.ChannelThreads.SetState(s.ctx, second.ChannelID, ChannelFrozen, time.Now()))

			third := link("thread-salt-" + connector + "-3")

			s.Equal("moved", third.PersonSalt)
			s.Equal([]string{first.PersonSalt}, third.RetiredPersonSalts)
		})
	}
}

// ClaimedElsewhere finds a claim of the message in another channel of the thread only while Claim
// keeps it, so a delivery a day later is taken again as in the open channel, not sent into a
// closed one.
func (s *StoreSuite) TestAClaimIsFoundElsewhereOnlyWhileItIsKept() {
	closed := thread("thread-claimed-closed", "C0000CHAN:9")
	_, err := s.store.ChannelThreads.Link(s.ctx, closed)
	s.Require().NoError(err)
	key := ChannelThreadKey{ConnectorID: closed.ConnectorID, ProviderUnitID: closed.ProviderUnitID, ThreadKey: closed.ThreadKey}
	for _, id := range []string{"fresh", "old"} {
		_, err := s.store.ChannelThreadMessages.Claim(s.ctx, closed.ChannelID, ClaimInbound, id)
		s.Require().NoError(err)
	}
	_, err = s.store.global.ExecContext(s.ctx, `UPDATE channel_thread_messages SET created_at = now() - interval '25 hours'
		WHERE channel_id = ? AND message_id = 'old'`, closed.ChannelID)
	s.Require().NoError(err)

	found, err := s.store.ChannelThreadMessages.ClaimedElsewhere(s.ctx, closed.CustomerID, key, ClaimInbound, "fresh", "")
	s.Require().NoError(err)
	s.Equal(closed.ChannelID, found)
	found, err = s.store.ChannelThreadMessages.ClaimedElsewhere(s.ctx, closed.CustomerID, key, ClaimInbound, "old", "")
	s.Require().NoError(err)
	s.Empty(found, "past channelMessageKeep")
	found, err = s.store.ChannelThreadMessages.ClaimedElsewhere(s.ctx, closed.CustomerID, key, ClaimInbound, "fresh", closed.ChannelID)
	s.Require().NoError(err)
	s.Empty(found, "the channel left out")
}

// Defect: after the person's thread moved to a new channel, the closed row kept its own last
// inbound, so a task scheduled in the old channel found the reply window closed while the person
// wrote in the new one. A closed row reads the person's latest inbound, of its own key alone.
func (s *StoreSuite) TestAClosedThreadReadsItsPersonsLatestInbound() {
	link := func(channelID string) {
		_, err := s.store.ChannelThreads.Link(s.ctx, &ChannelThread{ChannelID: channelID, CustomerID: "acme-app",
			ConnectorID: WhatsAppConnector, ProviderUnitID: "PNID", ThreadKey: "15550005", ConnectionID: "connection-one"})
		s.Require().NoError(err)
	}
	link("thread-inbound-old")
	_, err := s.store.global.ExecContext(s.ctx,
		"UPDATE channel_threads SET last_inbound_at = now() - interval '25 hours' WHERE channel_id = 'thread-inbound-old'")
	s.Require().NoError(err)
	s.Require().NoError(s.store.ChannelThreads.SetState(s.ctx, "thread-inbound-old", ChannelFrozen, time.Now()))
	link("thread-inbound-new")
	open, err := s.store.ChannelThreads.Get(s.ctx, "thread-inbound-new")
	s.Require().NoError(err)
	// The same number on another line of the customer is another person's thread, written later.
	_, err = s.store.ChannelThreads.Link(s.ctx, &ChannelThread{ChannelID: "thread-inbound-elsewhere", CustomerID: "acme-app",
		ConnectorID: WhatsAppConnector, ProviderUnitID: "PNID-2", ThreadKey: "15550005", ConnectionID: "connection-one"})
	s.Require().NoError(err)
	_, err = s.store.global.ExecContext(s.ctx,
		"UPDATE channel_threads SET last_inbound_at = now() + interval '1 hour' WHERE channel_id = 'thread-inbound-elsewhere'")
	s.Require().NoError(err)

	old, err := s.store.ChannelThreads.Get(s.ctx, "thread-inbound-old")

	s.Require().NoError(err)
	s.WithinDuration(open.LastInboundAt, old.LastInboundAt, time.Millisecond)
}
