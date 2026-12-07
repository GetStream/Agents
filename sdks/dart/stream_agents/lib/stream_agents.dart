/// The Flutter SDK for Stream Agents.
///
/// Start from [StreamAgents] and [AISessionController], render conversations with [AgentChatView]
/// or [AgentSessionBuilder], and persist history in Stream Chat via `session.chat()` and
/// [aiConversation]. For real-time voice and camera calls over Stream Video, add
/// `stream_agents_voice`.
library;

export 'package:stream_agents_core/stream_agents_core.dart';
export 'src/chat/chat.dart';
export 'src/flutter/flutter.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
