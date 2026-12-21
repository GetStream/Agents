package session

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
)

// armedTimer is a replaceable time.AfterFunc timer guarded by a caller-held mutex.
// Stopping or re-arming increments gen so a callback already firing ignores stale ticks.
type armedTimer struct {
	timer *time.Timer
	gen   uint64
}

func (t *armedTimer) arm(d time.Duration, fn func(gen uint64)) {
	t.stop()
	gen := t.gen
	t.timer = time.AfterFunc(d, func() { fn(gen) })
}

func (t *armedTimer) stop() {
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}
	t.gen++
}

func (t *armedTimer) current(gen uint64) bool {
	return gen == t.gen
}

// voiceIdle tracks voice conversation inactivity and pauses while the agent is busy.
// All fields are guarded by Session.mu.
type voiceIdle struct {
	timeout time.Duration
	active  bool
	// present is set while a participant other than the agent is in the call. When the timer
	// expires, the session ends with TimeoutIdle if present is true, and with TimeoutAlone if
	// present is false.
	present bool
	// replyTurn is the turn ID of the last Responding event. The speech of the agent resets the
	// timer only in this turn. The agent can speak a line without a request, for example to ask
	// if the person is still there. This line has no Responding event. It does not reset the
	// timer.
	replyTurn  string
	responding bool
	tools      int
	tasks      map[string]struct{}
	anonTasks  int
	timer      armedTimer
}

func (i *voiceIdle) busy() bool {
	return i.responding || i.tools > 0 || len(i.tasks) > 0 || i.anonTasks > 0
}

func (i *voiceIdle) reset() {
	i.active = false
	i.present = false
	i.replyTurn = ""
	i.responding = false
	i.tools = 0
	i.tasks = nil
	i.anonTasks = 0
	i.timer.stop()
}

func (i *voiceIdle) addTask(id string) {
	if id == "" {
		i.anonTasks++
		return
	}
	if i.tasks == nil {
		i.tasks = map[string]struct{}{}
	}
	i.tasks[id] = struct{}{}
}

func (i *voiceIdle) doneTask(id string) {
	if id != "" {
		delete(i.tasks, id)
	} else if i.anonTasks > 0 {
		i.anonTasks--
	}
}

// startVoiceLimits begins the max-duration timer and idle tracking for an active voice run
// after Join succeeds.
func (s *Session) startVoiceLimits(run *presence, spec Spec) {
	s.mu.Lock()
	if s.state != Closing && s.state != Ended {
		s.voiceStartedAt = time.Now()
		s.maxDurationTimer.stop()
		if s.maxDuration > 0 {
			s.maxDurationTimer.arm(s.maxDuration, s.maxDurationExpired)
		}
	}
	s.mu.Unlock()

	if spec.Edge != nil {
		s.setIdlePresent(true)
		return
	}
	if run == nil {
		return
	}
	// The code holds run.mu until setIdlePresent returns. Thus observe takes a join or a leave
	// either before this read of run.people or after this call.
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.retired {
		return
	}
	s.setIdlePresent(len(run.people) > 0)
}

// stopVoiceLimits clears voice-only timers when a session moves back to text.
func (s *Session) stopVoiceLimits() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.voiceStartedAt = time.Time{}
	s.maxDurationTimer.stop()
	s.idle.reset()
}

// SetMaxDuration updates the voice call's maximum duration limit. Zero means unlimited (cancels
// any active timer). When voice is running and the new limit is already exceeded, the session
// ends immediately.
func (s *Session) SetMaxDuration(d time.Duration) {
	s.setMaxDuration(d, true)
}

