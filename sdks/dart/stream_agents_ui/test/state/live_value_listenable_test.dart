import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// A [LiveValue] wrapper that counts active stream subscriptions to verify leak-free lifecycle.
final class _CountingLiveValue<T> implements LiveValue<T> {
  _CountingLiveValue(T initial) : _inner = LiveValueController<T>(initial);

  final LiveValueController<T> _inner;
  int activeSubscriptions = 0;
  int totalSubscriptions = 0;

  @override
  T get value => _inner.value;

  set value(T next) => _inner.value = next;

  @override
  late final Stream<T> stream = Stream<T>.multi((controller) {
    activeSubscriptions += 1;
    totalSubscriptions += 1;
    final sub = _inner.stream.listen(
      controller.add,
      onError: controller.addError,
      onDone: controller.close,
    );
    controller.onCancel = () {
      activeSubscriptions -= 1;
      return sub.cancel();
    };
  });

  void close() => _inner.close();
}

void main() {
  group('LiveValueListenableExtension', () {
    test(
      'reads lazily, dedupes replay, tracks listeners, re-subscribes, and handles self-removal',
      () async {
        // Synchronous reads do not subscribe to the underlying stream.
        final lazySource = _CountingLiveValue<int>(42);
        addTearDown(lazySource.close);
        final lazyListenable = lazySource.toValueListenable();

        expect(lazyListenable.value, 42);
        expect(lazySource.activeSubscriptions, 0);
        expect(lazySource.totalSubscriptions, 0);

        lazySource.value = 99;
        expect(lazyListenable.value, 99);
        expect(lazySource.activeSubscriptions, 0);

        // First listener subscribes, dedupes initial replay, fans out, and cancels on last removal.
        final source = _CountingLiveValue<String>('initial');
        addTearDown(source.close);

        final listenable = source.toValueListenable();
        final seenA = <String>[];
        final seenB = <String>[];
        void listenerA() => seenA.add(listenable.value);
        void listenerB() => seenB.add(listenable.value);

        listenable.addListener(listenerA);
        expect(source.activeSubscriptions, 1);

        // Initial replay from LiveValue.stream must not trigger a spurious notification.
        await pumpEventQueue();
        expect(seenA, isEmpty);

        listenable.addListener(listenerB);
        expect(source.activeSubscriptions, 1);

        source.value = 'next';
        await pumpEventQueue();
        expect(seenA, ['next']);
        expect(seenB, ['next']);

        // Removing one listener keeps the subscription alive for the remaining listener.
        listenable.removeListener(listenerA);
        expect(source.activeSubscriptions, 1);

        source.value = 'third';
        await pumpEventQueue();
        expect(seenA, ['next']);
        expect(seenB, ['next', 'third']);

        // Removing the last listener cancels the underlying subscription immediately.
        listenable.removeListener(listenerB);
        await pumpEventQueue();
        expect(source.activeSubscriptions, 0);

        // Adding a listener again re-subscribes cleanly.
        source.value = 'fourth';
        listenable.addListener(listenerA);
        expect(source.activeSubscriptions, 1);
        expect(source.totalSubscriptions, 2);
        expect(listenable.value, 'fourth');

        await pumpEventQueue();
        expect(seenA, ['next']);

        source.value = 'fifth';
        await pumpEventQueue();
        expect(seenA, ['next', 'fifth']);

        listenable.removeListener(listenerA);
        await pumpEventQueue();
        expect(source.activeSubscriptions, 0);

        // Listener self-removal during notification safely unsubscribes and stops firing.
        final selfRemoveSource = _CountingLiveValue<int>(0);
        addTearDown(selfRemoveSource.close);

        final selfRemoveListenable = selfRemoveSource.toValueListenable();
        var calls = 0;
        late VoidCallback once;
        once = () {
          calls += 1;
          selfRemoveListenable.removeListener(once);
        };

        selfRemoveListenable.addListener(once);
        await pumpEventQueue();

        selfRemoveSource.value = 1;
        await pumpEventQueue();
        expect(calls, 1);
        expect(selfRemoveSource.activeSubscriptions, 0);

        selfRemoveSource.value = 2;
        await pumpEventQueue();
        expect(calls, 1);
      },
    );
  });

  group('LiveValueBuilder', () {
    testWidgets(
      'renders initial value, rebuilds on updates, preserves child, and re-binds cleanly',
      (tester) async {
        final first = _CountingLiveValue<String>('alpha');
        final second = _CountingLiveValue<String>('beta');
        addTearDown(() {
          first.close();
          second.close();
        });

        var childBuilds = 0;
        final staticChild = Builder(
          builder: (context) {
            childBuilds += 1;
            return const SizedBox.shrink();
          },
        );

        await tester.pumpWidget(
          Directionality(
            textDirection: TextDirection.ltr,
            child: LiveValueBuilder<String>(
              value: first,
              child: staticChild,
              builder: (context, value, child) => Column(children: [Text(value), ?child]),
            ),
          ),
        );

        expect(find.text('alpha'), findsOneWidget);
        expect(first.activeSubscriptions, 1);
        expect(second.activeSubscriptions, 0);
        expect(childBuilds, 1);

        first.value = 'alpha-2';
        await tester.pump();
        await tester.pump();
        expect(find.text('alpha-2'), findsOneWidget);

        // Re-bind to a different LiveValue and verify old subscription is cancelled.
        await tester.pumpWidget(
          Directionality(
            textDirection: TextDirection.ltr,
            child: LiveValueBuilder<String>(
              value: second,
              child: staticChild,
              builder: (context, value, child) => Column(children: [Text(value), ?child]),
            ),
          ),
        );
        await tester.pump();

        expect(find.text('beta'), findsOneWidget);
        expect(first.activeSubscriptions, 0);
        expect(second.activeSubscriptions, 1);

        second.value = 'beta-2';
        await tester.pump();
        await tester.pump();
        expect(find.text('beta-2'), findsOneWidget);

        // Disposing the widget cancels the active subscription.
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
        expect(second.activeSubscriptions, 0);
      },
    );
  });
}
