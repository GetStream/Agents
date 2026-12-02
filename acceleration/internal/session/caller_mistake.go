package session

import (
	"errors"
	"slices"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	persistent "github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// callerMistakes are the errors a session, a turn or routing refuses a request with that are
// the caller's to correct. Their messages say what to change and name nothing of the router's.
// The list lives here because the API answers them as 400 invalid_request (refusal.RefusedRequest)
// and the end of a Create they refuse counts as the customer's (createFailure), and the API
// package imports this one, not the other way round.
var callerMistakes = []error{
	ErrInvalid, persistent.ErrInvalid, agent.ErrInvalid, harness.ErrInvalid,
	routing.ErrRequest, routing.ErrModelNotAllowed,
	ErrNoStreamApp, ErrAppStreamKeysRejected, ErrNoAgentChannelType, ErrUnsafeAgentChannelType,
	ErrConversationReadOnly, ErrConversationElsewhere, ErrMemoryRegion,
	streamapp.ErrStreamAppMoved, streamapp.ErrReadOnly, agent.ErrNoVideo,
	persistent.ErrResponseRunning, persistent.ErrCommandNotFound,
	sts.ErrNoText, sts.ErrNoImages, sts.ErrNoTools, sts.ErrInstructionsFixed, sts.ErrToolsFixed, sts.ErrNoCallUpdates,
	tts.ErrIDSpoken,
}

// CallerMistake reports whether err is one of callerMistakes, or a conversation the caller may
// not read.
func CallerMistake(err error) bool {
	if _, refused := errors.AsType[persistent.RefusedRead](err); refused {
		return true
	}
	return slices.ContainsFunc(callerMistakes, func(mistake error) bool { return errors.Is(err, mistake) })
}
