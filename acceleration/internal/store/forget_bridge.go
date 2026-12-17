package store

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// forgetKeepsOptOuts is whether forgetting an end user leaves the opt-outs of their numbers. An
// opt-out names a number, not a user, and deleting it would let messages start again to a
// person who said STOP. Whether a user's delete may also drop it is a legal and product decision
// still open; keeping it is the side that messages no one who opted out.
const forgetKeepsOptOuts = true

// contactNumberKinds are the contact map kinds whose address is a number or a chat handle a
// person writes from: what the channel bridge and the lines key that person's rows by.
var contactNumberKinds = []string{ContactPhone, "whatsapp", "sms", "imessage"}

// userBridge is what of the channel bridge and the lines is an app's end user's: the numbers
// and handles they write from, each in every form a row may hold it ("+1555..." and
// "1555..."), and the thread channels of their chats.
type userBridge struct {
	addresses []string
	threads   []string
}

// addressForms are an address as E.164 writes it and as WhatsApp writes it, digits with no
// "+", so a row holding either is found.
func addressForms(address string) []string {
	if address == "" {
		return nil
	}
	digits := strings.TrimPrefix(address, "+")
	return []string{address, "+" + digits, digits}
}

// userBridgeOf finds an app's end user's numbers and threads on db: the numbers linked to them
// (user_phones) and the contact map rows of a number kind linked to them, and the threads whose
// person is one of those numbers, or whose author writes as the user in the thread channel
// (ChannelAuthorUserID): the user a bridged person is in Stream Chat. A matched thread's
// person's numbers count as theirs too, so their deliveries go with it.
//
// It runs before the forget unlinks the user's phones and contact map rows.
func userBridgeOf(ctx context.Context, db bun.IDB, appID, userID string) (userBridge, error) {
	var linked []string
	err := db.NewSelect().Model((*UserPhone)(nil)).Column("phone").Where("customer_id = ? AND user_id = ?", appID, userID).
		Union(db.NewSelect().Model((*ContactMapEntry)(nil)).Column("address").
			Where("customer_id = ? AND user_id = ? AND kind IN (?)", appID, userID, bun.In(contactNumberKinds))).
		Scan(ctx, &linked)
	if err != nil {
		return userBridge{}, err
	}
	addresses := map[string]bool{}
	for _, address := range linked {
		for _, form := range addressForms(address) {
			addresses[form] = true
		}
	}
	known := slices.Collect(maps.Keys(addresses))
	var threads []ChannelThread
	q := db.NewSelect().Model(&threads).Where("ct.customer_id = ?", appID).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			q = q.Where("starts_with(?, ct.connector_id || '-')", userID)
			if len(known) == 0 {
				return q
			}
			return q.WhereOr("ct.thread_key IN (?)", bun.In(known)).
				WhereOr("ct.chat_person IN (?)", bun.In(known)).
				WhereOr("ct.starter IN (?)", bun.In(known)).
				WhereOr("ct.thread_parts->>'from' IN (?)", bun.In(known))
		})
	if err := q.Order("ct.channel_id").Scan(ctx); err != nil {
		return userBridge{}, err
	}
	var bridge userBridge
	for _, thread := range threads {
		authors := append([]string{thread.ThreadKey, thread.ChatPerson}, slices.Collect(maps.Values(thread.ThreadParts))...)
		theirs := addresses[thread.ThreadKey] || addresses[thread.ChatPerson] || addresses[thread.Starter] || addresses[thread.ThreadParts["from"]]
		for _, author := range authors {
			if author != "" && ChannelAuthorUserID(thread.CustomerID, thread.ConnectorID, thread.ProviderUnitID, author) == userID {
				theirs = true
				for _, form := range addressForms(author) {
					addresses[form] = true
				}
			}
		}
		if theirs {
			bridge.threads = append(bridge.threads, thread.ChannelID)
		}
	}
	delete(addresses, "")
	bridge.addresses = slices.Sorted(maps.Keys(addresses))
	return bridge, nil
}

// bridgeRows is one set of rows forgetting an end user deletes from the channel bridge and the
// lines, as a filter on its model, and the count it fills.
type bridgeRows struct {
	model any
	where func(bun.QueryBuilder) bun.QueryBuilder
	count *int64
}

