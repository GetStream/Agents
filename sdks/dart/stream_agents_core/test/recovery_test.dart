import 'dart:async';

import 'package:stream_agents_core/src/recovery.dart';
import 'package:test/test.dart';

void main() {
  group('Recovery', () {
    late Duration now;

    Recovery fresh() {
      now = Duration.zero;
      return Recovery(elapsed: () => now);
    }

    test('initial, offline, and network-switch transitions', () {
      // A first reading of no network is not believed.
      var recovery = fresh();
      expect(recovery.on(const NetworkLost(null)), Decision.none);
      expect(recovery.mayTry(onCall: false), isTrue);
      expect(recovery.isOffline, isFalse);

      // A first reading of a network is not a move to it, and repeating it does nothing.
      recovery = fresh();
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.none);
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.none);

      // Losing the active network lets the socket go and blocks attempts until it returns.
      expect(recovery.on(const NetworkLost('wifi')), Decision.letGo);
      expect(recovery.isOffline, isTrue);
      expect(recovery.mayTry(onCall: false), isFalse);

      // Network returning wakes attempts again.
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.isOffline, isFalse);
      expect(recovery.mayTry(onCall: false), isTrue);

      // Moving directly to another network lets the old socket go; losing the old one afterwards
      // lets nothing go.
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.letGo);
      expect(recovery.on(const NetworkLost('wifi')), Decision.none);
    });

    test('cellular settle rules across outages, handovers, calls, and wifi preemption', () {
      // Cellular after an outage waits to settle, and wakes once settled.
      var recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.settle);
      expect(recovery.mayTry(onCall: false), isFalse);
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.none);
      expect(recovery.on(const Settled()), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
      expect(recovery.on(const Settled()), Decision.none);

      // Wi-Fi taking the place of cellular while it settles wakes immediately.
      recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.settle);
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);

      // Cellular coming back while on a call wakes immediately.
      recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(seconds: 2);
      expect(
        recovery.on(const NetworkAvailable('mobile', cellular: true, onCall: true)),
        Decision.wake,
      );

      // Cellular replacing Wi-Fi within the handover moment wakes immediately.
      recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'));
      now += const Duration(milliseconds: 300);
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.wake);

      // Cellular after an initial reading of no network is not waited on.
      recovery = fresh()..on(const NetworkLost(null));
      expect(recovery.on(const NetworkAvailable('mobile', cellular: true)), Decision.wake);
    });

    test('app foreground, background, and grace period transitions', () {
      // Watching while shown and foregrounding when never away do nothing.
      var recovery = fresh();
      expect(recovery.on(const Watching(appShown: true)), Decision.none);
      expect(recovery.isAway, isFalse);
      expect(recovery.on(const Foreground()), Decision.none);

      // Watching while hidden starts in the background with a grace period.
      recovery = fresh();
      expect(recovery.on(const Watching(appShown: false)), Decision.timeGrace);
      expect(recovery.isAway, isTrue);
      expect(recovery.hasTime, isTrue);

      // Background starts grace: no retries unless on call, newly opened sockets kept during grace.
      recovery = fresh();
      expect(recovery.on(const Background()), Decision.timeGrace);
      expect(recovery.mayTry(onCall: false), isFalse);
      expect(recovery.mayTry(onCall: true), isTrue);
      expect(recovery.letsGoOnOpening(onCall: false), isFalse);

      // Grace over lets non-call sockets go (including ones just opening), but keeps calls.
      final graceDecision = recovery.on(const GraceOver());
      expect(recovery.letsGo(graceDecision, onCall: false), isTrue);
      expect(recovery.letsGo(graceDecision, onCall: true), isFalse);
      expect(recovery.letsGoOnOpening(onCall: false), isTrue);
      expect(recovery.letsGoOnOpening(onCall: true), isFalse);

      // Returning to foreground wakes attempts held in the background.
      expect(recovery.on(const Foreground()), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);

      // Returning to foreground before grace expires makes a late GraceOver a no-op.
      recovery = fresh()
        ..on(const Background())
        ..on(const Foreground());
      expect(recovery.on(const GraceOver()), Decision.none);
    });

    test('combined network and lifecycle interactions', () {
      // Losing network in the background lets go even for calls, and foregrounding while still
      // offline does not permit attempts until the network returns.
      var recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const Background());
      final lost = recovery.on(const NetworkLost('wifi'));
      expect(lost, Decision.letGo);
      expect(recovery.letsGo(lost, onCall: true), isTrue);
      expect(recovery.mayTry(onCall: true), isFalse);

      expect(recovery.on(const Foreground()), Decision.wake);
      expect(recovery.isAway, isFalse);
      expect(recovery.mayTry(onCall: false), isFalse);

      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);

      // Network returning while still in the background allows calls but keeps non-calls held
      // until foreground.
      recovery = fresh()
        ..on(const NetworkAvailable('wifi'))
        ..on(const NetworkLost('wifi'))
        ..on(const Background());
      expect(recovery.on(const NetworkAvailable('wifi')), Decision.wake);
      expect(recovery.isOffline, isFalse);
      expect(recovery.mayTry(onCall: false), isFalse);
      expect(recovery.mayTry(onCall: true), isTrue);
      expect(recovery.on(const Foreground()), Decision.wake);
      expect(recovery.mayTry(onCall: false), isTrue);
    });

    test('pause and untilMayTry wake-up and cancellation mechanics', () async {
      // untilMayTry holds while offline and resumes as soon as the network returns.
      final recovery = fresh()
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

      // untilMayTry also exits promptly when cancelled.
      recovery.on(const NetworkLost('wifi'));
      final cancelTry = Completer<void>();
      final heldTry = recovery.untilMayTry(() => false, cancelTry.future);
      cancelTry.complete();
      await heldTry;

      // pause is cut short when the network wakes it.
      final wakeWatch = Stopwatch()..start();
      final waitingWake = recovery.pause(const Duration(seconds: 30), Completer<void>().future);
      recovery.on(const NetworkAvailable('wifi'));
      await waitingWake;
      expect(wakeWatch.elapsed, lessThan(const Duration(seconds: 1)));

      // A wake from before pause does not cut that wait short.
      final fullWatch = Stopwatch()..start();
      await recovery.pause(const Duration(milliseconds: 200), Completer<void>().future);
      expect(fullWatch.elapsed, greaterThanOrEqualTo(const Duration(milliseconds: 200)));

      // pause is cut short when the session lets go (cancelled future completes), and zero returns
      // immediately.
      final released = Completer<void>();
      final cancelWatch = Stopwatch()..start();
      final waitingCancel = recovery.pause(const Duration(seconds: 30), released.future);
      released.complete();
      await waitingCancel;
      expect(cancelWatch.elapsed, lessThan(const Duration(seconds: 1)));

      await recovery.pause(Duration.zero, Completer<void>().future);
    });
  });
}
