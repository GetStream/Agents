package session

import (
	"context"
	"errors"
	"net"
	"slices"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	persistent "github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// callerMistakes are the errors a request is refused with when the caller has to fix something.
// Their messages say what to change and do not mention the router's internals. The list lives here
// because the API turns them into a 400 invalid_request (refusal.RefusedRequest), createFailure
// counts a Create refused with one as the customer's, and the API package imports this one, not
// the other way round.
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

// FailureCode is the code of the error frame that the API sends for err. A stored failure has
// the same code, so a client that reads it later is told the same thing.
func FailureCode(err error) (code string) {
	switch {
	case errors.Is(err, policy.ErrScreenUnchecked):
		return errcode.PromptInjectionUnchecked
	case errors.Is(err, harness.ErrCorrectable):
		return errcode.InvalidRequest
	case policy.Code(err) != "":
		return policy.Code(err)
	case errors.Is(err, ErrNoStreamKeys), errors.Is(err, ErrStreamKeysRejected):
		return errcode.NotConfigured
	case errors.Is(err, routing.ErrCustomerKeyUnavailable), errors.Is(err, store.ErrCallUnchecked):
		return errcode.Unavailable
	case errors.Is(err, ErrToolNotConfigured):
		return errcode.ToolNotConfigured
	case errors.Is(err, ErrNoMemory), errors.Is(err, ErrNotConfigured):
		return errcode.NotConfigured
	case errors.Is(err, persistent.ErrNotYours):
		return errcode.NotFound
	case errors.Is(err, persistent.ErrAlreadyOpen):
		return errcode.Conflict
	case errors.Is(err, ErrConcurrencyLimited):
		return errcode.ConcurrencyLimited
	case CallerMistake(err):
		return errcode.InvalidRequest
	case errors.Is(err, policy.ErrScreenImages), errors.Is(err, policy.ErrPromptInjection):
		return errcode.PromptInjection
	case VendorFailed(err):
		return errcode.ModelFailed
	case DependencyFailed(err):
		return errcode.Unavailable
	}
	return errcode.InternalError
}

// DependencyFailed reports whether err is a failure of what the router depends on rather than
// a refusal of what the caller asked: a deadline that passed, the network, a vendor, or the
// database. Its text names hosts, addresses, URLs, bodies and SQL, so a caller is never sent it.
func DependencyFailed(err error) bool {
	_, network := errors.AsType[net.Error](err)
	return network || VendorFailed(err) || store.Transient(err)
}

// VendorFailed reports whether err is a failure of a model or speech vendor, or a deadline that
// passed while the router waited for one.
func VendorFailed(err error) bool {
	_, vendor := errors.AsType[*llm.ProviderFailure](err)
	_, speech := errors.AsType[*providerfailure.Error](err)
	return vendor || speech || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, routing.ErrVendorsFailed)
}
