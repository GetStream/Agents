package userteams

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// TTL is how long a user's teams read from Stream are taken on trust. Every message and
// socket of a running chat in a teams app asks, and every occurrence of a task, and Stream rate
// limits the query per app. A user taken out of a team reaches its agents for up to this long
// after. A user added to one is not kept out as long: held teams that refuse ask again
// (Recheck).
const TTL = 30 * time.Second

// Recheck is how often held teams that refuse a user are asked of Stream again. A user
// refused over and over costs Stream one query this often, and one added to a team since the
// last time Stream was asked is let in once this long has passed at most.
const Recheck = time.Second

// maxHeld bounds the users whose teams one router holds, across every app it serves.
const maxHeld = 100_000

// ErrUnreadable is returned for an end user whose teams the resolver could not read.
var ErrUnreadable = errors.New("userteams: could not read the user's teams from Stream")

// errNoStream is a deployment with no Stream app, or none for the customer.
var errNoStream = errors.New("userteams: no Stream app is configured for this customer")

// errSharedStream is a customer acting in the deployment's shared Stream app, which is not its own.
var errSharedStream = errors.New("userteams: the customer has no Stream app of its own to read teams from")

// Option adjusts a Resolver as NewResolver makes it.
type Option func(*Resolver)

// WithClock sets the clock the resolver uses to age the teams it holds, so that a test can let
// them expire without waiting.
func WithClock(now func() time.Time) Option {
	return func(r *Resolver) {
		if now != nil {
			r.held.now = now
		}
	}
}

// Resolver reads which teams limit an end user, and holds what Stream told it for TTL. A nil
// Resolver, or one with no store, refuses every end user.
type Resolver struct {
	store  *store.Store
	stream *streamapp.Clients
	logger *slog.Logger
	held   *heldTeams
}

