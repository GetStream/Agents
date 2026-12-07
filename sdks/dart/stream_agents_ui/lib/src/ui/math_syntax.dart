import 'package:markdown/markdown.dart' as md;

/// The AST tag emitted by [MathInlineSyntax] and [MathBlockSyntax].
const kMathTag = 'math';

/// The attribute set on [kMathTag] elements to distinguish inline from display math.
const kMathDisplayAttribute = 'display';

/// Value of [kMathDisplayAttribute] for inline math (`\(…\)` or `$…$`).
const kMathDisplayInline = 'inline';

/// Value of [kMathDisplayAttribute] for block display math (`\[…\]` or `$$…$$`).
const kMathDisplayBlock = 'block';

/// Matches LaTeX expressions appearing mid-line (`\(x^2\)`, `\[E = mc^2\]`, and optionally
/// `$x^2$` / `$$E = mc^2$$`).
///
/// Register after `md.CodeSyntax()` so inline code spans keep precedence.
class MathInlineSyntax extends md.InlineSyntax {
  /// Creates a [MathInlineSyntax].
  MathInlineSyntax({this.useDollarDelimiters = false})
    : super(
        useDollarDelimiters ? _kBothPattern : _kBackslashPattern,
        startCharacter: useDollarDelimiters ? null : _kBackslash,
      );

  /// Whether `$…$` and `$$…$$` are recognized alongside `\(…\)` and `\[…\]`.
  final bool useDollarDelimiters;

  static const _kBackslash = 0x5C;

  static const _kBackslashPattern = r'\\\[([\s\S]+?)\\\]|\\\((.+?)\\\)';
  static const _kBothPattern =
      r'\\\[([\s\S]+?)\\\]|\\\((.+?)\\\)'
      r'|\$\$([\s\S]+?)\$\$|\$([^$\n]+?)\$';

  @override
  bool onMatch(md.InlineParser parser, Match match) {
    String? group(int i) => i <= match.groupCount ? match[i] : null;

    final blockTex = group(1) ?? group(3);
    final tex = blockTex ?? group(2) ?? group(4) ?? '';

    if (tex.trim().isEmpty) {
      parser.addNode(md.Text(match[0]!));
      return true;
    }

    parser.addNode(
      md.Element.text(kMathTag, tex.trim())
        ..attributes[kMathDisplayAttribute] = blockTex != null
            ? kMathDisplayBlock
            : kMathDisplayInline,
    );
    return true;
  }
}

/// Matches display LaTeX blocks (`\[…\]`, and `$$…$$` when [useDollarDelimiters] is `true`).
class MathBlockSyntax extends md.BlockSyntax {
  /// Creates a [MathBlockSyntax].
  const MathBlockSyntax({this.useDollarDelimiters = false});

  /// Whether `$$…$$` is recognized alongside `\[…\]`.
  final bool useDollarDelimiters;

  static final _kParenPattern = RegExp(r'^\s{0,3}\\\[');
  static final _kBothPattern = RegExp(r'^\s{0,3}(?:\\\[|\$\$)');

  @override
  RegExp get pattern => useDollarDelimiters ? _kBothPattern : _kParenPattern;

  @override
  md.Node? parse(md.BlockParser parser) {
    final opening = pattern.firstMatch(parser.current.content)!;
    final closer = opening[0]!.trimLeft() == r'$$' ? r'$$' : r'\]';

    final consumed = <String>[parser.current.content];
    final lines = <String>[];
    final head = parser.current.content.substring(opening.end);
    parser.advance();

    var trailing = '';

    final headClose = head.indexOf(closer);
    if (headClose >= 0) {
      lines.add(head.substring(0, headClose));
      trailing = head.substring(headClose + closer.length);
    } else {
      lines.add(head);
      while (!parser.isDone) {
        final line = parser.current.content;
        consumed.add(line);
        parser.advance();
        final close = line.indexOf(closer);
        if (close >= 0) {
          lines.add(line.substring(0, close));
          trailing = line.substring(close + closer.length);
          break;
        }
        lines.add(line);
      }
    }

    trailing = trailing.trimRight();

    final tex = lines.join('\n').trim();
    if (tex.isEmpty) {
      return md.Element('p', [md.UnparsedContent(consumed.join('\n'))]);
    }

    return md.Element('p', [
      md.Element.text(kMathTag, tex)..attributes[kMathDisplayAttribute] = kMathDisplayBlock,
      if (trailing.trim().isNotEmpty) md.UnparsedContent(trailing),
    ]);
  }
}
