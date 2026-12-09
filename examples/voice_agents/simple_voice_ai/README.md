# Simple voice AI (accelerated)

A voice agent with nothing in the pipeline running in Python. `agent.yaml` names it,
`instructions.md` says what it is, and it names no models at all: a config that says
nothing about who does the work gets the router's defaults.

| Modality   | Default target   |
| ---------- | ---------------- |
| Transcribe | `en-low-latency` |
| Answer     | `llm-fast`       |
| Speak      | `en-low-latency` |
| Think      | `llm-thinking`   |

Each of those is a capability rather than a model, so the router picks inside the tier by
live health and a degraded provider drops down the list. Set `stt`, `tts`, `llm` or
`subagent` on the config to pin any of them to one provider.

The agent has no `skills/` directory, so it gets the built-in `think`, `recall` and
`explain`. Work handed to any of them runs on the subagent while the conversation
carries on.

## Prerequisites

A running acceleration router: see [acceleration/README.md](../../../acceleration/README.md).

- `ROUTER_POSTGRES_DSN`, since a stored agent config is a row. Without it the sync is
  refused rather than half-applied.
- A key for whichever providers the router routes each default to, `GOOGLE_API_KEY`,
  `ELEVENLABS_API_KEY` and `OPENAI_API_KEY` among them. Provider credentials live with the
  router, not here.
- `TAVILY_API_KEY`, optionally, which is what lets the agent answer about traffic, weather
  or anything else that depends on today. Without it there is no `search` tool and the
  agent can only say it cannot check: a thinking model reasons well but knows nothing
  about this morning.

## Run

```bash
cd examples/voice_agents/simple_voice_ai
uv sync
uv run simple_voice_ai.py
```

It stores this directory with `agent.sync()`, creates a new call, opens the demo page on it
in the browser and joins it. Talk into the demo page.

Needs a `.env` with:

```
STREAM_API_KEY=your_stream_key
STREAM_API_SECRET=your_stream_secret
STREAM_ACCELERATION_URL=http://localhost:8080
```

For an authenticated router, leave `STREAM_ACCELERATION_CUSTOMER_ID` unset so the SDK
sends a signed request. Set it to `examples` only when running a local router in
`noauth` mode.

`agent.sync()` finds the directory `agent.yaml` marks and stores it before the call;
`.agent_sync` records the md5, so a second run over the same files sends nothing.

## Use Gnani for the whole conversation

On a router with Prisma, Evon and Timbre enabled, set `GNANI_API_KEY` in the router’s environment and use this `agent.yaml` with the same example.

```yaml
name: simple_voice_ai
mode: voice
region: in
sts: ""
stt: gnani/prisma-v3.0
llm: gnani/evon-v3.5
tts: gnani/timbre-v3.0
voice: Shivani
```

Rebuild and restart the local router after adding the providers, then run `uv run simple_voice_ai.py` as above. Ask “What is the capital of France?” and listen for the spoken answer. Prisma sends the transcript when you finish speaking. Evon answers with thinking off by default, and Timbre streams the reply in the selected voice.
