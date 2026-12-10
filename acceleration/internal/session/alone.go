package session

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	// defaultAloneTimeout is how long the agent may be the only participant connected to a
	// voice call before the router verifies via Stream's API and ends the call.
	defaultAloneTimeout = 2 * time.Minute
	// defaultAlonePollInterval is how often the router checks Stream's call state while it
	// believes at least one non-agent participant is connected, catching missed leave events.
	defaultAlonePollInterval = time.Minute
	// defaultAloneRetryInterval is how long the router waits before retrying Stream's call
	// state verification after a transient error.
	defaultAloneRetryInterval = 30 * time.Second
	// aloneQueryTimeout bounds a single QueryCallParticipants verification request.
	aloneQueryTimeout = 10 * time.Second
)

// CallSnapshot is who Stream's Video API reports is connected to a call right now.
type CallSnapshot struct {
	// Ended is true when the call no longer exists (404) or its session has ended.
	Ended        bool
	Participants []stt.Participant
	Anonymous    int
}

// CallParticipants queries who is currently connected to a Stream call.
type CallParticipants func(ctx context.Context, callType, callID string) (CallSnapshot, error)

// streamCallParticipants queries Stream's Video QueryCallParticipants API for the connected
// participants of a call. A 404 or an ended call/session is reported as Ended rather than an
// error.
func streamCallParticipants(client *getstream.Stream) CallParticipants {
	return func(ctx context.Context, callType, callID string) (CallSnapshot, error) {
		got, err := client.Video().QueryCallParticipants(ctx, callID, callType, &getstream.QueryCallParticipantsRequest{})
		if err != nil {
			if refused, ok := errors.AsType[*getstream.StreamError](err); ok && refused.StatusCode == http.StatusNotFound {
				return CallSnapshot{Ended: true}, nil
			}
			return CallSnapshot{}, stack.Wrap(err)
		}
		if got == nil {
			return CallSnapshot{Ended: true}, nil
		}
		if got.Data.Call.EndedAt != nil || (got.Data.Call.Session != nil && got.Data.Call.Session.EndedAt != nil) {
			return CallSnapshot{Ended: true}, nil
		}
		participants := make([]stt.Participant, 0, len(got.Data.Participants))
		for _, p := range got.Data.Participants {
			participants = append(participants, stt.Participant{
				ID:     p.UserSessionID,
				UserID: p.User.ID,
			})
		}
		anonymous := 0
		if got.Data.Call.Session != nil && got.Data.Call.Session.AnonymousParticipantCount > 0 {
			anonymous = got.Data.Call.Session.AnonymousParticipantCount
		}
		if extra := got.Data.TotalParticipants - len(participants); extra > anonymous {
			anonymous = extra
		}
		return CallSnapshot{
			Participants: participants,
			Anonymous:    anonymous,
		}, nil
	}
}

type alonePhase int

const (
	// phaseAloneCheck waits for the alone timeout to elapse, then verifies via API before
	// ending the call.
	phaseAloneCheck alonePhase = iota
	// phasePoll periodically verifies via API while local state believes someone else is
	// connected, catching missed ParticipantLeft events.
	phasePoll
)

// aloneMonitor watches one active voice run and ends the call if only the agent is connected
// for timeout straight, always verifying against Stream's Video API before ending so a missed
// join event cannot end an active call and a missed leave event cannot leave the agent stuck.
type aloneMonitor struct {
	session     *Session
	run         *presence
	callType    string
	callID      string
	agentUserID string
	query       CallParticipants
	timeout     time.Duration
	pollEvery   time.Duration
	retryAfter  time.Duration

	mu         sync.Mutex
	stopped    bool
	generation uint64
	phase      alonePhase
	timer      *time.Timer
	armed      uint64
	checking   bool
}

func newAloneMonitor(s *Session, run *presence, spec Spec) *aloneMonitor {
	if run == nil || s.callParticipants == nil || spec.CallID == "" || spec.Edge != nil {
		return nil
	}
	if s.aloneTimeout < 0 {
		return nil
	}
	timeout := s.aloneTimeout
	if timeout == 0 {
		timeout = defaultAloneTimeout
	}
	pollEvery := s.alonePollInterval
	if pollEvery <= 0 {
		pollEvery = defaultAlonePollInterval
	}
	retryAfter := s.aloneRetryInterval
	if retryAfter <= 0 {
		retryAfter = defaultAloneRetryInterval
	}
	return &aloneMonitor{
		session:     s,
		run:         run,
		callType:    spec.CallType,
		callID:      spec.CallID,
		agentUserID: spec.UserID,
		query:       s.callParticipants,
		timeout:     timeout,
		pollEvery:   pollEvery,
		retryAfter:  retryAfter,
	}
}

