/// Real-time voice and camera vision for Stream Agents over Stream Video.
///
/// Re-exports `package:stream_agents_ui/stream_agents_ui.dart` and adds [VoiceSession],
/// [AIVoiceController], `session.voice` ([AISessionVoice]), GLSL voice visualizers
/// ([AIVoiceGlowView], [AIVoiceWaveView]), [AIVoiceTheme], and drop-in voice UI widgets
/// ([AIVoiceView], [AIVoiceIndicator], [AIVoiceControls], [AICameraPreview], [AICaptionView],
/// [AIVoiceApprovalBanner], and [AIVoiceBuilder]).
library;

export 'package:stream_agents_ui/stream_agents_ui.dart';
export 'src/rtc/rtc.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
