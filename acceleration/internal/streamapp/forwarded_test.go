//go:build integration

package streamapp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

const (
	forwardedKey    = "forwarded-key"
	forwardedSecret = "the-apps-own-secret"
	gatewayBearer   = "the-routers-bearer"
)

// gateway is the mint endpoint of the gateway in front of the router, signing with the
// app's secret, which only it holds.
type gateway struct {
	*httptest.Server
	clock *clock
	mu    sync.Mutex
	asked []map[string]any
}

func (s *StoredSuite) gateway() *gateway {
	g := &gateway{clock: s.clock}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gatewayBearer {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["path"] = r.URL.Path
		g.mu.Lock()
		g.asked = append(g.asked, body)
		g.mu.Unlock()
		lasts := 24 * time.Hour
		claims := jwt.MapClaims{}
		if ttl, ok := body["ttl_seconds"].(float64); ok {
			lasts = time.Duration(ttl) * time.Second
			claims["user_id"] = body["user_id"]
		}
		expires := g.clock.Now().Add(lasts)
		claims["exp"] = expires.Unix()
		apiKey, _ := body["api_key"].(string)
		if apiKey == "" {
			apiKey = forwardedKey
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"api_key": apiKey, "token": signed(claims), "expires_at": expires,
		})
	}))
	s.T().Cleanup(g.Close)
	return g
}

func (g *gateway) requests() []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]map[string]any(nil), g.asked...)
}

func signed(claims jwt.MapClaims) string {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(forwardedSecret))
	if err != nil {
		panic(err)
	}
	return token
}

// serverToken is a server token the gateway minted, lasting the time given from now.
func (s *StoredSuite) serverToken(lasts time.Duration) string {
	return signed(jwt.MapClaims{"exp": s.clock.Now().Add(lasts).Unix()})
}

func (s *StoredSuite) forwarded(mint *gateway) *Forwarded {
	options := ForwardedOptions{Store: s.store, Sealer: s.sealer, BaseURL: s.stream.URL, Now: s.clock.Now}
	if mint != nil {
		var err error
		options.Mint, err = NewMint(mint.URL, gatewayBearer)
		s.Require().NoError(err)
	}
	forwarded, err := NewForwarded(options)
	s.Require().NoError(err)
	return forwarded
}

func (s *StoredSuite) forwardedSource(forwarded *Forwarded) *Stored {
	source, err := NewStored(StoredOptions{
		Store: s.store, Deployment: s.deployment, Forwarded: forwarded, Now: s.clock.Now,
	})
	s.Require().NoError(err)
	return source
}

func (s *StoredSuite) TestAnAppIsActedInWithTheTokenTheGatewayForwardedForIt() {
	forwarded := s.forwarded(nil)
	token := s.serverToken(24 * time.Hour)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, token)
	s.Require().NoError(err)

	identity, err := s.forwardedSource(forwarded).For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, identity.StreamApp)
	s.Equal(forwardedKey, identity.APIKey)
	s.Equal(token, identity.Token.Reveal())
	s.True(identity.Secret.Empty(), "the router holds none of the app's secrets")
}

func (s *StoredSuite) TestAnotherReplicaActsWithATokenOneReplicaKept() {
	token := s.serverToken(24 * time.Hour)
	_, err := s.forwarded(nil).Keep(s.ctx, s.customer, forwardedKey, token)
	s.Require().NoError(err)

	identity, err := s.forwardedSource(s.forwarded(nil)).For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(token, identity.Token.Reveal())
}

func (s *StoredSuite) TestAnOlderTokenDoesNotReplaceANewerOne() {
	forwarded := s.forwarded(nil)
	newer := s.serverToken(24 * time.Hour)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, newer)
	s.Require().NoError(err)

	kept, err := s.forwarded(nil).Keep(s.ctx, s.customer, forwardedKey, s.serverToken(23*time.Hour))

	s.Require().NoError(err)
	s.False(kept)
	identity, err := s.forwardedSource(s.forwarded(nil)).For(s.ctx, s.customer)
	s.Require().NoError(err)
	s.Equal(newer, identity.Token.Reveal())
}

