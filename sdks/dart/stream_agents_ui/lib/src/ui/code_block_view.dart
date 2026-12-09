import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'ai_theme.dart';

/// Builds a syntax-highlighted [TextSpan] for a fenced code block.
///
/// Return `null` for unsupported languages to fall back to plain monospace text.
typedef CodeHighlighter = TextSpan? Function(CodeHighlightRequest request);

/// Input passed to a [CodeHighlighter].
@immutable
final class CodeHighlightRequest {
  /// Creates a [CodeHighlightRequest].
  const CodeHighlightRequest({
    required this.code,
    required this.language,
    required this.baseStyle,
    required this.brightness,
  });

  /// Raw source text without surrounding markdown fences.
  final String code;

  /// Language tag from the opening fence, verbatim (e.g. `'dart'`, `'python'`).
  final String language;

  /// Resolved monospace base style of the code block.
  final TextStyle baseStyle;

  /// Surface brightness of the code block frame (`dark` by default).
  final Brightness brightness;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is CodeHighlightRequest &&
          other.code == code &&
          other.language == language &&
          other.baseStyle == baseStyle &&
          other.brightness == brightness;

  @override
  int get hashCode => Object.hash(code, language, baseStyle, brightness);
}

const _kMaxHighlightChars = 20000;
const _kHighlightGrowthThreshold = 64;
const _kHighlightSettleDelay = Duration(milliseconds: 120);
const _kCornerRadius = Radius.circular(10);

/// Renders a fenced code block with a language label, copy-to-clipboard button, horizontal scroll,
/// and optional throttled syntax highlighting via [highlighter].
class CodeBlockView extends StatefulWidget {
  /// Creates a [CodeBlockView].
  const CodeBlockView({
    super.key,
    required this.code,
    this.language,
    this.highlighter,
    this.backgroundColor,
    this.headerBackgroundColor,
    this.codeTextStyle,
  });

  /// Raw code text without surrounding fences.
  final String code;

  /// Optional language identifier shown in the header and passed to [highlighter].
  final String? language;

  /// Optional syntax highlighter callback.
  final CodeHighlighter? highlighter;

  /// Optional code block background override.
  final Color? backgroundColor;

  /// Optional header bar background override.
  final Color? headerBackgroundColor;

  /// Optional monospace text style override.
  final TextStyle? codeTextStyle;

  @override
  State<CodeBlockView> createState() => _CodeBlockViewState();
}

