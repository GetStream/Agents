import 'dart:async';

import 'package:stream_agents_core/internal.dart';
import 'package:test/test.dart';

void main() {
  group('LiveValueController', () {
    test(
      'replays, dedupes, fans out, conflates while paused, cancels mid-dispatch, and closes',
      () async {
        // Initial replay, change sequence, and zero-listener writes.
        final value = LiveValueController(0);
        value.value = 1;
        expect(value.value, 1);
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

        // Multiple listeners share one stream instance; late subscribers start from latest value.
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

        // Single listener cancelling mid-dispatch stops receiving further updates.
        final cancelMid = LiveValueController(1);
        final midSeen = <int>[];
        late StreamSubscription<int> midSub;
        midSub = cancelMid.stream.listen((v) {
          midSeen.add(v);
          if (v == 2) {
            unawaited(midSub.cancel());
          }
        });
        await pumpEventQueue();
        cancelMid.value = 2;
        cancelMid.value = 3;
        await pumpEventQueue();
        expect(midSeen, [1, 2]);
        cancelMid.close();

        // Paused listener receives only the latest value upon resuming.
        final paused = LiveValueController(0);
        final pausedSeen = <int>[];
        final pausedSub = paused.stream.listen(pausedSeen.add);
        await pumpEventQueue();

        pausedSub.pause();
        for (var i = 1; i <= 50; i++) {
          paused.value = i;
        }
        pausedSub.resume();
        await pumpEventQueue();
        expect(pausedSeen, [0, 50]);
        await pausedSub.cancel();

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
      },
    );
  });
}
