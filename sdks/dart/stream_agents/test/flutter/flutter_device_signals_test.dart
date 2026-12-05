import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/flutter/flutter.dart';
import 'package:stream_agents_core/internal.dart';

void main() {
  group('FlutterDeviceSignals', () {
    setUp(() {
      deviceSignals = NoopDeviceSignals.new;
    });

    tearDown(() {
      deviceSignals = NoopDeviceSignals.new;
    });

    test('registers AppAndNetwork idempotently without clobbering custom overrides', () {
      // Pure-Dart default is NoopDeviceSignals and safely ignores listen/cancel.
      final defaultSignals = deviceSignals();
      expect(defaultSignals, isA<NoopDeviceSignals>());
      final emitted = <DeviceSignal>[];
      defaultSignals.listen(emitted.add, onCall: () => false);
      defaultSignals.cancel();
      expect(emitted, isEmpty);

      // ensureFlutterDeviceSignals registers when default, is idempotent, and preserves overrides.
      ensureFlutterDeviceSignals();
      expect(deviceSignals, AppAndNetwork.new);
      expect(deviceSignals(), isA<AppAndNetwork>());
      ensureFlutterDeviceSignals();
      expect(deviceSignals, AppAndNetwork.new);

      deviceSignals = _FakeDeviceSignals.new;
      ensureFlutterDeviceSignals();
      expect(deviceSignals, _FakeDeviceSignals.new);
      expect(deviceSignals(), isA<_FakeDeviceSignals>());

      // initStreamAgentsFlutter registers when default and preserves custom overrides.
      deviceSignals = NoopDeviceSignals.new;
      initStreamAgentsFlutter();
      expect(deviceSignals, AppAndNetwork.new);
      deviceSignals = _FakeDeviceSignals.new;
      initStreamAgentsFlutter();
      expect(deviceSignals, _FakeDeviceSignals.new);

      // StreamAgentsFlutter.ensureInitialized registers when default and preserves overrides.
      deviceSignals = NoopDeviceSignals.new;
      StreamAgentsFlutter.ensureInitialized();
      expect(deviceSignals, AppAndNetwork.new);
      deviceSignals = _FakeDeviceSignals.new;
      StreamAgentsFlutter.ensureInitialized();
      expect(deviceSignals, _FakeDeviceSignals.new);
    });

    test('AppAndNetwork gracefully handles missing WidgetsBinding and early/repeated cancel', () {
      final earlyCancel = AppAndNetwork();
      expect(earlyCancel.cancel, returnsNormally);

      final signals = AppAndNetwork();
      final emitted = <DeviceSignal>[];
      signals.listen(emitted.add, onCall: () => false);
      signals.cancel();
      // Calling cancel a second time is safe.
      signals.cancel();

      expect(emitted, isEmpty);
    });
  });
}

final class _FakeDeviceSignals implements DeviceSignals {
  @override
  void listen(void Function(DeviceSignal signal) signal, {required bool Function() onCall}) {}

  @override
  void cancel() {}
}
