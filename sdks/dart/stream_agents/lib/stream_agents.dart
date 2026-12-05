/// The client for Stream Agents.
///
/// Start from [StreamAgents]. `session.chat()` answers the Stream Chat channel a conversation
/// is kept in, [aiConversation] shows it with Stream Chat's AI components, and [VoiceSession]
/// joins the agent's call over Stream Video so the conversation can be spoken.
library;

export 'package:stream_agents_core/stream_agents_core.dart';
export 'src/chat/chat.dart';
export 'src/flutter/flutter.dart';
export 'src/rtc/rtc.dart';
export 'src/state/state.dart';
export 'src/ui/ui.dart';