// start arms the initial timer based on whether non-agent participants are already known.
func (a *aloneMonitor) start(hasPeople bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return
	}
	if hasPeople {
		a.phase = phasePoll
		a.armLocked(a.pollEvery)
		a.session.setIdleActive(true)
		return
	}
	a.phase = phaseAloneCheck
	a.armLocked(a.timeout)
}

// onParticipantJoined records that a non-agent joined, cancelling any pending alone-end timer
// and switching to periodic verification. Serializes setIdleActive under a.mu against verify.
func (a *aloneMonitor) onParticipantJoined() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return
	}
	a.generation++
	a.phase = phasePoll
	a.armLocked(a.pollEvery)
	a.session.setIdleActive(true)
}

// onParticipantLeft records that a non-agent left. When no non-agent remains, the full alone
// timeout starts fresh and idle tracking pauses under a.mu so verify cannot race with it.
func (a *aloneMonitor) onParticipantLeft(hasPeople bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopped {
		return
	}
	a.generation++
	if hasPeople {
		a.phase = phasePoll
		a.armLocked(a.pollEvery)
		return
	}
	a.phase = phaseAloneCheck
	a.armLocked(a.timeout)
	a.session.setIdleActive(false)
}

// stop cancels any pending timer and prevents any in-flight verification from acting.
func (a *aloneMonitor) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopped = true
	a.armed++
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
}

func (a *aloneMonitor) armLocked(d time.Duration) {
	if a.timer != nil {
		a.timer.Stop()
	}
	a.armed++
	armed := a.armed
	a.timer = time.AfterFunc(d, func() { a.onTimer(armed) })
}

func (a *aloneMonitor) onTimer(armed uint64) {
	a.mu.Lock()
	if a.stopped || armed != a.armed || a.checking {
		a.mu.Unlock()
		return
	}
	a.checking = true
	gen := a.generation
	phase := a.phase
	a.mu.Unlock()

	goroutine.Go(a.session.ctx, func() {
		a.verify(a.session.ctx, gen, phase)
	})
}

func (a *aloneMonitor) verify(ctx context.Context, gen uint64, phase alonePhase) {
	queryCtx, cancel := context.WithTimeout(ctx, aloneQueryTimeout)
	snapshot, err := a.query(queryCtx, a.callType, a.callID)
	cancel()

	spec := a.session.Spec()
	var end func(EndReason)
	var shouldEnd bool

	a.mu.Lock()
	a.checking = false
	if a.stopped || a.generation != gen {
		a.mu.Unlock()
		return
	}
	if err != nil {
		a.session.logger.Warn("could not verify call participants for alone check",
			"session", a.session.id, "call", a.callID, "error", err)
		if phase == phaseAloneCheck {
			a.armLocked(a.retryAfter)
		} else {
			a.armLocked(a.pollEvery)
		}
		a.mu.Unlock()
		return
	}

	others := nonAgentParticipants(a.agentUserID, snapshot.Participants)
	someoneConnected := !snapshot.Ended && (len(others) > 0 || snapshot.Anonymous > 0)

	if someoneConnected {
		a.run.reconcilePeople(a.session, spec, others)
		a.phase = phasePoll
		a.armLocked(a.pollEvery)
		a.session.setIdleActive(true)
		a.mu.Unlock()
		return
	}

	// Nobody else is connected according to Stream's API.
	a.run.reconcilePeople(a.session, spec, nil)

	if snapshot.Ended || phase == phaseAloneCheck {
		a.stopped = true
		a.armed++
		if a.timer != nil {
			a.timer.Stop()
			a.timer = nil
		}
		shouldEnd = true
		end = a.session.end
		a.mu.Unlock()
	} else {
		// Periodic poll caught a missed ParticipantLeft: start the full alone timeout now.
		a.phase = phaseAloneCheck
		a.armLocked(a.timeout)
		a.session.setIdleActive(false)
		a.mu.Unlock()
		return
	}

	if shouldEnd && end != nil {
		end(TimeoutAlone)
	}
}

