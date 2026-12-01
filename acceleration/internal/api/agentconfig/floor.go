package agentconfig

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// RenderedFloorControl renders a stored choice for the wire, the opt-out included, and nothing
// for none chosen: an agent reads back what it stored.
func RenderedFloorControl(stored store.FloorControl) *schema.FloorControl {
	if stored.IsZero() {
		return nil
	}
	rendered := &schema.FloorControl{Model: new(stored.Model)}
	if stored.MaxWaitMs != 0 {
		rendered.MaxWaitMs = new(stored.MaxWaitMs)
	}
	return rendered
}

// maxWaitCheck bounds asking the chorus-asr server what it publishes while an agent is
// written, so a server that is down does not hold the write.
const maxWaitCheck = 2 * time.Second

// FloorComplaint reports what is wrong with a floor control's max_wait_ms, if anything,
// and what a sync should be told about one it keeps that may not do what it says. chosen is
// the agent's floor control after the write, and was before it.
//
// A wait is checked against the frontier the chorus-asr server publishes, so one shorter than
// every measured point's is refused while the agent is written, unless it is unchanged. A wait
// the server could not be asked about is kept, with a warning: the agent is not refused for a
// server that is down. So is one that chooses a point failing the dictation guard, with what it
// was measured to do.
func FloorComplaint(ctx context.Context, audioFloor *audiofloor.Client, logger *slog.Logger, chosen, was store.FloorControl) (warning, message string, ok bool) {
	if chosen.MaxWaitMs == 0 || chosen == was || audioFloor == nil || !session.FloorModeOf(chosen).Asks() {
		return "", "", true
	}
	// As the server publishes it now, rather than as the sessions last read it: the agent is
	// written once, and a session reads the policy again as it goes.
	asking, cancel := context.WithTimeout(ctx, maxWaitCheck)
	defer cancel()
	policy, err := audioFloor.PolicyNow(asking)
	if err != nil {
		logger.Warn("could not check an agent's floor_control.max_wait_ms against the chorus-asr server", "error", err)
		return "floor_control.max_wait_ms is kept unchecked: the chorus-asr server did not say what it publishes, " +
			"and a wait shorter than every point it publishes ends turns by its default", "", true
	}
	ending, err := policy.Resolve(session.EndOfTurnOf(chosen))
	if err != nil {
		return "", err.Error(), false
	}
	return guardWarning(ending), "", true
}

// guardWarning says, of a measured point that fails the dictation guard, what it was measured
// to do to callers reading out a number, an ID or a spelled name: the app asking for it is
// told rather than finding out on a call.
func guardWarning(ending audiofloor.Ending) string {
	point := ending.Point
	if point == nil || point.Measured.DictationGuard {
		return ""
	}
	m := point.Measured
	return fmt.Sprintf("floor_control.max_wait_ms chooses the %d ms point, which fails the dictation guard: it ended %d of %d slow counts before their last number, "+
		"and %s of real pauses inside a dictated number, ID or spelled name; an agent whose callers read those out wants a point that passes",
		point.MaxWaitMs, m.SlowCountsCut, m.SlowCounts, strconv.FormatFloat(100*m.DictationPausesCut, 'f', 1, 64)+"%")
}