// NewResolver returns a Resolver that holds no teams yet. stream is nil when the deployment has
// no Stream app, and then no user's teams can be read.
func NewResolver(st *store.Store, stream *streamapp.Clients, logger *slog.Logger, opts ...Option) *Resolver {
	r := &Resolver{store: st, stream: stream, logger: logger, held: newHeldTeams()}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// For returns the Scope of whoever makes a request. A server-side request comes from the app's
// backend, which teams do not limit, so it gets a Scope that refuses nothing.
func (r *Resolver) For(ctx context.Context, appID string, caller routing.Caller, serverSide bool) (Scope, error) {
	if serverSide {
		return Scope{}, nil
	}
	return r.ForUser(ctx, appID, caller)
}

// ForUser is the Scope of an end user. A resolver that is nil or has no store returns
// ErrUnreadable, since the zero Scope would open every team's configs to them.
func (r *Resolver) ForUser(ctx context.Context, appID string, caller routing.Caller) (Scope, error) {
	if r == nil || r.store == nil {
		return Scope{}, ErrUnreadable
	}
	settings, err := r.store.Apps.GetSettings(ctx, appID)
	if err != nil {
		return Scope{}, err
	}
	if !settings.AgentTeamsChecked() {
		return Scope{}, nil
	}
	return r.callerTeams(ctx, appID, caller)
}

// callerTeams is the gate of the end user caller, by their teams as their user in the
// customer's own Stream app holds them: an app the customer holds a token for, or the
// deployment's own app when the customer is that app's. A customer that only borrows the
// deployment's app reads none: user ids there are not the customer's and whoever holds that
// app writes their teams. A caller with no token is in none: the user id it goes by is a claim
// nobody checked, and reading that user's teams would let anybody borrow them. What Stream
// tells is held for TTL (heldTeams), and held teams that refuse ask it again.
func (r *Resolver) callerTeams(ctx context.Context, customerID string, caller routing.Caller) (Scope, error) {
	if !caller.Verified {
		return newScope(nil, nil), nil
	}
	bound, ok, err := r.stream.OptionalFor(ctx, customerID)
	switch {
	case err == nil && !ok:
		err = errNoStream
	case err == nil && !bound.Identity.Registered && !r.stream.OwnsApp(customerID, bound.Identity.StreamApp):
		err = errSharedStream
	}
	if err == nil {
		key := heldTeamsKey(customerID, bound.Client, caller.UserID)
		read := func(ctx context.Context) ([]string, error) {
			return conversation.UserTeams(ctx, bound.Client, caller.UserID)
		}
		if teams, held := r.held.of(key); held {
			again := func(ctx context.Context) ([]string, bool) {
				teams, held, err := r.held.again(ctx, key, read)
				if err != nil {
					r.logger.Warn("could not read a user's teams from Stream again, the held ones stand",
						"user", caller.UserID, "error", err)
				}
				return teams, held
			}
			return newScope(teams, again), nil
		}
		var teams []string
		if teams, err = read(ctx); err == nil {
			r.held.keep(key, teams)
			return newScope(teams, nil), nil
		}
	}
	r.logger.Error("could not read a user's teams from Stream", "user", caller.UserID, "error", err)
	return Scope{}, ErrUnreadable
}

// heldTeams are end users' teams as Stream last told them, each for TTL, by customer, Stream
// app and user (heldTeamsKey). A read that failed is not held: while Stream fails, a user it told
// nothing in the last TTL is refused as before, and held teams that refuse stand (again).
type heldTeams struct {
	mu sync.Mutex
	// now is the clock a read's age is told by, read under mu.
	now  func() time.Time
	read map[string]teamsRead
}

// teamsRead is one user's teams and when Stream told them.
type teamsRead struct {
	teams []string
	at    time.Time
	// asked is when Stream was last asked again for a refusal of these teams, answered or not.
	// asking is closed once that read ends, and is nil when none is running.
	asked  time.Time
	asking chan struct{}
}

func newHeldTeams() *heldTeams {
	return &heldTeams{now: time.Now, read: map[string]teamsRead{}}
}

// heldTeamsKey names a user of customer in the Stream app client acts in: a user id is the app's,
// and the same id under two customers or two apps is held twice.
func heldTeamsKey(customerID string, client *getstream.Stream, userID string) string {
	return customerID + "\x00" + client.BaseUrl() + "\x00" + client.ApiKey() + "\x00" + userID
}

// of is the teams held under key, when Stream told them less than TTL ago.
func (h *heldTeams) of(key string) ([]string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	held, ok := h.read[key]
	if !ok || h.now().Sub(held.at) >= TTL {
		return nil, false
	}
	return held.teams, true
}

// keep holds teams under key from now. A full cache is emptied rather than walked, as
// conversation's known users are.
func (h *heldTeams) keep(key string, teams []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.read) >= maxHeld {
		clear(h.read)
	}
	h.read[key] = teamsRead{teams: teams, at: h.now()}
}

// again is the teams held under key once Stream is asked for them through read again, for a
// refusal they make: a user added to a team since is let in now, not once TTL has passed.
// Stream is asked for a key at most once per Recheck, answered or not, and a refusal while
// it is being asked waits for that answer, so a user refused over and over does not ask each
// time. held is false when nothing is held under key any more. err is read's, for the caller
// that ran it; the teams held before stand.
func (h *heldTeams) again(ctx context.Context, key string, read func(context.Context) ([]string, error)) (teams []string, held bool, err error) {
	h.mu.Lock()
	entry, ok := h.read[key]
	asking := entry.asking
	due := ok && asking == nil && h.now().Sub(entry.asked) >= Recheck
	if due {
		asking = make(chan struct{})
		entry.asked, entry.asking = h.now(), asking
		h.read[key] = entry
	}
	h.mu.Unlock()
	if !due {
		if asking != nil {
			select {
			case <-asking:
			case <-ctx.Done():
			}
		}
		teams, held = h.of(key)
		return teams, held, nil
	}

	fresh, err := read(ctx)
	h.mu.Lock()
	// The entry may have been replaced or dropped while Stream was asked: only the one asking
	// takes the answer.
	if entry, ok := h.read[key]; ok && entry.asking == asking {
		entry.asking = nil
		if err == nil {
			entry.teams, entry.at = fresh, h.now()
		}
		h.read[key] = entry
	}
	h.mu.Unlock()
	close(asking)
	if err != nil {
		teams, held = h.of(key)
		return teams, held, err
	}
	return fresh, true, nil
}
