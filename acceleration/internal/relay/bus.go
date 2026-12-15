// Package relay carries pub/sub messages between the nodes of a deployment over Redis
// (used by node.Workers for cross-node dispatch work).
package relay

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/rueidis"
)

// publishTimeout bounds one publish.
const publishTimeout = 2 * time.Second

// resubscribeAfter is how long a broken subscription waits before trying again, which is
// long enough not to spin against a Redis that is down and short enough that a peer
// reconnects promptly once Redis recovers.
const resubscribeAfter = time.Second

// Options configures a Bus.
type Options struct {
	// Redis is required, and is the same client the rest of the deployment uses.
	Redis  rueidis.Client
	Logger *slog.Logger
}

// Bus publishes and subscribes to Redis pub/sub channels.
type Bus struct {
	redis  rueidis.Client
	logger *slog.Logger
}

// New returns a Bus backed by Redis.
func New(options Options) (*Bus, error) {
	if options.Redis == nil {
		return nil, errors.New("relay: a redis client is required")
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Bus{
		redis:  options.Redis,
		logger: logger,
	}, nil
}

// Publish sends one message, which every node subscribed to the channel receives.
func (b *Bus) Publish(ctx context.Context, channel string, message any) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()

	return b.redis.Do(ctx, b.redis.B().Publish().Channel(channel).Message(string(payload)).Build()).Error()
}

// Subscribe starts delivering a channel's messages to deliver, and returns once the
// subscription is live so that whatever the caller publishes next is heard by its peers.
//
// It goes on delivering until the context is done, resubscribing if the connection
// breaks, and closes the channel it returns once it has stopped. Messages arrive on a
// goroutine of the client's, one at a time, so deliver has to hand anything slow to
// somebody else.
func (b *Bus) Subscribe(ctx context.Context, channel string, deliver func([]byte)) (<-chan struct{}, error) {
	live := make(chan error, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b.subscribe(ctx, channel, deliver, live)
	}()

	select {
	case err := <-live:
		return stopped, err
	case <-ctx.Done():
		return stopped, ctx.Err()
	}
}

// subscribe holds the subscription up, reporting only the first attempt: a caller waits
// to know whether the bus works at all, and a connection lost later is this loop's
// problem rather than theirs.
func (b *Bus) subscribe(ctx context.Context, channel string, deliver func([]byte), live chan<- error) {
	first := true
	for ctx.Err() == nil {
		err := b.redis.Dedicated(func(conn rueidis.DedicatedClient) error {
			broken := conn.SetPubSubHooks(rueidis.PubSubHooks{
				OnMessage: func(message rueidis.PubSubMessage) { deliver([]byte(message.Message)) },
			})
			// Do rather than Receive, because it returns once Redis has confirmed the
			// subscription rather than when it ends, which is what makes waiting for it
			// possible.
			if err := conn.Do(ctx, conn.B().Subscribe().Channel(channel).Build()).Error(); err != nil {
				return err
			}
			if first {
				live <- nil
				first = false
			}
			select {
			case err := <-broken:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		if first {
			live <- err
			first = false
		}
		if ctx.Err() != nil || errors.Is(err, rueidis.ErrClosing) {
			return
		}
		b.logger.Warn("the relay subscription broke", "channel", channel, "error", err)
		select {
		case <-time.After(resubscribeAfter):
		case <-ctx.Done():
			return
		}
	}
}