class _CodeBlockViewState extends State<CodeBlockView> {
  TextSpan? _span;
  String _highlightedCode = '';
  Timer? _settleTimer;
  TextStyle? _lastBaseStyle;
  Brightness? _lastBrightness;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final style = _resolveBaseStyle(context);
    final brightness = _resolveBrightness(context);
    if (style != _lastBaseStyle || brightness != _lastBrightness) {
      _lastBaseStyle = style;
      _lastBrightness = brightness;
      _highlight(style, brightness);
    }
  }

  @override
  void didUpdateWidget(covariant CodeBlockView oldWidget) {
    super.didUpdateWidget(oldWidget);
    final style = _resolveBaseStyle(context);
    final brightness = _resolveBrightness(context);
    final structuralChange =
        widget.language != oldWidget.language ||
        widget.highlighter != oldWidget.highlighter ||
        style != _lastBaseStyle ||
        brightness != _lastBrightness ||
        !widget.code.startsWith(_highlightedCode);

    _lastBaseStyle = style;
    _lastBrightness = brightness;

    if (structuralChange ||
        widget.code.length - _highlightedCode.length >= _kHighlightGrowthThreshold) {
      _highlight(style, brightness);
    } else if (widget.code.length != _highlightedCode.length) {
      _settleTimer?.cancel();
      _settleTimer = Timer(_kHighlightSettleDelay, () {
        if (!mounted) return;
        setState(() => _highlight(_resolveBaseStyle(context), _resolveBrightness(context)));
      });
    }
  }

  @override
  void dispose() {
    _settleTimer?.cancel();
    super.dispose();
  }

  Color _resolveBackground(BuildContext context) =>
      widget.backgroundColor ??
      AITheme.of(context).codeBlockBackgroundColor ??
      const Color(0xFF16181D);

  Brightness _resolveBrightness(BuildContext context) =>
      ThemeData.estimateBrightnessForColor(_resolveBackground(context));

  TextStyle _resolveBaseStyle(BuildContext context) {
    final aiTheme = AITheme.of(context);
    return widget.codeTextStyle ??
        TextStyle(
          fontFamily: 'monospace',
          fontSize: 13,
          height: 1.5,
          color: aiTheme.codeBlockTextColor ?? const Color(0xFFE6EDF3),
        );
  }

  void _highlight(TextStyle baseStyle, Brightness brightness) {
    _settleTimer?.cancel();
    _settleTimer = null;
    _highlightedCode = widget.code;

    final highlighter = widget.highlighter;
    final language = widget.language;
    if (highlighter == null ||
        language == null ||
        language.isEmpty ||
        widget.code.length > _kMaxHighlightChars) {
      _span = null;
      return;
    }

    try {
      final result = highlighter(
        CodeHighlightRequest(
          code: widget.code,
          language: language,
          baseStyle: baseStyle,
          brightness: brightness,
        ),
      );
      if (result == null) {
        _span = null;
        return;
      }
      final plain = result.toPlainText(includeSemanticsLabels: false, includePlaceholders: false);
      _span = plain == widget.code ? result : null;
    } on Object {
      _span = null;
    }
  }

  TextSpan? _displaySpan(TextStyle baseStyle) {
    final span = _span;
    if (span == null) return null;
    if (_highlightedCode.length >= widget.code.length) return span;
    return TextSpan(
      style: baseStyle,
      children: [
        span,
        TextSpan(text: widget.code.substring(_highlightedCode.length)),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final bg = _resolveBackground(context);
    final headerBg =
        widget.headerBackgroundColor ?? aiTheme.codeBlockHeaderColor ?? const Color(0xFF1E2028);
    final labelColor = aiTheme.codeBlockLabelColor ?? const Color(0xFF9BA3B0);
    final copiedColor = aiTheme.successColor ?? const Color(0xFF22C55E);
    final baseStyle = _resolveBaseStyle(context);
    final span = _displaySpan(baseStyle);

    return Container(
      margin: const EdgeInsets.symmetric(vertical: 8),
      decoration: BoxDecoration(color: bg, borderRadius: const BorderRadius.all(_kCornerRadius)),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          ColoredBox(
            color: headerBg,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(12, 6, 4, 6),
              child: Row(
                children: [
                  if (widget.language case final lang? when lang.isNotEmpty)
                    Text(
                      lang,
                      style: TextStyle(
                        color: labelColor,
                        fontSize: 12,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  const Spacer(),
                  _CopyCodeButton(code: widget.code, color: labelColor, copiedColor: copiedColor),
                ],
              ),
            ),
          ),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.all(12),
            child: span == null
                ? SelectableText(widget.code, style: baseStyle)
                : SelectableText.rich(span, style: baseStyle),
          ),
        ],
      ),
    );
  }
}

class _CopyCodeButton extends StatefulWidget {
  const _CopyCodeButton({required this.code, required this.color, required this.copiedColor});

  final String code;
  final Color color;
  final Color copiedColor;

  @override
  State<_CopyCodeButton> createState() => _CopyCodeButtonState();
}

class _CopyCodeButtonState extends State<_CopyCodeButton> {
  bool _copied = false;
  Timer? _resetTimer;

  Future<void> _onTap() async {
    await Clipboard.setData(ClipboardData(text: widget.code));
    if (!mounted) return;
    setState(() => _copied = true);
    _resetTimer?.cancel();
    _resetTimer = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => _copied = false);
    });
  }

  @override
  void dispose() {
    _resetTimer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return IconButton(
      onPressed: _onTap,
      tooltip: _copied ? 'Copied' : 'Copy code',
      visualDensity: VisualDensity.compact,
      constraints: const BoxConstraints(minWidth: 32, minHeight: 32),
      padding: const EdgeInsets.all(6),
      icon: Icon(
        _copied ? Icons.check_rounded : Icons.copy_rounded,
        size: 16,
        color: _copied ? widget.copiedColor : widget.color,
      ),
    );
  }
}
