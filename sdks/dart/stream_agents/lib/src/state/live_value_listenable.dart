import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// Adapts a pure-Dart [LiveValue] to Flutter's [ValueListenable] contract.
extension LiveValueListenableExtension<T> on LiveValue<T> {
  /// Returns a lightweight [LiveValueListenable] backed by this [LiveValue].
  ///
  /// The returned listenable subscribes to [LiveValue.stream] lazily when its first listener is
  /// added and cancels the subscription as soon as its last listener is removed, so callers never
  /// need to dispose it.
  ValueListenable<T> toValueListenable() => LiveValueListenable<T>(this);
}

/// A [ValueListenable] adapter around a [LiveValue] that manages its underlying stream
/// subscription strictly by active listener count.
///
/// Reading [value] always returns the source's current value synchronously. Subscribing to
/// [LiveValue.stream] happens when the first listener attaches, and the subscription is cancelled
/// automatically when the last listener is removed.
final class LiveValueListenable<T> implements ValueListenable<T> {
  /// Creates a [ValueListenable] backed by [_source].
  LiveValueListenable(this._source);

  final LiveValue<T> _source;
  final List<VoidCallback> _listeners = [];
  StreamSubscription<T>? _subscription;
  T? _lastNotified;
  bool _hasLastNotified = false;

  @override
  T get value => _source.value;

  @override
  void addListener(VoidCallback listener) {
    final wasEmpty = _listeners.isEmpty;
    _listeners.add(listener);
    if (wasEmpty) {
      _lastNotified = _source.value;
      _hasLastNotified = true;
      late final StreamSubscription<T> subscription;
      subscription = _source.stream.listen(
        (next) {
          if (identical(_subscription, subscription)) {
            _onData(next);
          }
        },
        onDone: () {
          if (identical(_subscription, subscription)) {
            _onDone();
          }
        },
      );
      _subscription = subscription;
    }
  }

  @override
  void removeListener(VoidCallback listener) {
    final removed = _listeners.remove(listener);
    if (removed && _listeners.isEmpty) {
      _cancelSubscription();
    }
  }

  void _onData(T next) {
    if (_hasLastNotified && next == _lastNotified) {
      return;
    }
    _lastNotified = next;
    _hasLastNotified = true;
    if (_listeners.isEmpty) {
      return;
    }
    for (final listener in List<VoidCallback>.of(_listeners)) {
      if (_listeners.contains(listener)) {
        listener();
      }
    }
  }

  void _onDone() {
    _subscription = null;
    _hasLastNotified = false;
    _lastNotified = null;
  }

  void _cancelSubscription() {
    final subscription = _subscription;
    _subscription = null;
    _hasLastNotified = false;
    _lastNotified = null;
    if (subscription != null) {
      unawaited(subscription.cancel());
    }
  }
}

/// Builds a widget subtree from a [LiveValue] without manually managing a stream subscription.
///
/// Uses [LiveValueListenableExtension.toValueListenable] with [ValueListenableBuilder] and
/// re-binds automatically when [value] changes.
class LiveValueBuilder<T> extends StatefulWidget {
  /// Creates a widget that rebuilds whenever [value] changes.
  const LiveValueBuilder({super.key, required this.value, required this.builder, this.child});

  /// The reactive value to observe.
  final LiveValue<T> value;

  /// Called with the latest [value] and optional [child].
  final Widget Function(BuildContext context, T value, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged on rebuilds.
  final Widget? child;

  @override
  State<LiveValueBuilder<T>> createState() => _LiveValueBuilderState<T>();
}

class _LiveValueBuilderState<T> extends State<LiveValueBuilder<T>> {
  late ValueListenable<T> _listenable;

  @override
  void initState() {
    super.initState();
    _listenable = widget.value.toValueListenable();
  }

  @override
  void didUpdateWidget(LiveValueBuilder<T> oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(widget.value, oldWidget.value) && widget.value != oldWidget.value) {
      _listenable = widget.value.toValueListenable();
    }
  }

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<T>(
      valueListenable: _listenable,
      builder: widget.builder,
      child: widget.child,
    );
  }
}
