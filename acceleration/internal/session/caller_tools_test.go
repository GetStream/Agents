package session

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

type CallerToolsLimitSuite struct {
	suite.Suite
}

func TestCallerToolsLimitSuite(t *testing.T) {
	suite.Run(t, new(CallerToolsLimitSuite))
}

// nestedJSON builds an object or array value of the given nesting depth.
func nestedJSON(depth int, arrays bool) any {
	if depth == 1 {
		return map[string]any{}
	}
	if arrays {
		return []any{nestedJSON(depth-1, arrays)}
	}
	return map[string]any{"a": nestedJSON(depth-1, arrays)}
}

// paramsOfBytes returns a JSON object whose unescaped encoding is exactBytes long (must be >= 8).
func paramsOfBytes(exactBytes int) map[string]any {
	// {"a":"<x>"} is 8 bytes plus the string value.
	return map[string]any{"a": strings.Repeat("x", exactBytes-8)}
}

func (s *CallerToolsLimitSuite) TestNormalToolsPassValidation() {
	tools := []harness.Tool{
		{
			Name:        "lookup_order",
			Description: "Find an order by its number.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"order_id": map[string]any{"type": "string"},
				},
			},
		},
	}

	s.NoError(CheckCallerTools(tools))
}

func (s *CallerToolsLimitSuite) TestTooManyToolsAreRefused() {
	tools := make([]harness.Tool, MaxCallerTools)
	for i := range tools {
		tools[i] = harness.Tool{Name: fmt.Sprintf("tool_%d", i), Description: "ok"}
	}
	s.NoError(CheckCallerTools(tools))

	tools = append(tools, harness.Tool{Name: "tool_over", Description: "ok"})
	err := CheckCallerTools(tools)
	limit, ok := errors.AsType[*CallerToolsLimitError](err)
	s.Require().True(ok, "expected CallerToolsLimitError, got %v", err)
	s.Equal("tools", limit.Field)
	s.Equal(fmt.Sprintf("must have %d items or fewer", MaxCallerTools), limit.Reason)
}

func (s *CallerToolsLimitSuite) TestOversizedDescriptionIsRefused() {
	s.NoError(CheckCallerTools([]harness.Tool{{Name: "t", Description: strings.Repeat("a", MaxCallerToolDescription)}}))
	s.NoError(CheckCallerTools([]harness.Tool{{Name: "t", Description: strings.Repeat("é", MaxCallerToolDescription)}}))

	err := CheckCallerTools([]harness.Tool{{Name: "t", Description: strings.Repeat("a", MaxCallerToolDescription+1)}})
	limit, ok := errors.AsType[*CallerToolsLimitError](err)
	s.Require().True(ok, "expected CallerToolsLimitError, got %v", err)
	s.Equal("tools[0].description", limit.Field)
	s.Equal(fmt.Sprintf("must have %d characters or fewer", MaxCallerToolDescription), limit.Reason)
}

func (s *CallerToolsLimitSuite) TestOversizedParametersAreRefused() {
	s.NoError(CheckCallerTools([]harness.Tool{{
		Name: "t", Description: "ok", Parameters: paramsOfBytes(MaxCallerToolParametersBytes),
	}}))

	// Angle brackets and ampersands count as one byte each rather than six-byte HTML escapes.
	escapedChars := strings.Repeat("<>&", MaxCallerToolParametersBytes/3+1)[:MaxCallerToolParametersBytes-8]
	s.NoError(CheckCallerTools([]harness.Tool{{
		Name: "t", Description: "ok", Parameters: map[string]any{"a": escapedChars},
	}}))

	err := CheckCallerTools([]harness.Tool{{
		Name: "t", Description: "ok", Parameters: paramsOfBytes(MaxCallerToolParametersBytes + 1),
	}})
	limit, ok := errors.AsType[*CallerToolsLimitError](err)
	s.Require().True(ok, "expected CallerToolsLimitError, got %v", err)
	s.Equal("tools[0].parameters", limit.Field)
	s.Equal(fmt.Sprintf("must be %d bytes or less as JSON", MaxCallerToolParametersBytes), limit.Reason)
}

