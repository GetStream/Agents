//go:build integration

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/fakeprovider"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TestRemovingTheAppsClientDeletesTheClientAfterCallerCancelsMidRevoke verifies that a caller
// disconnect after revocation starts does not leave the OAuth client row behind.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientDeletesTheClientAfterCallerCancelsMidRevoke() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 2)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	s.provider.BeforeRevoke(func() { once.Do(cancel) })
	defer s.provider.BeforeRevoke(nil)

	s.serveDelete(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")

	s.Equal(before+2, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
		s.Empty(s.logged.lines(revokeFailed, id), id)
		s.Empty(s.logged.lines(markFailed, id), id)
	}
}

// TestRemovingTheAppsClientPreservesAReplacementClientInstalledAfterDisconnect verifies that a
// conditional post-revoke delete leaves a replacement OAuth client installed after disconnect intact.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientPreservesAReplacementClientInstalledAfterDisconnect() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 2)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const replacementClientID = "replacement-client-id"
	var once sync.Once
	var putStatus atomic.Int32
	s.provider.BeforeRevoke(func() {
		once.Do(func() {
			cancel()
			putStatus.Store(int32(s.serverClient.do(http.MethodPut, "/v1/agents/connectors/"+connector+"/oauth-client",
				ConnectorOAuthClientRequest{ClientID: replacementClientID, ClientSecret: "replacement-secret"}, nil)))
		})
	})
	defer s.provider.BeforeRevoke(nil)

	s.serveDelete(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")

	s.Equal(http.StatusOK, int(putStatus.Load()))
	s.Equal(before+2, s.provider.Hits(fakeprovider.PathRevoke))
	var got StoredConnectorOAuthClient
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, &got))
	s.Equal(replacementClientID, got.ClientID)
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
	}
}

// TestRemovingTheAppsClientWhileReadingAGrantAfterCallerHangsUpRevokesAndDeletes verifies that
// detached grant reads finish revoking opted-in grants and deleting the client after hang-up.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWhileReadingAGrantAfterCallerHangsUpRevokesAndDeletes() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 2)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	release := s.holdCredentials(ids[1])
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answered := make(chan int, 1)
	go func() { answered <- s.serveDelete(ctx, "/v1/agents/connectors/"+connector+"/oauth-client") }()

	s.awaitCredentialWaiter()
	cancel()
	release()
	<-answered

	s.Equal(before+2, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
	for _, id := range ids {
		s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(id).Status, id)
	}
}

// Without revoke_on_delete, caller hang-up stops the client delete and keeps the row, as on base.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWithoutOptInStopsDeleteWhenCallerHangsUp() {
	connector := s.customAtFake(func(*core.CustomConnector) {})
	s.connectedAppConnections(connector, 1)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.beforeQueryOnce(`DELETE FROM "connector_oauth_clients"`, cancel)

	answer := s.serveDeleteAnswer(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
}

// TestRemovingTheAppsClientWithUnreadableGrantStopsDeleteWhenCallerHangsUp verifies that an entry
// in held with empty Scheme does not detach the client delete.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientWithUnreadableGrantStopsDeleteWhenCallerHangsUp() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 1)
	s.sealUnderUnknownKey(ids[0])
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.beforeQueryOnce(`DELETE FROM "connector_oauth_clients"`, cancel)

	answer := s.serveDeleteAnswer(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
	s.Contains(s.logged.String(), "read the tokens of connection "+ids[0])
}

// TestRemovingTheAppsClientStopsBeforeReadingDefinitionsWhenCallerCancelsBeforeListing verifies
// that listing the client's grants stays on caller ctx.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientStopsBeforeReadingDefinitionsWhenCallerCancelsBeforeListing() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	s.connectedAppConnections(connector, 2)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.beforeQueryOnce("cc.client_registration =", cancel)

	var answer *httptest.ResponseRecorder
	reads := s.definitionReads.during(connector, func() {
		answer = s.serveDeleteAnswer(ctx, "/v1/agents/connectors/"+connector+"/oauth-client")
	})

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.Zero(reads)
	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
}

