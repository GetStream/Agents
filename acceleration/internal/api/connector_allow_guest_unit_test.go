package api

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAllowGuestComplaint(t *testing.T) {
	connID := "conn-app"
	fixed := AgentConnectorBinding{
		Name:        "notify",
		ConnectorId: "slack_bot",
		Connection:  AgentConnectorSelection{Type: AgentConnectorSelectionTypeFixed, ConnectionId: &connID},
		Tools:       []ConnectorToolGrant{{Name: "post_message_as_bot", SchemaDigest: "sha256:abc"}},
		AllowGuest:  true,
	}

	_, ok := allowGuestComplaint(fixed)
	require.True(t, ok)

	sessionBinding := fixed
	sessionBinding.Connection = AgentConnectorSelection{Type: AgentConnectorSelectionTypeSession}
	msg, ok := allowGuestComplaint(sessionBinding)
	require.False(t, ok)
	require.Equal(t, `the connector binding "notify" is not fixed and must not have allow_guest`, msg)

	withSandbox := fixed
	withSandbox.Sandbox = true
	msg, ok = allowGuestComplaint(withSandbox)
	require.False(t, ok)
	require.Equal(t, `the connector binding "notify" has allow_guest and sandbox: set only one of them`, msg)

	withApproval := fixed
	withApproval.RequireApproval = []string{"post_message_as_bot"}
	msg, ok = allowGuestComplaint(withApproval)
	require.False(t, ok)
	require.Equal(t, `the connector binding "notify" has allow_guest and require_approval: set only one of them`, msg)
}

func TestAllowGuestRoundTripsBetweenAPIAndStore(t *testing.T) {
	connID := "conn-app"
	bindings := []AgentConnectorBinding{
		{
			Name:        "notify",
			ConnectorId: "slack_bot",
			Connection:  AgentConnectorSelection{Type: AgentConnectorSelectionTypeFixed, ConnectionId: &connID},
			Tools:       []ConnectorToolGrant{{Name: "post_message_as_bot", SchemaDigest: "sha256:abc"}},
			AllowGuest:  true,
		},
		{
			Name:        "internal",
			ConnectorId: "linear",
			Connection:  AgentConnectorSelection{Type: AgentConnectorSelectionTypeFixed, ConnectionId: &connID},
			Tools:       []ConnectorToolGrant{{Name: "list_comments", SchemaDigest: "sha256:abc"}},
		},
	}

	stored := storedBindings(bindings)
	require.True(t, stored[0].AllowGuest)
	require.False(t, stored[1].AllowGuest)

	rendered := toAgentConnectorBindings(stored)
	require.True(t, rendered[0].AllowGuest)
	require.False(t, rendered[1].AllowGuest)
}
