# Yoob Plugin

Speech-to-text and expressive text-to-speech with [Yoob](https://yoob.com).

## Features

- **STT**: realtime WebSocket streaming with partial and final transcripts. Models: `yoob-asr-turbo-v1` (default, lowest latency) and `yoob-asr-pro-v1` (most accurate). A final transcript closes each utterance, so no extra turn detector is required.
- **TTS**: streamed 48 kHz speech. Inline tags such as `[laughing]`, `[sigh]` or `[whisper] ... [/whisper]` are performed, not read out. Works with cloned voices.

## Installation

```bash
uv add "vision-agents[yoob]"
# or directly
uv add vision-agents-plugins-yoob
```

## Usage

```python
from vision_agents.core import Agent, User
from vision_agents.plugins import getstream, openai, yoob

agent = Agent(
    edge=getstream.Edge(),
    agent_user=User(name="Assistant"),
    instructions="You're a friendly voice assistant.",
    llm=openai.LLM(),
    stt=yoob.STT(model="yoob-asr-turbo-v1", language="en"),
    tts=yoob.TTS(voice="w1243", instructions="warm, upbeat"),
)
```

Both read the `YOOB_API_KEY` environment variable (get a key at [app.yoob.com](https://app.yoob.com)).

## Configuration

`yoob.STT`: `api_key`, `model` (`yoob-asr-turbo-v1` or `yoob-asr-pro-v1`), `language` (for example `en`, `de`, `he`; detected when `None`), `base_url`.

`yoob.TTS`: `api_key`, `voice` (any id from `GET https://tts-api.yoob.com/v1/voices`), `instructions`, `speed`, `quality` (`fast`, the default, for a quicker first sound, or `best`), `base_url`.

## Tests

```bash
uv run pytest plugins/yoob/tests -m "not integration"
YOOB_API_KEY=... uv run pytest plugins/yoob/tests -m integration
```
