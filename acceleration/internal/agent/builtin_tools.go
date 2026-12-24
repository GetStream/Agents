package agent

import "github.com/GetStream/Vision-Agents/acceleration/internal/sandbox"

// builtInTools are the router's own tools that take a call by their name before it reaches
// the tool runner (executeTool, callTool, availableTools), each with what it does. A tool of
// the caller's own by one of these names never runs: the built-in one answers the call, or
// the agent drops the tool where the built-in one cannot run, as end_call in a written
// conversation. Tools whose caller's own version wins (load_skill, the scheduling tools) and
// the caller's get_video_frames are not here.
var builtInTools = map[string]string{
	toolTransfer:       "transfers the call to a person",
	toolPress:          "presses keys on the call",
	toolEndCall:        "ends the call",
	toolLookup:         "searches the knowledge base",
	toolSearch:         "searches the web",
	confirmTool:        "answers the approval question of a tool on a voice call",
	sandbox.ToolName:   "runs code in the sandbox",
	GenerateImageTool:  "makes an image",
	forgetMemoriesTool: "deletes what the agent remembers about the person",
	delegateSkill:      "hands a skill to the subagent of a speech-to-speech model",
	cancelSkill:        "cancels a skill handed to the subagent of a speech-to-speech model",
}

// BuiltInTool reports what the router's built-in tool called name does, and whether there
// is one: a tool of a caller's own by that name never runs.
func BuiltInTool(name string) (string, bool) {
	does, ok := builtInTools[name]
	return does, ok
}
