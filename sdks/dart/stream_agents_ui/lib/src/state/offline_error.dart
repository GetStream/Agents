import 'dart:async';

import 'package:stream_agents_core/stream_agents_core.dart';

/// User-facing copy shown when an operation fails because the device is offline or cannot reach
/// the network.
const _offlineMessage = "You're offline. Check your internet connection and try again.";

/// Fallback user-facing copy shown when a failure has no safe display message.
const _fallbackMessage = "Couldn't connect to the agent.";

/// Substrings (lowercased) in exception messages that indicate an offline or unreachable network.
const _offlineHints = <String>[
  'unable to resolve host',
  'failed host lookup',
  'network is unreachable',
  'network is down',
  'connection refused',
  'connection reset',
  'connection aborted',
  'software caused connection abort',
  'socketexception',
  'no internet',
  'offline',
  'timed out',
  'could not get through',
  'failed to fetch',
  'no address associated with hostname',
  'broken pipe',
];

/// Returns whether [error] indicates that the device is offline or the network is unreachable.
///
/// Treats [TransportException], [SocketClosedException], and [TimeoutException] as offline
/// failures, inspects [TransportException.cause], and checks lowercased messages of non-router
/// errors for common network and socket failure phrases. A [RouterException] represents an HTTP
/// response received from the router and is never classified as offline.
bool isOfflineError(Object? error) {
  if (error == null) return false;
  if (error is RouterException) return false;
  if (error is TransportException) {
    return true;
  }
  if (error is SocketClosedException || error is TimeoutException) {
    return true;
  }
  final text = switch (error) {
    AgentsException(:final message) => '$message $error'.toLowerCase(),
    _ => '$error'.toLowerCase(),
  };
  for (final hint in _offlineHints) {
    if (text.contains(hint)) return true;
  }
  return false;
}

/// Formats [error] into concise, user-facing copy without exposing raw socket errors or stack
/// traces.
///
/// When [isOffline] is `true` or [isOfflineError] matches [error], returns a standard offline
/// message. For other [AgentsException] values, returns [AgentsException.message] when non-empty.
/// Otherwise falls back to a generic connection error message.
String userFacingErrorMessage(Object? error, {bool isOffline = false}) {
  if (isOffline || isOfflineError(error)) {
    return _offlineMessage;
  }
  if (error is AgentsException) {
    final trimmed = error.message.trim();
    if (trimmed.isNotEmpty) {
      return trimmed;
    }
  }
  return _fallbackMessage;
}
