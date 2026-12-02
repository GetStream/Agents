package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"
	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatlog"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// guestTokenValidity is how long a guest's token lasts.
//
// Longer than a listener's, because a guest is a person having a conversation rather than a
// process reading one: somebody who asked a question, read the answer, and came back after
// lunch should not find themselves logged out of a conversation they can see on the screen.
// Short enough that a token left in a stale browser tab stops working eventually.
const guestTokenValidity = 24 * time.Hour

// guestPrefix marks the ids this mints, so a guest is recognisable as one in a transcript
// and in the Stream dashboard without looking the row up.
const guestPrefix = "guest-"

// guestRole is what Stream is told these users are. It is the role an app turns off when it
// does not admit guests, so naming it here is what makes that switch mean anything.
const guestRole = "guest"

// guestsPerAddress is how many new guests one address may mint in one app in guestWindow.
// An IPv6 address is counted by its /64 (routing.Caller.CountedAddress).
//
// A device keeps the guest it was minted and comes back as them with its refresh_secret, so a
// person mints a guest once per browser, not once per visit. Every new guest is a user written
// to the app's Stream app and a row here, so a page that mints one on every load, or many
// devices behind one address, should be told to wait rather than add users without end. Sixty
// an hour is set well above one office or household behind one address, and is a choice,
// not a measurement. The app's backend is not counted: it can make users in its Stream app
// without the router anyway, as the daily quota trusts it with its spend.
const guestsPerAddress = 60

// guestWindow is the window guestsPerAddress counts in.
const guestWindow = time.Hour

// newGuestsPrefix starts the key an address's new guests in one app are counted under.
const newGuestsPrefix = "guests:new:"

// createGuestUser mints a guest so somebody can talk to an agent before they sign up, or
// gives a guest coming back a fresh token.
//
// Open to a page on purpose. A guest a backend had to mint is a guest that costs every
// anonymous visitor a round trip through the customer's own servers, which is exactly the
// integration this is meant to remove. What keeps it safe is that a guest id is not evidence
// of who anybody is: it is the author of the guest's messages and a member of their channels,
// so whoever shared a channel with them knows it. A token for an existing guest is only handed
// to a caller that proves it is that guest (returningGuest); any other caller naming an id is
// minted a new guest, exactly as if it had named none.
func (s *Server) createGuestUser(ctx context.Context, request *createGuestUserRequest) (*createGuestUserResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	// A suspended organization may do no work at all, and a guest is only minted to do some.
	// Its money is not asked: a guest costs nothing, and an organization out of credit still
	// runs the models that cost nothing.
	if _, err := s.policies.Admit(ctx, routing.Owner{CustomerID: customerID, Attribution: routing.AttributionFrom(ctx)}); err != nil {
		return nil, err
	}
	bound, mintable, err := s.streamFor(ctx, customerID)
	if elsewhere(err) {
		return nil, invalidRequest("this app's Stream app is disconnected, so no guest can be made in it")
	}
	if err != nil {
		return nil, err
	}
	if !mintable {
		return nil, errNoStreamKeys
	}

	body := GuestUserRequest{}
	if request.Body != nil {
		body = *request.Body
	}

	// Asked before the guest is minted rather than after. A token handed out by an app that
	// does not admit guests is one the next request rejects, which reads as a broken
	// deployment rather than as a setting somebody chose.
	if s.store != nil {
		app, err := s.store.Apps.Get(ctx, customerID)
		if err != nil && !errors.Is(err, store.ErrNoApp) {
			return nil, err
		}
		if !app.Settings.GuestAllowed() {
			return nil, forbidden("this app does not admit guests")
		}
	}

	// A reserved id is never a guest's, so it is taken as naming none, and a new guest is
	// minted, as for any id the caller cannot prove is theirs.
	if requested := strings.TrimSpace(value(body.Id)); requested != "" && !strings.HasPrefix(requested, reservedUserIDPrefix) {
		returning, err := s.returningGuest(ctx, customerID, bound, requested, body)
		if err != nil || returning != nil {
			return returning, err
		}
	}
	return s.newGuest(ctx, customerID, bound, body)
}

