# Floorcheck Scenarios

Declarative, reproducible end-to-end voice-loop and `chorus-asr` floor-control scenarios.

## Running

```bash
cd performance_benchmark

# Run all scenarios against a local or remote router
STREAM_ACCELERATION_URL=http://127.0.0.1:28080 \
STREAM_ACCELERATION_CUSTOMER_ID=e2elocal \
STREAM_API_KEY=... STREAM_API_SECRET=... ELEVENLABS_API_KEY=... \
  go run -tags webrtc ./cmd/floorcheck run -scenarios scenarios/ -out out/floorcheck

# Run a single scenario by name substring, overriding STT
go run -tags webrtc ./cmd/floorcheck run -scenarios scenarios/ -filter backchannel -stt stream/chorus-asr -out out/floorcheck

# Re-evaluate programmatic assertions offline from saved events.jsonl (no live call)
go run ./cmd/floorcheck replay out/floorcheck
```

## How reproducibility works

- **Content-addressed audio cache:** Each `(model, voice, text)` clip is synthesized once via ElevenLabs `eleven_v3` (supporting `[coughs]`, `[clears throat]`, `[chuckles]`, `[sighs]`, and natural `"Mm-hmm"` / `"Uh-huh"`), stored as 16 kHz mono WAV in `-cache`, and replayed bit-identically on every subsequent run. You can also reference pre-recorded human audio directly via `clip_file`.
- **Deterministic acoustics:** `acoustics` mixes seeded room/café noise (`noise_db`), speaker gain (`gain_db`), and speakerphone echo (`echo_db`, `echo_delay_ms`) identically across runs.
- **Programmatic assertions:** Each scenario writes `call_stereo.wav`, `events.jsonl`, `scenario.json`, and `report.json` under `<out>/<name>/`. `floorcheck run` exits non-zero on any failed assertion so it can gate deploys or run nightly in CI.

## Adding a scenario

Drop a new `.yaml` file into `scenarios/` and run `go test -race ./internal/floorcheck/...` to verify its schema.
