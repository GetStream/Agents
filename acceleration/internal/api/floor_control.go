package api

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type FloorControl = schema.FloorControl

func floorControlOr(stored store.FloorControl, sent *FloorControl) store.FloorControl {
	return agentconfig.FloorControlOr(stored, sent)
}

func renderedFloorControl(stored store.FloorControl) *FloorControl {
	return agentconfig.RenderedFloorControl(stored)
}

func (s *Server) floorControlRefusal(sent *FloorControl, endOfTurn any) (APIError, bool) {
	return agentconfig.FloorRefusal(s.audioFloor, sent, endOfTurn)
}

func (s *Server) sessionFloorRefusal(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	return agentconfig.SessionFloorRefusal(ctx, s.audioFloor, s.logger, request.FloorControl, request.EndOfTurn)
}

func (s *Server) floorControlComplaint(ctx context.Context, chosen, was store.FloorControl) (warning, message string, ok bool) {
	return agentconfig.FloorComplaint(ctx, s.audioFloor, s.logger, chosen, was)
}