// newGuest mints a guest nobody has been before, and a refresh secret to come back with.
func (s *Server) newGuest(ctx context.Context, customerID string, bound streamapp.Bound, body GuestUserRequest) (*createGuestUserResponse, error) {
	// Counted before the guest is written, so a refused one is in neither Chat nor the store.
	// A caller with no address counts against nobody, as in the daily quota.
	if caller := CallerFrom(ctx); !caller.ServerSide && caller.IP != "" {
		key := newGuestsPrefix + url.QueryEscape(customerID) + ":" + caller.CountedAddress()
		if _, over := s.newGuests.Admit(ctx, "", key, guestsPerAddress, guestWindow); over > 0 {
			wait := waitSeconds(over)
			return nil, huma.ErrorWithHeaders(rateLimited(fmt.Sprintf(
				"this address, or its IPv6 /64, has minted %d guests of this app this hour: try again in %ss", guestsPerAddress, wait)),
				http.Header{"Retry-After": {wait}})
		}
	}
	userID := guestPrefix + store.NewID()
	name := value(body.Name)
	if name == "" {
		name = "Guest"
	}

	if err := s.updateGuestProfile(ctx, bound, userID, name, value(body.Custom)); err != nil {
		return nil, err
	}
	token, expiresAt, err := s.mintGuestToken(ctx, bound, userID, "")
	if err != nil {
		return nil, err
	}

	// Recorded after the token is minted, so a guest that could not be given one leaves no
	// row behind. Without a store guests still work; they simply cannot be claimed later or
	// come back once their token expires, because there is nothing that says which ids were
	// ever guests of this app.
	rendered := GuestUser{Id: userID, Token: token, Name: &name, ExpiresAt: &expiresAt, Custom: body.Custom}
	if s.store != nil {
		secret, hash, err := store.NewGuestSecret()
		if err != nil {
			return nil, err
		}
		guest := &store.User{
			ID: userID, CustomerID: customerID, Name: name, Custom: value(body.Custom), RefreshSecretHash: hash,
			RefreshFamilySecretHash: store.GuestSecretFamilyHash(secret),
		}
		if err := s.store.Users.InsertGuest(ctx, guest); err != nil {
			return nil, err
		}
		rendered.RefreshSecret = &secret
	}
	return &createGuestUserResponse{Body: rendered}, nil
}

// returningGuest gives an existing guest a fresh token, when the caller proves it may have
// one. It answers nil, with no error, for a caller that proves nothing, which is then minted a
// new guest instead: refusing would tell whoever is guessing which ids are guests and which
// have signed up, and would strand a device holding a guest from before secrets existed.
//
// Three things prove it:
//   - the app's backend, which can mint a token for anyone anyway;
//   - the guest's own token, still valid, naming this id. A token the router first mints
//     carries no role claim, so it reads as KindAuthenticated rather than KindGuest; the token
//     a KindGuest refreshes to says the role theirs did. A caller that only named an id in a
//     header is KindAnonymous and proves nothing;
//   - the refresh secret the guest was last handed, which is spent by being used.
func (s *Server) returningGuest(ctx context.Context, customerID string, bound streamapp.Bound, requested string, body GuestUserRequest) (*createGuestUserResponse, error) {
	kind := KindFrom(ctx)
	server := kind == auth.KindServer
	self := (kind == auth.KindAuthenticated || kind == auth.KindGuest) && CallerFrom(ctx).UserID == requested
	if s.store == nil {
		// Nothing records which ids are guests, so nothing can say this one is not
		// somebody's real account.
		if server {
			return nil, invalidRequest("this deployment records no guests, so a guest id cannot be reused")
		}
		return nil, nil
	}

	if !server && !self {
		return s.redeemGuestSecret(ctx, customerID, bound, requested, strings.TrimSpace(value(body.RefreshSecret)))
	}

	held, err := s.store.Users.GetGuest(ctx, customerID, requested)
	switch {
	case err != nil || (!held.Minted && !s.ownApp(customerID, bound.Identity.StreamApp)):
		// Not a guest this customer was handed. It may be nobody at all, or a real user, which
		// is not something this can tell apart -- so the name is refused rather than guessed
		// at. In an app shared with other customers, a guest only recorded from a token the
		// app signed itself is no proof either: the app may sign any id. In its own app every
		// id is the customer's anyway.
		return nil, invalidRequest("that id is not a guest of this app, so a token cannot be minted for it")
	case held.ClaimedBy != "":
		return nil, invalidRequest("that guest has been claimed, so they have an account to sign in with")
	}

	// Only the backend may rename a guest here: a guest's own token is proof of who they are,
	// not a profile editor, and the name is what a transcript shows to the people reading it.
	name, custom := held.Name, held.Custom
	if server {
		name = cmp.Or(value(body.Name), held.Name, "Guest")
		if body.Custom != nil {
			custom = *body.Custom
		}
		if err := s.updateGuestProfile(ctx, bound, requested, name, custom); err != nil {
			return nil, err
		}
		if err := s.store.Users.SetGuestProfile(ctx, customerID, requested, name, custom); err != nil {
			return nil, err
		}
	}

	// What a guest keeps is kept for the kind their token proves (auth.Kind.Reaches), so the
	// next token proves the same one. The backend's says nothing of the guest's.
	var role string
	if kind == auth.KindGuest || (server && s.seenAsGuest(customerID, bound, held)) {
		role = guestRole
	}
	token, expiresAt, err := s.mintGuestToken(ctx, bound, requested, role)
	if err != nil {
		return nil, err
	}
	secret, _, err := store.NewGuestSecret()
	if err != nil {
		return nil, err
	}

	// The backend hands out a new secret, replacing the old: it is what an app does for a
	// device it has decided is this guest. The guest's own token only gives one to a guest
	// holding none, such as one minted before secrets existed, or an expired one; one holding a
	// working secret keeps it, and one whose secret a replay cleared is given none.
	issued := true
	if server {
		err = s.store.Users.SetGuestSecret(ctx, customerID, requested, secret)
	} else {
		issued, err = s.store.Users.GiveGuestSecret(ctx, customerID, requested, secret)
	}
	if err != nil {
		return nil, err
	}
	if !issued {
		secret = ""
	}
	return returned(requested, token, name, custom, expiresAt, secret), nil
}

