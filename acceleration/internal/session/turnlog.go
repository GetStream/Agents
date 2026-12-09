package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/geoip"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TurnLine is the line the router logs once for every turn a session takes: who asked, from
// where, what it cost and how it ended. Chat's ClickHouse projects it out of app_logs into
// logs.agent_turns (mv_app_to_agent_turns, infra/charts/clickhouse/templates/init-schema-job.yaml),
// which is what abuse of the agents is looked for in: the view reads these keys by name.
//
// The session is under session_id and the turn under turn_id, not session and turn as on the
// other lines: logs.agent_session_events takes every line carrying a session key, and would
// keep each turn's excerpts a second time.
const TurnLine = "agent turn"

// What the turn log keeps of what was said (TurnLogOptions.Content).
const (
	// TurnContentExcerpt keeps the start of the prompt and of the reply, with credentials
	// taken out by the logger (store.RedactLogAttr).
	TurnContentExcerpt = "excerpt"
	// TurnContentOff keeps only their lengths and the prompt's hash.
	TurnContentOff = "off"
)

// turnContentIncognito is what an incognito session's turns say of their content: never the
// words, whatever the deployment keeps of others', since the session promised to keep none.
const turnContentIncognito = "incognito"

// promptExcerpt and replyExcerpt are how much of each is kept, in characters: enough to read
// what was asked for and what came back, short of keeping the conversation.
const (
	promptExcerpt = 1000
	replyExcerpt  = 500
)

// turnTools is how many distinct tool names a turn's line names. A turn that called more is
// counted in full (tool_calls); only the names stop.
const turnTools = 16

// turnLogGrace is how long a finished turn waits before its line is written. A model call is
// reported when its response settles, which can be just after the reply it carried, and its
// tokens belong on the turn's line.
const turnLogGrace = 2 * time.Second

// earlyCallsKept bounds the model calls held for a turn that has not started responding
// yet, such as the flow controller's ruling on it. Past it they are dropped: a turn that
// never started is not logged.
const earlyCallsKept = 64

// TurnLogOptions configures the turn log. A nil *TurnLogOptions in ManagerOptions logs none.
type TurnLogOptions struct {
	// Logger is where the lines go. The router's own logger, so they reach app_logs with the
	// rest. Required.
	Logger *slog.Logger
	// Geo places the caller's address. Nil records the address without a place.
	Geo *geoip.Locator
	// Content is TurnContentExcerpt or TurnContentOff. Empty is TurnContentExcerpt.
	Content string
	// Grace is how long a finished turn waits for its last model call (turnLogGrace when
	// unset).
	Grace time.Duration
}

// normalized is the options with their defaults, or an error naming what is wrong.
func (o TurnLogOptions) normalized() (TurnLogOptions, error) {
	if o.Logger == nil {
		return o, errors.New("session: the turn log needs a logger")
	}
	switch o.Content {
	case "":
		o.Content = TurnContentExcerpt
	case TurnContentExcerpt, TurnContentOff:
	default:
		return o, errors.New("session: turn log content must be " + TurnContentExcerpt + " or " + TurnContentOff)
	}
	if o.Grace <= 0 {
		o.Grace = turnLogGrace
	}
	return o, nil
}

// turnScope is who a session's turns are for, fixed when it opens.
type turnScope struct {
	app, organization, tier, apiKey, callerKind, userID string
	origin                                              string
	agentID, configID, session, conversation            string
	incognito                                           bool
	// opener is the device the session was opened from, which a turn nobody typed (one that
	// was heard on a call) is put down to.
	opener routing.Client
}

func scopeOf(spec Spec) turnScope {
	attribution := spec.Attribution
	scope := turnScope{
		app: spec.CustomerID, organization: attribution.OrganizationID, tier: attribution.OrganizationTier,
		callerKind: attribution.CallerKind, userID: attribution.UserID,
		agentID: spec.AgentID, configID: spec.ConfigID, session: spec.ID, conversation: spec.ConversationID,
		incognito: spec.Incognito, opener: spec.opener,
	}
	// An origin (hook:chat, job:campaign) holds a ':', which no key does.
	if strings.Contains(attribution.APIKey, ":") {
		scope.origin = attribution.APIKey
	} else {
		scope.apiKey = attribution.APIKey
	}
	return scope
}

