/// Real-time voice and camera vision for Stream Agents over Stream Video.
///
/// Re-exports `package:stream_agents/stream_agents.dart` and adds [VoiceSession],
/// [AIVoiceController], `session.voice` ([AISessionVoice]), and drop-in voice UI widgets such as
/// [AgentVoiceView], [AgentVoiceIndicator], [AgentVoiceControls], [AgentCameraPreview],
/// [AgentCaptionView], and [AgentVoiceApprovalBanner].
library;

export 'package:stream_agents/stream_agents.dart';
export 'src/rtc/rtc.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
