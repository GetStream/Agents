package api

import (
	"maps"
	"slices"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/permission"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// An operation made client-accessible with no entry is refused to every device, and an entry
// for an operation that is gone, or no longer client-accessible, is a permission nothing checks.
func TestEveryClientAccessibleOperationNamesItsPermissions(t *testing.T) {
	var open []string
	for _, operation := range specifiedOperations((&Server{}).newAPI(chi.NewRouter()).OpenAPI()) {
		if operation.open {
			open = append(open, operation.id)
		}
	}
	require.NotEmpty(t, open)
	require.ElementsMatch(t, open, slices.Collect(maps.Keys(permission.Operations)))
}

// Catches a route served by hand that names an operation with no row being opened to devices, or
// answered with a refusal that tells a signed-in user to sign in.
func TestAnOperationWithNoRowIsRefusedToASignedInUser(t *testing.T) {
	server := &Server{permissions: testPermissions}

	refusal, refused := server.permissionRefusal(t.Context(), permission.For(auth.KindAuthenticated, routing.Caller{}),
		"anOperationWithNoRow", "app")

	require.True(t, refused)
	require.Equal(t, errNoPermissionsListed, refusal)
}