// turnLog follows one session's turns through its events and logs each once it is over.
type turnLog struct {
	options TurnLogOptions
	scope   turnScope
	// voicing says whether the session is on a call now, read as each turn starts.
	voicing func() bool

	mu sync.Mutex
	// open holds each turn under the id of every reply that continued it, as Session.turns
	// does, until its line is written.
	open map[string]*loggedTurn
	// early is model calls made for a turn before it started responding.
	early   map[string]*turnUsage
	ordinal int
	closed  bool
}

// turnUsage is what the model calls made for a turn added up to.
type turnUsage struct {
	calls, errors                                       int
	inputTokens, cachedTokens, outputTokens, costMicros int64
	// provider and model are the last reply's, which is what answered.
	provider, model string
	errorCode       string
}

func (u *turnUsage) add(call llm.CallTiming) {
	u.calls++
	u.inputTokens += call.InputTokens
	u.cachedTokens += call.CachedInputTokens
	u.outputTokens += call.OutputTokens
	u.costMicros += call.CostMicros
	if !call.Success {
		u.errors++
		u.errorCode = call.ErrorCode
	}
	if call.Purpose == llm.PurposeReply || u.model == "" {
		u.provider, u.model = call.Provider, call.Model
	}
}

func (u *turnUsage) merge(other *turnUsage) {
	u.calls += other.calls
	u.errors += other.errors
	u.inputTokens += other.inputTokens
	u.cachedTokens += other.cachedTokens
	u.outputTokens += other.outputTokens
	u.costMicros += other.costMicros
	if other.errorCode != "" {
		u.errorCode = other.errorCode
	}
	if u.model == "" {
		u.provider, u.model = other.provider, other.model
	}
}

// loggedTurn is one turn being followed. Guarded by turnLog.mu.
type loggedTurn struct {
	id          string
	ids         []string
	ordinal     int
	modality    string
	participant string
	client      routing.Client
	scheduled   bool
	photos      int
	startedAt   time.Time
	endedAt     time.Time

	prompt, reply string
	steps         int
	ttftMs        float64
	usage         turnUsage

	toolCalls, toolErrors int
	tools                 []string
	lookups, searches     int
	delegations           int

	blocked          bool
	blockReason      string
	blockProbability float64

	outcome, failure string
	finished         bool
	written          bool
	timer            *time.Timer
}

func newTurnLog(options TurnLogOptions, scope turnScope, voicing func() bool) *turnLog {
	return &turnLog{options: options, scope: scope, voicing: voicing,
		open: map[string]*loggedTurn{}, early: map[string]*turnUsage{}}
}

// observe follows one event of the session's. A nil turnLog follows nothing.
func (l *turnLog) observe(event Event) {
	if l == nil {
		return
	}
	switch typed := event.(type) {
	case agent.Responding:
		l.responding(typed)
	case agent.ModelCall:
		l.modelCall(typed.CallTiming)
	case agent.ToolStarted:
		l.update(typed.TurnID, func(turn *loggedTurn) {
			turn.toolCalls++
			if !slices.Contains(turn.tools, typed.Tool) && len(turn.tools) < turnTools {
				turn.tools = append(turn.tools, typed.Tool)
			}
		})
	case agent.ToolRan:
		if typed.Err != nil {
			l.update(typed.TurnID, func(turn *loggedTurn) { turn.toolErrors++ })
		}
	case agent.LookedUp:
		l.update(typed.TurnID, func(turn *loggedTurn) { turn.lookups++ })
	case agent.Searched:
		l.update(typed.TurnID, func(turn *loggedTurn) { turn.searches++ })
	case agent.Delegated:
		l.update(typed.TurnID, func(turn *loggedTurn) { turn.delegations++ })
	case agent.Blocked:
		l.update(typed.TurnID, func(turn *loggedTurn) {
			turn.blocked = true
			turn.blockReason = typed.Reason
			turn.blockProbability = typed.Probability
		})
	case agent.Responded:
		l.update(typed.TurnID, func(turn *loggedTurn) {
			turn.reply = typed.Text
			if turn.ttftMs == 0 {
				turn.ttftMs = typed.TimeToFirstTokenMs
			}
			if !typed.PendingWork {
				l.finishLocked(turn, "completed", "")
			}
		})
	case agent.Interrupted:
		l.update(typed.TurnID, func(turn *loggedTurn) { l.finishLocked(turn, "interrupted", "") })
	case agent.Error:
		l.failed(typed)
	}
}

