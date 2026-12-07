package schema

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// GreetingMode is how a greeting is said.
type GreetingMode string

const (
	GreetingModeExact     GreetingMode = "exact"
	GreetingModeVariation GreetingMode = "variation"
)

func (GreetingMode) Schema(registry huma.Registry) *huma.Schema {
	ref := NamedEnum(registry, "GreetingMode", "exact says the text word for word. variation has the model say "+
		"its own variation of it on every call, so callers do not hear the same opening each time. A "+
		"speech-to-speech model cannot say exact words, so it always says its own rendering of the text.",
		string(GreetingModeExact), string(GreetingModeVariation))
	registry.Map()["GreetingMode"].Default = string(GreetingModeExact)
	return ref
}

// Greeting is the Greeting schema.
type Greeting struct {
	Mode *GreetingMode `json:"mode,omitempty"`
	Text string        `json:"text" doc:"What the agent says on joining. Empty means the agent waits to be spoken to."`
}

func (*Greeting) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "What the agent says as it joins, before anyone speaks."
	return schema
}

// HistoryMessage is one message of a conversation the caller kept itself. Its name, text
// and created_at are what a TranscriptMessage calls them; a transcript line is not reused
// whole because its speaker and created_at are required, and a caller's thread may know
// neither.
//
// The 256 and 60000 here and the 100 on CreateSessionRequest.history are
// conversation.MaxAuthorName, MaxHistoryRunes and MaxHistoryMessages, which a tag cannot
// name; session.Spec.Normalize refuses past the constants whatever the tags say.
type HistoryMessage struct {
	CreatedAt *time.Time  `json:"created_at,omitempty" doc:"When it was said. The model is shown it beside a person's message, so it can tell an hour ago from just now."`
	Name      *string     `json:"name,omitempty" doc:"Who said it, when several people share the thread. The model is shown it as a label, never as who is asking now." maxLength:"256"`
	Role      HistoryRole `json:"role"`
	Text      string      `json:"text" minLength:"1" maxLength:"60000"`
}

// HistoryRole user is what a person said, assistant what the agent answered.
type HistoryRole string

// Defines values for HistoryRole.
const (
	HistoryRoleAssistant HistoryRole = "assistant"
	HistoryRoleUser      HistoryRole = "user"
)

func (HistoryRole) Schema(registry huma.Registry) *huma.Schema {
	ref := NamedEnum(registry, "HistoryRole", "user is what a person said, assistant what the agent answered. These are the only turns a resumed conversation hands the model; instructions say anything a system message would.", "user", "assistant")
	// AgentLogSource has user too, and oapi-codegen prefixes every constant of two enums
	// sharing a value, which would rename the Go SDK's User, Agent, System and Tool. Naming
	// these keeps them, as ConnectionOwnerType does.
	registry.Map()["HistoryRole"].Extensions = map[string]any{
		"x-enum-varnames": []string{"HistoryRoleUser", "HistoryRoleAssistant"},
	}
	return ref
}

// ModelOverwrites What to change about the models for one session, over whatever its agent config decided.
// It is one object rather than a dozen fields at the top level because it is one idea: everything here overrides the config, and a caller reading a session back wants to see what they changed in one place rather than diffed against a config they would have to fetch. Only the safe knobs are here. Instructions and tools are not, because a caller able to rewrite those could make a session impersonate a different agent. A backend sets one session's instructions with the instructions of CreateSessionRequest instead, which a device may not send.
type ModelOverwrites struct {
	Llm             *string                   `json:"llm,omitempty" doc:"A provider/model or a capability shortcut, in place of the config's."`
	MaxOutputTokens *int                      `json:"max_output_tokens,omitempty" doc:"Caps the reply, reasoning included. Omitted leaves the provider's default."`
	Search          *string                   `json:"search,omitempty"`
	Sts             *string                   `json:"sts,omitempty" doc:"A speech-to-speech target. Naming one here makes the session native even if the config did not, which means no transcriber, model or voice is opened."`
	Stt             *string                   `json:"stt,omitempty"`
	Temperature     *float64                  `json:"temperature,omitempty" doc:"How random the answer is. Omitted leaves the provider's own default, which is not the same as zero: zero is a real request for a deterministic model."`
	Thinking        *ModelOverwritesThinking  `json:"thinking,omitempty" doc:"How hard to reason before answering. It becomes the reasoning effort on the request, which is the vocabulary the providers that support one already speak, and means nothing to a model that does not reason." enum:"none,minimal,low,medium,high"`
	Tts             *string                   `json:"tts,omitempty"`
	Verbosity       *ModelOverwritesVerbosity `json:"verbosity,omitempty" doc:"How much detail to give. Dropped for models that do not take it." enum:"low,medium,high"`
}