func nonAgentParticipants(agentUserID string, participants []stt.Participant) []stt.Participant {
	var others []stt.Participant
	for _, p := range participants {
		if !isAgent(agentUserID, p) {
			others = append(others, p)
		}
	}
	return others
}

// startAlone starts the alone-in-call monitor for run on a voice call, if Stream participant
// verification is available.
func (s *Session) startAlone(run *presence, spec Spec) {
	monitor := newAloneMonitor(s, run, spec)
	if monitor == nil {
		return
	}
	run.mu.Lock()
	if run.retired {
		run.mu.Unlock()
		return
	}
	run.alone = monitor
	hasPeople := len(run.people) > 0
	run.mu.Unlock()
	monitor.start(hasPeople)
}

// startMaxDuration begins timing the current voice call against s.maxDuration.
func (s *Session) startMaxDuration() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended {
		return
	}
	s.voiceStartedAt = time.Now()
	s.stopMaxDurationLocked()
	if s.maxDuration > 0 {
		armed := s.maxDurationArmed
		s.maxDurationTimer = time.AfterFunc(s.maxDuration, func() { s.maxDurationExpired(armed) })
	}
}

// stopMaxDuration stops any active max-duration timer and clears voiceStartedAt.
func (s *Session) stopMaxDuration() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.voiceStartedAt = time.Time{}
	s.stopMaxDurationLocked()
}

// stopMaxDurationLocked stops the max-duration timer and bumps its generation. Called holding s.mu.
func (s *Session) stopMaxDurationLocked() {
	if s.maxDurationTimer != nil {
		s.maxDurationTimer.Stop()
		s.maxDurationTimer = nil
	}
	s.maxDurationArmed++
}

// setMaxDurationValue updates the configured voice duration limit without arming a timer.
// Used right before startMaxDuration during StartVoice so there is no window on the prior limit.
func (s *Session) setMaxDurationValue(d time.Duration) {
	if d < 0 {
		return
	}
	seconds := int(d / time.Second)

	s.labelMu.Lock()
	s.spec.Limits.MaxDurationSeconds = &seconds
	s.labelMu.Unlock()

	s.mu.Lock()
	if s.state != Closing && s.state != Ended {
		s.maxDuration = d
	}
	s.mu.Unlock()
}

// SetMaxDuration updates the voice call's maximum duration limit. Zero means unlimited (cancels
// any active timer). When voice is running and the new limit is already exceeded, the session
// ends immediately.
func (s *Session) SetMaxDuration(d time.Duration) {
	if d < 0 {
		return
	}
	seconds := int(d / time.Second)

	s.labelMu.Lock()
	s.spec.Limits.MaxDurationSeconds = &seconds
	s.labelMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended {
		return
	}
	s.maxDuration = d
	s.stopMaxDurationLocked()
	if s.voiceStartedAt.IsZero() || d == 0 {
		return
	}
	remaining := max(d-time.Since(s.voiceStartedAt), 0)
	armed := s.maxDurationArmed
	s.maxDurationTimer = time.AfterFunc(remaining, func() { s.maxDurationExpired(armed) })
}

// MaxDurationSeconds reports the active voice duration limit in seconds (0 = unlimited), or nil
// for a text-only session when neither the session nor its agent config set one.
func (s *Session) MaxDurationSeconds() *int {
	s.labelMu.Lock()
	text := s.spec.Text
	explicit := s.spec.Limits.MaxDurationSeconds
	s.labelMu.Unlock()

	s.mu.Lock()
	d := s.maxDuration
	s.mu.Unlock()

	if text && explicit == nil {
		return nil
	}
	seconds := int(d / time.Second)
	return &seconds
}

func (s *Session) maxDurationExpired(armed uint64) {
	s.commandMu.Lock()
	s.mu.Lock()
	if s.state == Closing || s.state == Ended || armed != s.maxDurationArmed || s.voiceStartedAt.IsZero() {
		s.mu.Unlock()
		s.commandMu.Unlock()
		return
	}
	s.maxDurationTimer = nil
	end := s.end
	s.mu.Unlock()
	s.commandMu.Unlock()
	if end != nil {
		end(TimeoutMaxDuration)
	}
}

