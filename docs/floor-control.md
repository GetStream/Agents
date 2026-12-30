# Floor control for cascading voice agents

On a call, the floor is whose turn it is to speak. Floor control decides when the caller has
finished, and what the agent does when the caller talks over it.

On hosted Stream Agents, cascading voice agents (STT → LLM → TTS) get this by default from
`stream/chorus-asr`, with nothing to configure. `stream/chorus-asr` is a speech model that
listens to the caller's audio beside your pipeline: your STT still writes the words, and your
LLM and TTS still produce the reply. This guide is about the cascade. It does not cover
speech-to-speech agents.

## What callers get

- **The agent waits while the caller is still going.** A pause to think, a slow count, or a
  phone number, ID or spelled name read out in pieces is heard as the middle of a turn. How
  often such a pause is still cut is measured for each setting, in
  [How `max_wait_ms` works](#how-max_wait_ms-works).
- **No fixed silence timer.** The model scores each pause from the audio. When it is sure the
  caller has finished, the turn ends at the first check, 200 ms after their voice stops. An
  unclear pause is waited on.
- **Backchannels and noise do not interrupt.** While the agent talks, "uh-huh", "mm-hmm",
  "okay", "right", "yeah", a laugh, a cough, or the agent's own voice echoed back on the line
  do not cut off the reply, and nothing extra is answered.
- **A real interruption is acted on.** The agent stops, or shortens its reply and answers what
  the caller added. See
  [When the caller talks over the agent](#when-the-caller-talks-over-the-agent).
- **Your models stay.** It works beside any STT, LLM and TTS.

### When the caller talks over the agent

The agent's voice pauses as soon as the caller is heard, for at most 800 ms, while the model
rules on what they said. The audio is held during the pause, not dropped. Then:

| The caller says | The agent |
| --- | --- |
| "Uh-huh", a laugh, a cough | **Resumes** where it paused, and answers nothing |
| "Stop", "wait", "hold on" | **Stops** and stays quiet |
| A correction or a new question, such as "no, Porto" or "sorry, what was the second one?" | **Stops**, then answers once, on everything the caller said |
| One more item for the same request, such as "and in Porto?" over a forecast | **Shortens** the reply: adds nothing more to it, stops speaking 250 ms after the ruling, then answers the item |

The agent is tested to stop within 800 ms of the caller's first word. A line the agent says of
its own accord, such as a greeting or a check-in, is stopped rather than shortened.

## Configuration

A cascading voice agent on hosted Stream Agents needs no `floor_control`. Add it to
`agent.yaml` to change how patient the agent is, or to opt out:

```yaml
# agent.yaml
name: clinic-front-desk
mode: voice
stt: deepgram/flux-general-en
llm: gemini/gemini-3.8-flash
tts: cartesia/sonic-preview

floor_control:
  model: stream/chorus-asr
  max_wait_ms: 1400   # optional p90 wait budget, not a silence timer
```

| Key | Value |
| --- | --- |
| `model` | `stream/chorus-asr`, or `flow-controller` to opt out and leave the floor to the flow controller |
| `max_wait_ms` | Optional, and only with `model: stream/chorus-asr`. A p90 wait budget in milliseconds: see [How `max_wait_ms` works](#how-max_wait_ms-works) |

- **Changing it.** A `floor_control` you send replaces the stored one whole, `max_wait_ms`
  included. Leaving it out keeps what is stored, so deleting the block from `agent.yaml` does
  not reset it: send `floor_control: {}` to go back to the default.
- **Opting out.** `floor_control: {model: flow-controller}`.
- **One session.** A server-side `createSession` can set `floor_control` for that session
  alone.
- **Cascade only.** A new voice agent that sets none of `stt`, `llm`, `tts`, `llm_fallbacks`,
  `keyterms`, `floor_control` or `guardrail` runs on the speech-to-speech default where it is
  available. Naming your models, as above, makes it a cascade.

## How `max_wait_ms` works

**`max_wait_ms` is a latency budget, not a silence timer.** It says how long you accept a
caller who has finished waiting before the agent takes the turn, at p90. It does not make the
agent wait that long after each pause.

1. **The model checks each pause.** The first check comes 200 ms after the caller's voice
   stops, and the next ones about every 300 ms. Each check scores, from the audio, how likely
   the caller is to have finished. The turn ends when the score reaches the bar of the agent's
   operating point for that moment of the pause. A pause of 2,500 ms ends the turn whatever
   the score.
2. **An operating point is a set of bars.** It asks for near certainty early in a pause, and
   for much less later. At the default point the bar is 0.99 until 1,100 ms into the pause and
   0.3 from then on, both slightly higher on the first pause of a turn. So a turn the model is
   sure about ends at the first check, and one it is not sure about waits for the later bar.
3. **Your budget picks a point.** Each model release ships operating points measured on
   held-out calls. `max_wait_ms` takes the one with the fewest cut-ins whose measured p90 wait
   is within your budget. Every budget between two points picks the same one: `1100` and
   `1399` behave the same.

The operating points of the current release, `chorus-asr` `v62-final` (2026-12-05):

| `max_wait_ms` | Operating point | Mid-turn pauses cut | Median wait | p90 wait | Dictation pauses cut | Slow counts cut |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| `500` to `1099` | 500 ms, the fastest | 12.37% | 500 ms | 500 ms | 11.36% | 9 of 9 |
| not set, or `1100` to `1399` | 1,100 ms, the default | 3.95% | 1,100 ms | 1,100 ms | 8.86% | 0 of 9 |
| `1400` to `1699` | 1,400 ms | 2.92% | 1,400 ms | 1,400 ms | 7.76% | 0 of 9 |
| `1700` to `1999` | 1,700 ms | 2.40% | 1,700 ms | 1,700 ms | 7.20% | 0 of 9 |
| `2000` and up | 2,000 ms | 1.93% | 1,700 ms | 2,000 ms | 6.37% | 0 of 9 |

Measured on held-out speakers of AppTek's dev set, with dictation pauses from held-out
SpokenWOZ calls.

- *Mid-turn pauses cut* is the share of pauses inside a turn that the point took for its end.
- *Wait* is how long a caller who had finished waited for the turn to end. Your LLM and TTS
  take their own time after that.
- *Dictation pauses* are a caller's pauses inside a number, an ID or a spelled name.
- *Slow counts* are nine counts read one number a second, cut when the turn ended before the
  last number.

On this set the median wait at the default point was 1,100 ms: at least half of the finished
turns were not clear enough to end at an earlier check. Read the wait columns as what callers
typically get, and the 200 ms first check as the best case.

- **Callers who dictate.** The fastest point cut every slow count. Keep the default, or a
  higher budget, when callers read out numbers or IDs, or spell names. A sync that picks the
  fastest point is saved, and its `warnings` say what the point does to them.
- **Too low.** A budget under the fastest point's p90 wait, 500 ms for this release, is
  refused when the agent is saved. The message names the minimum.
- **New releases.** The points belong to the model release, and a new one ships its own. A
  stored budget that no point of a new release fits falls back to the default point.

## Results

Stream's own measurements of the current release, `chorus-asr` `v62-final` (2026-12-05), from
its model card. They score the model's decisions on recorded audio. The scenarios under
[Try it](#try-it) test the whole agent.

### End of turn

| Benchmark | Result |
| --- | --- |
| Smart Turn, 23 languages (31,527 clips) | 94.60% accuracy, 0.9872 AUC |
| Smart Turn, English (7,820 clips) | 95.26% accuracy, 0.9883 AUC |
| Smart Turn, the 22 other languages (23,707 clips) | 94.39% accuracy, 0.9867 AUC |
| LiveKit `eot-bench`, English (`general`, 400 turns) | 0.9760 AUC. 7.66% false cut-offs at a 300 ms mean wait, 3.83% at 600 ms. 452 ms mean wait at 5% false cut-offs, 258 ms at 10% |
| LiveKit `eot-bench`, English (`general`), with noise at -50 dBFS | 0.9625 AUC. 11.77% false cut-offs at a 300 ms mean wait. 620 ms mean wait at 5% false cut-offs |
| `eot-bench`, German, Hindi, Japanese and Dutch (3,826) | 0.9698 AUC. 8.06% false cut-offs at a 300 ms mean wait, 3.39% at 600 ms. 445 ms mean wait at 5% false cut-offs |
| `eot-bench`, the same four languages, with noise at -50 dBFS (3,826) | 0.9554 AUC. 11.28% false cut-offs at a 300 ms mean wait, 4.49% at 600 ms. 560 ms mean wait at 5% false cut-offs |
| AppTek real calls, dev set (22,201 clips) | 0.9211 AUC, 27.75% false positive rate at 94.4% recall |
| CallHome, 8 kHz phone audio, 5 languages (2,486 clips) | 0.7447 ROC-AUC. 67.50% accuracy and 67.89% F1 at a 0.5 threshold |

Our `eot-bench` runs above take one score 0.2 s into each pause on audio alone. A *false cut-off* is a mid-turn pause taken
for the end of the turn, and the *mean wait* is the average delay before a finished turn ends.

Top 3 on LiveKit's `eot-bench` English set (`general`, 400 turns; lower is better):

| Model | Cut-offs @ 300 ms wait | Cut-offs @ 600 ms wait | Wait @ 5% cut-offs | Wait @ 10% cut-offs |
| --- | ---: | ---: | ---: | ---: |
| **Stream `chorus-asr` (`v62-final`)** | **7.66%** | **3.83%** | **452 ms** | 258 ms |
| LiveKit Turn Detector `v1.1` | 7.8% | 4.1% | 462 ms | **250 ms** |
| p99lab `turn-1` | 10.6% | 4.5% | 553 ms | 321 ms |

*Note:* `chorus-asr` is scored once at 0.2 s on audio alone (`general` only, not v1.1's newer
`short_turns`/`accented` sets); LiveKit `v1.1` and `p99lab turn-1` are from the published
[`livekit/eot-bench` report](https://github.com/livekit/eot-bench/blob/main/output/livekit__eot-bench-data__validation__min_silence_100ms/en/comparison/report.md#general)
(policy sweep, and `v1.1` also reads the agent's last message).

### Barge-in

| Benchmark | Result |
| --- | --- |
| TurnBench, interruptions (public Dev split, 38 conversations, default 0.50 threshold) | 93.95% recall, 3.32% false positive rate, 752 ms p50 latency |
| TurnBench, end of turn (same split and threshold) | 79.57% recall, 9.31% false positive rate, 714 ms p50 latency |
| TurnBench, barge-in events, streaming (7.6 hours: 349 interruptions, 3,784 negatives) | 0.9934 AUC. 98.57% recall and 1.98% false positive rate at p ≥ 0.5 |
| TurnBench, barge-in events, offline (4,133 events) | 0.9950 AUC. 98.28% recall and 1.66% false positive rate at p ≥ 0.5. 0.0% false stops on bleed (257), laughter (176) and noise (1,099) |
| Full-Duplex-Bench v1.5, `full_input` (200/298) | 100.0% interruption recall, 1.02% backchannel false positive rate, 12.0% background-speech false positive rate |
| Full-Duplex-Bench v1.5, `isolated` | 100.0% interruption recall, 0.00% backchannel false positive rate |
| Full-Duplex-Bench v1.0, pauses (137/137) | 91.24% hold accuracy, 8.76% cut-in, 0.9172 AUC |

Caveats from the model card:

- TurnBench is scored on its public Dev split, not on the private Test split.
- On Full-Duplex-Bench v1.5's `talking_to_other` set, the false positive rate at p ≥ 0.5 is
  92% (0.9680 AUC): the model takes speech meant for someone else for an interruption.

## Try it

- [examples/routers/chorus_asr_example](../examples/routers/chorus_asr_example/README.md) syncs
  an example agent to a router you run, joins a call, and prints a link to talk to it.
- [performance_benchmark/scenarios](../performance_benchmark/scenarios/README.md) holds 34
  scripted call scenarios (backchannels, dictation, echo, noisy rooms, barge-in, several
  languages) that run end to end against a live agent.