// redeemGuestSecret gives a fresh token to the guest whose refresh secret this is, and the
// next secret in its place. A secret that is wrong, spent, expired or missing answers nil, so
// the caller is minted a new guest instead.
//
// The token is minted before the secret is spent, so a failure to mint, which can be a call to
// Stream's gateway, leaves the device holding a secret that still works. Spending it is one
// conditional update, so of two requests replaying it only one is answered; the other's token is
// never handed out. Every request carrying a secret costs a mint, right or wrong, which says
// nothing about whether the id is a guest's.
func (s *Server) redeemGuestSecret(ctx context.Context, customerID string, bound streamapp.Bound, requested, secret string) (*createGuestUserResponse, error) {
	if secret == "" {
		return nil, nil
	}
	next, _, err := store.NextGuestSecret(secret)
	if err != nil {
		return nil, err
	}
	// What the guest keeps is kept for the kind their token said, so the next one says it too. A
	// row that is no guest's is refused below.
	held, err := s.store.Users.GetGuest(ctx, customerID, requested)
	if err != nil && !errors.Is(err, store.ErrNotAGuest) {
		return nil, err
	}
	var role string
	if s.seenAsGuest(customerID, bound, held) {
		role = guestRole
	}
	token, expiresAt, err := s.mintGuestToken(ctx, bound, requested, role)
	if err != nil {
		return nil, err
	}
	held, err = s.store.Users.RotateGuestSecret(ctx, customerID, requested, secret, next)
	if errors.Is(err, store.ErrGuestSecretReplayed) {
		// Answered as any refused secret, so whoever replayed it learns nothing. Whoever redeemed
		// it first may be the thief, so the guest's secret is gone and only the app's backend
		// brings them back. A device retrying a request whose answer it lost, later than
		// GuestSecretReplayGrace, also lands here: this line is a leak or such a late retry.
		s.logger.WarnContext(ctx, "a spent guest refresh secret was presented again, so the guest's secret was cleared",
			"user", requested)
		return nil, nil
	}
	if errors.Is(err, store.ErrGuestSecretRefused) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return returned(requested, token, held.Name, held.Custom, expiresAt, next), nil
}

