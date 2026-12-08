import 'dart:async';

import 'package:meta/meta.dart';

/// How long the device may be without a network and still be moving from one to another rather
/// than offline. A Wi-Fi to cellular handover says Wi-Fi went before cellular is there, a few
/// hundred milliseconds apart; airplane mode going off, or a real outage, leaves the device with
/// none for seconds. Back on cellular within this, the socket is opened again at once.
@visibleForTesting
Duration handoverWindow = const Duration(seconds: 1);

/// Something the device said, for [Recovery.on].
@immutable
sealed class DeviceSignal {
  const DeviceSignal();
}

/// [network] is the network the device is on, the first reading of one included: anything that
/// tells one network from another. [cellular] when it is a mobile network, which Wi-Fi often
/// follows. [onCall] when the session is on a call, which cannot wait for Wi-Fi without the
/// agent's socket.
final class NetworkAvailable extends DeviceSignal {
  /// Reports that [network] is available, optionally over [cellular] or while [onCall].
  const NetworkAvailable(this.network, {this.cellular = false, this.onCall = false});

  /// An opaque token identifying the active network interface or transport set.
  final Object network;

  /// Whether the active network is cellular-only.
  final bool cellular;

  /// Whether the session is currently on a voice call.
  final bool onCall;
}

/// The network [network] went, and no other took its place.
final class NetworkLost extends DeviceSignal {
  /// Reports that [network] was lost and the device is offline.
  const NetworkLost(this.network);

  /// The network token that was lost, or null if unknown.
  final Object? network;
}

/// The app went to the background: none of it shows.
final class Background extends DeviceSignal {
  /// Reports that the application moved to the background.
  const Background();
}

/// What the app was doing when the watch began: [appShown] when it shows. One that does not,
/// such as a process woken by a push, is in the background, though it never went there while
/// watched.
final class Watching extends DeviceSignal {
  /// Reports the initial visibility state of the application when watching started.
  const Watching({required this.appShown});

  /// Whether the application was visible in the foreground when watching began.
  final bool appShown;
}

/// The app's grace period in the background, from its last [Background], is over.
final class GraceOver extends DeviceSignal {
  /// Reports that the background grace timer has elapsed.
  const GraceOver();
}

/// The app came back to the foreground.
final class Foreground extends DeviceSignal {
  /// Reports that the application returned to the foreground.
  const Foreground();
}

/// The wait for the network to settle, from a [Decision.settle], is over.
final class Settled extends DeviceSignal {
  /// Reports that the cellular-to-Wi-Fi settle window has elapsed.
  const Settled();
}

/// What the session does about a [DeviceSignal].
enum Decision {
  /// Nothing.
  none,

  /// Lets the socket go as lost, rather than read on a connection nothing will come over: the
  /// network went, or the device moved to another one.
  letGo,

  /// Lets the socket go, unless the session is on a call, as the app is in the background.
  letGoInBackground,

  /// Cuts a wait to open the socket again short: one could get through now.
  wake,

  /// Starts the app's grace period in the background, over in a [GraceOver].
  timeGrace,

  /// Waits for the network to settle, over in a [Settled], before the socket is opened again:
  /// cellular coming back after the device was offline is often followed seconds later by
  /// Wi-Fi.
  settle,
}

/// Whether a session's socket can carry anything, decided from what the device says of its
/// network and of the app: what lets the socket go, holds an attempt to open it again until one
/// could get through, and cuts a wait between two attempts short.
///
/// The app going to the background keeps the socket for a grace period, so a reply in flight or
/// a tool running can finish, then lets it go, so the router hears it go rather than timing out
/// a socket a suspended app cannot read. A session on a call keeps it: the call keeps the app
/// running, and the agent still calls its tools.
///
/// Only the decisions are here, so they need no device to be checked: a watch of the device
/// hands it the signals and acts on what it decides. [elapsed] is the time on a clock that only
/// goes forward, which says how long the network has been gone.
final class Recovery {
  /// Creates a recovery state machine using [elapsed] as its monotonic clock.
  Recovery({Duration Function()? elapsed}) : _elapsed = elapsed ?? _started();

  /// A clock started now.
  static Duration Function() _started() {
    final watch = Stopwatch()..start();
    return () => watch.elapsed;
  }

  final Duration Function() _elapsed;

  /// What the device last said of the network: null before it said anything.
  bool? _network;

  /// The network the device last said it is on, while it is.
  Object? _current;

  /// When the network went, by [_elapsed], while it is gone.
  Duration? _lostAt;

  /// Whether the network came back on cellular and the socket waits to see if another takes its
  /// place, so that it is opened once, on that one, rather than on both. Offline until then.
  bool _settling = false;

