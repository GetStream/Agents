package controller

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/connectorscopes/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// scopesField is the name of the body field that holds the scopes.
const scopesField = "scopes"

// SetConnectorScopeSubset stores the scopes an app asks its users for at a connector.
type SetConnectorScopeSubset struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.SetConnectorScopeSubsetInput, *payload.SetConnectorScopeSubsetOutput] = SetConnectorScopeSubset{}

func (SetConnectorScopeSubset) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "setConnectorScopeSubset",
		Summary: "Ask a connector's users for fewer scopes",
		Description: "Sets the scopes that every later consent of the app's connections to the connector asks for, " +
			"instead of all the scopes the connector lists. Each connection is offered only the tools whose scopes " +
			"are both in this list and in the connection's grant. A consent made before keeps its grant until the user connects again. Only a connector " +
			"whose scopes_narrowable is true takes it.\n\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end user's device.",
		StatusDescription: "The scopes the app asks for",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c SetConnectorScopeSubset) Handle(ctx context.Context, in *payload.SetConnectorScopeSubsetInput) (*payload.SetConnectorScopeSubsetOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}
	definition, err := c.Deps.Store().ConnectorDefinitions.Latest(ctx, identity.AppID, in.ID)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoConnectorDefinition, unknownConnector(in.ID))
	}
	scopes := definition.Manifest.Scopes
	if !scopes.Narrowable {
		return nil, refusal(field.Invalid(scopesField, fmt.Sprintf("the connector %q asks for all of its scopes and takes no subset",
			quote.Value(in.ID)), nil), scopesField)
	}
	for i, scope := range in.Body.Scopes {
		if !slices.Contains(scopes.List, scope) {
			return nil, refusal(field.Invalid(fmt.Sprintf("scopes[%d]", i),
				"is not a scope of this connector: use one of the scopes the connector lists", scope), fmt.Sprintf("scopes.%d", i))
		}
	}
	// The scopes are stored in the connector's order, so a consent lists them as the full list
	// does.
	subset := &store.ConnectorScopeSubset{CustomerID: identity.AppID, ConnectorID: definition.ID,
		Scopes: scopes.Narrowed(in.Body.Scopes).List}
	if err := c.Deps.Store().ConnectorScopeSubsets.Upsert(ctx, subset); err != nil {
		return nil, err
	}
	return &payload.SetConnectorScopeSubsetOutput{Body: payload.ConnectorScopeSubset{Scopes: subset.Scopes}}, nil
}
