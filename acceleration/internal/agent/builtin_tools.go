package agent

// builtInTools are the router's own tools (harness.DefaultTools) that the agent takes every
// call to by name, each with what it does: callTool runs the built-in tool when the session
// can, and availableTools drops the tool when it cannot, as end_call in a written
// conversation. A tool of the caller's own by one of these names never runs.
//
// The router's other tools are not here, because a caller's tool by the same name still runs:
// the agent offers its own load_skill, run_code, confirm_tool_call and forget_memories only
// when no tool of the caller's has the name, takes generate_image only from a written agent
// that draws, and delegate_skill and cancel_skill only from a speech-to-speech model.
var builtInTools = map[string]string{
	toolTransfer: "transfers the call to a person",
	toolPress:    "presses keys on the call",
	toolEndCall:  "ends the call",
	toolLookup:   "searches the knowledge base",
	toolSearch:   "searches the web",
}

// BuiltInTool reports what the router's built-in tool called name does, and whether there
// is one that takes every call by that name: a tool of a caller's own by the name never runs.
func BuiltInTool(name string) (string, bool) {
	does, ok := builtInTools[name]
	return does, ok
}