func (s *CallerToolsLimitSuite) TestDeeplyNestedParametersAreRefused() {
	for _, arrays := range []bool{false, true} {
		s.NoError(CheckCallerTools([]harness.Tool{{
			Name: "t", Description: "ok", Parameters: map[string]any{"a": nestedJSON(MaxCallerToolParametersDepth-1, arrays)},
		}}))

		err := CheckCallerTools([]harness.Tool{{
			Name: "t", Description: "ok", Parameters: map[string]any{"a": nestedJSON(MaxCallerToolParametersDepth, arrays)},
		}})
		limit, ok := errors.AsType[*CallerToolsLimitError](err)
		s.Require().True(ok, "expected CallerToolsLimitError, got %v", err)
		s.Equal("tools[0].parameters", limit.Field)
		s.Equal(fmt.Sprintf("must have %d levels or fewer", MaxCallerToolParametersDepth), limit.Reason)
	}
}

func (s *CallerToolsLimitSuite) TestCumulativeToolBytesExceedingLimitAreRefused() {
	// Four tools at 16 KiB of parameters each fit within 64 KiB once names and descriptions fit.
	eachParams := 16000
	var tools []harness.Tool
	used := 0
	for i := range 4 {
		name := fmt.Sprintf("t%d", i)
		desc := "ok"
		tools = append(tools, harness.Tool{Name: name, Description: desc, Parameters: paramsOfBytes(eachParams)})
		used += len(name) + len(desc) + eachParams
	}
	remaining := MaxCallerToolsBytes - used
	// Add a fifth tool that lands right on the limit.
	fitName, fitDesc := "last", "ok"
	fitParams := remaining - len(fitName) - len(fitDesc)
	atLimit := append(tools, harness.Tool{Name: fitName, Description: fitDesc, Parameters: paramsOfBytes(fitParams)})
	s.NoError(CheckCallerTools(atLimit))

	overLimit := append(tools, harness.Tool{Name: fitName, Description: fitDesc, Parameters: paramsOfBytes(fitParams + 1)})
	err := CheckCallerTools(overLimit)
	limit, ok := errors.AsType[*CallerToolsLimitError](err)
	s.Require().True(ok, "expected CallerToolsLimitError, got %v", err)
	s.Equal("tools", limit.Field)
	s.Equal(fmt.Sprintf("must be %d bytes or less in total", MaxCallerToolsBytes), limit.Reason)
}

func (s *CallerToolsLimitSuite) TestSpecNormalizeEnforcesCallerToolLimits() {
	spec := Spec{
		CustomerID: "acme",
		Text:       true,
		Incognito:  true,
		Tools: []harness.Tool{{
			Name:        "big",
			Description: "ok",
			Parameters:  paramsOfBytes(MaxCallerToolParametersBytes + 1),
		}},
	}

	err := spec.Normalize()
	s.Require().Error(err)
	s.True(errors.Is(err, routing.ErrRequest), "expected routing.ErrRequest, got %v", err)
}

func (s *CallerToolsLimitSuite) TestNormalizeAllowsOversizedStoredToolsWhenReopened() {
	spec := Spec{
		Origin:              OriginDevice,
		CustomerID:          "acme",
		Text:                true,
		PersistConversation: true,
		ConversationID:      "conv-1",
		Reopened:            time.Now().UTC(),
		Tools: []harness.Tool{{
			Name:        "big",
			Description: "ok",
			Parameters:  paramsOfBytes(MaxCallerToolParametersBytes + 1),
		}},
	}

	s.NoError(spec.Normalize())
}

func (s *CallerToolsLimitSuite) TestNormalizeAllowsOversizedStoredToolsWhenForked() {
	spec := Spec{
		Origin:              OriginDevice,
		CustomerID:          "acme",
		Text:                true,
		PersistConversation: true,
		ConversationID:      "conv-2",
		ForkedFrom:          "parent-session",
		Tools: []harness.Tool{{
			Name:        "big",
			Description: "ok",
			Parameters:  paramsOfBytes(MaxCallerToolParametersBytes + 1),
		}},
	}

	s.NoError(spec.Normalize())
}
