package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/connectorscopes/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// DeleteConnectorScopeSubset removes the app's subset, so its users are asked for every scope
// again.
type DeleteConnectorScopeSubset struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.DeleteConnectorScopeSubsetInput, *payload.DeleteConnectorScopeSubsetOutput] = DeleteConnectorScopeSubset{}

func (DeleteConnectorScopeSubset) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "deleteConnectorScopeSubset",
		Summary: "Ask a connector's users for all its scopes again",
		Description: "Removes the scopes set with PUT /v1/agents/connectors/{id}/scopes, so every later consent asks for all the " +
			"scopes the connector lists. A connection keeps the grant it has until the user connects again.\n\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.",
		Status:            http.StatusNoContent,
		StatusDescription: "Consents ask for all the connector's scopes",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c DeleteConnectorScopeSubset) Handle(ctx context.Context, in *payload.DeleteConnectorScopeSubsetInput) (*payload.DeleteConnectorScopeSubsetOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}
	definition, err := c.Deps.Store().ConnectorDefinitions.Latest(ctx, identity.AppID, in.ID)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoConnectorDefinition, unknownConnector(in.ID))
	}
	if err := c.Deps.Store().ConnectorScopeSubsets.Delete(ctx, identity.AppID, definition.ID); err != nil {
		return nil, err
	}
	return nil, nil
}
