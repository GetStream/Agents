// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:markdown/markdown.dart' as md;

import 'ai_markdown_image_loading.dart';
import 'ai_math_view.dart';
import 'ai_theme.dart';
import 'code_block_view.dart';
import 'math_syntax.dart';

/// Callback fired when the user taps a hyperlink in rendered markdown.
typedef MarkdownTapLinkCallback = void Function(String text, String? href, String title);

/// Builds a widget for a LaTeX math expression found in markdown.
typedef MathBuilder =
    Widget Function(BuildContext context, String tex, TextStyle? style, {required bool inline});

/// Optional custom builder for fenced code blocks (such as JSON / Vega / ECharts charts).
///
/// Return a widget to override the default [CodeBlockView] for a fence, or `null` to fall back to
/// [CodeBlockView].
typedef CodeFenceBuilder = Widget? Function(BuildContext context, String? language, String source);

const _kFenceCacheCapacity = 32;

final _fenceCache =
    _LruCache<({String? language, String source, CodeHighlighter? highlighter}), Widget>(
      _kFenceCacheCapacity,
    );

/// Clears the internal code-fence widget cache. Exposed for tests.
@visibleForTesting
void debugClearFenceCaches() => _fenceCache.clear();

/// Markdown renderer tailored for AI replies.
///
/// Renders GFM markdown with:
/// * Built-in LaTeX math (`\(…\)`, `\[…\]`, and optionally `$…$` / `$$…$$`) via [AIMathView] by
///   default (overrideable with [mathBuilder]).
/// * Framed [CodeBlockView] widgets wrapped in an LRU [RepaintBoundary] cache so streaming ticks
///   never repaint finished code fences above the growing text.
/// * Optional [fenceBuilder] hook for custom fenced blocks such as interactive charts.
/// * No image loaded unless [imageLoading] allows it: each other one is a link to its address, or
///   plain text when that is not a web address.
class AIMarkdownBody extends StatefulWidget {
  /// Creates an [AIMarkdownBody].
  const AIMarkdownBody({
    super.key,
    required this.data,
    this.onTapLink,
    this.selectable = false,
    this.styleSheet,
    this.mathBuilder,
    this.fenceBuilder,
    this.useDollarDelimitersForMath = false,
    this.codeHighlighter,
    this.imageLoading = AIMarkdownImageLoading.never,
  });

  /// Markdown source text to render.
  final String data;

  /// Optional hyperlink tap handler.
  final MarkdownTapLinkCallback? onTapLink;

  /// Whether body text is selectable (enabled automatically on desktop/web in
  /// `StreamingMessageView`).
  final bool selectable;

  /// Optional markdown style sheet overriding the ambient [AITheme] styling.
  final MarkdownStyleSheet? styleSheet;

  /// Optional custom LaTeX renderer. Defaults to [AIMathView].
  final MathBuilder? mathBuilder;

  /// Optional custom fenced code-block renderer (for example charts). Returning `null` falls back
  /// to [CodeBlockView].
  final CodeFenceBuilder? fenceBuilder;

  /// Whether `$…$` and `$$…$$` are recognized alongside `\(…\)` and `\[…\]`. Defaults to `false`.
  final bool useDollarDelimitersForMath;

  /// Optional syntax highlighter forwarded to [CodeBlockView].
  final CodeHighlighter? codeHighlighter;

  /// Which images load. Defaults to [AIMarkdownImageLoading.never]. Each other image is a link to
  /// its address, which [onTapLink] receives when it is tapped, or plain text when that is not a web
  /// address.
  final AIMarkdownImageLoading imageLoading;

  @override
  State<AIMarkdownBody> createState() => _AIMarkdownBodyState();
}

class _AIMarkdownBodyState extends State<AIMarkdownBody> {
  late Map<String, MarkdownElementBuilder> _builders;
  late List<md.InlineSyntax> _inlineSyntaxes;
  late List<md.BlockSyntax> _blockSyntaxes;
  int _configGeneration = 0;

  @override
  void initState() {
    super.initState();
    _rebuildParserConfig();
  }

