import 'dart:async';

import 'package:stream_agents/src/core/recovery.dart';
import 'package:test/test.dart';

void main() {
  group('Recovery', () {
    late Duration now;
    late Recovery recovery;

    setUp(() {
      now = Duration.zero;
      recovery = Recovery(elapsed: () => now);
    });

    test('a first reading of no network is not believed', () {
      expect(recovery.on(const NetworkLost(null)), Decision.none);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('the network going lets the socket go', () {
      recovery.on(const NetworkAvailable('wifi'));

      expect(recovery.on(const NetworkLost('wifi')), Decision.letGo);
    });

    test('no attempt is made while the network is gone', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));

      expect(recovery.mayTry(onCall: false), isFalse);
    });

    test('the network coming back wakes an attempt', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));

      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('cellular coming back after the device was offline waits for the network to settle', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);

      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.settle);
      expect(recovery.mayTry(onCall: false), isFalse);
    });

    test('wifi taking the place of cellular while it settles opens the socket at once', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);
      recovery.on(const NetworkAvailable('mobile', cellular: true));

      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('cellular that settled opens the socket', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);
      recovery.on(const NetworkAvailable('mobile', cellular: true));

      expect(recovery.on(const Settled()), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('cellular coming back on a call opens the socket at once', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);

      expect(
        recovery.on(const NetworkAvailable('mobile', cellular: true, onCall: true)),
        Decision.wake,
      );
    });

    test('cellular taking the place of wifi within a moment opens the socket at once', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(milliseconds: 300);

      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.wake);
    });

    test('cellular after a first reading of no network is not waited on', () {
      recovery.on(const NetworkLost(null));

      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.wake);
    });

    test('the device moving to another network lets the socket go', () {
      recovery.on(const NetworkAvailable('wifi'));

      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.letGo);
    });

    test('a first reading of a network is not a move to it', () {
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.none);
    });

    test('the network the device moved away from going lets nothing go', () {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkAvailable('mobile'));

      expect(recovery.on(const NetworkLost('wifi')), Decision.none);
    });

    test('an attempt held for the network is made as soon as it is back', () async {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      var tried = false;
      unawaited(
        recovery.untilMayTry(() => false, Completer<void>().future).then((_) => tried = true),
      );
      await Future<void>.delayed(Duration.zero);
      expect(tried, isFalse);

      recovery.on(const NetworkAvailable('wifi'));

      await Future<void>.delayed(Duration.zero);
      expect(tried, isTrue);
    });

    test('a wait between attempts is cut short when the network comes back', () async {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      final watch = Stopwatch()..start();
      final waiting = recovery.pause(const Duration(seconds: 30), Completer<void>().future);

      recovery.on(const NetworkAvailable('wifi'));

      await waiting;
      expect(watch.elapsed, lessThan(const Duration(seconds: 1)));
    });

    test('a wake from before a wait does not cut that wait short', () async {
      recovery
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'))
        ..on(const NetworkAvailable('wifi'));
      final watch = Stopwatch()..start();

      await recovery.pause(const Duration(milliseconds: 200), Completer<void>().future);

      expect(watch.elapsed, greaterThanOrEqualTo(const Duration(milliseconds: 200)));
    });

    test('a wait is cut short when the session lets go', () async {
      final released = Completer<void>();
      final watch = Stopwatch()..start();
      final waiting = recovery.pause(const Duration(seconds: 30), released.future);

      released.complete();

      await waiting;
      expect(watch.elapsed, lessThan(const Duration(seconds: 1)));
    });

    test('the app going to the background starts its grace period', () {
      expect(recovery.on(const Background()), Decision.timeGrace);
    });

    test('the grace period over in the background lets the socket go', () {
      recovery.on(const Background());

      final decision = recovery.on(const GraceOver());

      expect(recovery.letsGo(decision, onCall: false), isTrue);
    });

    test('a session on a call keeps its socket in the background', () {
      recovery.on(const Background());

      final decision = recovery.on(const GraceOver());

      expect(recovery.letsGo(decision, onCall: true), isFalse);
    });

    test('no attempt is made in the background', () {
      recovery.on(const Background());

      expect(recovery.mayTry(onCall: false), isFalse);
    });

    test('a session on a call may open its socket again in the background', () {
      recovery.on(const Background());

      expect(recovery.mayTry(onCall: true), isTrue);
    });

    test('a grace period over after the app came back lets nothing go', () {
      recovery
        ..on(const Background())
        ..on(const Foreground());

      expect(recovery.on(const GraceOver()), Decision.none);
    });

    test('a socket that opens in the background is kept during the grace period', () {
      recovery.on(const Background());

      expect(recovery.letsGoOnOpening(onCall: false), isFalse);
    });

    test('a socket that opens in the background once the grace period is over is let go', () {
      recovery
        ..on(const Background())
        ..on(const GraceOver());

      expect(recovery.letsGoOnOpening(onCall: false), isTrue);
    });

    test('the app coming back wakes an attempt held in the background', () {
      recovery.on(const Background());

      expect(recovery.on(const Foreground()), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('a session watched while the app does not show is in the background', () {
      expect(recovery.on(const Watching(appShown: false)), Decision.timeGrace);
      expect(recovery.isAway, isTrue);
    });

    test('a session watched while the app shows is not away', () {
      expect(recovery.on(const Watching(appShown: true)), Decision.none);
      expect(recovery.isAway, isFalse);
    });

    test('the app showing when it was never away wakes nothing', () {
      expect(recovery.on(const Foreground()), Decision.none);
    });
  });
}
