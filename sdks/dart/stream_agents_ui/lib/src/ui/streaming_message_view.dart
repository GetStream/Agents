import 'dart:async';

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart' show MarkdownStyleSheet;

import 'ai_markdown_body.dart';
import 'ai_markdown_image_loading.dart';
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

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is TypewriterValue && other.text == text && other.state == state;

  @override
  int get hashCode => Object.hash(text, state);
}

/// Drives grapheme-safe streaming text reveal with O(1) incremental advancement and common-prefix
/// diffing.
class TypewriterController extends ValueNotifier<TypewriterValue> {
  /// Creates a [TypewriterController], starting fully revealed at [text].
  TypewriterController({String text = '', this.typingSpeed = const Duration(milliseconds: 5)})
    : _targetString = text,
      _range = CharacterRange.at(text, 0, text.length),
      super(TypewriterValue(text: text));

  /// Delay per grapheme cluster revealed. Defaults to 5ms.
  final Duration typingSpeed;

  Timer? _timer;
  String _targetString;
  CharacterRange _range;

  /// Immediately displays [newText] without animation.
  set text(String newText) {
    _timer?.cancel();
    _timer = null;
    _targetString = newText;
    _range = CharacterRange.at(newText, 0, newText.length);
    value = TypewriterValue(text: newText);
  }

  /// Updates the target text to [newText], preserving the shared grapheme prefix already on screen.
  void updateText(String newText, {bool autoStart = true}) {
    final currentShown = value.text;
    if (newText == _targetString) {
      if (autoStart) startTyping();
      return;
    }

    final int sharedUtf16Length;
    if (newText.startsWith(currentShown)) {
      sharedUtf16Length = currentShown.length;
    } else {
      sharedUtf16Length = _commonPrefixUtf16Length(currentShown, newText);
    }

    _targetString = newText;
    _range = CharacterRange.at(newText, 0, sharedUtf16Length);
    final shown = sharedUtf16Length == currentShown.length ? currentShown : _range.current;
    if (shown != currentShown) {
      value = TypewriterValue(text: shown, state: value.state);
    }
    if (autoStart) startTyping();
  }

  static int _commonPrefixUtf16Length(String a, String b) {
    final ai = a.characters.iterator;
    final bi = b.characters.iterator;
    var utf16Length = 0;
    while (ai.moveNext() && bi.moveNext() && ai.current == bi.current) {
      utf16Length += ai.current.length;
    }
    return utf16Length;
  }

  /// Starts revealing any unrevealed characters in the target text.
  void startTyping() {
    if (value.state == TypewriterState.typing) return;
    if (_range.isEmpty && _targetString.isEmpty) return;
    if (_range.current.length >= _targetString.length) return;
    value = TypewriterValue(text: value.text, state: TypewriterState.typing);
    _timer?.cancel();
    _timer = Timer.periodic(typingSpeed, (timer) {
      if (_range.expandNext()) {
        value = TypewriterValue(text: _range.current, state: TypewriterState.typing);
      } else {
        timer.cancel();
        _timer = null;
        value = TypewriterValue(text: _targetString);
      }
    });
  }

  /// Stops typing and reveals the entire target text immediately.
  void finishTyping() {
    _timer?.cancel();
    _timer = null;
    _range = CharacterRange.at(_targetString, 0, _targetString.length);
    value = TypewriterValue(text: _targetString);
  }

  @override
  void dispose() {
    _timer?.cancel();
    _timer = null;
    super.dispose();
  }
}

/// Renders an AI message with smooth typewriter reveal while [expectMoreText] is `true`, and
/// full markdown, code blocks, and LaTeX math via [AIMarkdownBody].
///
/// Respects [MediaQueryData.disableAnimations] (reduced motion) by revealing text immediately, and
/// skips allocating timers or controllers for already-finished messages.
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
    this.imageLoading = AIMarkdownImageLoading.never,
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

  /// Which images in the reply load. Defaults to [AIMarkdownImageLoading.never].
  final AIMarkdownImageLoading imageLoading;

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
  TypewriterController? _controller;
  var _wasFinished = false;
  var _didInitDependencies = false;
  TypewriterState? _pendingState;

  TypewriterController _ensureController({required String initialText}) {
    final existing = _controller;
    if (existing != null) return existing;
    final created = TypewriterController(text: initialText, typingSpeed: widget.typingSpeed)
      ..addListener(_onTypewriterValueChanged);
    _controller = created;
    return created;
  }

  void _onTypewriterValueChanged() {
    final value = _controller!.value;
    _reportState(value.state);
    if (_displayText != value.text) {
      setState(() => _displayText = value.text);
    }
    _scheduleFinishCheck();
  }

  bool get _isFinished {
    if (widget.expectMoreText || widget.text.isEmpty) return false;
    final ctrl = _controller;
    if (ctrl == null) return _displayText == widget.text;
    return ctrl.value.state != TypewriterState.typing && ctrl.value.text == widget.text;
  }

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
    if (widget.onTypewriterStateChanged == null) return;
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
    _displayText = widget.expectMoreText ? '' : widget.text;
    if (!widget.expectMoreText) {
      _reportState(TypewriterState.idle);
      _scheduleFinishCheck();
    }
  }

  bool get _reduceMotion => MediaQuery.maybeDisableAnimationsOf(context) ?? false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reduceMotion = _reduceMotion;
    if (!_didInitDependencies) {
      _didInitDependencies = true;
      if (widget.expectMoreText) {
        if (reduceMotion) {
          _displayText = widget.text;
          _reportState(TypewriterState.idle);
        } else {
          final ctrl = _ensureController(initialText: '');
          ctrl.updateText(widget.text);
          _displayText = ctrl.value.text;
          _reportState(ctrl.value.state);
        }
        _scheduleFinishCheck();
      }
      return;
    }
    if (reduceMotion && _controller?.value.state == TypewriterState.typing) {
      _controller!.finishTyping();
    }
  }

  @override
  void didUpdateWidget(covariant StreamingMessageView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.text != oldWidget.text) {
      final typesOut = widget.expectMoreText || oldWidget.expectMoreText;
      if (_reduceMotion || !typesOut) {
        if (_controller case final ctrl?) {
          ctrl.text = widget.text;
        }
        _displayText = widget.text;
      } else {
        final ctrl = _ensureController(initialText: _displayText);
        ctrl.updateText(widget.text);
        _displayText = ctrl.value.text;
      }
    }
    _scheduleFinishCheck();
  }

  @override
  void dispose() {
    _controller
      ?..removeListener(_onTypewriterValueChanged)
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
      imageLoading: widget.imageLoading,
    );
  }
}
