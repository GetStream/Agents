package api

import (
	"context"
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type FloorControl = schema.FloorControl

var (
	errNoChorusASR = apierr.ErrNoChorusASR
	errEndOfTurn   = apierr.ErrEndOfTurn
)

// floorControlOr is what a caller sent in place of stored: left out keeps it, sent replaces
// it whole, and empty is no choice again, which the router's default rules.
func floorControlOr(stored store.FloorControl, sent *FloorControl) store.FloorControl {
	if sent == nil {
		return stored
	}
	return store.FloorControl{Model: value(sent.Model), MaxWaitMs: value(sent.MaxWaitMs)}
}

func renderedFloorControl(stored store.FloorControl) *FloorControl {
	return agentconfig.RenderedFloorControl(stored)
}

// floorControlRefusal is why a floor control sent is refused, if it is: end_of_turn, which it
// replaced; what the schema says, held here too for the socket's start frame, which no schema
// checks; and stream/chorus-asr on a router without a chorus-asr server. Only what is sent is
// held to the router: a stored choice a write leaves out stays as it is, and its sessions ask
// nothing of a router without a server.
func (s *Server) floorControlRefusal(sent *FloorControl, endOfTurn any) (APIError, bool) {
	if endOfTurn != nil {
		return errEndOfTurn, true
	}
	if sent == nil {
		return APIError{}, false
	}
	chosen := floorControlOr(store.FloorControl{}, sent)
	switch {
	case chosen.Model == "" && sent.MaxWaitMs != nil:
		return invalidRequest("floor_control.model is required: name stream/chorus-asr, or flow-controller, or send {} for the router's default"), true
	case chosen.Model != "" && chosen.Model != store.FloorControlChorusASR && chosen.Model != store.FloorControlFlowController:
		return invalidRequest(fmt.Sprintf("floor_control.model is %q: stream/chorus-asr is the one model there is, and flow-controller keeps the flow controller", chosen.Model)), true
	case chosen.Model == store.FloorControlFlowController && sent.MaxWaitMs != nil:
		return invalidRequest("floor_control.max_wait_ms is stream/chorus-asr's: the flow controller has no wait to choose"), true
	case sent.MaxWaitMs != nil && *sent.MaxWaitMs < 1:
		return invalidRequest("floor_control.max_wait_ms is a number of milliseconds above 0"), true
	case session.FloorModeOf(chosen).Asks() && s.audioFloor == nil:
		return errNoChorusASR, true
	}
	return APIError{}, false
}

// sessionFloorRefusal is why a new session's request is refused for what it sends of
// floor_control, if it is: held to what a config's write is.
func (s *Server) sessionFloorRefusal(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	if failure, refused := s.floorControlRefusal(request.FloorControl, request.EndOfTurn); refused {
		return failure, true
	}
	if request.FloorControl == nil {
		return APIError{}, false
	}
	if _, message, ok := s.floorControlComplaint(ctx, floorControlOr(store.FloorControl{}, request.FloorControl), store.FloorControl{}); !ok {
		return invalidRequest(message), true
	}
	return APIError{}, false
}

func (s *Server) floorControlComplaint(ctx context.Context, chosen, was store.FloorControl) (warning, message string, ok bool) {
	return agentconfig.FloorComplaint(ctx, s.audioFloor, s.logger, chosen, was)
}
