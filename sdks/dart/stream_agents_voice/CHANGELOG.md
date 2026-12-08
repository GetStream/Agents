## 0.8.0

Initial extraction of real-time voice and camera vision from `stream_agents_ui` into a dedicated
package so text-only Flutter apps carry zero WebRTC / Stream Video dependencies.

✅ Added

- Re-exports `package:stream_agents_ui/stream_agents_ui.dart` (single dependency and import for
  voice or chat + voice apps).
- `AgentSessionVoice` extension adding `session.voice` on `AgentSessionController` for lazy,
  lifecycle-bound chat-to-voice handoff.
- `VoiceController` (`.standalone`, `.preview`), `VoiceSession`, `VideoClients`
  (`agents.useVideo`), `CameraFacing`, `VoicePresence`, `VoiceCaption`, `VoiceCaptionTracker`,
  `VoiceSpeaker`, `VoiceSpeakerTracker`, and `describeAgentWork`.
- Self-contained voice UI widgets, theming, and GLSL visualizers: `VoiceTheme`,
  `StreamAgentsVoiceThemeData`, `VoiceView`, `VoiceIndicator`, `VoiceControls`,
  `VoiceBuilder`, `VoiceSnapshot`, `VoiceGlow`, `VoiceWave`, `VoiceCameraPreview`,
  `VoiceCaptions`, and `VoiceToolApprovalCard`.
