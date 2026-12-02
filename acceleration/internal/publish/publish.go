// Package publish names the interfaces the router's outbound events are sent through, so
// that each such call reads the same and can be found by one name.
package publish

import "context"

// Publisher sends events on without waiting on I/O or a slow consumer: it may take a short
// lock, never a network call. Publish never fails the caller and is safe for concurrent
// use. A publisher that can fall behind keeps its own bounded queue and drops what it
// cannot send.
type Publisher[E any] interface {
	Publish(E)
}

// DurablePublisher queues an event durably before it returns. Nil means it was queued for
// every destination that takes it, possibly none; an error means it was not queued.
type DurablePublisher[E any] interface {
	Publish(ctx context.Context, event E) error
}

// Fanout publishes to each publisher in order.
type Fanout[E any] []Publisher[E]

func (f Fanout[E]) Publish(e E) {
	for _, p := range f {
		p.Publish(e)
	}
}