func (*ModelOverwrites) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["max_output_tokens"].Format = ""
	schema.Description = "What to change about the models for one session, over whatever its agent config decided.\nIt is one object rather than a dozen fields at the top level because it is one idea: everything here overrides the config, and a caller reading a session back wants to see what they changed in one place rather than diffed against a config they would have to fetch. Only the safe knobs are here. Instructions and tools are not, because a caller able to rewrite those could make a session impersonate a different agent. A backend sets one session's instructions with the instructions of CreateSessionRequest instead, which a device may not send."
	return schema
}

// ModelOverwritesThinking is the ModelOverwritesThinking schema.
type ModelOverwritesThinking string

// Defines values for ModelOverwritesThinking.
const (
	ModelOverwritesThinkingHigh    ModelOverwritesThinking = "high"
	ModelOverwritesThinkingLow     ModelOverwritesThinking = "low"
	ModelOverwritesThinkingMedium  ModelOverwritesThinking = "medium"
	ModelOverwritesThinkingMinimal ModelOverwritesThinking = "minimal"
	ModelOverwritesThinkingNone    ModelOverwritesThinking = "none"
)

// Valid indicates whether the value is a known member of the ModelOverwritesThinking enum.
func (e ModelOverwritesThinking) Valid() bool {
	switch e {
	case ModelOverwritesThinkingHigh:
		return true
	case ModelOverwritesThinkingLow:
		return true
	case ModelOverwritesThinkingMedium:
		return true
	case ModelOverwritesThinkingMinimal:
		return true
	case ModelOverwritesThinkingNone:
		return true
	default:
		return false
	}
}

// ModelOverwritesVerbosity is the ModelOverwritesVerbosity schema.
type ModelOverwritesVerbosity string

// Defines values for ModelOverwritesVerbosity.
const (
	ModelOverwritesVerbosityHigh   ModelOverwritesVerbosity = "high"
	ModelOverwritesVerbosityLow    ModelOverwritesVerbosity = "low"
	ModelOverwritesVerbosityMedium ModelOverwritesVerbosity = "medium"
)

// Valid indicates whether the value is a known member of the ModelOverwritesVerbosity enum.
func (e ModelOverwritesVerbosity) Valid() bool {
	switch e {
	case ModelOverwritesVerbosityHigh:
		return true
	case ModelOverwritesVerbosityLow:
		return true
	case ModelOverwritesVerbosityMedium:
		return true
	default:
		return false
	}
}

const (
	FloorControlChorusASR      = "stream/chorus-asr"
	FloorControlFlowController = "flow-controller"
)

// FloorControl is the model that controls an agent's floor, and how long a caller may wait
// once they stop.
type FloorControl struct {
	Model     *string `json:"model,omitempty" pattern:"^(stream/chorus-asr|flow-controller)$" example:"stream/chorus-asr" doc:"The model that controls the floor, hearing the caller's audio: when they have finished, and what to do about speech over the agent. stream/chorus-asr is the one model there is; flow-controller keeps the flow controller, which rules the floor where no model does, whatever the router defaults an agent that chose none to. Required, unless floor_control is empty. stream/chorus-asr on a router without a chorus-asr server is refused (400 not_configured)."`
	MaxWaitMs *int    `json:"max_wait_ms,omitempty" minimum:"1" example:"800" doc:"The most a caller who has finished may wait for the answer, in milliseconds. It chooses the point of the model's measured trade-off with the fewest cut-ins whose measured p90 wait is within it, and is refused (400) when it is shorter than every point's. Left out, the server's default point. It is stream/chorus-asr's: with flow-controller it is refused (400)."`
}

