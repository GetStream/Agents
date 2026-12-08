/// The Flutter chat and UI SDK for Stream Agents.
///
/// Start from [StreamAgents] and [AISessionController], render conversations with [AIChatView],
/// [AIConversationView], [ChatComposer], or [AISessionBuilder], and persist history in Stream
/// Chat via `session.chat()`. For real-time voice and camera calls over Stream Video, add
/// `stream_agents_voice`.
library;

export 'package:stream_agents_core/stream_agents_core.dart';
export 'src/chat/chat.dart' hide AIChannelSync;
export 'src/flutter/flutter.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
