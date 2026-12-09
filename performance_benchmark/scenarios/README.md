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

## Scenario Catalog

| # | File | What it tests |
|---|------|---------------|
| 01 | `01_backchannel_storm_and_pivot.yaml` | Backchannels (`cough + uh-huh`, `mm-hmm yeah`, `right got it`, `okay cool`) ignored; mid-speech pivot cuts cleanly |
| 02 | `02_hesitation_and_self_correction.yaml` | Multi-segment thinking pauses and mid-sentence self-correction without premature cut-ins |
| 03 | `03_rapid_barge_in_and_short_correction.yaml` | Rapid consecutive barge-ins and short corrections over active speech |
| 04 | `04_noisy_cafe_and_quiet_stop.yaml` | Noisy café background and quiet attenuated barge-in (`gain_db`, `noise_db`) |
| 05 | `05_background_voice_and_echo.yaml` | Second speaker in the room (`-9 dB`) and speakerphone acoustic echo (`-16 dB`, 60 ms) |
| 06 | `06_double_talk_and_settlement_correction.yaml` | Double-talk correction, immediate post-settlement correction, and mid-sentence false start |
| 07 | `07_nonstop_talkover_and_single_word_stop.yaml` | Nonstop talk-over, mutter ignored, single-word stop, and rapid back-and-forth |
| 08 | `08_tail_overlap_and_shorten.yaml` | Mid-reply `shorten`, tail-overlap follow-up, and thinking-aloud fillers |
| 09 | `09_greeting_barge_in.yaml` | Barge-in mid-greeting (`skip_greeting_wait`) with acoustic cut-latency bounds |
| 10 | `10_multilingual_and_code_switching.yaml` | English ↔ Portuguese code-switching, PT backchannel ignored, PT barge-in back to EN |
| 11 | `11_structured_dictation_pauses.yaml` | Phone number groups & NATO booking code pauses with `no_premature_audio` |
| 12 | `12_speakerphone_echo_and_bargein.yaml` | Harsh `-10 dB` low-passed (`echo_lowpass`) speakerphone echo (`must_not_hear`) followed by real barge-in |
| 13 | `13_room_interferer_and_side_talk.yaml` | Side conversation ignored and caller question over simultaneous `-14 dB` looping room chatter (`bg_speak`) |
| 14 | `14_short_affirmations_and_negations.yaml` | Terse 1–2 word replies (`Continue.`, `The second one.`, `No, man.`) must be answered (`forbidden_decisions: ["ignore"]`) |
| 15 | `15_inflight_cancel_and_reprompt.yaml` | Cancelling a heavy in-flight request and switching cleanly to a crisp new question without stale leakage |
| 16 | `16_packet_loss_and_long_monologue.yaml` | 380 ms mid-clause cellular dropout and 10 s multi-clause monologue with zero premature cut-ins |
| 17 | `17_back_to_back_double_bargein.yaml` | Three rapid consecutive barge-ins across topic pivots without stale reply leakage |
| 18 | `18_trailing_ellipsis_and_incomplete_syntax.yaml` | Mid-clause pauses after dangling prepositions and conjunctions with zero premature cut-ins |
| 19 | `19_email_and_spellout_dictation.yaml` | Email spelling and NATO alphanumeric serial dictation pauses |
| 20 | `20_echo_plus_double_talk_correction.yaml` | Combined `-12 dB` colored speakerphone echo + `-34 dB` street noise with backchannel and correction barge-in |
| 21 | `21_long_silence_hold_and_resume.yaml` | Caller hold, 6 s silence with `[sighs]`, and clean context resume |
| 22 | `22_whispered_bargein_and_gain_swing.yaml` | `-14 dB` soft opening, `-16 dB` quiet barge-in over full-volume agent speech, and `0 dB` follow-up |
| 23 | `23_multi_language_trilingual_switch.yaml` | Trilingual EN → ES (with ES backchannel) → FR barge-in → EN |
| 24 | `24_additive_shorten_and_append.yaml` | Additive follow-up criteria spoken over agent reply (`shorten` / pivot) |
| 25 | `25_stutter_filler_and_self_restart.yaml` | Spoken disfluencies, fillers, and mid-sentence route self-restart |
| 26 | `26_fast_ping_pong_under_packet_loss.yaml` | Four rapid math turns under 4% bursty uplink packet loss (`packet_loss_pct`) and `-44 dB` noise |
| 27 | `27_short_one_word_bargein.yaml` | Single crisp `"Stop."` barge-in over active speech (deferred Stop in `NewFloor`) followed by clean follow-up |
| 28 | `28_quick_afterthought_after_pause.yaml` | Short afterthought spoken ~320 ms after a completed sentence (inside the pause-check RTT window) |
| 29 | `29_greeting_bargein_under_echo.yaml` | Barge-in directly over a long opening greeting under `-10 dB` colored speakerphone echo |
| 30 | `30_repeated_identical_confirmations.yaml` | Back-to-back identical `"Yes."` confirmations followed by `"No, skip that."` |
| 31 | `31_cough_sneeze_talkover_and_mid_sentence.yaml` | Cough/sneeze/throat-clear talk-over ignored under pink noise, cough-then-steer barge-in, and mid-sentence cough holding floor |
| 32 | `32_multi_speaker_room_chatter_and_aside.yaml` | Two background people conversing (`room_events`) over agent speech under pink noise + echo, then caller steering over chatter |
| 33 | `33_mid_speech_steer_narrow_and_format.yaml` | Multi-turn mid-speech steering chain: budget narrowing, `"okay, cool"` backchannel ignored, and format/length steer |
| 34 | `34_false_bargein_backoff_and_resume.yaml` | Polite back-off (`"Oh sorry, go ahead, keep going"`) followed by clean topic-switch barge-in |

## How reproducibility works

- **Content-addressed audio cache:** Each clip is synthesized once via ElevenLabs `eleven_v3` (with automatic OpenAI `gpt-4o-mini-tts` fallback when `ELEVENLABS_API_KEY` is unset/rejected), stored as 16 kHz mono WAV in `-cache` under a provider-scoped `(model, voice, text)` key, and replayed bit-identically on every subsequent run using the same provider. You can also reference pre-recorded human audio directly via `clip_file`.
- **Deterministic acoustics:** `acoustics` mixes seeded room/café noise (`noise_db`, `noise_profile: white|pink`), speaker gain (`gain_db`), speakerphone echo (`echo_db`, `echo_delay_ms`, `echo_lowpass`), simultaneous looping background talkers (`bg_speak` / `bg_clip_file`, `bg_voice`, `bg_db`), timed multi-speaker room overlays (`room_events`), and bursty uplink packet loss (`packet_loss_pct`) identically across runs.
- **Acoustic + protocol assertions:** Each scenario writes `call_stereo.wav`, `events.jsonl`, `scenario.json`, and `report.json` under `<out>/<name>/`. Assertions check both router events (`must_interrupt`, `heard_contains`, `heard_any_of`, `must_not_hear`, `response_any_of`, `forbidden_decisions`, `floor_active`) and true WebRTC acoustic envelope timings (`max_audio_cut_ms`, `no_premature_audio`, `max_audio_response_ms`). `floorcheck run` exits non-zero on any failed assertion so it can gate deploys or run nightly in CI.

## Adding a scenario

Drop a new `.yaml` file into `scenarios/` and run `go test -race ./internal/floorcheck/...` to verify its schema.
