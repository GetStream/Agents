package agent

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
)

// Every tool of the built-in set is answered by name before the tool runner, so a caller's tool
// by one of those names never runs.
func TestEveryDefaultToolIsABuiltInTool(t *testing.T) {
	defaults, err := harness.DefaultTools()
	require.NoError(t, err)
	require.NotEmpty(t, defaults.Tools)

	for _, tool := range defaults.Tools {
		_, builtIn := BuiltInTool(tool.Name)
		require.True(t, builtIn, tool.Name)
	}
}

// The caller's own tool keeps these names: the agent asks the caller for video frames, and
// offers its own load_skill and scheduling tools only when the caller declared none by the name.
func TestToolsTheCallerMayNameAreNotBuiltIn(t *testing.T) {
	for _, name := range []string{VideoFramesTool, harness.LoadSkillTool, harness.ReadSkillFileTool, "schedule_task"} {
		_, builtIn := BuiltInTool(name)
		require.False(t, builtIn, name)
	}
}
