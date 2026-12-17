//go:build integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/schemes/oauth2code"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// boundRevoke sets the router's revoke timeout to wait for the duration of the test.
func (s *AuthorizationsSuite) boundRevoke(wait time.Duration) {
	s.router.revokeTimeout = wait
	s.T().Cleanup(func() { s.router.revokeTimeout = revokeTimeout })
}

// newRevokingClient creates a custom connector opting into revoke_on_delete at revokeURL, puts its
// OAuth client, and connects n app-owned connections.
func (s *AuthorizationsSuite) newRevokingClient(revokeURL string, n int) (string, []string) {
	connector := s.revokingConnector("customer", revokeURL, optInRevoke)
	s.putClient(connector, s.provider.ClientSecret)
	return connector, s.connectedAppConnections(connector, n)
}

type revokeSpan struct {
	mu           sync.Mutex
	firstArrival time.Time
	lastReturn   time.Time
}

func (r *revokeSpan) enter() {
	now := time.Now()
	r.mu.Lock()
	if r.firstArrival.IsZero() {
		r.firstArrival = now
	}
	r.mu.Unlock()
}

func (r *revokeSpan) leave() {
	now := time.Now()
	r.mu.Lock()
	if now.After(r.lastReturn) {
		r.lastReturn = now
	}
	r.mu.Unlock()
}

func (r *revokeSpan) duration() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.firstArrival.IsZero() || r.lastReturn.Before(r.firstArrival) {
		return 0
	}
	return r.lastReturn.Sub(r.firstArrival)
}

type revokeServer struct {
	*httptest.Server
	span *revokeSpan
}

// newStallingRevokeServer returns a TLS server that holds every revoke request until canceled.
func (s *AuthorizationsSuite) newStallingRevokeServer() *revokeServer {
	span := &revokeSpan{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		span.enter()
		defer span.leave()
		if _, err := io.ReadAll(r.Body); err != nil {
			return
		}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	s.T().Cleanup(srv.Close)
	return &revokeServer{Server: srv, span: span}
}

// newProxyingRevokeServer returns a TLS server that calls onToken (returning HTTP status if non-zero)
// before forwarding valid revoke requests to the suite's fake provider.
func (s *AuthorizationsSuite) newProxyingRevokeServer(onToken func(token string, r *http.Request) (status int, ok bool)) *revokeServer {
	provider, err := url.Parse(s.provider.URL)
	s.Require().NoError(err)
	proxy := httputil.NewSingleHostReverseProxy(provider)
	proxy.Transport = s.provider.Client().Transport

	span := &revokeSpan{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		span.enter()
		defer span.leave()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		form, _ := url.ParseQuery(string(body))
		if onToken != nil {
			if status, ok := onToken(form.Get("token"), r); !ok {
				if status != 0 {
					w.WriteHeader(status)
				}
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.URL.Path = fakeprovider.PathRevoke
		proxy.ServeHTTP(w, r)
	}))
	s.T().Cleanup(srv.Close)
	return &revokeServer{Server: srv, span: span}
}

// refreshTokenOf reads the refresh token stored for connection id.
func (s *AuthorizationsSuite) refreshTokenOf(id string) string {
	stored, _ := s.held(id)
	var payload struct {
		RefreshToken string `json:"refresh_token"`
	}
	s.Require().NoError(json.Unmarshal(stored.Payload, &payload))
	s.Require().NotEmpty(payload.RefreshToken)
	return payload.RefreshToken
}

type panicOnTokenScheme struct {
	core.Scheme
	panicToken string
}

func (p panicOnTokenScheme) Revoke(ctx context.Context, stored core.StoredCredentials, m core.ResolvedManifest) error {
	var payload struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(stored.Payload, &payload); err == nil && payload.RefreshToken == p.panicToken {
		panic("boom in revoke")
	}
	return p.Scheme.Revoke(ctx, stored, m)
}

// Removing an OAuth client with 20 connections whose revoke server stalls past revokeTimeout
// finishes within one timeout budget, leaves all 20 connections connected, and logs each timeout.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWith20StallingRevokesPastTimeoutFinishesInOneBudget() {
	s.Require().Equal(revokeTimeout, s.router.revokeTimeout)
	budget := 300 * time.Millisecond
	s.boundRevoke(budget)
	slow := s.newStallingRevokeServer()
	connector, ids := s.newRevokingClient(slow.URL+"/revoke", 20)

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)
	revokeDuration := slow.span.duration()

	s.Require().Equal(http.StatusNoContent, status)
	s.Positive(revokeDuration)
	s.Less(revokeDuration, 2*budget, "20 stalling revokes must share one batch budget rather than running in waves or sequentially")
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(id).Status, id)
		s.Len(s.logged.lines(revokeFailed, id), 1, id)
	}
}