func (s *StoredSuite) TestATokenThatNeverExpiresIsNotKept() {
	_, err := s.forwarded(nil).Keep(s.ctx, s.customer, forwardedKey, signed(jwt.MapClaims{}))

	s.Error(err)
}

func (s *StoredSuite) TestATokenAboutToExpireIsRefreshedAtTheGateway() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(30*time.Minute))
	s.Require().NoError(err)

	identity, err := s.forwardedSource(forwarded).For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.clock.Now().Add(24*time.Hour).Unix(), identity.TokenExpires.Unix())
	asked := mint.requests()
	s.Require().Len(asked, 1)
	s.Equal("/internal/v1/apps/"+s.customer+"/server-token", asked[0]["path"])
	s.Equal(forwardedKey, asked[0]["api_key"])
}

func (s *StoredSuite) TestAskingWhereAnAppWithATokenAboutToExpireActsAsksTheGatewayNothing() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(30*time.Minute))
	s.Require().NoError(err)

	app, err := NewClients(s.forwardedSource(forwarded), ClientsOptions{}).Placed(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, app, "its own app, as For answers")
	s.Empty(mint.requests())
}

// With no fallback an app's work is made in its own app or nowhere, so a token that has run out
// leaves it there. Catches an app that stopped acting read as sharing the deployment's app, which
// would let it hold a number against every app on the deployment.
func (s *StoredSuite) TestAskingWhereAnAppWhoseTokenRanOutActsAnswersItsOwnApp() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(time.Hour+time.Minute))
	s.Require().NoError(err)
	s.clock.Advance(2 * time.Hour)

	app, err := NewClients(s.forwardedSource(forwarded), ClientsOptions{}).Placed(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, app)
	s.Empty(mint.requests(), "asking where is not acting")
}

// An app whose policy requires an app of its own is in the same place with the fallback on.
// Catches it answered as ErrNoIdentity, a settled answer that reads as sharing every app, which
// would refuse a trunk owner's calls from a number this app bought.
func (s *StoredSuite) TestAskingWhereAnAppThatMustActInItsOwnAndWhoseTokenRanOutActsAnswersItsOwnApp() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(time.Hour+time.Minute))
	s.Require().NoError(err)
	s.clock.Advance(2 * time.Hour)
	source, err := NewStored(StoredOptions{
		Store: s.store, Deployment: s.deployment, Forwarded: forwarded, Now: s.clock.Now,
		FallbackToDeployment: true,
	})
	s.Require().NoError(err)
	source.SetFloor(func(context.Context, string) (bool, error) { return true, nil })

	app, err := NewClients(source, ClientsOptions{}).Placed(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, app)
	s.Empty(mint.requests(), "asking where is not acting")
}

func (s *StoredSuite) TestAnExpiredTokenTheGatewayWillNotReplaceActsNowhere() {
	forwarded := s.forwarded(nil)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(time.Hour+time.Minute))
	s.Require().NoError(err)
	s.clock.Advance(2 * time.Hour)

	_, err = s.forwardedSource(forwarded).For(s.ctx, s.customer)

	s.ErrorIs(err, ErrNoIdentity)
}

func (s *StoredSuite) TestAnAppNoTokenWasForwardedForActsNowhere() {
	_, err := s.forwardedSource(s.forwarded(nil)).For(s.ctx, s.customer)

	s.ErrorIs(err, ErrNoIdentity)
}

// placeholder is the row the migration seeds for an app that had registered its keys: no
// token, already expired, naming the key to mint with.
func (s *StoredSuite) placeholder() {
	_, err := s.store.StreamAppTokens.Keep(s.ctx, &store.StreamAppToken{
		StreamAppPK: s.app, CustomerID: s.customer, APIKey: forwardedKey, Sealed: []byte{}, ExpiresAt: time.Unix(0, 0),
	})
	s.Require().NoError(err)
}

