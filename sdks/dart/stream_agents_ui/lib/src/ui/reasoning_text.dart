import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/painting.dart';
import 'package:markdown/markdown.dart' as md;

final _blankLine = RegExp(r'\r?\n[ \t]*\r?\n');
final _heading = RegExp(r'^\s*#{1,6}\s+(.*\S)\s*$');

/// Splits [text] at blank lines into trimmed, non-empty paragraphs.
@internal
List<String> splitReasoningParagraphs(String text) => [
  for (final paragraph in text.split(_blankLine))
    if (paragraph.trim() case final trimmed when trimmed.isNotEmpty) trimmed,
];

/// Incrementally splits growing reasoning text into paragraphs without re-splitting finished ones.
@internal
final class ReasoningParagraphs {
  final _done = <String>[];
  var _source = '';
  var _tailStart = 0;

  /// Latest split paragraphs.
  List<String> get paragraphs => _paragraphs;
  var _paragraphs = const <String>[];

  /// Updates the paragraph list for [text].
  List<String> update(String text) {
    if (text == _source) return _paragraphs;
    if (!text.startsWith(_source)) {
      _done.clear();
      _tailStart = 0;
    }
    _source = text;

    var tail = text.substring(_tailStart);
    final lastBreak = _blankLine.allMatches(tail).lastOrNull;
    if (lastBreak != null) {
      _done.addAll(splitReasoningParagraphs(tail.substring(0, lastBreak.start)));
      _tailStart += lastBreak.end;
      tail = tail.substring(lastBreak.end);
    }

    final last = tail.trim();
    return _paragraphs = [..._done, if (last.isNotEmpty) last];
  }
}

/// Builds a link recognizer for inline markdown links inside reasoning text.
@internal
typedef ReasoningLinkRecognizer =
    GestureRecognizer? Function(String text, String? href, String? title);

/// Parses inline markdown (bold, italic, strikethrough, inline code, links) in a single reasoning
/// paragraph into [InlineSpan]s.
@internal
List<InlineSpan> reasoningInlineSpans(
  String paragraph, {
  required TextStyle codeStyle,
  required TextStyle linkStyle,
  ReasoningLinkRecognizer? linkRecognizer,
}) {
  final source = paragraph
      .split('\n')
      .map(
        (line) => switch (_heading.firstMatch(line)) {
          final match? => '**${match[1]}**',
          null => line,
        },
      )
      .join('\n');

  try {
    final nodes = md.Document(
      encodeHtml: false,
      inlineSyntaxes: [md.StrikethroughSyntax()],
    ).parseInline(source);
    return [for (final node in nodes) _span(node, codeStyle, linkStyle, linkRecognizer, null)];
  } on Object {
    return [TextSpan(text: paragraph)];
  }
}

InlineSpan _span(
  md.Node node,
  TextStyle codeStyle,
  TextStyle linkStyle,
  ReasoningLinkRecognizer? linkRecognizer,
  GestureRecognizer? recognizer,
) {
  if (node is! md.Element) return TextSpan(text: node.textContent, recognizer: recognizer);

  List<InlineSpan> children([GestureRecognizer? link]) => [
    for (final child in node.children ?? const <md.Node>[])
      _span(child, codeStyle, linkStyle, linkRecognizer, link ?? recognizer),
  ];

  return switch (node.tag) {
    'strong' => TextSpan(
      style: const TextStyle(fontWeight: FontWeight.w600),
      children: children(),
    ),
    'em' => TextSpan(
      style: const TextStyle(fontStyle: FontStyle.italic),
      children: children(),
    ),
    'del' => TextSpan(
      style: const TextStyle(decoration: TextDecoration.lineThrough),
      children: children(),
    ),
    'code' => TextSpan(text: node.textContent, style: codeStyle, recognizer: recognizer),
    'br' => TextSpan(text: '\n', recognizer: recognizer),
    'img' => TextSpan(text: node.attributes['alt'] ?? '', recognizer: recognizer),
    'a' => TextSpan(
      style: linkStyle,
      children: children(
        linkRecognizer?.call(node.textContent, node.attributes['href'], node.attributes['title']),
      ),
    ),
    _ => TextSpan(children: children()),
  };
}

/// Smoothly reveals incoming reasoning text at 30 Hz so bursts stream fluidly.
@internal
final class ReasoningTextReveal extends ChangeNotifier {
  /// Starts showing [text] in full.
  ReasoningTextReveal(String text) : _shown = text, _target = text;

  /// Reveal interval (~30 fps).
  static const interval = Duration(milliseconds: 33);

  /// Currently visible slice of text.
  String get shown => _shown;
  String _shown;

  String _target;
  Timer? _timer;

  /// When `true`, drains remaining backlog rapidly (used once thinking completes).
  bool hurried = false;

  /// Whether a reveal timer is currently active.
  bool get isRevealing => _timer != null;

  /// Updates target [text], animating when [animated] is `true` and [text] extends the target.
  void update(String text, {required bool animated}) {
    if (text == _target) {
      if (!animated && isRevealing) _show(text);
      return;
    }
    if (!animated || !text.startsWith(_target)) return _show(text);
    _target = text;
    _timer ??= Timer.periodic(interval, (_) => tick());
  }

  /// Advances one reveal tick.
  @visibleForTesting
  void tick() {
    final backlog = _target.length - _shown.length;
    if (backlog <= 0) return _stop();

    var end = _shown.length + math.max<int>(1, backlog ~/ (hurried ? 2 : 6));
    if (end < _target.length && _isHighSurrogate(_target.codeUnitAt(end - 1))) end++;
    _shown = _target.substring(0, end);
    if (end == _target.length) _stop();
    notifyListeners();
  }

  void _show(String text) {
    _stop();
    _target = text;
    if (_shown == text) return;
    _shown = text;
    notifyListeners();
  }

  void _stop() {
    _timer?.cancel();
    _timer = null;
  }

  @override
  void dispose() {
    _stop();
    super.dispose();
  }

  static bool _isHighSurrogate(int unit) => unit >= 0xD800 && unit <= 0xDBFF;
}
