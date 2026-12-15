package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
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

// deviceSessionFields lists the permission each field needs, for each request that opens or carries on a session.
// A field that picks an agent config needs none: the check drops what the config turns on and does not refuse it.
// The test reads only top-level fields, so whoever adds a field inside memory, video or tools[] must add its
// permission here. It also does not check that the session reads the field it maps to a permission.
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

// responseFields lists the permission each field of CreateResponseRequest needs. createResponse asks for one through
// a row of permission.Variants, since only the body tells the field apart.
var responseFields = map[string]permission.Name{
	"audio": permission.SessionVoice, "files": permission.TurnFiles, "images": free,
	"max_output_tokens": permission.TurnSettings, "reasoning_effort": permission.TurnSettings,
	"replaces": permission.TurnRewrite, "request_id": free, "text": free, "ui_action": free,
	"videos": permission.SessionVideo,
}

// A field a device sends to createResponse that names no permission is free to every device, as reasoning_effort and
// files once were. This test fails until the field is in responseFields, with its permission or as free.
func TestEveryFieldADeviceSendsToCreateAResponseIsGuardedOrFree(t *testing.T) {
	var sent []string
	for field := range reflect.TypeFor[CreateResponseRequest]().Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if field.Tag.Get("serverside") != "true" {
			sent = append(sent, name)
		}
	}
	require.ElementsMatch(t, sent, slices.Collect(maps.Keys(responseFields)))

	variants := slices.Concat(slices.Collect(maps.Values(permission.Variants))...)
	for field, name := range responseFields {
		if name != free {
			require.Contains(t, variants, name, "createResponse asks for no variant that needs %q, the permission of %s", name, field)
		}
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

// A device that an operation refuses gets a 403. A client generated from a spec that lists no 403
// for the operation has no type for that answer.
func TestEveryOperationThatCanRefuseADeviceListsA403(t *testing.T) {
	var checked []string
	for _, item := range (&Server{}).newAPI(chi.NewRouter()).OpenAPI().Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if operation == nil || len(permission.Operations[operation.OperationID]) == 0 {
				continue
			}
			checked = append(checked, operation.OperationID)
			require.Contains(t, operation.Responses, strconv.Itoa(http.StatusForbidden), operation.OperationID)
		}
	}
	require.Contains(t, checked, permission.WatchSession, "the hand-written sockets are checked too")
}

// A frame type that applyCommand takes with no row in frameChecks is answered as unknown, and a row
// for a type it does not take checks a frame that does nothing.
func TestEveryFrameTypeHasAPermissionCheck(t *testing.T) {
	require.ElementsMatch(t, frameTypesApplied(t), slices.Collect(maps.Keys(frameChecks)))
}

// A frame checked against an operation that permission.Operations does not list is refused to every
// device, and a refusal needs the context its error frame is sent with.
func TestEveryFrameCheckNamesAListedOperation(t *testing.T) {
	for frameType, check := range frameChecks {
		require.Contains(t, permission.Operations, check.operation, frameType)
		if check.operation != permission.WatchSession {
			require.NotEmpty(t, check.context, frameType)
		}
	}
}

// frameTypesApplied is the frame types in the cases of the switch on command.Type in applyCommand.
func frameTypesApplied(t *testing.T) []string {
	file, err := parser.ParseFile(token.NewFileSet(), "sessionws.go", nil, parser.SkipObjectResolution)
	require.NoError(t, err)
	var types []string
	ast.Inspect(file, func(node ast.Node) bool {
		function, ok := node.(*ast.FuncDecl)
		if !ok || function.Name.Name != "applyCommand" {
			return true
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switched, ok := node.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			if tag, ok := switched.Tag.(*ast.SelectorExpr); !ok || tag.Sel.Name != "Type" {
				return true
			}
			for _, statement := range switched.Body.List {
				for _, value := range statement.(*ast.CaseClause).List {
					literal, ok := value.(*ast.BasicLit)
					require.True(t, ok, "a case of the frame switch is not a string literal")
					frameType, err := strconv.Unquote(literal.Value)
					require.NoError(t, err)
					types = append(types, frameType)
				}
			}
			return false
		})
		return false
	})
	require.NotEmpty(t, types, "applyCommand has no switch on command.Type")
	return types
}
