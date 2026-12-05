import 'dart:async';

import 'package:test/test.dart';
import 'package:stream_agents_core/internal.dart';

void main() {
  group('LiveValueController', () {
    test('replays initial value, dedupes equal writes, and fans out on one stream', () async {
      // Initial replay and change sequence.
      final value = LiveValueController(1);
      final seen = <int>[];
      final subscription = value.stream.listen(seen.add);
      await pumpEventQueue();
      value.value = 2;
      value.value = 3;
      await pumpEventQueue();
      expect(seen, [1, 2, 3]);
      await subscription.cancel();

      // Setting the same value notifies nobody.
      final deduped = LiveValueController('a');
      final seenStrings = <String>[];
      final stringSub = deduped.stream.listen(seenStrings.add);
      await pumpEventQueue();
      deduped.value = 'a';
      await pumpEventQueue();
      expect(seenStrings, ['a']);
      await stringSub.cancel();

      // Multiple listeners each see every change, on one shared stream instance, and late
      // subscribers start from the latest value.
      final shared = LiveValueController(0);
      final stream = shared.stream;
      expect(identical(shared.stream, stream), isTrue);

      final first = <int>[];
      final second = <int>[];
      final a = stream.listen(first.add);
      final b = stream.listen(second.add);
      await pumpEventQueue();
      shared.value = 1;
      await pumpEventQueue();
      expect(first, [0, 1]);
      expect(second, [0, 1]);
      expect(await stream.first, 1);
      await a.cancel();
      await b.cancel();
    });

    test('conflates updates while paused and keeps final value readable after close', () async {
      // Paused listener receives only the latest value upon resuming.
      final paused = LiveValueController(0);
      final seen = <int>[];
      final subscription = paused.stream.listen(seen.add);
      await pumpEventQueue();

      subscription.pause();
      for (var i = 1; i <= 50; i++) {
        paused.value = i;
      }
      subscription.resume();
      await pumpEventQueue();
      expect(seen, [0, 50]);
      await subscription.cancel();

      // Closing ends active streams, ignores further writes, and keeps the last value readable.
      final closed = LiveValueController(7);
      final done = Completer<void>();
      closed.stream.listen(null, onDone: done.complete);
      await pumpEventQueue();

      closed.close();
      closed.value = 8;

      await done.future.timeout(const Duration(seconds: 1));
      expect(closed.value, 7);
      expect(await closed.stream.toList(), [7]);
    });
  });
}
