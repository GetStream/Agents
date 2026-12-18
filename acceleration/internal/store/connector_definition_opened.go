package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// OpenedDefinitions reads the connector definitions a binding can open: the latest one, and the
// one its connection is on. A session opens the binding at that second revision.
type OpenedDefinitions interface {
	Definitions
	// Get returns one revision of a definition the customer can see (ConnectorDefinitions.Get).
	// It returns no definition for a revision marked broken, since a session opens no connection on it.
	Get(ctx context.Context, customerID, id string, revision int) (ConnectorDefinition, error)
	// BindingConnection returns the connection that binding of config opens, and false when no
	// connection is known yet, as for a session binding before a session picks one. It also
	// returns false for a connection that a session would not open now.
	BindingConnection(ctx context.Context, customerID string, config AgentConfig, binding ConnectorBinding) (ConnectorConnection, bool, error)
}

// OpenedDefinitions reads the connector definitions and connections of the store.
func (s *Store) OpenedDefinitions() OpenedDefinitions { return definitionsOn{s.global} }

// Get returns no definition for a revision marked broken, since a session opens no connection
// on it.
func (d definitionsOn) Get(ctx context.Context, customerID, id string, revision int) (ConnectorDefinition, error) {
	_, broken, err := brokenRevision(ctx, d.db, id, revision)
	if err != nil {
		return ConnectorDefinition{}, err
	}
	if broken {
		return ConnectorDefinition{}, ErrNoConnectorDefinition
	}
	return connectorDefinition(ctx, d.db, customerID, id, revision)
}

// BindingConnection reads a fixed binding's live connection on d.db, and only a connected one
// that belongs to the app, since a session opens no other. It returns none too when the binding
// connector's latest revision takes no app connection, which the session refuses. A session
// binding has no connection here, since the session picks it.
func (d definitionsOn) BindingConnection(ctx context.Context, customerID string, _ AgentConfig, binding ConnectorBinding) (ConnectorConnection, bool, error) {
	if binding.Connection.Type != ConnectionFixed {
		return ConnectorConnection{}, false, nil
	}
	connection, found, err := liveConnection(ctx, d.db, customerID, binding.Connection.ConnectionID)
	if err != nil {
		return ConnectorConnection{}, false, stack.Wrap(fmt.Errorf("store: connector connection of a binding: %w", err))
	}
	if !found || connection.Status != ConnectionConnected || connection.OwnerType != OwnerApp {
		return connection, false, nil
	}
	latest, err := latestVisibleDefinition(ctx, d.db, customerID, binding.ConnectorID)
	if err != nil {
		return ConnectorConnection{}, false, err
	}
	return connection, latest.Manifest.AllowsOwner(connection.OwnerType), nil
}

// liveConnection reads the connector, the revision, the status, the owner type and the id of the customer's
// connection with id, and false when no live connection has it.
func liveConnection(ctx context.Context, db bun.IDB, customerID, id string) (ConnectorConnection, bool, error) {
	var connection ConnectorConnection
	err := db.NewSelect().Model(&connection).Column("id", "connector_id", "definition_revision", "status", "owner_type").
		Where("customer_id = ?", customerID).
		Where("id = ?", id).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectorConnection{}, false, nil
	}
	return connection, err == nil, err
}
