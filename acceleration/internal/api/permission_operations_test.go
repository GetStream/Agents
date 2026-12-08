package api

import (
	"maps"
	"reflect"
	"slices"
	"strings"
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

// free marks a request field that needs no permission.
const free permission.Name = ""

// deviceSessionFields holds, for each request a device sends to open or carry on a session, the
// permission each field needs. A field that picks an agent config is free: the check drops what the
// config turns on, it does not refuse it. The test reads only the top-level fields, so a new field
// inside memory, video or tools[] needs a decision from whoever adds it. It also does not check
// that the session reads the field it maps to a permission.
var deviceSessionFields = map[reflect.Type]map[string]permission.Name{
	reflect.TypeFor[CreateSessionRequest](): {
		"agent": free, "backchannel": free, "config_id": free, "connector_bindings": permission.SessionConnectors,
		"context_truncated": free, "conversation_id": free, "custom": free, "description": free,
		"end_of_turn": free, "id": free, "incognito": permission.SessionIncognito, "keyterms": free,
		"languages": free, "memory": permission.SessionMemory, "min_confidence": free,
		"navigating": permission.SessionNavigate, "project_id": free, "return_url": free,
		"start_voice": permission.SessionVoice, "timezone": free, "title": free, "tool_timeout_ms": free,
		"tools": permission.SessionTools, "ui": free, "video": permission.SessionVideo,
	},
	reflect.TypeFor[ResumeSessionRequest](): {"tool_timeout_ms": free, "tools": permission.SessionTools},
	reflect.TypeFor[ForkSessionRequest](): {
		"agent": free, "config_id": free, "custom": free, "description": free,
		"incognito": permission.SessionIncognito, "messages": free, "project_id": free, "response_id": free,
		"title": free, "tool_timeout_ms": free,
	},
}

// A new field a device may send would skip the permission check unseen. This test fails until the
// field is in deviceSessionFields, with its permission or as free.
func TestEveryFieldADeviceSendsToOpenASessionIsGuardedOrFree(t *testing.T) {
	for request, decided := range deviceSessionFields {
		var sent []string
		for field := range request.Fields() {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if field.Tag.Get("serverside") != "true" {
				sent = append(sent, name)
			}
		}
		require.ElementsMatch(t, sent, slices.Collect(maps.Keys(decided)), request.Name())
	}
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
