package endpoint

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// Identity is who made a request, as the router's authentication read it. Every controller
// learns it the same way, through its dependencies, and scopes what it reads and writes to
// AppID.
type Identity struct {
	// OrganizationID is the organization AppID belongs to, empty in a deployment that names an
	// app without naming its organization.
	OrganizationID string
	// AppID is the app the request is for: the customer every tenant-scoped read takes.
	AppID string
	// UserID is the end user the request is for, empty for a backend acting for nobody and
	// for an anonymous caller.
	UserID string
	// Kind is what sort of caller made it: a backend, an end user, a guest or anonymous.
	Kind auth.Kind
	// Caller is the end user and where they called from, which a daily limit is counted
	// against and a session is owned by.
	Caller routing.Caller
}
