package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/callapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/jsonkeys"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/valuerule"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// These steps of creating a session are in package controller, so that a controller can call them. The two methods
// below call them with the server's own store and logger, so the callers in this package do not pass those.

func (s *Server) logNotConfigured(ctx context.Context, customerID string, err error) {
	controller.LogNotConfigured(ctx, s.logger, customerID, err)
}

func (s *Server) rememberTimezone(ctx context.Context, customerID string, spec session.Spec) {
	controller.RememberTimezone(ctx, s.store, s.logger, customerID, spec)
}

// keyDeviceAgent gives an end user's device's voice session an agent id nobody chose.
func keyDeviceAgent(ctx context.Context, spec *session.Spec) {
	controller.KeyDeviceAgent(ServerSideFrom(ctx), spec)
}

var (
	socketSessionSchemaOnce sync.Once
	socketSessionSchemas    huma.Registry
	socketSessionSchema     *huma.Schema
)

// sessionRequestSchema compiles CreateSessionRequest's OpenAPI schema once so the session socket
// enforces the same struct tags as POST /v1/agents/sessions without coupling to Server setup.
func sessionRequestSchema() (huma.Registry, *huma.Schema) {
	socketSessionSchemaOnce.Do(func() {
		reg := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
		socketSessionSchemas = reg
		socketSessionSchema = reg.Schema(reflect.TypeFor[CreateSessionRequest](), true, "")
		valuerule.Apply(reg, socketSessionSchema)
	})
	return socketSessionSchemas, socketSessionSchema
}

// decodeSocketSession checks and decodes the session object of a socket start frame against the
// same schema tags and request rules as POST /v1/agents/sessions.
//
// It returns malformed=true when raw is not a valid CreateSessionRequest JSON object (so
// openSocketSession answers with its startFirst error), and refused=true with the APIError when
// schema, authz or field validation fails.
func decodeSocketSession(ctx context.Context, raw json.RawMessage) (req CreateSessionRequest, failure APIError, refused, malformed bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		if failure, refused = refuseSessionRequest(ctx, req); refused {
			return req, failure, true, false
		}
		return req, APIError{}, false, false
	}
	if trimmed[0] != '{' {
		return req, APIError{}, false, true
	}
	if err := json.Unmarshal(trimmed, &req); err != nil {
		return req, APIError{}, false, true
	}
	var untyped any
	if err := json.Unmarshal(trimmed, &untyped); err != nil {
		return req, APIError{}, false, true
	}
	schemas, schema := sessionRequestSchema()
	var result huma.ValidateResult
	huma.Validate(schemas, schema, huma.NewPathBuffer([]byte("body"), 0), huma.ModeWriteToServer, untyped, &result)
	if len(result.Errors) > 0 {
		return req, validationRefusal(result.Errors), true, false
	}
	// Build the error detail that Huma builds for this body on POST /v1/agents/sessions, so the socket and the HTTP
	// endpoint answer with the same text.
	if err := jsonkeys.Check(trimmed, bodyLocation, &req); err != nil {
		return req, validationRefusal([]error{&huma.ErrorDetail{Location: bodyLocation, Message: err.Error()}}), true, false
	}
	if failure, refused = refuseSessionRequest(ctx, req); refused {
		return req, failure, true, false
	}
	return req, APIError{}, false, false
}

// refuseSessionRequest refuses the socket's first frame the way POST /v1/agents/sessions refuses
// its body: fields only a backend may send first, then Validate. The socket carries its own audio
// and joins no Stream call, so a call is refused with errSocketCall after the schema check and
// before every rule of Validate.
func refuseSessionRequest(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	if failure, refused := serverside.Refuse(ctx, &request); refused {
		return failure, true
	}
	if request.Call != nil {
		return errSocketCall, true
	}
	if err := validateBody(ctx, &request); err != nil {
		if failure, ok := errors.AsType[APIError](err); ok {
			return failure, true
		}
		return invalidRequest(err.Error()), true
	}
	return APIError{}, false
}

func (s *Server) refuseCallOutside(ctx context.Context, customerID string, call SessionCall, acting int64) error {
	return callapp.RefuseOutside(ctx, s.sessions, s.store, s.stream, customerID, call.Type, call.Id, acting)
}

// ownApp reports whether app is the customer's own Stream app (streamapp.Own).
func (s *Server) ownApp(customerID string, app int64) bool {
	return s.stream.OwnsApp(customerID, app)
}
