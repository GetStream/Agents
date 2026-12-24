package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// builtInToolRefusal refuses a tool in a tool group that has the name of one of the router's
// built-in tools: the built-in tool takes every call by that name, so the SDK's function never
// runs (agent.BuiltInTool). A name that a group of prior already held is let through, so a
// config stored before the check can still be changed in other ways; a sync warns about it
// (builtInToolWarnings).
func builtInToolRefusal(groups, prior []store.ToolGroup) (APIError, bool) {
	held := map[string]bool{}
	for _, group := range prior {
		for _, tool := range group.Tools {
			held[strings.TrimSpace(tool)] = true
		}
	}
	for i, group := range groups {
		for j, tool := range group.Tools {
			name := strings.TrimSpace(tool)
			does, builtIn := agent.BuiltInTool(name)
			if !builtIn || held[name] {
				continue
			}
			return APIError{Type: ErrorTypeInvalidRequest, Code: codeValidationFailed,
				Message: fmt.Sprintf("tools[%d].tools has the tool %q, which is the name of a built-in tool of the router "+
					"that %s: the built-in tool takes every call by that name, so give the tool another name", i, name, does)}.
				WithExceptionFields(map[string]string{
					fmt.Sprintf("tools.%d.tools.%d", i, j): "is the name of a built-in tool",
				}), true
		}
	}
	return APIError{}, false
}

// builtInToolWarnings name each tool in a tool group that has the name of a built-in tool, for
// a sync to say about one that builtInToolRefusal let through.
func builtInToolWarnings(groups []store.ToolGroup) []string {
	var warnings []string
	for i, group := range groups {
		for _, tool := range group.Tools {
			name := strings.TrimSpace(tool)
			if does, builtIn := agent.BuiltInTool(name); builtIn {
				warnings = append(warnings, fmt.Sprintf("tools[%d].tools has the tool %q, which is the name of a built-in "+
					"tool of the router that %s: the agent never runs your tool by that name, so rename it in agent.yaml",
					i, name, does))
			}
		}
	}
	return warnings
}

// durationWarnings says what a max_duration_seconds of 0 lets a voice call do. A limits block
// that leaves it out keeps the default, so only an explicit 0 is warned about.
func durationWarnings(limits store.AgentLimits) []string {
	if limits.MaxDurationSeconds == nil || *limits.MaxDurationSeconds != 0 {
		return nil
	}
	return []string{fmt.Sprintf("limits.max_duration_seconds is 0, so a voice call of this agent has no time limit: "+
		"while someone keeps talking, the call runs and is billed until it is hung up, and only "+
		"max_idle_timeout_seconds (%d seconds) ends a quiet one. Remove it for the default of %d seconds, "+
		"or set the longest call you accept", int(limits.EffectiveMaxIdleTimeout().Seconds()), store.DefaultMaxDurationSeconds)}
}

// modelTarget is one routing target a config names, with the field that names it.
type modelTarget struct {
	// field is the field as a message names it (llm_fallbacks[0]), and path as exception_fields
	// does (llm_fallbacks.0).
	field, path string
	modality    routing.Modality
	target      string
	stored      bool
}

// modelTargets are the routing targets of config, each marked stored when prior named it in
// the same field, or anywhere in its fallbacks for a fallback, so a reordered list is not new.
func modelTargets(config, prior store.AgentConfig) []modelTarget {
	one := func(field string, modality routing.Modality, target, was string) modelTarget {
		target = strings.TrimSpace(target)
		return modelTarget{field: field, path: field, modality: modality, target: target, stored: target == strings.TrimSpace(was)}
	}
	named := []modelTarget{
		one("llm", routing.LLM, config.Models.LLM, prior.Models.LLM),
		one("subagent", routing.LLM, config.Models.Subagent, prior.Models.Subagent),
		one("stt", routing.STT, config.Models.STT, prior.Models.STT),
		one("tts", routing.TTS, config.Models.TTS, prior.Models.TTS),
		one("sts", routing.STS, config.Models.STS, prior.Models.STS),
		one("search", routing.Search, config.Models.Search, prior.Models.Search),
		one("image", routing.Image, config.Models.Image, prior.Models.Image),
	}
	for i, fallback := range config.Models.LLMFallbacks {
		target := strings.TrimSpace(fallback)
		stored := slices.ContainsFunc(prior.Models.LLMFallbacks, func(was string) bool { return strings.TrimSpace(was) == target })
		named = append(named, modelTarget{field: fmt.Sprintf("llm_fallbacks[%d]", i), path: fmt.Sprintf("llm_fallbacks.%d", i),
			modality: routing.LLM, target: target, stored: stored})
	}
	return named
}

// routerConfigTargets refuses a model field that names one of the app's router configs. A
// session of an agent routes its models by provider/model or shortcut and never reads a
// router config, so an agent that names one cannot route that model. A target this deployment
// routes is never refused, even if a router config has the same name. A field that prior
// already held is let through, so a config stored before the check can still be changed in
// other ways, and its warning is returned instead, for a sync to give.
func (s *Server) routerConfigTargets(ctx context.Context, customerID string, config, prior store.AgentConfig) (APIError, bool, []string, error) {
	var warnings []string
	for _, named := range modelTargets(config, prior) {
		if named.target == "" {
			continue
		}
		if _, own := routing.CustomName(named.target); own {
			continue
		}
		if routed, ok := s.routerFor(Modality(named.modality)); ok && routed.Config().Names(named.target) {
			continue
		}
		found, err := s.namesRouterConfig(ctx, customerID, named.target)
		if err != nil {
			return APIError{}, false, nil, err
		}
		if !found {
			continue
		}
		problem := fmt.Sprintf("%s names the router config %q, which an agent cannot use: a session of the agent "+
			"routes %s by a shortcut or a provider/model and does not read router configs", named.field, quote.Value(named.target), named.field)
		if !named.stored {
			return APIError{Type: ErrorTypeInvalidRequest, Code: codeValidationFailed,
				Message: problem + ". Set a shortcut or a provider/model"}.
				WithExceptionFields(map[string]string{named.path: "names a router config, which an agent cannot use"}), true, nil, nil
		}
		warnings = append(warnings, problem+", so its sessions cannot route it. Set a shortcut or a provider/model in agent.yaml")
	}
	return APIError{}, false, warnings, nil
}

// namesRouterConfig reports whether the customer holds a router config with the ID or the name
// target, as a modality stream finds one (routerOptions).
func (s *Server) namesRouterConfig(ctx context.Context, customerID, target string) (bool, error) {
	if s.store == nil {
		return false, nil
	}
	_, err := s.findRouterConfig(ctx, customerID, target)
	if errors.Is(err, store.ErrNoRouterConfig) {
		return false, nil
	}
	return err == nil, err
}
