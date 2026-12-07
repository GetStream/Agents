import 'dart:async';
import 'dart:math';

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart' show MarkdownStyleSheet;

import 'ai_markdown_body.dart';
import 'code_block_view.dart';

bool get _isDesktopDeviceOrWeb =>
    kIsWeb ||
    defaultTargetPlatform == TargetPlatform.macOS ||
    defaultTargetPlatform == TargetPlatform.windows ||
    defaultTargetPlatform == TargetPlatform.linux;

/// Current typing state of a [TypewriterController].
enum TypewriterState {
  /// Not currently revealing text.
  idle,

  /// Actively revealing text character by character.
  typing,

  /// Paused mid-reveal.
  paused,

  /// Stopped and reset to empty text.
  stopped,
}

/// Immutable snapshot of revealed [text] and [state] emitted by [TypewriterController].
@immutable
final class TypewriterValue {
  /// Creates a [TypewriterValue].
  const TypewriterValue({this.text = '', this.state = TypewriterState.idle});

  /// Currently revealed text.
  final String text;

  /// Current reveal state.
  final TypewriterState state;

  /// Returns a copy with the given fields replaced.
  TypewriterValue copyWith({String? text, TypewriterState? state}) =>
      TypewriterValue(text: text ?? this.text, state: state ?? this.state);

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is TypewriterValue && other.text == text && other.state == state;

  @override
  int get hashCode => Object.hash(text, state);
}

/// Drives grapheme-safe streaming text reveal with common-prefix diffing.
class TypewriterController extends ValueNotifier<TypewriterValue> {
  /// Creates a [TypewriterController], starting fully revealed at [text].
  TypewriterController({String text = '', this.typingSpeed = const Duration(milliseconds: 5)})
    : super(TypewriterValue(text: text)) {
    _targetText = value.text.characters;
    _currentCharIndex = _targetText.length;
  }

  /// Delay per grapheme cluster revealed. Defaults to 5ms.
  final Duration typingSpeed;

  Timer? _timer;
  late int _currentCharIndex;
  late Characters _targetText;

  void _reveal(int charIndex, {TypewriterState? state}) {
    _currentCharIndex = charIndex;
    value = value.copyWith(text: _targetText.take(charIndex).string, state: state);
  }

  /// Immediately displays [newText] without animation.
  set text(String newText) {
    _timer?.cancel();
    _targetText = newText.characters;
    _reveal(_targetText.length, state: TypewriterState.idle);
  }

  /// Updates the target text to [newText], preserving the shared grapheme prefix already on screen.
  void updateText(String newText, {bool autoStart = true}) {
    _targetText = newText.characters;
    final shared = _commonPrefixLength(value.text.characters, _targetText);
    if (shared < _currentCharIndex) _reveal(shared);
    if (autoStart) startTyping();
  }

  static int _commonPrefixLength(Characters a, Characters b) {
    final ai = a.iterator;
    final bi = b.iterator;
    var length = 0;
    while (ai.moveNext() && bi.moveNext() && ai.current == bi.current) {
      length++;
    }
    return length;
  }

  /// Starts revealing any unrevealed characters in the target text.
  void startTyping() {
    if (value.state == TypewriterState.typing) return;
    if (_currentCharIndex >= _targetText.length) return;
    value = value.copyWith(state: TypewriterState.typing);
    _timer?.cancel();
    _timer = Timer.periodic(typingSpeed, (timer) {
      if (_currentCharIndex < _targetText.length) {
        _reveal(min(_currentCharIndex + 1, _targetText.length));
      } else {
        timer.cancel();
        value = value.copyWith(state: TypewriterState.idle);
      }
    });
  }

  /// Pauses typing at the current character index.
  void pauseTyping() {
    if (value.state != TypewriterState.typing) return;
    _timer?.cancel();
    value = value.copyWith(state: TypewriterState.paused);
  }

  /// Stops typing and clears the revealed text back to empty.
  void stopTyping() {
    _timer?.cancel();
    _reveal(0, state: TypewriterState.stopped);
  }

  /// Stops typing and reveals the entire target text immediately.
  void finishTyping() {
    _timer?.cancel();
    _reveal(_targetText.length, state: TypewriterState.idle);
  }

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }
}

/// Builder signature for [TypewriterBuilder].
typedef TypewriterWidgetBuilder =
    Widget Function(BuildContext context, TypewriterValue value, Widget? child);

/// Listens to a [TypewriterController] and rebuilds when its revealed text or state changes.
class TypewriterBuilder extends StatelessWidget {
  /// Creates a [TypewriterBuilder].
  const TypewriterBuilder({super.key, required this.controller, required this.builder, this.child});

  /// Controller providing revealed text updates.
  final TypewriterController controller;

  /// Builder invoked with the latest [TypewriterValue].
  final TypewriterWidgetBuilder builder;

  /// Optional static child passed through unchanged.
  final Widget? child;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder<TypewriterValue>(
    valueListenable: controller,
    builder: builder,
    child: child,
  );
}