// A stuck credential lock stops reading at forcedDeleteWait and skips later revisions, but it
// still revokes the grant already read before deleting the client.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientTimesOutStuckGrantReadAndRevokesWhatItRead() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 2)
	s.revise(connector, func(m *core.Manifest) { m.Name, m.RevokeOnDelete = "Fake v2", true })
	ids = append(ids, s.connectedAppConnections(connector, 1)[0])
	before := s.provider.Hits(fakeprovider.PathRevoke)
	s.boundForcedDelete(300 * time.Millisecond)
	release := s.holdCredentials(ids[1])
	defer release()

	var answer *httptest.ResponseRecorder
	reads := s.definitionReads.during(connector, func() {
		answer = s.deleteWithin(context.Background(), "/v1/agents/connectors/"+connector+"/oauth-client", 5*time.Second)
	})

	s.Require().Equal(http.StatusNoContent, answer.Code, answer.Body.String())
	s.Equal(int64(2), reads, "only revision 1 in readRevocableGrants and revokeHeld for ids[0] should query connector_definitions")
	s.Equal(before+1, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[0]).Status)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[1]).Status)
	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[2]).Status)
	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
	logs := s.logged.String()
	s.Contains(logs, "read the tokens of connection "+ids[1])
	s.Contains(logs, "context deadline exceeded")
	s.Contains(logs, "stop reading grants before connection "+ids[2]+" (1 remaining)")
}

// TestRemovingTheAppsClientTimesOutStuckPostRevokeDeleteWithinBound verifies that the detached
// client row delete is bounded by forcedDeleteWait.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientTimesOutStuckPostRevokeDeleteWithinBound() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 1)
	before := s.provider.Hits(fakeprovider.PathRevoke)
	s.boundForcedDelete(300 * time.Millisecond)
	s.onQueryRead(`DELETE FROM "connector_oauth_clients"`, func(ctx context.Context) context.Context {
		<-ctx.Done()
		return ctx
	})

	answer := s.deleteWithin(context.Background(), "/v1/agents/connectors/"+connector+"/oauth-client", 5*time.Second)

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.Equal(before+1, s.provider.Hits(fakeprovider.PathRevoke))
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[0]).Status)
	s.onQueryRead("", nil)
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
}

// TestRemovingTheAppsClientTimesOutStuckGrantListing verifies that SelectGrantedOfClient honors
// forcedDeleteWait.
func (s *AuthorizationsSuite) TestRemovingTheAppsClientTimesOutStuckGrantListing() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	s.connectedAppConnections(connector, 1)
	s.boundForcedDelete(300 * time.Millisecond)
	s.onQueryRead("cc.client_registration =", func(ctx context.Context) context.Context {
		<-ctx.Done()
		return ctx
	})

	answer := s.deleteWithin(context.Background(), "/v1/agents/connectors/"+connector+"/oauth-client", 5*time.Second)

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.onQueryRead("", nil)
	s.Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/connectors/"+connector+"/oauth-client", nil, nil))
}

// TestDeletingAUsersConnectionsTimesOutStuckGrantReadAndDeletesUser verifies that a stuck
// credential lock stops reading at forcedDeleteWait, revokes what was read, and still deletes
// the user's connections on the active caller ctx.
func (s *AuthorizationsSuite) TestDeletingAUsersConnectionsTimesOutStuckGrantReadAndDeletesUser() {
	alice := s.data.createUser()
	ids := []string{
		s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke),
		s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke),
		s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke),
	}
	before := s.provider.Hits(fakeprovider.PathRevoke)
	s.boundForcedDelete(300 * time.Millisecond)
	release := s.holdCredentials(ids[1])
	defer release()

	answer := s.deleteWithin(context.Background(), "/v1/agents/users/"+alice.userID+"/connections", 5*time.Second)

	s.Require().Equal(http.StatusNoContent, answer.Code, answer.Body.String())
	s.Equal(before+1, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range ids {
		s.Equal(http.StatusNotFound, s.serverClient.actingFor(alice).do(http.MethodGet, "/v1/agents/connections/"+id, nil, nil), id)
	}
	logs := s.logged.String()
	s.Contains(logs, "read the tokens of connection "+ids[1])
	s.Contains(logs, "context deadline exceeded")
	s.Contains(logs, "stop reading grants before connection "+ids[2]+" (1 remaining)")
}

