/// Real-time voice and camera vision for Stream Agents over Stream Video.
///
/// Re-exports `package:stream_agents_ui/stream_agents_ui.dart` and adds [VoiceSession],
/// [VoiceController], `session.voice` ([AgentSessionVoice]), GLSL voice visualizers
/// ([VoiceGlow], [VoiceWave]), [VoiceTheme], and drop-in voice UI widgets
/// ([VoiceView], [VoiceIndicator], [VoiceControls], [VoiceCameraPreview], [VoiceCaptions],
/// [VoiceToolApprovalCard], and [VoiceBuilder]).
library;

export 'package:stream_agents_ui/stream_agents_ui.dart';
export 'src/rtc/rtc.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
