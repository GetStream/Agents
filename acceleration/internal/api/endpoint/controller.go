// Package endpoint defines the transport-free controller contract.
package endpoint

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/events"
)

// Access declares whether an end user's device may reach an endpoint.
type Access string

const (
	AccessServerOnly       Access = ""                  // zero value: refused for end-user devices
	AccessClientAccessible Access = "client_accessible" // sets x-client-accessible: true
)

// Spec declares what an endpoint is.
type Spec struct {
	Name              string
	Summary           string
	Description       string
	Tags              []string
	Status            int    // 0 is 200
	StatusDescription string // description of the Status response
	Access            Access
	Errors            map[int]string // documented failures; "" keeps the standard description
	Events            []events.Type  // event types the endpoint can emit
	Deprecated        bool
}

// Controller is one API operation, independent of the HTTP framework.
type Controller[Input, Output any] interface {
	// Spec describes the operation without needing runtime dependencies.
	Spec() Spec
	Handle(ctx context.Context, in Input) (Output, error)
}

// Authorizer is optionally implemented by a Controller whose request carries
// caller-dependent authorization rules. It runs after server-side field checks
// and before input validation and Handle.
type Authorizer[Input any] interface {
	Authorize(ctx context.Context, in Input) error
}