func (s *StoredSuite) TestASeededPlaceholderIsRefreshedAtTheGateway() {
	s.placeholder()
	mint := s.gateway()

	identity, err := s.forwardedSource(s.forwarded(mint)).For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(forwardedKey, identity.APIKey)
	s.Equal(s.clock.Now().Add(24*time.Hour).Unix(), identity.TokenExpires.Unix())
	asked := mint.requests()
	s.Require().Len(asked, 1)
	s.Equal("/internal/v1/apps/"+s.customer+"/server-token", asked[0]["path"])
	s.Equal(forwardedKey, asked[0]["api_key"])
	reread, err := s.forwardedSource(s.forwarded(nil)).For(s.ctx, s.customer)
	s.Require().NoError(err)
	s.Equal(identity.Token.Reveal(), reread.Token.Reveal(), "the minted token replaced the placeholder")
}

func (s *StoredSuite) TestASeededPlaceholderWithNoGatewayActsNowhere() {
	s.placeholder()

	_, err := s.forwardedSource(s.forwarded(nil)).For(s.ctx, s.customer)

	s.ErrorIs(err, ErrNoIdentity)
}

func (s *StoredSuite) TestWorkPinnedToAnAppIsFinishedWithItsForwardedToken() {
	forwarded := s.forwarded(nil)
	token := s.serverToken(24 * time.Hour)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, token)
	s.Require().NoError(err)

	identity, err := s.forwardedSource(forwarded).ForApp(s.ctx, s.customer, s.app)

	s.Require().NoError(err)
	s.Equal(token, identity.Token.Reveal())
}

func (s *StoredSuite) TestWorkPinnedToAnotherAppIsNotFinishedWithAForwardedToken() {
	forwarded := s.forwarded(nil)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(24*time.Hour))
	s.Require().NoError(err)

	_, err = s.forwardedSource(forwarded).ForApp(s.ctx, s.customer, s.app+1)

	s.ErrorIs(err, ErrStreamAppMoved)
}