// updateGuestProfile tells Stream who a guest is, with the role an app turns off when it does
// not admit them.
func (s *Server) updateGuestProfile(ctx context.Context, bound streamapp.Bound, userID, name string, custom map[string]any) error {
	role := guestRole
	_, err := bound.Client.UpdateUsers(ctx, &getstream.UpdateUsersRequest{
		Users: map[string]getstream.UserRequest{
			userID: {ID: userID, Name: &name, Role: &role, Custom: custom},
		},
	})
	return stack.Wrap(err)
}

// mintGuestToken mints a guest's Stream token, saying role when it is not empty, and says when
// it stops working.
func (s *Server) mintGuestToken(ctx context.Context, bound streamapp.Bound, userID, role string) (string, time.Time, error) {
	expiresAt := time.Now().UTC().Add(guestTokenValidity)
	token, _, err := s.stream.MintUserTokenAs(ctx, bound, requestKeyFrom(ctx), userID, role, guestTokenValidity)
	if err != nil {
		return "", time.Time{}, stack.Wrap(err)
	}
	return token, expiresAt, nil
}

// seenAsGuest reports whether a guest's tokens say the guest role: they are recorded from one
// the app signed (Users.Seen), and not minted with none, here or where an import brought them
// from. That import is the app's word, taken only in its own Stream app, where it signs any token
// anyway. Behind a proxy no token is read, and its gateway signs no role.
func (s *Server) seenAsGuest(customerID string, bound streamapp.Bound, held store.User) bool {
	minted := held.Minted || (held.MintedElsewhere && s.ownApp(customerID, bound.Identity.StreamApp))
	return !minted && s.authMode != auth.Proxy
}

// returned renders a guest coming back, with no refresh_secret when none was issued.
func returned(userID, token, name string, custom map[string]any, expiresAt time.Time, secret string) *createGuestUserResponse {
	rendered := GuestUser{Id: userID, Token: token, Name: &name, ExpiresAt: &expiresAt}
	if secret != "" {
		rendered.RefreshSecret = &secret
	}
	if len(custom) > 0 {
		rendered.Custom = &custom
	}
	return &createGuestUserResponse{Body: rendered}
}

// claimGuestUser moves a guest's conversations onto the account they turned out to be.
//
// Server-side only, and the one operation here that most needs to be: only the customer's
// own backend knows that a given guest is a given account, because it is the thing that just
// authenticated them. A page allowed to ask this could claim anybody's conversations by
// guessing a guest id, which is the whole attack.
func (s *Server) claimGuestUser(ctx context.Context, request *claimGuestUserRequest) (*claimGuestUserResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, notFound("this deployment records no guests, so there is nothing to claim")
	}
	guestID := strings.TrimSpace(request.Body.GuestId)
	userID := strings.TrimSpace(request.Body.UserId)
	if guestID == "" || userID == "" {
		return nil, invalidRequest("a guest id and a user id are required")
	}
	if failure, refused := refuseReservedUserID("user_id", userID); refused {
		return nil, failure
	}
	if guestID == userID {
		return nil, invalidRequest("a guest cannot be claimed by itself")
	}

	guest, err := s.store.Users.GetGuest(ctx, customerID, guestID)
	if err != nil {
		return nil, unknownOr(err, store.ErrNotAGuest, notFound("no such guest"))
	}
	// A second claim naming the same account is the same claim arriving twice, which is not a
	// conflict: a retried request must not read as somebody else's.
	if guest.ClaimedBy != "" && guest.ClaimedBy != userID {
		return nil, conflict("that guest was already claimed")
	}
	// Once every step below ran, the same claim has nothing left to do. Until then it runs them
	// all again, since the first may have stopped after marking the guest, before the sessions
	// in a shard moved or the account joined their channels.
	if guest.ClaimFinishedAt != nil {
		return &claimGuestUserResponse{Body: ClaimGuestResult{GuestId: guestID, UserId: userID, SessionsMoved: 0}}, nil
	}

	moved, err := s.store.Users.ClaimGuest(ctx, customerID, guestID, userID)
	// Another claim won since the guest was read.
	if errors.Is(err, store.ErrGuestClaimed) {
		return nil, conflict("that guest was already claimed")
	}
	if err != nil {
		return nil, err
	}

	// The guest's row has changed under every replica holding it, so the caches are told.
	// The account they turned out to be is not recorded here: the next request they make
	// carries their own token, and that is what says which kind of user they are.
	s.store.Users.Forget(ctx, customerID, guestID)

	// The channels come after the rows, and a failure here is logged rather than returned.
	// The conversations have already moved, which is the part that matters; a membership that
	// could not be added leaves the person able to find the conversation and unable to read
	// it, and answering with an error would have them try again against rows already moved.
	if err := s.addToGuestChannels(ctx, customerID, guestID, userID); err != nil {
		s.logger.Error("claimed a guest but could not add the account to their channels",
			"guest", guestID, "user", userID, "error", err)
	}
	// What the agent learned about the guest becomes the account's off the claim's path: the
	// memory store extracts the guest's last words after the claim, and may fail or be out of
	// quota, so the move is queued and run in passes until nothing is left (MoveGuestMemories).
	// Queued before the claim is finished, so a claim that could not queue it is sent again.
	if s.sessions != nil {
		if err := s.sessions.QueueMemoryMove(ctx, customerID, guestID, userID); err != nil && !errors.Is(err, session.ErrNoMemory) {
			return nil, err
		}
	}
	// Last, so a claim that stopped before here is finished by the same claim sent again.
	if err := s.store.Users.FinishGuestClaim(ctx, customerID, guestID, userID); err != nil {
		return nil, err
	}

	return &claimGuestUserResponse{Body: ClaimGuestResult{GuestId: guestID, UserId: userID, SessionsMoved: int(moved)}}, nil
}