  /// Whether the network is gone: the reading changed from there to gone, and has not changed
  /// back. A first reading of none is not believed, and neither is not knowing yet: a reading
  /// stuck there would stop every attempt to open the socket again.
  bool get isOffline => _isOffline;
  bool _isOffline = false;

  /// Whether the app is in the background: from when it went until it is back.
  bool get isAway => _isAway;
  bool _isAway = false;

  /// Whether the app's grace period in the background is still running.
  bool get hasTime => _hasTime;
  bool _hasTime = false;

  /// Completed at the next wake, so a wait started before one is cut short by it and one
  /// started after is not.
  Completer<void> _woken = Completer<void>();

  /// Takes in what the device said, and says what to do about it.
  Decision on(DeviceSignal signal) {
    final was = _network;
    switch (signal) {
      case NetworkLost(:final network):
        // One the device moved away from, going after another took its place.
        if (was == true && network != _current) return Decision.none;
        _network = false;
        _current = null;
        _settling = false;
        if (was != true) return Decision.none;
        _lostAt = _elapsed();
        _isOffline = true;
        return Decision.letGo;
      case NetworkAvailable(:final network, :final cellular, :final onCall):
        final before = _current;
        final lostAt = _lostAt;
        final offlineFor = lostAt == null ? null : _elapsed() - lostAt;
        _network = true;
        _current = network;
        _lostAt = null;
        // Another took the place of cellular while the socket waited, which was never opened on
        // that one: it is opened now, on this.
        if (_settling) {
          return network == before ? Decision.none : _settle();
        }
        // Back on cellular after the socket was let go for the network going: opened on it now,
        // the socket would be let go and opened again if Wi-Fi took its place a few seconds
        // later. Not after a first reading of none, which let nothing go; nor within a moment of
        // the loss, a handover; nor on a call, where seconds without the agent's socket are
        // heard.
        if (was == false &&
            cellular &&
            !onCall &&
            offlineFor != null &&
            offlineFor >= handoverWindow) {
          _settling = true;
          return Decision.settle;
        }
        _isOffline = false;
        return switch (was) {
          // The device moved to another network, often with no word of the old one going: a
          // socket on that one may never hear it went, so it is let go and opened again at once,
          // on this one.
          true => network == before ? Decision.none : Decision.letGo,
          false => _wake(),
          null => Decision.none,
        };
      case Settled():
        return _settling ? _settle() : Decision.none;
      case Background():
        return _away();
      case Watching(:final appShown):
        return appShown ? Decision.none : _away();
      case GraceOver():
        // Late, after the app came back, or after it went again and started another.
        if (!_isAway || !_hasTime) return Decision.none;
        _hasTime = false;
        return Decision.letGoInBackground;
      case Foreground():
        final away = _isAway;
        _isAway = false;
        _hasTime = false;
        return away ? _wake() : Decision.none;
    }
  }

  /// Ends the wait for the network to settle: the socket may be opened again, at once.
  Decision _settle() {
    _settling = false;
    _isOffline = false;
    return _wake();
  }

  Decision _away() {
    _isAway = true;
    _hasTime = true;
    return Decision.timeGrace;
  }

  Decision _wake() {
    final woken = _woken;
    _woken = Completer<void>();
    woken.complete();
    return Decision.wake;
  }

  /// Whether [decision] lets the socket go, for a session that is [onCall] or not.
  bool letsGo(Decision decision, {required bool onCall}) =>
      decision == Decision.letGo || (decision == Decision.letGoInBackground && !onCall);

  /// Whether a socket that just opened is let go of at once: the app went to the background
  /// while it was opening, and its grace period is over, so nothing would read it.
  bool letsGoOnOpening({required bool onCall}) => _isAway && !_hasTime && !onCall;

  /// Whether an attempt to open the socket again could get through: not with the network gone,
  /// nor in the background, unless a call keeps the app running.
  bool mayTry({required bool onCall}) => !_isOffline && (!_isAway || onCall);

  /// Waits [wait], or until woken or [cancelled] completes.
  Future<void> pause(Duration wait, Future<void> cancelled) async {
    if (wait <= Duration.zero) return;
    final done = Completer<void>();
    final timer = Timer(wait, () => done.isCompleted ? null : done.complete());
    void finish(void _) => done.isCompleted ? null : done.complete();
    _woken.future.then(finish).ignore();
    cancelled.then(finish).ignore();
    await done.future;
    timer.cancel();
  }

  /// Waits until an attempt could get through, which is at once when one could already, or
  /// until [cancelled] completes.
  Future<void> untilMayTry(bool Function() onCall, Future<void> cancelled) async {
    var over = false;
    cancelled.then((_) => over = true).ignore();
    while (!over && !mayTry(onCall: onCall())) {
      await Future.any([_woken.future, cancelled]);
    }
  }
}