// Removing an OAuth client with 10 slow revokes that each delay 100 ms completes within a 700 ms
// batch budget concurrently (impossible sequentially at 10 * 100 ms = 1 s) and marks all 10 revoked.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWith10SlowRevokesWithinBudgetRevokesAllConcurrently() {
	s.boundRevoke(2 * time.Second)
	slow := s.newProxyingRevokeServer(func(_ string, r *http.Request) (int, bool) {
		select {
		case <-time.After(100 * time.Millisecond):
			return 0, true
		case <-r.Context().Done():
			return 0, false
		}
	})
	connector, ids := s.newRevokingClient(slow.URL+"/revoke", 10)
	before := s.provider.Hits(fakeprovider.PathRevoke)

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)
	revokeDuration := slow.span.duration()

	s.Require().Equal(http.StatusNoContent, status)
	s.Positive(revokeDuration)
	s.Less(revokeDuration, 700*time.Millisecond, "concurrent revokes must finish inside 700 ms while sequential 10 * 100 ms would exceed it")
	s.Equal(before+10, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
		s.Empty(s.logged.lines(revokeFailed, id), id)
	}
}

// A forced custom connector delete with 20 slow revokes past revokeTimeout finishes within one
// timeout budget, logs each failed revoke, and still deletes the connector and all 20 connections.
func (s *AuthorizationsSuite) TestAForcedDeleteWith20StallingRevokesPastTimeoutFinishesInOneBudget() {
	budget := 300 * time.Millisecond
	s.boundRevoke(budget)
	slow := s.newStallingRevokeServer()
	connector, ids := s.newRevokingClient(slow.URL+"/revoke", 20)

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"?force=true", nil, nil)
	revokeDuration := slow.span.duration()

	s.Require().Equal(http.StatusNoContent, status)
	s.Positive(revokeDuration)
	s.Less(revokeDuration, 2*budget)
	s.assertConnectorDeleted(connector, ids)
	for _, id := range ids {
		s.Len(s.logged.lines(revokeFailed, id), 1, id)
	}
}

// Deleting a user's 20 connections whose revoke server stalls past revokeTimeout finishes within
// one timeout budget, logs each failed revoke, and deletes all 20 connections.
func (s *AuthorizationsSuite) TestDeletingAUsersConnectionsWith20StallingRevokesPastTimeoutFinishesInOneBudget() {
	budget := 300 * time.Millisecond
	s.boundRevoke(budget)
	slow := s.newStallingRevokeServer()
	alice := s.data.createUser()
	ids := make([]string, 0, 20)
	for range 20 {
		ids = append(ids, s.usersConnection(alice, slow.URL+"/revoke", optInRevoke))
	}

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/users/"+alice.userID+"/connections", nil, nil)
	revokeDuration := slow.span.duration()

	s.Require().Equal(http.StatusNoContent, status)
	s.Positive(revokeDuration)
	s.Less(revokeDuration, 2*budget)
	for _, id := range ids {
		s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connections/"+id, nil, nil), id)
		s.Len(s.logged.lines(revokeFailed, id), 1, id)
	}
}

// revokeGrants runs concurrently up to revokeConcurrency without spawning unbounded goroutines
// for more than revokeConcurrency connections.
func (s *AuthorizationsSuite) TestRevokeGrantsEnforcesBoundedConcurrencyCap() {
	const total = revokeConcurrency + 4
	s.boundRevoke(5 * time.Second)
	var inFlight, maxInFlight, arrivals atomic.Int32
	firstWaveReady := make(chan struct{})
	var closeOnce sync.Once
	gate := s.newProxyingRevokeServer(func(_ string, r *http.Request) (int, bool) {
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if arrivals.Add(1) >= revokeConcurrency {
			closeOnce.Do(func() { close(firstWaveReady) })
		}
		select {
		case <-firstWaveReady:
			select {
			case <-time.After(40 * time.Millisecond):
			case <-r.Context().Done():
				return 0, false
			}
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
			return 0, false
		}
		return 0, true
	})

	connector, ids := s.newRevokingClient(gate.URL+"/revoke", total)
	before := s.provider.Hits(fakeprovider.PathRevoke)

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)

	s.Require().Equal(http.StatusNoContent, status)
	s.Greater(maxInFlight.Load(), int32(1), "revokes must overlap rather than running sequentially")
	s.LessOrEqual(maxInFlight.Load(), int32(revokeConcurrency), "active revokes must never exceed revokeConcurrency")
	s.Equal(before+total, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
	}
}

