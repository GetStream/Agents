package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// OpenedDefinitions reads the connector definitions a binding can open: the latest one, and the
// one its connection is on, which is the revision a session opens the binding at.
type OpenedDefinitions interface {
	Definitions
	// Get returns one revision of a definition the customer can see (ConnectorDefinitions.Get).
	Get(ctx context.Context, customerID, id string, revision int) (ConnectorDefinition, error)
	// BindingConnection returns the connection that binding of config opens, and false when no
	// connection is known yet, as for a session binding before a session picks one.
	BindingConnection(ctx context.Context, customerID string, config AgentConfig, binding ConnectorBinding) (ConnectorConnection, bool, error)
}

// OpenedDefinitions reads the connector definitions and connections of the store.
func (s *Store) OpenedDefinitions() OpenedDefinitions { return definitionsOn{s.global} }

func (d definitionsOn) Get(ctx context.Context, customerID, id string, revision int) (ConnectorDefinition, error) {
	return connectorDefinition(ctx, d.db, customerID, id, revision)
}

// BindingConnection reads a fixed binding's live connection on d.db. A session binding has no
// connection here, since the session picks it.
func (d definitionsOn) BindingConnection(ctx context.Context, customerID string, _ AgentConfig, binding ConnectorBinding) (ConnectorConnection, bool, error) {
	if binding.Connection.Type != "fixed" || binding.Connection.ConnectionID == "" {
		return ConnectorConnection{}, false, nil
	}
	var connection ConnectorConnection
	err := d.db.NewSelect().Model(&connection).
		Column("id", "connector_id", "definition_revision").
		Where("customer_id = ?", customerID).
		Where("id = ?", binding.Connection.ConnectionID).
		Where("deleted_at IS NULL").
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectorConnection{}, false, nil
	}
	if err != nil {
		return ConnectorConnection{}, false, stack.Wrap(fmt.Errorf("store: connector connection of a binding: %w", err))
	}
	return connection, true, nil
}