func (s *StoredSuite) TestAClientBuiltFromAForwardedTokenSendsIt() {
	var authorization string
	recording := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{}`))
	}))
	s.T().Cleanup(recording.Close)
	forwarded, err := NewForwarded(ForwardedOptions{Store: s.store, Sealer: s.sealer, BaseURL: recording.URL, Now: s.clock.Now})
	s.Require().NoError(err)
	token := s.serverToken(24 * time.Hour)
	_, err = forwarded.Keep(s.ctx, s.customer, forwardedKey, token)
	s.Require().NoError(err)
	clients := NewClients(s.forwardedSource(forwarded), ClientsOptions{Now: s.clock.Now})

	bound, err := clients.For(s.ctx, s.customer)
	s.Require().NoError(err)
	_, _ = bound.Client.GetApp(s.ctx, nil)

	s.Equal(token, authorization)
}

func (s *StoredSuite) TestAUserTokenForAForwardedAppIsSignedAtTheGateway() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(24*time.Hour))
	s.Require().NoError(err)
	clients := NewClients(s.forwardedSource(forwarded), ClientsOptions{Now: s.clock.Now})
	bound, err := clients.For(s.ctx, s.customer)
	s.Require().NoError(err)

	token, key, err := clients.MintUserToken(s.ctx, bound, "", "agent-1", time.Hour)

	s.Require().NoError(err)
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(forwardedSecret), nil },
		jwt.WithTimeFunc(s.clock.Now))
	s.Require().NoError(err)
	s.Equal("agent-1", claims["user_id"])
	s.Equal("/internal/v1/apps/"+s.customer+"/user-token", mint.requests()[0]["path"])
	s.Equal(forwardedKey, mint.requests()[0]["api_key"], "work no request asked for mints for the key held")
	s.Equal(forwardedKey, key)
}

func (s *StoredSuite) TestTheGatewayMintsNoTokenThatSaysARole() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(24*time.Hour))
	s.Require().NoError(err)
	clients := NewClients(s.forwardedSource(forwarded), ClientsOptions{Now: s.clock.Now})
	bound, err := clients.For(s.ctx, s.customer)
	s.Require().NoError(err)

	_, _, err = clients.MintUserTokenAs(s.ctx, bound, "", "guest-1", "guest", "", time.Hour)

	s.ErrorIs(err, ErrCannotMint)
}

func (s *StoredSuite) TestAUserTokenIsMintedForTheKeyOfTheRequestBeingServed() {
	// The app is called with two keys and the token held is the other key's.
	mint := s.gateway()
	forwarded := s.forwarded(mint)
	_, err := forwarded.Keep(s.ctx, s.customer, forwardedKey, s.serverToken(24*time.Hour))
	s.Require().NoError(err)
	clients := NewClients(s.forwardedSource(forwarded), ClientsOptions{Now: s.clock.Now})
	bound, err := clients.For(s.ctx, s.customer)
	s.Require().NoError(err)

	_, key, err := clients.MintUserToken(s.ctx, bound, "the-callers-key", "guest-1", time.Hour)

	s.Require().NoError(err)
	s.Equal("the-callers-key", mint.requests()[0]["api_key"])
	s.Equal("the-callers-key", key)
}

func (s *StoredSuite) TestAKeptTokenIsUsedForACustomerThatHadNoneAMomentAgo() {
	forwarded := s.forwarded(nil)
	clients := NewClients(s.forwardedSource(forwarded), ClientsOptions{Now: s.clock.Now})
	_, err := clients.For(s.ctx, s.customer)
	s.Require().ErrorIs(err, ErrNoIdentity)

	s.Require().NoError(clients.KeepToken(s.ctx, s.customer, forwardedKey, s.serverToken(24*time.Hour)))

	_, err = clients.For(s.ctx, s.customer)
	s.NoError(err)
}

func (s *StoredSuite) TestAnAppWithNoStoredTokenPullsAServerTokenFromTheMintEndpoint() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)

	// Request-scoped pull forwards the caller's vouched api_key to the gateway.
	ctx := WithRequestKey(s.ctx, "caller-vouched-key")
	identity, err := s.forwardedSource(forwarded).For(ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, identity.StreamApp)
	s.Equal("caller-vouched-key", identity.APIKey)
	s.NotEmpty(identity.Token.Reveal())
	s.Require().Len(mint.requests(), 1)
	s.Equal("/internal/v1/apps/"+s.customer+"/server-token", mint.requests()[0]["path"])
	s.Equal("caller-vouched-key", mint.requests()[0]["api_key"])

	// Subsequent calls reuse the sealed token from Postgres without hitting mint again.
	again, err := s.forwardedSource(forwarded).For(s.ctx, s.customer)
	s.Require().NoError(err)
	s.Equal(identity.Token.Reveal(), again.Token.Reveal())
	s.Len(mint.requests(), 1)
}

func (s *StoredSuite) TestBackgroundPullWithoutRequestKeyUsesGatewayDefaultKey() {
	mint := s.gateway()
	forwarded := s.forwarded(mint)

	identity, err := s.forwardedSource(forwarded).For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, identity.StreamApp)
	s.Equal(forwardedKey, identity.APIKey)
	s.NotEmpty(identity.Token.Reveal())
	s.Require().Len(mint.requests(), 1)
	s.Equal("/internal/v1/apps/"+s.customer+"/server-token", mint.requests()[0]["path"])
	s.Empty(mint.requests()[0]["api_key"])
}

// refusingGateway answers every mint with a 503 and counts the calls. Each call waits for hold
// to be closed, if it is not nil.
func (s *StoredSuite) refusingGateway(hold chan struct{}) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if hold != nil {
			<-hold
		}
		http.Error(w, "the gateway has no token for this app", http.StatusServiceUnavailable)
	}))
	s.T().Cleanup(server.Close)
	return server, &calls
}

func (s *StoredSuite) forwardedLogging(url string, logs *bytes.Buffer) *Forwarded {
	mint, err := NewMint(url, gatewayBearer)
	s.Require().NoError(err)
	forwarded, err := NewForwarded(ForwardedOptions{
		Store: s.store, Sealer: s.sealer, Mint: mint, BaseURL: s.stream.URL, Now: s.clock.Now,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	s.Require().NoError(err)
	return forwarded
}

func (s *StoredSuite) TestAGatewayThatRefusesAnAppIsAskedOnceAndLogged() {
	gateway, calls := s.refusingGateway(nil)
	var logs bytes.Buffer
	source := s.forwardedSource(s.forwardedLogging(gateway.URL, &logs))

	for range 3 {
		_, err := source.For(s.ctx, s.customer)
		s.ErrorIs(err, ErrNoIdentity)
	}

	s.Equal(int32(1), calls.Load(), "the refusal is remembered, not asked again for each call")
	s.Contains(logs.String(), "the gateway has no token for this app", "the refusal is logged with the gateway's answer")
	s.Equal(1, bytes.Count(logs.Bytes(), []byte("minted no server token")), "one line for the refusal, not one per call")
}

func (s *StoredSuite) TestAGatewayThatRefusedAnAppIsAskedAgainAfterTheWindow() {
	gateway, calls := s.refusingGateway(nil)
	var logs bytes.Buffer
	source := s.forwardedSource(s.forwardedLogging(gateway.URL, &logs))
	_, err := source.For(s.ctx, s.customer)
	s.ErrorIs(err, ErrNoIdentity)

	s.clock.Advance(refusalWindow + time.Second)
	_, err = source.For(s.ctx, s.customer)

	s.ErrorIs(err, ErrNoIdentity)
	s.Equal(int32(2), calls.Load())
}

func (s *StoredSuite) TestAnAppGetsATokenOnceTheGatewayStopsRefusing() {
	mint := s.gateway()
	failing := true
	var failingMu sync.Mutex
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failingMu.Lock()
		down := failing
		failingMu.Unlock()
		if down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, mint.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	s.T().Cleanup(proxy.Close)
	var logs bytes.Buffer
	source := s.forwardedSource(s.forwardedLogging(proxy.URL, &logs))
	_, err := source.For(s.ctx, s.customer)
	s.ErrorIs(err, ErrNoIdentity)

	failingMu.Lock()
	failing = false
	failingMu.Unlock()
	s.clock.Advance(refusalWindow + time.Second)
	identity, err := source.For(s.ctx, s.customer)

	s.Require().NoError(err)
	s.Equal(s.app, identity.StreamApp)
}

func (s *StoredSuite) TestSessionsThatAskAtTheSameTimeShareOneRequestToTheGateway() {
	hold := make(chan struct{})
	gateway, calls := s.refusingGateway(hold)
	var logs bytes.Buffer
	source := s.forwardedSource(s.forwardedLogging(gateway.URL, &logs))
	const sessions = 5
	var wg sync.WaitGroup
	errs := make(chan error, sessions)
	for range sessions {
		wg.Go(func() {
			_, err := source.For(s.ctx, s.customer)
			errs <- err
		})
	}
	s.Require().Eventually(func() bool { return calls.Load() >= 1 }, 5*time.Second, 5*time.Millisecond)
	// The other sessions are asking by now: none of them can finish while the one request waits.
	s.Never(func() bool { return calls.Load() > 1 }, 300*time.Millisecond, 10*time.Millisecond)
	close(hold)
	wg.Wait()
	close(errs)

	for err := range errs {
		s.ErrorIs(err, ErrNoIdentity)
	}
	s.Equal(int32(1), calls.Load())
}
