package agent

import (
	"sync"
	"time"
)

// transferLimits decides when a conversation may start another transfer. When voice stops or starts,
// a new agent continues the conversation, and both agents use the same limits, since the old agent
// can still be ending its transfer.
type transferLimits struct {
	mu sync.Mutex
	// transferring is the agent whose warm transfer rings or introduces the caller, so no other
	// transfer starts.
	transferring *Agent
	// ringingUntil is when the phone of an interrupted warm transfer has stopped ringing for sure.
	ringingUntil time.Time
	// unreached counts the warm transfers of the conversation that reached nobody.
	unreached int
	// awaitsCaller is set when nobody answered a warm transfer, until the caller speaks.
	awaitsCaller bool
}

// begin returns why a cannot start a transfer now, or nil. A warm one that may start is in progress
// until end.
func (l *transferLimits) begin(a *Agent, warm bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.transferring != nil:
		return errTransferring
	case time.Now().Before(l.ringingUntil):
		return errStillRinging
	case warm && l.unreached >= maxUnreached:
		return errTooManyUnreached
	case warm && l.awaitsCaller:
		return errCallerNotAsked
	}
	if warm {
		l.transferring = a
	}
	return nil
}

func (l *transferLimits) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.transferring = nil
}

// interrupted counts a warm transfer whose phone may ring until the given time.
func (l *transferLimits) interrupted(until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ringingUntil = until
	l.unreached++
}

// unanswered counts a warm transfer that nobody answered, and reports whether it was the last one allowed.
func (l *transferLimits) unanswered() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unreached++
	// The caller has to speak again before the next try, or a model could keep dialling on its own.
	l.awaitsCaller = true
	return l.unreached >= maxUnreached
}

func (l *transferLimits) callerSpoke() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.awaitsCaller = false
}

// inTransfer reports whether a itself has a warm transfer in progress.
func (l *transferLimits) inTransfer(a *Agent) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.transferring == a
}
