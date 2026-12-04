/// The pure-Dart client and state layer for Stream Agents.
///
/// Start from [StreamAgents]. The generated wire types are not exported: everything here is
/// hand-written, so the spec can change without breaking a caller.
library;

export 'src/agent_event.dart';
export 'src/agent_session.dart' hide CameraHandler, CameraPicture, Reconnection;
export 'src/audio_notes.dart';
export 'src/backend.dart' hide expireBackendToken, sdkVersion, streamClient, userAgent;
export 'src/conversation.dart';
export 'src/errors.dart' hide withoutCredentials;
export 'src/guests.dart' show GuestStore, MemoryGuestStore, guestStorageKey;
export 'src/live_value.dart' hide LiveValueController;
export 'src/models.dart';
export 'src/router.dart';
export 'src/scheduled_tasks.dart' show ScheduledTasks;
export 'src/sessions.dart' show Responses, Sessions;
export 'src/stream_agents.dart';
export 'src/tools.dart' hide runCall, toolFailure;
export 'src/turn_message.dart';