// TestDeletingAUsersConnectionsStopsWhenCallerCancelsWhileReadingAGrant verifies that user delete
// grant reads remain tied to caller ctx so cancellation stops DeleteUser cleanly.
func (s *AuthorizationsSuite) TestDeletingAUsersConnectionsStopsWhenCallerCancelsWhileReadingAGrant() {
	alice := s.data.createUser()
	ids := []string{
		s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke),
		s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke),
	}
	before := s.provider.Hits(fakeprovider.PathRevoke)
	release := s.holdCredentials(ids[1])
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answered := make(chan *httptest.ResponseRecorder, 1)
	go func() { answered <- s.serveDeleteAnswer(ctx, "/v1/agents/users/"+alice.userID+"/connections") }()

	s.awaitCredentialWaiter()
	cancel()
	var answer *httptest.ResponseRecorder
	select {
	case answer = <-answered:
	case <-time.After(5 * time.Second):
		s.FailNow("DELETE did not stop promptly after caller canceled during grant read")
	}
	release()

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.Equal(before, s.provider.Hits(fakeprovider.PathRevoke))
	for _, id := range ids {
		s.Equal(http.StatusOK, s.serverClient.actingFor(alice).do(http.MethodGet, "/v1/agents/connections/"+id, nil, nil), id)
	}
}

// TestDeletingAUsersConnectionsTimesOutStuckGrantListing verifies that SelectGrantedOfUser honors
// forcedDeleteWait.
func (s *AuthorizationsSuite) TestDeletingAUsersConnectionsTimesOutStuckGrantListing() {
	alice := s.data.createUser()
	id := s.usersConnection(alice, s.provider.URL+fakeprovider.PathRevoke, optInRevoke)
	s.boundForcedDelete(300 * time.Millisecond)
	s.onQueryRead("cc.owner_id =", func(ctx context.Context) context.Context {
		<-ctx.Done()
		return ctx
	})

	answer := s.deleteWithin(context.Background(), "/v1/agents/users/"+alice.userID+"/connections", 5*time.Second)

	s.Equal(http.StatusInternalServerError, answer.Code, answer.Body.String())
	s.Contains(answer.Body.String(), `"code":"internal_error"`)
	s.onQueryRead("", nil)
	s.Equal(http.StatusOK, s.serverClient.actingFor(alice).do(http.MethodGet, "/v1/agents/connections/"+id, nil, nil))
}

// TestMarkRevokedRunsConcurrentlyAndStopsAtRevokeBudgetAfterCallerCancels verifies that a locked
// connection does not hang markRevoked or block marking the remaining connections after hang-up.
func (s *AuthorizationsSuite) TestMarkRevokedRunsConcurrentlyAndStopsAtRevokeBudgetAfterCallerCancels() {
	connector := s.customAtFake(func(c *core.CustomConnector) { c.RevokeOnDelete = true })
	ids := s.connectedAppConnections(connector, 2)
	conns := []store.ConnectorConnection{
		{CustomerID: s.customerID(), ID: ids[0]},
		{CustomerID: s.customerID(), ID: ids[1]},
	}
	s.boundRevoke(300 * time.Millisecond)
	release := s.holdCredentials(ids[0])
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.router.markRevoked(ctx, conns, nil)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		s.FailNow("markRevoked did not return within 5s")
	}

	s.Equal(ConnectionStatus(store.ConnectionConnected), s.get(ids[0]).Status)
	s.Equal(ConnectionStatus(store.ConnectionNeedsReauthorization), s.get(ids[1]).Status)
	line := s.logged.line(s.T(), markFailed, ids[0])
	s.Contains(line, "context deadline exceeded")
	s.Empty(s.logged.lines(markFailed, ids[1]))
}

func (s *AuthorizationsSuite) deleteWithin(ctx context.Context, path string, limit time.Duration) *httptest.ResponseRecorder {
	answered := make(chan *httptest.ResponseRecorder, 1)
	go func() { answered <- s.serveDeleteAnswer(ctx, path) }()
	select {
	case answer := <-answered:
		return answer
	case <-time.After(limit):
		s.FailNow("DELETE " + path + " did not answer within " + limit.String())
		return nil
	}
}
