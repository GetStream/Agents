package store

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// bridgeMessageKeep is how long a sent message's row is kept: longer than Meta reports
// statuses for a message and than Chat retries an event, so a quoted reply, a reaction or a
// status of a month-old message still finds it.
const bridgeMessageKeep = 30 * 24 * time.Hour

// bridgeMessagesPrunedEvery is how often rows older than bridgeMessageKeep are deleted, rarely
// enough that a busy line does not pay for it on every send.
const bridgeMessagesPrunedEvery = time.Minute

// BridgeMessage is one WhatsApp message the router sent for a staff message in Chat.
type BridgeMessage struct {
	bun.BaseModel `bun:"table:bridge_messages,alias:bm"`

	// WAMID is the id Meta gave the WhatsApp message.
	WAMID      string `bun:"wamid,pk"`
	CustomerID string `bun:"customer_id,notnull"`
	// StreamAppPK is the Stream app of the Chat message; zero, stored as NULL, is the
	// deployment's own.
	StreamAppPK   int64  `bun:"stream_app_pk,nullzero"`
	ChatMessageID string `bun:"chat_message_id,notnull"`
	// PhoneNumberID is the business number it was sent from.
	PhoneNumberID string `bun:"phone_number_id,notnull"`
	// Recipient is the number it was sent to.
	Recipient string    `bun:"recipient,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// Validate refuses a row that does not tie a WhatsApp message to a Chat one.
func (m *BridgeMessage) Validate() error {
	return validate("bridge message").
		required("wamid", m.WAMID).
		required("customer_id", m.CustomerID).
		required("chat_message_id", m.ChatMessageID).
		required("phone_number_id", m.PhoneNumberID).
		required("recipient", m.Recipient).
		done()
}

// BridgeMessages are the WhatsApp messages sent for staff messages in Chat, in the shared
// database.
type BridgeMessages struct {
	store *Store
	// pruned is when old rows were last deleted, in Unix nanoseconds.
	pruned atomic.Int64
}

// Insert records a sent message. A second insert of the same wamid changes nothing.
func (r *BridgeMessages) Insert(ctx context.Context, message *BridgeMessage) error {
	if err := message.Validate(); err != nil {
		return stack.Wrap(err)
	}
	if err := r.prune(ctx); err != nil {
		return err
	}
	_, err := r.store.global.NewInsert().Model(message).
		Column("wamid", "customer_id", "stream_app_pk", "chat_message_id", "phone_number_id", "recipient").
		On("CONFLICT (wamid) DO NOTHING").
		Exec(ctx)
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: insert bridge message: %w", err))
	}
	return nil
}

// WAMID returns the id of the first WhatsApp message sent for a customer's Chat message, or ""
// when none was.
func (r *BridgeMessages) WAMID(ctx context.Context, customerID, chatMessageID string) (string, error) {
	var ids []string
	err := r.store.global.NewSelect().Model((*BridgeMessage)(nil)).
		Column("wamid").
		Where("customer_id = ? AND chat_message_id = ?", customerID, chatMessageID).
		OrderExpr("created_at").
		Limit(1).
		Scan(ctx, &ids)
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("store: bridge message: %w", err))
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// prune deletes rows older than bridgeMessageKeep, at most once every bridgeMessagesPrunedEvery.
func (r *BridgeMessages) prune(ctx context.Context) error {
	now := time.Now().UTC()
	if last := r.pruned.Load(); now.UnixNano()-last < int64(bridgeMessagesPrunedEvery) || !r.pruned.CompareAndSwap(last, now.UnixNano()) {
		return nil
	}
	if _, err := r.store.deleteInBatches(ctx, r.store.global, "bridge_messages", "created_at < ?", now.Add(-bridgeMessageKeep)); err != nil {
		return stack.Wrap(fmt.Errorf("store: prune bridge messages: %w", err))
	}
	return nil
}