// Validate checks the pure input rules of FloorControl that need no deployment state: a wait
// requires a model, the model is recognized, flow-controller takes no wait, and a wait is
// positive. A nil or empty FloorControl is valid.
func (f *FloorControl) Validate() error {
	if f == nil {
		return nil
	}
	model := Value(f.Model)
	switch {
	case model == "" && f.MaxWaitMs != nil:
		return errors.New("floor_control.model is required: name stream/chorus-asr, or flow-controller, or send {} for the router's default")
	case model != "" && model != FloorControlChorusASR && model != FloorControlFlowController:
		return fmt.Errorf("floor_control.model is %q: stream/chorus-asr is the one model there is, and flow-controller keeps the flow controller", model)
	case model == FloorControlFlowController && f.MaxWaitMs != nil:
		return errors.New("floor_control.max_wait_ms is stream/chorus-asr's: the flow controller has no wait to choose")
	case f.MaxWaitMs != nil && *f.MaxWaitMs < 1:
		return errors.New("floor_control.max_wait_ms is a number of milliseconds above 0")
	}
	return nil
}

func (*FloorControl) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "The model that controls an agent's floor, and how long a caller may wait once they stop. " +
		"Left out or null, the stored choice stays; an empty object is no choice again, which the router's default rules: " +
		"the flow controller, or stream/chorus-asr at the server's default point where the router defaults every agent to it; " +
		"{model: flow-controller} keeps the flow controller whatever the router's default; " +
		"anything else replaces the stored choice whole."
	schema.AdditionalProperties = false
	return schema
}

// ResumeHistory is how a conversation is handed back to the model when a session carries
// it on.
type ResumeHistory struct {
	IncludeTools  *bool `json:"include_tools,omitempty" doc:"Hand each reply back with the tool calls it made and what they returned, as they were recorded, so a resumed agent knows what it already looked up and does not run its tools again. Over max_characters the oldest results are replaced with [result trimmed] before any turn is left out, and the conversation's first message is kept. A reply whose calls were not recorded, have been removed with their session or redacted under a retention setting is handed back as text. Results are replayed as recorded: credentials redacted and any result over 8 KB cut to its first 2048 characters. False turns off what a broader level turned on. If no level sets it, it is true for a session that offers tools on a thread channel, such as an SMS, WhatsApp, iMessage or Slack thread, and false for any other session."`
	MaxMessages   *int  `json:"max_messages,omitempty" minimum:"1" maximum:"100" doc:"How many turns are handed back, newest first. Tool calls and their results are not turns. Omitted is 100."`
	MaxCharacters *int  `json:"max_characters,omitempty" minimum:"1000" maximum:"400000" doc:"How many characters are handed back, tool calls and results included: about four to a token. The whole of it is sent, and billed, with the first reply after the conversation is resumed, and is cached from then on by models that cache, so keep it well inside the model's context window. Omitted is 60000."`
}

func (*ResumeHistory) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "How a conversation is handed back to the model when a session carries it on."
	return schema
}

// CallUsage What the call spent, summed over every request it made. Counted once the call is over, so it is absent while one is still running. Requests that failed are included: a model that read the prompt and then fell over is still billed for it.
type CallUsage struct {
	CachedInputTokens int64 `json:"cached_input_tokens" doc:"The part of those prompts a provider served from its own cache."`
	CostMicros        int64 `json:"cost_micros" doc:"Millionths of a dollar, priced from the providers' configured rates."`
	InputTokens       int64 `json:"input_tokens" doc:"Every prompt the models read, the cached part included."`
	OutputTokens      int64 `json:"output_tokens" doc:"Everything the models generated, reasoning included."`
	Requests          int64 `json:"requests" doc:"How many calls to a model it took, transcription and speech included."`
}

func (*CallUsage) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "What the call spent, summed over every request it made. Counted once the call is over, so it is absent while one is still running. Requests that failed are included: a model that read the prompt and then fell over is still billed for it."
	return schema
}