// setIdleActive enables or disables the voice idle timer. Active when a non-agent participant
// is on the call (or on a direct audio socket) and stopped when nobody is present or voice stops.
// No-op when the active state has not changed so periodic aloneMonitor polls do not reset the timer.
func (s *Session) setIdleActive(active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended || s.maxIdleTimeout <= 0 {
		s.idleActive = false
		s.stopIdleLocked()
		return
	}
	if s.idleActive == active {
		return
	}
	s.idleActive = active
	if !active {
		s.stopIdleLocked()
		return
	}
	if !s.idleBusyLocked() {
		s.armIdleLocked()
	}
}

// resetIdle clears all idle state when voice stops or a session closes.
func (s *Session) resetIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetIdleLocked()
}

func (s *Session) resetIdleLocked() {
	s.idleActive = false
	s.idleResponding = false
	s.idleTools = 0
	s.idleTasks = nil
	s.idleAnonTasks = 0
	s.stopIdleLocked()
}

// idleBusyLocked reports whether the agent is actively responding, running a tool, or waiting
// on a delegated subagent task, during which the idle timer stays paused. Called holding s.mu.
func (s *Session) idleBusyLocked() bool {
	return s.idleResponding || s.idleTools > 0 || len(s.idleTasks) > 0 || s.idleAnonTasks > 0
}

// observeIdle resets or pauses the voice idle timer on conversation activity.
func (s *Session) observeIdle(event Event) {
	switch event.(type) {
	case agent.Responding, agent.Responded, agent.Interrupted,
		agent.Delegated, agent.TaskSettled, agent.TaskCancelled,
		agent.ToolStarted, agent.ToolUpdated, agent.ToolApprovalDecided, agent.ToolRan,
		agent.SpeechStarted, agent.SpeechStopped,
		agent.Hearing, agent.Heard,
		agent.ResponseDelta, agent.Said, agent.Speaking, agent.Spoke:
	default:
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended || s.maxIdleTimeout <= 0 || s.voiceStartedAt.IsZero() {
		return
	}
	switch e := event.(type) {
	case agent.Responding:
		s.idleResponding = true
		s.stopIdleLocked()
	case agent.Responded, agent.Interrupted:
		s.idleResponding = false
		if s.idleActive && !s.idleBusyLocked() {
			s.armIdleLocked()
		}
	case agent.Delegated:
		if e.TaskID != "" {
			if s.idleTasks == nil {
				s.idleTasks = map[string]struct{}{}
			}
			s.idleTasks[e.TaskID] = struct{}{}
		} else {
			s.idleAnonTasks++
		}
		s.stopIdleLocked()
	case agent.TaskSettled:
		if e.TaskID != "" {
			delete(s.idleTasks, e.TaskID)
		} else if s.idleAnonTasks > 0 {
			s.idleAnonTasks--
		}
		if s.idleActive && !s.idleBusyLocked() {
			s.armIdleLocked()
		}
	case agent.TaskCancelled:
		if e.TaskID != "" {
			delete(s.idleTasks, e.TaskID)
		} else if s.idleAnonTasks > 0 {
			s.idleAnonTasks--
		}
		if s.idleActive && !s.idleBusyLocked() {
			s.armIdleLocked()
		}
	case agent.ToolStarted:
		s.idleTools++
		s.stopIdleLocked()
	case agent.ToolRan:
		if s.idleTools > 0 {
			s.idleTools--
		}
		if s.idleActive && !s.idleBusyLocked() {
			s.armIdleLocked()
		}
	default:
		if s.idleActive && !s.idleBusyLocked() {
			s.armIdleLocked()
		}
	}
}

func (s *Session) armIdleLocked() {
	s.stopIdleLocked()
	armed := s.idleArmed
	s.idleTimer = time.AfterFunc(s.maxIdleTimeout, func() { s.idleExpired(armed) })
}

func (s *Session) stopIdleLocked() {
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.idleArmed++
}

func (s *Session) idleExpired(armed uint64) {
	s.commandMu.Lock()
	s.mu.Lock()
	if s.state == Closing || s.state == Ended || armed != s.idleArmed || !s.idleActive || s.idleBusyLocked() {
		s.mu.Unlock()
		s.commandMu.Unlock()
		return
	}
	s.idleTimer = nil
	end := s.end
	s.mu.Unlock()
	s.commandMu.Unlock()
	if end != nil {
		end(TimeoutIdle)
	}
}
