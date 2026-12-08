/// Internal APIs shared between `stream_agents_ui` and sibling packages such as
/// `stream_agents_voice`.
///
/// Not part of the public API; may change without notice between releases.
// ignore_for_file: invalid_export_of_internal_element
library;

export 'src/state/agent_session_controller.dart' show AgentSessionControllerInternal;
export 'src/ui/session_error_state.dart' show AIStatusBanner;