// Removing an OAuth client with mixed revoke outcomes and an unopted revision marks only the
// connections whose revokes succeeded, leaves failed and unopted ones connected, and logs errors.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWithMixedRevokeOutcomesMarksOnlyRevokedConnections() {
	var failMu sync.RWMutex
	failTokens := map[string]bool{}
	var unoptedHits atomic.Int32
	var unoptedToken string
	mixed := s.newProxyingRevokeServer(func(token string, _ *http.Request) (int, bool) {
		failMu.RLock()
		isUnopted := token == unoptedToken && unoptedToken != ""
		shouldFail := failTokens[token]
		failMu.RUnlock()
		if isUnopted {
			unoptedHits.Add(1)
		}
		if shouldFail {
			return http.StatusInternalServerError, false
		}
		return 0, true
	})

	connector := s.revokingConnector("customer", mixed.URL+"/revoke", "")
	s.putClient(connector, s.provider.ClientSecret)
	unoptedID := s.connectedAppConnections(connector, 1)[0]
	unoptedStored, unoptedManifest := s.held(unoptedID)

	s.revise(connector, func(m *core.Manifest) { m.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 6)
	failIdx := map[int]bool{1: true, 4: true}
	storedByID := make(map[string]core.StoredCredentials, len(ids))
	manifestByID := make(map[string]core.ResolvedManifest, len(ids))

	failMu.Lock()
	unoptedToken = s.refreshTokenOf(unoptedID)
	for i, id := range ids {
		stored, manifest := s.held(id)
		storedByID[id] = stored
		manifestByID[id] = manifest
		if failIdx[i] {
			failTokens[s.refreshTokenOf(id)] = true
		}
	}
	failMu.Unlock()

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)

	s.Require().Equal(http.StatusNoContent, status)
	s.Zero(unoptedHits.Load(), "an unopted revision connection must not be sent to revoke")
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(unoptedID).Status)
	s.Empty(s.logged.lines(revokeFailed, unoptedID))

	s.putClient(connector, s.provider.ClientSecret)
	s.NoError(s.renew(unoptedStored, unoptedManifest))
	for i, id := range ids {
		if failIdx[i] {
			s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(id).Status, id)
			s.NoError(s.renew(storedByID[id], manifestByID[id]), id)
			s.Len(s.logged.lines(revokeFailed, id), 1, id)
		} else {
			s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
			s.assertRefusedAtTheProvider(storedByID[id], manifestByID[id])
			s.Empty(s.logged.lines(revokeFailed, id), id)
		}
	}
}

// A forced connector delete that fails at the store after mixed revoke outcomes marks only the
// connections whose revokes succeeded and leaves the failed ones connected.
func (s *AuthorizationsSuite) TestAForcedDeleteThatFailsWithMixedRevokeOutcomesMarksOnlyRevokedConnections() {
	var failMu sync.RWMutex
	failTokens := map[string]bool{}
	mixed := s.newProxyingRevokeServer(func(token string, _ *http.Request) (int, bool) {
		failMu.RLock()
		shouldFail := failTokens[token]
		failMu.RUnlock()
		if shouldFail {
			return http.StatusBadGateway, false
		}
		return 0, true
	})

	connector, ids := s.newRevokingClient(mixed.URL+"/revoke", 4)
	failMu.Lock()
	failTokens[s.refreshTokenOf(ids[1])] = true
	failTokens[s.refreshTokenOf(ids[3])] = true
	failMu.Unlock()

	ctx := context.Background()
	tx := s.lockDefinition(connector)
	defer func() { _ = tx.Rollback() }()
	answered := make(chan int, 1)
	go func() {
		status, _ := s.deleteConnectorForced(ctx, connector)
		answered <- status
	}()

	_, err := tx.ExecContext(ctx, "SELECT pg_cancel_backend(?)", s.deleteWaitingOn(tx))
	s.Require().NoError(err)

	s.Equal(http.StatusInternalServerError, <-answered)
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[0]).Status)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[1]).Status)
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[2]).Status)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[3]).Status)
	s.Len(s.logged.lines(revokeFailed, ids[1]), 1)
	s.Len(s.logged.lines(revokeFailed, ids[3]), 1)
}

