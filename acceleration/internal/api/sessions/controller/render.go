package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// SessionStateOf maps internal session lifecycle states onto the two-value API enum.
func SessionStateOf(state session.State) payload.SessionState {
	if state == session.Ended {
		return payload.Ended
	}
	return payload.Live
}

// Describe puts the caller's own labels on a rendered session. They are the same fields on
// either side of the wire, so a caller reads back what they asked for rather than having to
// remember it.
func Describe(rendered *payload.Session, spec session.Spec) {
	if spec.AgentName != "" {
		rendered.Agent = &spec.AgentName
	}
	if spec.ConfigID != "" {
		rendered.ConfigId = &spec.ConfigID
	}
	if spec.Incognito {
		rendered.Incognito = &spec.Incognito
	}
	if spec.Title != "" {
		rendered.Title = &spec.Title
	}
	if spec.Description != "" {
		rendered.Description = &spec.Description
	}
	if spec.Project != "" {
		rendered.ProjectId = &spec.Project
	}
	if team := usage.Team(spec.Attribution.UsageCategories); team != "" {
		rendered.Team = &team
	}
	if len(spec.Custom) > 0 {
		rendered.Custom = &spec.Custom
	}
	if spec.ForkedFrom != "" {
		rendered.ForkedFrom = &spec.ForkedFrom
	}
	if !spec.ModelOverwrites.Empty() {
		rendered.ModelOverwrites = ModelOverwritesFor(spec.ModelOverwrites)
	}
}

// ModelOverwritesFor renders the held model overwrites back, so a caller reads what they asked for.
func ModelOverwritesFor(held store.ModelOverwrites) *schema.ModelOverwrites {
	rendered := &schema.ModelOverwrites{
		Temperature: held.Temperature, MaxOutputTokens: held.MaxOutputTokens,
	}
	if held.LLM != "" {
		rendered.Llm = &held.LLM
	}
	if held.STT != "" {
		rendered.Stt = &held.STT
	}
	if held.TTS != "" {
		rendered.Tts = &held.TTS
	}
	if held.STS != "" {
		rendered.Sts = &held.STS
	}
	if held.Search != "" {
		rendered.Search = &held.Search
	}
	if held.Thinking != "" {
		thinking := schema.ModelOverwritesThinking(held.Thinking)
		rendered.Thinking = &thinking
	}
	if held.Verbosity != "" {
		verbosity := schema.ModelOverwritesVerbosity(held.Verbosity)
		rendered.Verbosity = &verbosity
	}
	return rendered
}