// SessionVideo is the SessionVideo schema.
type SessionVideo struct {
	MaxFrames *int    `json:"max_frames,omitempty" doc:"Number of recent frames captured for a visual task. Default one." minimum:"1" maximum:"8"`
	Source    *string `json:"source,omitempty" doc:"Track or processor source. Omitted requires one unambiguous available source."`
}

func (*SessionVideo) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["max_frames"].Format = ""
	return schema
}

// SessionMode How the session hears and speaks: a transcriber, a conversation model and a voice; one speech-to-speech model; or in writing.
type SessionMode string

// Defines values for SessionMode.
const (
	SessionModeCascade SessionMode = "cascade"
	SessionModeNative  SessionMode = "native"
	SessionModeText    SessionMode = "text"
)

// Valid indicates whether the value is a known member of the SessionMode enum.
func (e SessionMode) Valid() bool {
	switch e {
	case SessionModeCascade:
		return true
	case SessionModeNative:
		return true
	case SessionModeText:
		return true
	default:
		return false
	}
}

func (SessionMode) Schema(registry huma.Registry) *huma.Schema {
	return NamedEnum(registry, "SessionMode", "How the session hears and speaks: a transcriber, a conversation model and a voice; one speech-to-speech model; or in writing.", "cascade", "native", "text")
}

// CallOutcome is how a placed call ended.
type CallOutcome string

const (
	CallOutcomeCompleted CallOutcome = "completed"
	CallOutcomeBusy      CallOutcome = "busy"
	CallOutcomeNoAnswer  CallOutcome = "no_answer"
	CallOutcomeFailed    CallOutcome = "failed"
	CallOutcomeCanceled  CallOutcome = "canceled"
	CallOutcomeUnknown   CallOutcome = "unknown"
)

func (CallOutcome) Schema(registry huma.Registry) *huma.Schema {
	return NamedEnum(registry, "CallOutcome", "How a placed call ended.\n"+
		"completed: the person answered and the call ended.\n"+
		"busy: the line was busy or the person declined.\n"+
		"no_answer: it rang and nobody answered.\n"+
		"failed: the vendor could not place it, for a bad number or a carrier fault.\n"+
		"canceled: the vendor says the call was hung up before an answer.\n"+
		"unknown: the vendor reports nothing about how it ended, and the phone never joined.",
		"completed", "busy", "no_answer", "failed", "canceled", "unknown")
}

// SessionEndReason is why a session ended: a session.EndReasons value a row can keep.
type SessionEndReason string

func (SessionEndReason) Schema(registry huma.Registry) *huma.Schema {
	var values, meanings []string
	for _, info := range session.EndReasons {
		// A session that never opened has no row to keep its reason on.
		if info.Stage == session.StageStarting {
			continue
		}
		values = append(values, string(info.Reason))
		meanings = append(meanings, string(info.Reason)+", "+info.Meaning+
			" (fault "+string(info.Fault)+", stage "+string(info.Stage)+")")
	}
	return NamedEnum(registry, "SessionEndReason", "Why the session ended, with whose fault it was and the stage it came at: "+
		strings.Join(meanings, "; ")+".", values...)
}

// SessionEndFault is whose doing a session's end was.
type SessionEndFault string

func (SessionEndFault) Schema(registry huma.Registry) *huma.Schema {
	return NamedEnum(registry, "SessionEndFault", "Whose doing a session's end was: none, the agent or the app ended it; caller, the person on the call; router, the router itself; vendor, a model vendor; carrier, the phone carrier; customer_config, the app's configuration or its own key; customer_credit, the organization's credit or spend limits.",
		string(session.FaultNone), string(session.FaultCaller), string(session.FaultRouter), string(session.FaultVendor),
		string(session.FaultCarrier), string(session.FaultCustomerConfig), string(session.FaultCustomerCredit))
}

// SessionEndStage is how far a session had got when it ended.
type SessionEndStage string

func (SessionEndStage) Schema(registry huma.Registry) *huma.Schema {
	return NamedEnum(registry, "SessionEndStage", "How far a session had got when it ended: ringing, before a person was on the line of a phone call; conversation, once the session was open.",
		string(session.StageRinging), string(session.StageConversation))
}
