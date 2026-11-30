// Package events defines the event contract declared on endpoints.
package events

// Type names a kind of event an endpoint can emit.
type Type string

// Event is one emitted event carrying its payload.
type Event interface {
	Type() Type
}
