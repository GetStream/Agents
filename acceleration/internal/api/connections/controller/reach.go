package controller

import (
	"context"
	"errors"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ReachableConnection is the live connection id names, if the caller may have it, and
// otherwise the one not-found every other missing connection gets.
func ReachableConnection(ctx context.Context, st *store.Store, id string) (store.ConnectorConnection, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return store.ConnectorConnection{}, apierr.ErrMissingCustomer
	}
	if st == nil {
		return store.ConnectorConnection{}, apierr.ErrNoConnections
	}
	connection, err := st.ConnectorConnections.Get(ctx, customerID, id)
	if errors.Is(err, store.ErrNoConnectorConnection) || err == nil && !mayReach(ctx, connection) {
		return store.ConnectorConnection{}, apierr.ConnectionNotFound(quote.Value(id))
	}
	if err != nil {
		return store.ConnectorConnection{}, err
	}
	return connection, nil
}

// mayReach is the prototype's owner rule (connectionOwnerMatches in internal/api/connectors.go
// on codex/connector-support at cf62af0d): the app's backend reaches the app's connections,
// and a user's only while it acts for that user.
func mayReach(ctx context.Context, connection store.ConnectorConnection) bool {
	if connection.OwnerType == store.OwnerApp {
		return reqctx.ServerSideFrom(ctx)
	}
	user := reqctx.ActingUserFrom(ctx)
	return connection.OwnerType == store.OwnerUser && user != "" && user == connection.OwnerID
}