// responding starts a turn, or counts another reply of one a tool or delegated work continues.
func (l *turnLog) responding(event agent.Responding) {
	// Read before taking mu: Voicing takes the session's labelMu.
	modality := "text"
	if l.voicing != nil && l.voicing() {
		modality = "voice"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if held := l.open[event.Continues]; event.Continues != "" && held != nil {
		held.steps++
		if _, known := l.open[event.TurnID]; !known {
			held.ids = append(held.ids, event.TurnID)
			l.open[event.TurnID] = held
		}
		return
	}
	// Delegated work coming back speaks again under the turn's own id.
	if held := l.open[event.TurnID]; held != nil {
		held.steps++
		return
	}
	l.ordinal++
	participant := event.Participant.UserID
	if participant == "" {
		participant = event.Participant.ID
	}
	turn := &loggedTurn{
		id: event.TurnID, ids: []string{event.TurnID}, ordinal: l.ordinal, modality: modality,
		participant: participant, client: event.Client, scheduled: event.Scheduled, photos: event.Photos,
		startedAt: time.Now(), prompt: event.Prompt, steps: 1,
	}
	if turn.client == (routing.Client{}) {
		turn.client = l.scope.opener
	}
	if early := l.early[event.TurnID]; early != nil {
		turn.usage.merge(early)
		delete(l.early, event.TurnID)
	}
	l.open[event.TurnID] = turn
}

func (l *turnLog) modelCall(call llm.CallTiming) {
	if call.TurnID == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if turn := l.open[call.TurnID]; turn != nil {
		turn.usage.add(call)
		return
	}
	if l.closed {
		return
	}
	held := l.early[call.TurnID]
	if held == nil {
		if len(l.early) >= earlyCallsKept {
			return
		}
		held = &turnUsage{}
		l.early[call.TurnID] = held
	}
	held.add(call)
}

// update changes the turn turnID is part of, if it is still being followed.
func (l *turnLog) update(turnID string, change func(*loggedTurn)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if turn := l.open[turnID]; turn != nil && !turn.written {
		change(turn)
	}
}

// failed ends every turn in flight, as Session.failTurns does: an error names the part that
// failed rather than the turn. The turn the prompt injection screen refused ends refused.
func (l *turnLog) failed(event agent.Error) {
	reason := ""
	if event.Err != nil {
		reason = event.Err.Error()
	}
	if event.Context != "" {
		reason = strings.TrimSuffix(event.Context+": "+reason, ": ")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	refused := l.open[event.TurnID]
	for _, turn := range l.open {
		outcome := "failed"
		if turn == refused && errors.Is(event.Err, policy.ErrPromptInjection) {
			outcome = "refused"
		}
		l.finishLocked(turn, outcome, reason)
	}
}

// finishLocked ends turn and writes its line after the grace. l.mu must be held.
func (l *turnLog) finishLocked(turn *loggedTurn, outcome, failure string) {
	if turn.finished {
		return
	}
	turn.finished = true
	turn.outcome, turn.failure = outcome, failure
	turn.endedAt = time.Now()
	if l.closed {
		return
	}
	turn.timer = time.AfterFunc(l.options.Grace, func() { l.write(turn) })
}

// close ends what is still in flight as abandoned and writes every line not yet written. It is
// called once the session's events have all been observed.
func (l *turnLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.closed = true
	l.early = map[string]*turnUsage{}
	var pending []*loggedTurn
	for _, turn := range l.open {
		if slices.Contains(pending, turn) {
			continue
		}
		l.finishLocked(turn, "abandoned", "")
		if turn.timer != nil {
			turn.timer.Stop()
		}
		pending = append(pending, turn)
	}
	l.mu.Unlock()
	slices.SortFunc(pending, func(a, b *loggedTurn) int { return a.ordinal - b.ordinal })
	for _, turn := range pending {
		l.write(turn)
	}
}

// write logs turn's line, once.
func (l *turnLog) write(turn *loggedTurn) {
	l.mu.Lock()
	if turn.written {
		l.mu.Unlock()
		return
	}
	turn.written = true
	for _, id := range turn.ids {
		if l.open[id] == turn {
			delete(l.open, id)
		}
	}
	attrs := l.attrsLocked(turn)
	l.mu.Unlock()

	attrs = append(attrs, l.placed(turn.client)...)
	l.options.Logger.LogAttrs(context.Background(), slog.LevelInfo, TurnLine, attrs...)
}

// attrsLocked is the line's keys, each left out when it is empty or zero: the view reads a
// missing number as zero, or NULL where zero would mean something else. l.mu must be held.
func (l *turnLog) attrsLocked(turn *loggedTurn) []slog.Attr {
	scope := l.scope
	var attrs []slog.Attr
	str := func(key, value string) {
		if value != "" {
			attrs = append(attrs, slog.String(key, value))
		}
	}
	count := func(key string, value int64) {
		if value != 0 {
			attrs = append(attrs, slog.Int64(key, value))
		}
	}
	flag := func(key string, value bool) {
		if value {
			attrs = append(attrs, slog.Bool(key, true))
		}
	}

	str("app_id", scope.app)
	str("organization_id", scope.organization)
	str("organization_tier", scope.tier)
	str("api_key", scope.apiKey)
	str("origin", scope.origin)
	str("caller_kind", scope.callerKind)
	str("user_id", scope.userID)
	str("participant", turn.participant)
	str("agent_id", scope.agentID)
	str("config_id", scope.configID)
	str("session_id", scope.session)
	str("conversation_id", scope.conversation)
	str("turn_id", turn.id)
	count("ordinal", int64(turn.ordinal))
	str("modality", turn.modality)
	flag("scheduled", turn.scheduled)
	str("outcome", turn.outcome)
	str("error", store.SafeLogText(turn.failure))
	attrs = append(attrs, slog.Int64("duration_ms", turn.endedAt.Sub(turn.startedAt).Milliseconds()))
	if turn.ttftMs > 0 {
		attrs = append(attrs, slog.Float64("ttft_ms", turn.ttftMs))
	}
	count("steps", int64(turn.steps))

	usage := turn.usage
	count("model_calls", int64(usage.calls))
	count("model_errors", int64(usage.errors))
	str("model_error_code", usage.errorCode)
	str("provider", usage.provider)
	str("model", usage.model)
	count("input_tokens", usage.inputTokens)
	count("cached_tokens", usage.cachedTokens)
	count("output_tokens", usage.outputTokens)
	count("cost_micros", usage.costMicros)

	count("tool_calls", int64(turn.toolCalls))
	count("tool_errors", int64(turn.toolErrors))
	str("tools", strings.Join(turn.tools, ","))
	count("lookups", int64(turn.lookups))
	count("searches", int64(turn.searches))
	count("delegations", int64(turn.delegations))
	count("photos", int64(turn.photos))

	flag("blocked", turn.blocked)
	str("block_reason", store.SafeLogText(turn.blockReason))
	if turn.blocked && turn.blockProbability > 0 {
		attrs = append(attrs, slog.Float64("block_probability", turn.blockProbability))
	}

	count("prompt_chars", int64(len([]rune(turn.prompt))))
	count("reply_chars", int64(len([]rune(turn.reply))))
	str("prompt_hash", promptHash(turn.prompt))
	content := l.options.Content
	if scope.incognito {
		content = turnContentIncognito
	}
	str("content", content)
	if content == TurnContentExcerpt {
		str("prompt", excerpt(turn.prompt, promptExcerpt))
		str("reply", excerpt(turn.reply, replyExcerpt))
	}
	return attrs
}

// placed is the client's keys: its address, where that is, and what it said it was.
func (l *turnLog) placed(client routing.Client) []slog.Attr {
	var attrs []slog.Attr
	str := func(key, value string) {
		if value != "" {
			attrs = append(attrs, slog.String(key, value))
		}
	}
	str("client_ip", client.Address)
	if client.Address != "" {
		source := "direct"
		if client.Forwarded {
			source = "forwarded"
		}
		attrs = append(attrs, slog.String("ip_source", source))
	}
	place, err := l.options.Geo.Locate(client.Address)
	if err != nil {
		l.options.Logger.Debug("could not place a turn's address", "error", err)
	}
	str("geo_country", place.Country)
	str("geo_region", place.Region)
	str("geo_city", place.City)
	if place.ASN != 0 {
		attrs = append(attrs, slog.Uint64("geo_asn", uint64(place.ASN)))
	}
	str("geo_as_org", place.ASOrg)
	str("network_cloud", place.Cloud)
	str("user_agent", client.UserAgent)
	str("x_stream_client", client.Name)
	return attrs
}

// promptHash names a prompt by its words, so the same prompt sent again, in any case and
// spacing, is found by one value without keeping it: 16 hex characters of its SHA-256.
func promptHash(prompt string) string {
	normalized := strings.Join(strings.Fields(strings.ToLower(prompt)), " ")
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:8])
}

// excerpt is the start of text, at most most characters, marked when it was cut.
func excerpt(text string, most int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= most {
		return string(runes)
	}
	return string(runes[:most]) + "…"
}