/// Renders an AI message with smooth typewriter reveal while [expectMoreText] is `true`, and
/// full markdown, code blocks, and LaTeX math via [AIMarkdownBody].
///
/// Respects [MediaQueryData.disableAnimations] (reduced motion) by revealing text immediately.
class StreamingMessageView extends StatefulWidget {
  /// Creates a [StreamingMessageView].
  const StreamingMessageView({
    super.key,
    required this.text,
    this.onTapLink,
    this.typingSpeed = const Duration(milliseconds: 5),
    this.onTypewriterStateChanged,
    this.expectMoreText = false,
    this.onFinished,
    this.styleSheet,
    this.mathBuilder,
    this.fenceBuilder,
    this.useDollarDelimitersForMath = false,
    this.codeHighlighter,
  });

  /// Full text received so far.
  final String text;

  /// Optional markdown style sheet override.
  final MarkdownStyleSheet? styleSheet;

  /// Optional custom LaTeX math renderer. Defaults to `AIMathView`.
  final MathBuilder? mathBuilder;

  /// Optional custom fenced code-block renderer (for example charts).
  final CodeFenceBuilder? fenceBuilder;

  /// Whether `$…$` and `$$…$$` are treated as math delimiters.
  final bool useDollarDelimitersForMath;

  /// Optional syntax highlighter forwarded to `CodeBlockView`.
  final CodeHighlighter? codeHighlighter;

  /// Per-character reveal cadence while streaming. Defaults to 5ms.
  final Duration typingSpeed;

  /// Optional markdown link tap callback.
  final MarkdownTapLinkCallback? onTapLink;

  /// Optional callback invoked when the typewriter state changes.
  final ValueChanged<TypewriterState>? onTypewriterStateChanged;

  /// Whether the reply is still actively streaming.
  final bool expectMoreText;

  /// Called once when [expectMoreText] is `false` and all non-empty [text] has been revealed.
  final VoidCallback? onFinished;

  @override
  State<StreamingMessageView> createState() => _StreamingMessageViewState();
}

class _StreamingMessageViewState extends State<StreamingMessageView> {
  late String _displayText;
  late final TypewriterController _controller;
  var _wasFinished = false;
  TypewriterState? _pendingState;

  void _onTypewriterValueChanged() {
    final value = _controller.value;
    _reportState(value.state);
    setState(() => _displayText = value.text);
    _scheduleFinishCheck();
  }

  bool get _isFinished =>
      !widget.expectMoreText &&
      widget.text.isNotEmpty &&
      _controller.value.state != TypewriterState.typing &&
      _controller.value.text == widget.text;

  void _scheduleFinishCheck() {
    final isFinished = _isFinished;
    final justFinished = isFinished && !_wasFinished;
    _wasFinished = isFinished;
    if (!justFinished || widget.onFinished == null) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) widget.onFinished?.call();
    });
  }

  void _reportState(TypewriterState state) {
    final inFrame = switch (SchedulerBinding.instance.schedulerPhase) {
      SchedulerPhase.persistentCallbacks || SchedulerPhase.midFrameMicrotasks => true,
      _ => false,
    };
    if (!inFrame && _pendingState == null) {
      widget.onTypewriterStateChanged?.call(state);
      return;
    }
    final alreadyScheduled = _pendingState != null;
    _pendingState = state;
    if (alreadyScheduled) return;
    WidgetsBinding.instance.addPostFrameCallback((_) => _flushPendingState());
    SchedulerBinding.instance.ensureVisualUpdate();
  }

  void _flushPendingState() {
    final state = _pendingState;
    _pendingState = null;
    if (mounted && state != null) widget.onTypewriterStateChanged?.call(state);
  }

  @override
  void initState() {
    super.initState();
    _controller = TypewriterController(
      text: widget.expectMoreText ? '' : widget.text,
      typingSpeed: widget.typingSpeed,
    );
    if (widget.expectMoreText) _controller.updateText(widget.text);
    _controller.addListener(_onTypewriterValueChanged);
    _displayText = _controller.value.text;
    _pendingState = _controller.value.state;
    WidgetsBinding.instance.addPostFrameCallback((_) => _flushPendingState());
    _scheduleFinishCheck();
  }

  bool get _reduceMotion => MediaQuery.maybeDisableAnimationsOf(context) ?? false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_reduceMotion && _controller.value.state == TypewriterState.typing) {
      _controller.finishTyping();
    }
  }

  @override
  void didUpdateWidget(covariant StreamingMessageView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.text != oldWidget.text) {
      final typesOut = widget.expectMoreText || oldWidget.expectMoreText;
      if (_reduceMotion || !typesOut) {
        _controller.text = widget.text;
      } else {
        _controller.updateText(widget.text);
      }
    }
    _scheduleFinishCheck();
  }

  @override
  void dispose() {
    _controller
      ..removeListener(_onTypewriterValueChanged)
      ..dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AIMarkdownBody(
      data: _displayText,
      selectable: _isDesktopDeviceOrWeb,
      onTapLink: widget.onTapLink,
      styleSheet: widget.styleSheet,
      mathBuilder: widget.mathBuilder,
      fenceBuilder: widget.fenceBuilder,
      useDollarDelimitersForMath: widget.useDollarDelimitersForMath,
      codeHighlighter: widget.codeHighlighter,
    );
  }
}
