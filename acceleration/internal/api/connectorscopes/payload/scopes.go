// Package payload holds the wire types of the scope subset operations.
package payload

import "github.com/danielgtaylor/huma/v2"

type SetConnectorScopeSubsetInput struct {
	ID   string `path:"id" doc:"The ID of the connector, such as slack."`
	Body ConnectorScopeSubsetRequest
}

type SetConnectorScopeSubsetOutput struct {
	Body ConnectorScopeSubset
}

type DeleteConnectorScopeSubsetInput struct {
	ID string `path:"id" doc:"The ID of the connector, such as slack."`
}

type DeleteConnectorScopeSubsetOutput struct{}

// ConnectorScopeSubsetRequest is the body that sets the scopes an app asks its users for at
// one connector.
type ConnectorScopeSubsetRequest struct {
	Scopes []string `json:"scopes" minItems:"1" uniqueItems:"true" nullable:"false" doc:"The scopes to ask each user for when they connect. Each one must be a scope of the connector, for example chat:write for slack."`
}

func (*ConnectorScopeSubsetRequest) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "The scopes an app asks its users for at a connector, fewer than the connector lists."
	return schema
}

// ConnectorScopeSubset holds the scopes an app asks its users for at one connector.
type ConnectorScopeSubset struct {
	Scopes []string `json:"scopes" nullable:"false" doc:"The scopes each user is asked for when they connect, in the order the connector lists them."`
}

func (*ConnectorScopeSubset) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "The scopes an app asks its users for at a connector."
	return schema
}
