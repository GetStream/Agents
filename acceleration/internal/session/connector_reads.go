package session

import (
	"context"
	"errors"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// connectorReads is what the sensitive check of a session reads: the latest definitions, and the
// connection each binding opens. It keeps each connection it read, so the open that follows
// opens the connection the check weighed and reads it only once.
type connectorReads struct {
	store.Definitions
	manager *Manager
	spec    Spec
	// latest is what readLatest read, and nil for a check no open follows.
	latest latestDefinitions
	// selected are the connections of spec's own session bindings by alias, as the session named
	// or implied them.
	selected    map[string]string
	connections map[string]store.ConnectorConnection
}

func (m *Manager) connectorReads(spec Spec, definitions store.Definitions, latest latestDefinitions, selected map[string]string) *connectorReads {
	return &connectorReads{Definitions: definitions, manager: m, spec: spec, latest: latest, selected: selected,
		connections: map[string]store.ConnectorConnection{}}
}

func (r *connectorReads) Get(ctx context.Context, customerID, id string, revision int) (store.ConnectorDefinition, error) {
	return r.manager.options.Store.ConnectorDefinitions.Get(ctx, customerID, id, revision)
}

// BindingConnection is the connection openBinding would open for binding. None is known for a
// session binding that the session cannot give a connection of the caller's own.
func (r *connectorReads) BindingConnection(ctx context.Context, _ string, config store.AgentConfig, binding store.ConnectorBinding) (store.ConnectorConnection, bool, error) {
	id := binding.Connection.ConnectionID
	if binding.Connection.Type == selectionSession {
		if r.spec.Shared() || r.spec.MembersShared || !verifiedCaller(r.spec) {
			return store.ConnectorConnection{}, false, nil
		}
		var err error
		if id, err = r.selection(ctx, config, binding); err != nil {
			return store.ConnectorConnection{}, false, err
		}
	}
	if id == "" || r.manager.options.Connectors.Transports == nil {
		return store.ConnectorConnection{}, false, nil
	}
	connection, err := r.connection(ctx, r.manager.options.Store.ConnectorConnections, r.spec.CustomerID, id)
	if errors.Is(err, store.ErrNoConnectorConnection) {
		return store.ConnectorConnection{}, false, nil
	}
	if err != nil {
		return store.ConnectorConnection{}, false, err
	}
	return connection, mayUse(r.spec, binding, connection), nil
}

// selection is the connection a session binding of config uses. A binding of spec's own config
// uses the one the session named, else the caller's only connected one. A child agent's
// session names none, so its binding uses the implied one, which the child's spec, copied from
// its parent's caller and conversation, implies the same way.
func (r *connectorReads) selection(ctx context.Context, config store.AgentConfig, binding store.ConnectorBinding) (string, error) {
	own := config.ID == r.spec.ConfigID
	if id, found := r.selected[binding.Name]; own && found {
		return id, nil
	}
	id, err := r.manager.impliedSelection(ctx, r.spec, binding)
	if err == nil && own {
		r.selected[binding.Name] = id
	}
	return id, err
}

// connection is the live connection with id, read once for the check and the open. A login,
// which opens with no check, has no reads and reads it each time.
func (r *connectorReads) connection(ctx context.Context, connections *store.ConnectorConnections, customerID, id string) (store.ConnectorConnection, error) {
	if r == nil {
		return connections.Get(ctx, customerID, id)
	}
	if connection, kept := r.connections[id]; kept {
		return connection, nil
	}
	connection, err := connections.Get(ctx, customerID, id)
	if err == nil {
		r.connections[id] = connection
	}
	return connection, err
}

// latestManifest is the latest manifest of a connector the session binds.
func (r *connectorReads) latestManifest(connectorID string) core.Manifest {
	if r == nil {
		return core.Manifest{}
	}
	return r.latest[connectorID].Manifest
}