  @override
  void didUpdateWidget(covariant AIMarkdownBody oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.useDollarDelimitersForMath != oldWidget.useDollarDelimitersForMath ||
        widget.imageLoading != oldWidget.imageLoading) {
      _configGeneration++;
      _rebuildParserConfig();
    }
  }

  void _rebuildParserConfig() {
    _builders = <String, MarkdownElementBuilder>{
      'pre': _CodeFenceElementBuilder(
        highlighter: () => widget.codeHighlighter,
        fenceBuilder: () => widget.fenceBuilder,
      ),
      kMathTag: _MathElementBuilder(() => widget.mathBuilder),
    };
    _blockSyntaxes = <md.BlockSyntax>[
      MathBlockSyntax(useDollarDelimiters: widget.useDollarDelimitersForMath),
    ];
    _inlineSyntaxes = <md.InlineSyntax>[
      imageLoadingSyntax(() => widget.imageLoading),
      linkSyntax(),
      md.CodeSyntax(),
      MathInlineSyntax(useDollarDelimiters: widget.useDollarDelimitersForMath),
    ];
  }

  static MarkdownStyleSheet _defaultStyleSheet(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final body =
        aiTheme.assistantTextStyle ??
        TextStyle(color: aiTheme.textPrimaryColor, fontSize: 15, height: 1.5);
    final textPrimary = aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface;
    final border = aiTheme.borderColor ?? Theme.of(context).colorScheme.outline;
    final subtle = aiTheme.surfaceSubtleColor ?? Theme.of(context).colorScheme.surfaceContainerLow;
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;

    return MarkdownStyleSheet.fromTheme(Theme.of(context)).copyWith(
      p: body,
      a: TextStyle(color: primary, decoration: TextDecoration.underline),
      code: body.copyWith(
        fontFamily: 'monospace',
        fontSize: (body.fontSize ?? 15) * 0.88,
        backgroundColor: subtle,
      ),
      h1: body.copyWith(fontSize: 22, fontWeight: FontWeight.w600, color: textPrimary),
      h2: body.copyWith(fontSize: 19, fontWeight: FontWeight.w600, color: textPrimary),
      h3: body.copyWith(fontSize: 17, fontWeight: FontWeight.w600, color: textPrimary),
      h4: body.copyWith(fontSize: 15, fontWeight: FontWeight.w600, color: textPrimary),
      h5: body.copyWith(fontSize: 14, fontWeight: FontWeight.w600, color: textPrimary),
      h6: body.copyWith(fontSize: 13, fontWeight: FontWeight.w600, color: textPrimary),
      listBullet: body,
      tableHead: body.copyWith(fontWeight: FontWeight.w600, color: textPrimary),
      tableBody: body,
      tableBorder: TableBorder.all(color: border),
      blockquote: body.copyWith(color: aiTheme.textSecondaryColor),
      blockquoteDecoration: BoxDecoration(
        color: subtle,
        border: BorderDirectional(start: BorderSide(color: border, width: 3)),
      ),
      horizontalRuleDecoration: BoxDecoration(
        border: Border(top: BorderSide(color: border)),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final sheet = widget.styleSheet ?? _defaultStyleSheet(context);
    return MarkdownBody(
      key: ValueKey(_configGeneration),
      data: widget.data,
      selectable: widget.selectable,
      styleSheet: sheet.copyWith(codeblockDecoration: const BoxDecoration()),
      builders: _builders,
      blockSyntaxes: _blockSyntaxes,
      inlineSyntaxes: _inlineSyntaxes,
      onTapLink: widget.onTapLink,
    );
  }
}

class _CodeFenceElementBuilder extends MarkdownElementBuilder {
  _CodeFenceElementBuilder({required this.highlighter, required this.fenceBuilder});

  final CodeHighlighter? Function() highlighter;
  final CodeFenceBuilder? Function() fenceBuilder;

  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    md.Element element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    final code = element.children?.whereType<md.Element>().firstOrNull;
    final className = code?.attributes['class'];
    final language = className != null && className.startsWith('language-')
        ? className.substring('language-'.length)
        : null;
    final source = element.textContent.trimRight();

    final customFence = fenceBuilder();
    if (customFence != null) {
      final widget = customFence(context, language, source);
      if (widget != null) return RepaintBoundary(child: widget);
    }

    final normalizedLanguage = (language == null || language.isEmpty) ? null : language;
    final activeHighlighter = highlighter();
    final key = (language: normalizedLanguage, source: source, highlighter: activeHighlighter);
    final cached = _fenceCache.get(key);
    if (cached != null) return cached;

    return _fenceCache.set(
      key,
      RepaintBoundary(
        child: CodeBlockView(
          code: source,
          language: normalizedLanguage,
          highlighter: activeHighlighter,
        ),
      ),
    );
  }
}

class _MathElementBuilder extends MarkdownElementBuilder {
  _MathElementBuilder(this._builder);

  final MathBuilder? Function() _builder;

  @override
  Widget? visitElementAfterWithContext(
    BuildContext context,
    md.Element element,
    TextStyle? preferredStyle,
    TextStyle? parentStyle,
  ) {
    final tex = element.textContent;
    final style = preferredStyle ?? parentStyle;
    final inline = element.attributes[kMathDisplayAttribute] != kMathDisplayBlock;
    final builder = _builder();
    if (builder != null) return builder(context, tex, style, inline: inline);
    return AIMathView(tex: tex, isDisplay: !inline, style: style);
  }
}

final class _LruCache<K, V> {
  _LruCache(this.capacity);

  final int capacity;
  final _entries = <K, V>{};

  V? get(K key) {
    final value = _entries.remove(key);
    if (value != null) _entries[key] = value;
    return value;
  }

  V set(K key, V value) {
    _entries.remove(key);
    _entries[key] = value;
    if (_entries.length > capacity) {
      _entries.remove(_entries.keys.first);
    }
    return value;
  }

  void clear() => _entries.clear();
}
