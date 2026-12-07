import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_ui/src/flutter/flutter.dart';

void main() {
  group('FileGuestStore', () {
    late Directory tempDir;

    setUp(() async {
      tempDir = await Directory.systemTemp.createTemp('file_guest_store_test_');
    });

    tearDown(() async {
      if (tempDir.existsSync()) {
        await tempDir.delete(recursive: true);
      }
    });

    String pathIn(String relative) => '${tempDir.path}${Platform.pathSeparator}$relative';

    test(
      'persists UTF-8 payloads atomically, clears, and handles missing/empty/corrupt files',
      () async {
        final nestedStore = FileGuestStore(pathIn('deep/nested/guest.json'));
        expect(nestedStore, isA<GuestStore>());

        const payload = '{"id":"g-1","token":"tok_αβγ_🚀","refresh_secret":"sec-1"}';
        await nestedStore.write(payload);
        expect(await nestedStore.read(), payload);

        // Overwriting an existing file replaces it atomically without leaving temp files behind.
        final overwriteDir = Directory(pathIn('atomic'))..createSync();
        final filePath = pathIn('atomic/guest.json');
        final store = FileGuestStore(filePath);

        await store.write('{"id":"g-1","token":"first"}');
        await store.write('{"id":"g-2","token":"second"}');

        expect(await store.read(), '{"id":"g-2","token":"second"}');
        expect(overwriteDir.listSync().map((e) => e.path).toList(), [filePath]);

        // Clearing deletes the file so subsequent reads return null.
        expect(File(filePath).existsSync(), isTrue);
        await store.clear();
        expect(File(filePath).existsSync(), isFalse);
        expect(await store.read(), isNull);

        // Missing files, missing parent directories, and empty/corrupt contents.
        final missingFile = FileGuestStore(pathIn('missing.json'));
        final missingDir = FileGuestStore(pathIn('no/such/dir/guest.json'));
        expect(await missingFile.read(), isNull);
        expect(await missingDir.read(), isNull);
        await expectLater(missingFile.clear(), completes);
        await expectLater(missingDir.clear(), completes);

        final recoveryPath = pathIn('recovery.json');
        final recoveryStore = FileGuestStore(recoveryPath);
        await File(recoveryPath).writeAsString('');
        expect(await recoveryStore.read(), '');

        await File(recoveryPath).writeAsString('not-valid-json{{{');
        expect(await recoveryStore.read(), 'not-valid-json{{{');

        await recoveryStore.clear();
        expect(await recoveryStore.read(), isNull);
      },
    );
  });

  group('FlutterDeviceSignals', () {
    setUp(() => deviceSignals = NoopDeviceSignals.new);
    tearDown(() => deviceSignals = NoopDeviceSignals.new);

    test(
      'registers AppAndNetwork idempotently without clobbering overrides and cancels safely',
      () {
        final defaultSignals = deviceSignals();
        expect(defaultSignals, isA<NoopDeviceSignals>());
        final emitted = <DeviceSignal>[];
        defaultSignals.listen(emitted.add, onCall: () => false);
        defaultSignals.cancel();
        expect(emitted, isEmpty);

        for (final register in [
          ensureFlutterDeviceSignals,
          initStreamAgentsFlutter,
          StreamAgentsFlutter.ensureInitialized,
        ]) {
          deviceSignals = NoopDeviceSignals.new;
          register();
          expect(deviceSignals, AppAndNetwork.new);
          expect(deviceSignals(), isA<AppAndNetwork>());
          register();
          expect(deviceSignals, AppAndNetwork.new);

          deviceSignals = _FakeDeviceSignals.new;
          register();
          expect(deviceSignals, _FakeDeviceSignals.new);
          expect(deviceSignals(), isA<_FakeDeviceSignals>());
        }

        // AppAndNetwork gracefully handles missing WidgetsBinding and early/repeated cancel.
        expect(AppAndNetwork().cancel, returnsNormally);
        final signals = AppAndNetwork();
        signals.listen(emitted.add, onCall: () => false);
        signals.cancel();
        signals.cancel();
        expect(emitted, isEmpty);
      },
    );
  });
}

final class _FakeDeviceSignals implements DeviceSignals {
  @override
  void listen(void Function(DeviceSignal signal) signal, {required bool Function() onCall}) {}

  @override
  void cancel() {}
}