// A worker panic inside revokeGrants is recovered and logged so remaining connections still revoke
// and get marked without crashing the router.
func (s *AuthorizationsSuite) TestRevokeGrantsRecoversFromPanickingWorkerAndCompletesBatch() {
	connector, ids := s.newRevokingClient(s.provider.URL+fakeprovider.PathRevoke, 3)
	panicToken := s.refreshTokenOf(ids[1])
	before := s.provider.Hits(fakeprovider.PathRevoke)

	orig := s.connectors.Schemes[oauth2code.Name]
	s.connectors.Schemes[oauth2code.Name] = panicOnTokenScheme{Scheme: orig, panicToken: panicToken}
	s.T().Cleanup(func() { s.connectors.Schemes[oauth2code.Name] = orig })

	status := s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)

	s.Require().Equal(http.StatusNoContent, status)
	s.Equal(before+2, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[0]).Status)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[1]).Status)
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[2]).Status)
	panicLines := s.logged.lines("a grant revoke panicked", ids[1])
	s.Require().Len(panicLines, 1)
	s.Contains(panicLines[0], "stack=")
}

// Canceling the HTTP request after revokes begin does not stop the concurrent batch: all 10
// connections still revoke at the provider and get marked as needing reauthorization.
func (s *AuthorizationsSuite) TestRevokeGrantsCompletesBatchWhenCallerCancelsMidFlight() {
	connector, ids := s.newRevokingClient(s.provider.URL+fakeprovider.PathRevoke, 10)
	before := s.provider.Hits(fakeprovider.PathRevoke)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	s.provider.BeforeRevoke(func() {
		once.Do(func() {
			close(firstEntered)
			<-release
		})
	})
	defer s.provider.BeforeRevoke(nil)

	answered := make(chan int, 1)
	go func() {
		answered <- s.serveDelete(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")
	}()

	<-firstEntered
	cancel()
	close(release)
	<-answered

	s.Equal(before+10, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
		s.Empty(s.logged.lines(revokeFailed, id), id)
		s.Empty(s.logged.lines(markFailed, id), id)
	}
}

// Queued connections skip definition queries after the shared batch deadline expires.
// Every connection still logs one revoke failure while staying connected.
func (s *AuthorizationsSuite) TestRevokeGrantsSkipsDefinitionQueriesAfterBatchBudgetExpires() {
	s.boundRevoke(200 * time.Millisecond)
	slow := s.newStallingRevokeServer()
	connector, ids := s.newRevokingClient(slow.URL+"/revoke", 20)

	var status int
	expiredQueries := s.definitionReads.expiredDuring(connector, func() {
		status = s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)
	})

	s.Require().Equal(http.StatusNoContent, status)
	s.Zero(expiredQueries, "queued workers must not query connector_definitions after batchCtx expires")
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(id).Status, id)
		s.Len(s.logged.lines(revokeFailed, id), 1, id)
	}
}

// Connections without revoke_on_delete skip worker dispatch and definition queries.
// All 8 opted-in connections still reach the provider concurrently without waiting on them.
func (s *AuthorizationsSuite) TestRevokeGrantsSkipsConnectionsWithoutOptInWithoutUsingWorkerSlotsOrReadingDefinitions() {
	s.boundRevoke(2 * time.Second)
	var inFlight, maxInFlight, arrivals atomic.Int32
	firstWaveReady := make(chan struct{})
	var closeOnce sync.Once
	gate := s.newProxyingRevokeServer(func(_ string, r *http.Request) (int, bool) {
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if arrivals.Add(1) >= 8 {
			closeOnce.Do(func() { close(firstWaveReady) })
		}
		select {
		case <-firstWaveReady:
			return 0, true
		case <-r.Context().Done():
			return 0, false
		}
	})

	connector := s.revokingConnector("customer", gate.URL+"/revoke", "")
	s.putClient(connector, s.provider.ClientSecret)
	withoutOptInIDs := s.connectedAppConnections(connector, 10)
	s.revise(connector, func(m *core.Manifest) { m.RevokeOnDelete = true })
	withOptInIDs := s.connectedAppConnections(connector, 8)
	before := s.provider.Hits(fakeprovider.PathRevoke)

	var status int
	reads := s.definitionReads.during(connector, func() {
		status = s.serverClient.do(http.MethodDelete, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil)
	})

	s.Require().Equal(http.StatusNoContent, status)
	s.Equal(int64(10), reads, "only the 2 revisions in readRevocableGrants and 8 opted-in connections should query connector_definitions")
	s.Equal(int32(8), maxInFlight.Load(), "all 8 opted-in connections must run concurrently")
	s.Equal(before+8, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range withoutOptInIDs {
		s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(id).Status, id)
		s.Empty(s.logged.lines(revokeFailed, id), id)
	}
	for _, id := range withOptInIDs {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
		s.Empty(s.logged.lines(revokeFailed, id), id)
	}
}