// threadRows are the rows of b's threads, of customers, in the order they are deleted: a
// thread's claimed messages before the thread, whose key they hold with no cascade, and its
// episodes, whose card and raw text live in the thread channel. The thread's delete takes its
// members and queued messages by cascade. The counts are for the episodes and the threads.
func (b userBridge) threadRows(customers []string, counts *UserSettings) []bridgeRows {
	return []bridgeRows{
		{(*channelThreadMessage)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
			return q.Where("channel_id IN (?)", bun.In(b.threads))
		}, new(int64)},
		{(*Episode)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
			// A thread channel's cid is «<type>:<channel id>».
			return q.Where("customer_id IN (?) AND substr(thread_channel, strpos(thread_channel, ':') + 1) IN (?)",
				bun.In(customers), bun.In(b.threads))
		}, &counts.Episodes},
		{(*ChannelThread)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
			return q.Where("channel_id IN (?)", bun.In(b.threads))
		}, &counts.Threads},
	}
}

// rows are the sets of the bridge's rows that forgetting the user deletes, in the order it
// deletes them: their membership of other chats first, then their threads (threadRows), then
// their numbers' deliveries, link failures and sent staff messages on the app's lines. Their
// opt-outs stay while forgetKeepsOptOuts. A set that would match nothing, by an empty list, is left out.
func (b userBridge) rows(appID string, counts *UserSettings) []bridgeRows {
	var sets []bridgeRows
	if len(b.addresses) > 0 {
		sets = append(sets, bridgeRows{(*channelThreadMember)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
			return q.Where("member IN (?)", bun.In(b.addresses)).
				Where("channel_id IN (SELECT channel_id FROM channel_threads WHERE customer_id = ?)", appID)
		}, &counts.ThreadMembers})
	}
	if len(b.threads) > 0 {
		sets = append(sets, b.threadRows([]string{appID}, counts)...)
	}
	if len(b.addresses) == 0 {
		return sets
	}
	ofLines := func(q bun.QueryBuilder) bun.QueryBuilder {
		return q.Where("from_address IN (?)", bun.In(b.addresses)).
			Where("account_id IN (SELECT id FROM channel_accounts WHERE customer_id = ?)", appID)
	}
	sets = append(sets, bridgeRows{(*channelDelivery)(nil), ofLines, &counts.Deliveries},
		bridgeRows{(*channelLinkFailure)(nil), ofLines, &counts.LinkFailures})
	// The WhatsApp ids and statuses of staff messages sent to their numbers.
	sets = append(sets, bridgeRows{(*BridgeMessage)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
		return q.Where("customer_id = ? AND recipient IN (?)", appID, bun.In(b.addresses))
	}, new(int64)})
	if !forgetKeepsOptOuts {
		sets = append(sets, bridgeRows{(*OptOut)(nil), func(q bun.QueryBuilder) bun.QueryBuilder {
			return q.Where("customer_id = ? AND recipient IN (?)", appID, bun.In(b.addresses))
		}, new(int64)})
	}
	return sets
}

// countUserBridge counts the bridge's rows that forgetting an app's end user deletes.
func countUserBridge(ctx context.Context, db bun.IDB, appID, userID string, counts *UserSettings) error {
	bridge, err := userBridgeOf(ctx, db, appID, userID)
	if err != nil {
		return err
	}
	for _, set := range bridge.rows(appID, counts) {
		n, err := db.NewSelect().Model(set.model).ApplyQueryBuilder(set.where).Count(ctx)
		if err != nil {
			return err
		}
		*set.count = int64(n)
	}
	return nil
}

// forgetUserBridge deletes the bridge's rows of an app's end user in tx, counting them.
func forgetUserBridge(ctx context.Context, tx bun.Tx, appID, userID string, counts *UserSettings) error {
	bridge, err := userBridgeOf(ctx, tx, appID, userID)
	if err != nil {
		return err
	}
	for _, set := range bridge.rows(appID, counts) {
		result, err := tx.NewDelete().Model(set.model).ApplyQueryBuilder(set.where).Exec(ctx)
		if err != nil {
			return err
		}
		if *set.count, err = result.RowsAffected(); err != nil {
			return err
		}
	}
	return nil
}

// ForgetUserBridge deletes the channel bridge's and the lines' rows of an app's end user
// (forgetUserBridge) on their own, in one transaction, and returns their counts: what a Chat
// user delete (ChatBridge UserDeleted) erases. The rest of `router usage forget-user`, the
// user's links, contact map rows, profile and usage, is still the command's.
func (s *Store) ForgetUserBridge(ctx context.Context, appID, userID string) (UserSettings, error) {
	var counts UserSettings
	err := s.global.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return forgetUserBridge(ctx, tx, appID, userID, &counts)
	})
	if err != nil {
		return UserSettings{}, stack.Wrap(fmt.Errorf("store: forget user bridge: %w", err))
	}
	return counts, nil
}