func (s *Session) setMaxDuration(d time.Duration, rearm bool) {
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
	if !rearm {
		return
	}
	s.maxDurationTimer.stop()
	if !s.voiceStartedAt.IsZero() && d > 0 {
		s.maxDurationTimer.arm(max(d-time.Since(s.voiceStartedAt), 0), s.maxDurationExpired)
	}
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

func (s *Session) maxDurationExpired(gen uint64) {
	s.commandMu.Lock()
	s.mu.Lock()
	if s.state == Closing || s.state == Ended || !s.maxDurationTimer.current(gen) || s.voiceStartedAt.IsZero() {
		s.mu.Unlock()
		s.commandMu.Unlock()
		return
	}
	s.maxDurationTimer.timer = nil
	end := s.end
	s.mu.Unlock()
	s.commandMu.Unlock()
	if end != nil {
		end(TimeoutMaxDuration)
	}
}

// setIdlePresent records whether a participant other than the agent is in the call or on a direct
// audio socket. It also enables or disables the voice idle timer. The timer runs while somebody
// is present, and also while nobody is, so that an empty call ends too. A phone session is the
// exception. While nobody is in its call, the start timeout and the hangup timeout end the
// session. A full timeout starts when the first participant joins and when the last participant
// leaves. A second participant who joins does not reset it.
func (s *Session) setIdlePresent(present bool) {
	phone := s.phoneSession(s.Spec())
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended || !s.inVoice || s.idle.timeout <= 0 {
		s.idle.active = false
		s.idle.timer.stop()
		return
	}
	active := present || !phone
	if s.idle.active == active && s.idle.present == present {
		return
	}
	s.idle.present = present
	s.idle.active = active
	if !active {
		s.idle.timer.stop()
		return
	}
	if !s.idle.busy() {
		s.idle.timer.arm(s.idle.timeout, s.idleExpired)
	}
}

func isIdleActivity(event Event) bool {
	switch event.(type) {
	case agent.Responding, agent.Responded, agent.Interrupted,
		agent.Delegated, agent.TaskSettled, agent.TaskCancelled,
		agent.ToolStarted, agent.ToolUpdated, agent.ToolApprovalDecided, agent.ToolRan,
		agent.SpeechStarted, agent.SpeechStopped,
		agent.Hearing, agent.Heard,
		agent.ResponseDelta, agent.Said, agent.Speaking, agent.Spoke:
		return true
	default:
		return false
	}
}

// observeIdle resets or pauses the voice idle timer on conversation activity.
func (s *Session) observeIdle(event Event) {
	if !isIdleActivity(event) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == Closing || s.state == Ended || !s.inVoice || s.idle.timeout <= 0 {
		return
	}
	switch e := event.(type) {
	case agent.Responding:
		s.idle.responding = true
		s.idle.replyTurn = e.TurnID
	case agent.Responded:
		if e.TurnID != s.idle.replyTurn {
			return
		}
		s.idle.responding = false
	case agent.Speaking:
		if e.TurnID != s.idle.replyTurn {
			return
		}
	case agent.Spoke:
		if e.TurnID != s.idle.replyTurn {
			return
		}
	case agent.ResponseDelta:
		if e.TurnID != s.idle.replyTurn {
			return
		}
	case agent.Interrupted:
		s.idle.responding = false
	case agent.Delegated:
		s.idle.addTask(e.TaskID)
	case agent.TaskSettled:
		s.idle.doneTask(e.TaskID)
	case agent.TaskCancelled:
		s.idle.doneTask(e.TaskID)
	case agent.ToolStarted:
		s.idle.tools++
	case agent.ToolRan:
		if s.idle.tools > 0 {
			s.idle.tools--
		}
	}
	if s.idle.busy() {
		s.idle.timer.stop()
	} else if s.idle.active {
		s.idle.timer.arm(s.idle.timeout, s.idleExpired)
	}
}

func (s *Session) idleExpired(gen uint64) {
	s.commandMu.Lock()
	s.mu.Lock()
	if s.state == Closing || s.state == Ended || !s.idle.timer.current(gen) || !s.idle.active || s.idle.busy() {
		s.mu.Unlock()
		s.commandMu.Unlock()
		return
	}
	s.idle.timer.timer = nil
	reason := TimeoutIdle
	if !s.idle.present {
		reason = TimeoutAlone
	}
	end := s.end
	s.mu.Unlock()
	s.commandMu.Unlock()
	if end != nil {
		end(reason)
	}
}
