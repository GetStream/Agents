The router now exposes a standardized realtime STS transcription contract on both `/v1/sts/stream` and `/v1/agents/sessions/{id}/events`, and Go and JavaScript are updated.

What the router, Go SDK, and JavaScript SDK do now:

- **`/v1/sts/stream` (`streamws.go`, `sts.TranscriptAssembler`)**: Every STS model (OpenAI GPT-Live, OpenAI Realtime, xAI Grok Voice, Alibaba Qwen Omni/Audio, and Google Gemini Live) emits standardized `speech_started`/`speech_stopped` (with `segment_id` and optional `audio_start_ms`/`audio_end_ms`), `input_transcript` and `output_transcript` (with `segment_id`, monotonic `revision`, `mode`, `text`, assembled `snapshot`, `provider_finality`, `group_closed`, `capture_status`, and optional `event_id`, `generation`, `start_ms`, `end_ms`), plus `response_complete` carrying assembled `text` and `cost_micros`. Go's `stream.Turn.Transcript()` decodes these frames and `Conversation` adds `SetTools` and `SendFrame`.
- **`/v1/agents/sessions/{id}/events` (`native.go`, `sessionws.go`)**: Native STS sessions now emit `speech_started` and `speech_stopped` with stable `line_id`s, emit `hearing` and `heard` with matching `line_id` plus optional `revision`, `provider_finality`, and `capture_status`, link `responding` via `in_reply_to`, and tag replacement output updates with `replace: true` on `response_delta`.
- **JavaScript (`sdks/js`)**: Done. `SessionFold` anchors participant turns on `speech_started`, folds `hearing` revisions into `session.state.turns` (`interim: true`, monotonic `revision`), updates anchored turns in place when async `heard` arrives (or inserts ahead of the matching `in_reply_to` agent turn), replaces agent text on `response_delta.replace`, and retracts interim turns on `decision` `ignore`. `VoiceSession.start` and `VoiceSession.attach` enable `interim: true` by default; `TurnMessages` includes `turn_id` on incognito replies; `@stream-io/stream-agents/react` exports `useTranscript`.
- **Go (`sdks/go`)**: Done. `stream.Config` adds `STS` and `Interim`; `stream.Event` parses `LineID`, `InReplyTo`, `Replace`, `Revision`, `ProviderFinality`, and `CaptureStatus`; `stream.Turn.Transcript()` decodes `/v1/sts/stream` transcripts.

Other SDKs need to update:

- **Swift (`sdks/swift`)**: Add `interim=true` option to `AgentSession` (currently hardcoded `decisions=false`), fold `speech_started`, `hearing` (`interim: true`), `in_reply_to`, and `response_delta.replace` in `Conversation.swift` instead of discarding `hearing.text` and blindly appending async `heard` after agent replies.
- **Kotlin (`sdks/kotlin`)**: Same in `AgentSession.kt` and `Conversation.kt`.
- **Dart (`sdks/dart`)**: Same in `agent_session.dart` and `conversation.dart` (also add `speaking`, `speech_started`, and `speech_stopped` to `AgentEventKind`).
- **Python (`plugins/stream`, `sdks/python`)**:
  - `plugins/stream/sts.py`: preserve `_current_participant` across `interrupt()` so post-barge-in `input_transcript` events are not dropped, and forward `segment_id`/`revision`/`snapshot`/`provider_finality`/`group_closed`/`capture_status`.
  - `plugins/stream/router.py`: fix `Router.resolve()` for `Modality.STS` (currently falls through to `self.llm.realtime(...)`).
  - `plugins/stream/accelerated.py`: add `sts` and `interim` options and handle `hearing`/`speech_started`/`speech_stopped`/`interrupted`.
  - `sdks/python`: emit `UserTranscriptEvent`/`LLMResponseFinalEvent` in `RealtimeInferenceFlow` and persist flushed transcripts on `interrupt()`.
- **.NET, Ruby, Rust, PHP (`sdks/{dotnet,ruby,rust,php}`)**: Expose typed `/v1/sts/stream` transcript fields (`segment_id`, `revision`, `snapshot`, `provider_finality`, `group_closed`, `capture_status`) and `interim=true` + `line_id`/`in_reply_to`/`replace` on session watch streams.
