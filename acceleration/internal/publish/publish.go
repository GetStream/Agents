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

// Enqueuer stores an event in a persistent queue before it returns (today the
// connector_event_deliveries table in Postgres, one row for each destination), so the
// event outlives this process. It does not deliver the event and does not promise
// delivery: a worker sends it later, retries a failed send, and can give up.
//
// Nil means the event is stored for every destination that takes it, possibly none. An
// error means it is not stored, and the caller still holds the only copy: it answers its
// own source with the failure (so the source sends the event again) or keeps it for its
// next pass.
type Enqueuer[E any] interface {
	Enqueue(ctx context.Context, event E) error
}

// Fanout publishes to each publisher in order.
type Fanout[E any] []Publisher[E]

func (f Fanout[E]) Publish(e E) {
	for _, p := range f {
		p.Publish(e)
	}
}
