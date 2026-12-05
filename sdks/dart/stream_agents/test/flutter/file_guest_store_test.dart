import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/flutter/flutter.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

void main() {
  group('FileGuestStore', () {
    late Directory tempDir;

    setUp(() async {
      tempDir = await Directory.systemTemp.createTemp('file_guest_store_test_');
    });

    tearDown(() async {
      if (await tempDir.exists()) {
        await tempDir.delete(recursive: true);
      }
    });

    String pathIn(String relative) => '${tempDir.path}${Platform.pathSeparator}$relative';

    test(
      'persists UTF-8 payloads, creates nested dirs, overwrites atomically, and clears',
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
        final entries = overwriteDir.listSync().map((e) => e.path).toList();
        expect(entries, [filePath]);

        // Clearing deletes the file so subsequent reads return null.
        expect(await File(filePath).exists(), isTrue);
        await store.clear();
        expect(await File(filePath).exists(), isFalse);
        expect(await store.read(), isNull);
      },
    );

    test('handles missing files, missing parent directories, and empty/corrupt files', () async {
      final missingFile = FileGuestStore(pathIn('missing.json'));
      final missingDir = FileGuestStore(pathIn('no/such/dir/guest.json'));

      expect(await missingFile.read(), isNull);
      expect(await missingDir.read(), isNull);
      await expectLater(missingFile.clear(), completes);
      await expectLater(missingDir.clear(), completes);

      // Empty and raw/corrupt file contents round-trip cleanly and can be cleared.
      final recoveryPath = pathIn('recovery.json');
      final recoveryStore = FileGuestStore(recoveryPath);
      await File(recoveryPath).writeAsString('');
      expect(await recoveryStore.read(), '');

      await File(recoveryPath).writeAsString('not-valid-json{{{');
      expect(await recoveryStore.read(), 'not-valid-json{{{');

      await recoveryStore.clear();
      expect(await recoveryStore.read(), isNull);
    });
  });
}