// addToGuestChannels puts the real account into the transcripts the guest was talking in, so
// the conversations a claim just moved are readable by the person they moved to.
func (s *Server) addToGuestChannels(ctx context.Context, customerID, guestID, userID string) error {
	if s.stream == nil {
		return nil
	}

	// The sessions have already been rewritten, so they are found by the account rather than
	// by the guest. Only the ones that kept a transcript have a channel to join, and only the
	// ones the account reaches: an anonymous caller that went by its id is somebody else.
	moved, err := s.store.Sessions.Select(ctx, customerID, store.SessionFilter{
		UserID: userID, CallerKinds: []string{string(auth.KindAuthenticated), string(auth.KindServer)}, Limit: 200,
	})
	if err != nil {
		return err
	}

	var failures []error
	for _, one := range moved {
		channel := transcriptChannel(one)
		if channel == "" {
			continue
		}
		// Each conversation is joined in the app it was held in, which for a guest who
		// talked before their app had an identity of its own is the deployment's.
		bound, err := s.streamForApp(ctx, customerID, one.StreamAppPK, false)
		if _, refused := refusal(err, "", ""); refused {
			continue
		}
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if err := refuseChannelOutside(ctx, bound.Client, customerID, channel); err != nil {
			failures = append(failures, err)
			continue
		}
		_, err = bound.Client.Chat().UpdateChannel(ctx, chatlog.ChannelType, channel,
			&getstream.UpdateChannelRequest{
				AddMembers: []getstream.ChannelMemberRequest{{UserID: userID}},
			})
		if err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return stack.Wrap(errors.Join(failures...))
	}
	return nil
}

// transcriptChannel is the Stream Chat channel a session's words are in, empty for one that
// kept none.
//
// Two kinds of session write into the same channel type under different ids: a conversation
// held in writing is keyed by the id of the channel it opened, and a call's transcript is
// keyed by the agent taking it. Picking the wrong one here would add somebody to a channel
// that does not exist, which reports as success and reads as a claim that did nothing.
func transcriptChannel(one store.AgentSession) string {
	if one.ConversationID != "" {
		return conversationChannel(one.ConversationID)
	}
	return one.AgentID
}

// conversationChannel is the id of the agent channel a conversation id names. A conversation
// on a channel of another type, one an agent config answers in, names none: that channel is the
// customer's own, whose members the router does not choose, and it holds no call's transcript.
func conversationChannel(cid string) string {
	id, agent := strings.CutPrefix(cid, chatlog.ChannelType+":")
	if !agent {
		return ""
	}
	return id
}

// registerGuests declares the operations served in guests.go.

type createGuestUserRequest struct {
	Body *GuestUserRequest
}

type createGuestUserResponse struct {
	Body GuestUser
}

type claimGuestUserRequest struct {
	Body ClaimGuestRequest
}

type claimGuestUserResponse struct {
	Body ClaimGuestResult
}
