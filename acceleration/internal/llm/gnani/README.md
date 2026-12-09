# Gnani Evon v3.5

Set `GNANI_API_KEY` in the router's environment. Evon runs in India. To use it in an agent, select the model and region in `agent.yaml`.

```yaml
region: in
llm: gnani/evon-v3.5
```

Any other models the agent uses must also run in that region. Evon accepts text, streams its answer and can call functions. The router defaults to fast replies with thinking off.

For a standalone model stream, send this start frame to the router's authenticated `/v1/llm/stream` WebSocket.

```json
{"type":"start","llm":{"target":"gnani/evon-v3.5","region":"in"}}
```

After the `started` frame, send a turn. Use `reasoning_effort: "high"` when the task benefits from thinking, or `"none"` for a fast reply. Thinking streams separately from the answer and counts toward the output token budget.

```json
{"type":"respond","id":"sum","reasoning_effort":"high","messages":[{"role":"user","content":"What is 37 times 19?"}]}
```

Use `tool_choice: "required"` with exactly one function, or `"auto"` when offering several. Return the tool result with its call ID and include the previous messages on the next turn. See Gnani's guides to [thinking](https://docs.gnani.ai/api/LLM/thinking), [tool calling](https://docs.gnani.ai/api/LLM/tool-calling) and [plan limits](https://docs.gnani.ai/api/LLM/limits).
