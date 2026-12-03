import 'dart:async';

import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'recovery.dart';

/// How long a socket is kept once the app is in the background, so a reply in flight or a tool
/// running can finish.
const _backgroundGrace = Duration(seconds: 10);

/// How long a socket waits, once the network came back on cellular after the device was
/// offline, for Wi-Fi to take its place: on phones that hold both, Wi-Fi follows cellular a few
/// seconds later.
const _networkSettle = Duration(seconds: 5);

/// What the device says of its network and of the app, handed on as [DeviceSignal]s.
abstract interface class DeviceSignals {
  /// Starts handing on what the device says to [signal]: first what it is doing now, then each
  /// change. [onCall] says whether the session is on a call now.
  void listen(void Function(DeviceSignal signal) signal, {required bool Function() onCall});

  /// Stops handing anything on.
  void cancel();
}

/// Where a session's watch gets what the device says: the app's lifecycle and the device's
/// network, through Flutter.
@internal
DeviceSignals Function() deviceSignals = AppAndNetwork.new;

/// Watches the device for one session: hands [recovery] what the device says, and acts on what
/// it decides, letting the socket go through [lost] and timing the waits it asks for.
final class DeviceWatch {
  DeviceWatch(this.recovery, {required this.onCall, required this.lost})
    : _signals = deviceSignals();

  final Recovery recovery;
  final bool Function() onCall;
  final void Function(String reason) lost;
  final DeviceSignals _signals;
  Timer? _grace;
  Timer? _settling;
  bool _stopped = false;

  /// Starts watching. Once only, and never after [stop].
  void start() {
    if (_stopped) return;
    _signals.listen(_on, onCall: onCall);
  }

  /// Stops watching, and every wait it was timing.
  void stop() {
    if (_stopped) return;
    _stopped = true;
    _signals.cancel();
    _grace?.cancel();
    _settling?.cancel();
  }

  void _on(DeviceSignal signal) {
    if (_stopped) return;
    final decision = recovery.on(signal);
    switch (decision) {
      case Decision.timeGrace:
        _grace?.cancel();
        _grace = Timer(_backgroundGrace, () => _on(const GraceOver()));
      case Decision.settle:
        _settling?.cancel();
        _settling = Timer(_networkSettle, () => _on(const Settled()));
      case _ when recovery.letsGo(decision, onCall: onCall()):
        lost(switch (signal) {
          GraceOver() => 'the app has been in the background for ${_backgroundGrace.inSeconds}s',
          NetworkLost() => 'the network went away',
          _ => 'the device moved to another network',
        });
      default:
        break;
    }
  }
}

/// What Flutter says of the app's lifecycle, and connectivity_plus of the network.
///
/// On a phone, the app is in the background while it is hidden or paused, and back once it is
/// inactive or resumed again; a browser tab or a desktop window is never taken for away. A network is told apart by the kinds of connection the device has, so moving
/// from Wi-Fi to cellular reads as another network. A device or a test with no binding, or no
/// connectivity plugin, says nothing of what it lacks, and the socket is then found dropped by
/// the router's healthchecks alone.
final class AppAndNetwork implements DeviceSignals {
  AppLifecycleListener? _app;
  StreamSubscription<List<ConnectivityResult>>? _network;
  bool _cancelled = false;

  /// The network last said to be there, to name the one that goes.
  Object? _current;

  @override
  void listen(void Function(DeviceSignal signal) signal, {required bool Function() onCall}) {
    final binding = _binding();
    // No app to watch, such as in a background isolate or a test of core: nothing is said.
    if (binding == null) return;
    // A hidden browser tab or desktop window keeps running and reading its socket, so only a
    // phone's app going away lets it go.
    if (!_suspends) return _watchNetwork(signal, onCall: onCall);
    var shown = _isShown(binding.lifecycleState);
    signal(Watching(appShown: shown));
    _app = AppLifecycleListener(
      binding: binding,
      onStateChange: (state) {
        final now = _isShown(state);
        if (now == shown) return;
        shown = now;
        signal(now ? const Foreground() : const Background());
      },
    );
    _watchNetwork(signal, onCall: onCall);
  }

  void _watchNetwork(void Function(DeviceSignal signal) signal, {required bool Function() onCall}) {
    void network(List<ConnectivityResult> kinds) {
      if (_cancelled) return;
      if (kinds.isEmpty || kinds.contains(ConnectivityResult.none)) {
        final went = _current;
        _current = null;
        return signal(NetworkLost(went));
      }
      final current = _current = (kinds.map((kind) => kind.name).toList()..sort()).join('+');
      final cellular =
          kinds.contains(ConnectivityResult.mobile) &&
          !kinds.contains(ConnectivityResult.wifi) &&
          !kinds.contains(ConnectivityResult.ethernet);
      signal(NetworkAvailable(current, cellular: cellular, onCall: onCall()));
    }

    // Changes are listened to only once the plugin has answered: where it is missing, as in a
    // widget test, listening reports the missing plugin as an error of the app.
    final connectivity = Connectivity();
    connectivity.checkConnectivity().then((kinds) {
      if (_cancelled) return;
      network(kinds);
      _network = connectivity.onConnectivityChanged.listen(network, onError: (Object _) {});
    }, onError: (Object _) {});
  }

  @override
  void cancel() {
    _cancelled = true;
    _app?.dispose();
    _app = null;
    unawaited(_network?.cancel());
    _network = null;
  }

  /// The app's binding, or null when nothing started one. Flutter offers no way to ask, only a
  /// getter that throws: a [FlutterError] in a debug build and a [TypeError], its null check,
  /// in a release one.
  static WidgetsBinding? _binding() {
    try {
      return WidgetsBinding.instance;
    } on FlutterError {
      return null;
    } on TypeError {
      return null;
    }
  }

  /// Whether the OS suspends the app once it is away: a phone's, and not a browser's or a
  /// desktop's.
  static bool get _suspends =>
      !kIsWeb &&
      (defaultTargetPlatform == TargetPlatform.android ||
          defaultTargetPlatform == TargetPlatform.iOS);

  /// Whether the app shows in [state]. Before Flutter has said, it is taken as showing.
  static bool _isShown(AppLifecycleState? state) => switch (state) {
    null || AppLifecycleState.resumed || AppLifecycleState.inactive => true,
    AppLifecycleState.hidden || AppLifecycleState.paused || AppLifecycleState.detached => false,
  };
}
