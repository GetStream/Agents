// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Lightweight, zero-dependency LaTeX math renderer designed for the `math` slot of
/// `streamAIComponentBuilders`.
///
/// Converts common LaTeX constructs (Greek letters, operators, fractions, square roots,
/// superscripts, and subscripts) into readable Unicode mathematical typography via [formatTeX].
/// Inline expressions render as styled mathematical text, while display expressions
/// (`isDisplay: true`) render inside a centered, horizontally scrollable container with a subtle
/// surface tint and border.
class AgentMathView extends StatelessWidget {
  /// Creates an [AgentMathView] for the given LaTeX [tex] source.
  const AgentMathView({super.key, required this.tex, this.isDisplay = false, this.style});

  /// Raw LaTeX expression without enclosing delimiters (`\(…\)`, `\[…\]`, `$…$`, `$$…$$`).
  final String tex;

  /// Whether to render as a centered display block (`true`) or an inline expression (`false`).
  final bool isDisplay;

  /// Optional base text style inherited from surrounding prose.
  final TextStyle? style;

  /// Formats common LaTeX [tex] constructs into readable Unicode mathematical typography.
  ///
  /// Handles Greek letters (`\alpha`..`\omega`, `\Gamma`..`\Omega`), standard operators
  /// (`\sum`, `\int`, `\infty`, `\pm`, `\times`, `\cdot`, `\leq`, `\geq`, `\neq`, `\approx`,
  /// `\rightarrow`, and more), fractions (`\frac{a}{b}`), roots (`\sqrt{x}`), superscripts
  /// (`^2`, `^{n+1}`), and subscripts (`_i`, `_0`).
  static String formatTeX(String tex) {
    var result = tex.trim();
    if (result.isEmpty) return '';

    // Normalize line breaks and remove purely presentational sizing/spacing macros.
    result = result.replaceAll(r'\\', '\n');
    result = result.replaceAll(_spacingMacroPattern, ' ');
    result = result.replaceAll(_sizingMacroPattern, '');

    // Unwrap text/font commands like \text{...}, \mathrm{...}, \mathbf{...}.
    result = _unwrapSingleArgMacros(result, _textWrappers);

    // Handle blackboard bold letters such as \mathbb{R}.
    result = _replaceSingleArgMacro(
      result,
      r'\mathbb',
      (inner) => _blackboardMap[inner.trim()] ?? inner.trim(),
    );

    // Handle \binom{n}{k}, \frac{a}{b}, \dfrac{a}{b}, \tfrac{a}{b}, and \sqrt[n]{x} / \sqrt{x}.
    result = _replaceBinaryMacro(result, r'\binom', (a, b) => 'C($a, $b)');
    for (final fracMacro in const [r'\frac', r'\dfrac', r'\tfrac']) {
      result = _replaceBinaryMacro(result, fracMacro, _formatFraction);
    }
    result = _replaceSqrt(result);

    // Replace escaped punctuation literals before symbol lookup.
    result = result
        .replaceAll(r'\{', '{')
        .replaceAll(r'\}', '}')
        .replaceAll(r'\%', '%')
        .replaceAll(r'\$', r'$')
        .replaceAll(r'\&', '&')
        .replaceAll(r'\_', '_');

    // Single-pass exact command lookup so prefixes like \le never corrupt \leq or \leftarrow.
    result = result.replaceAllMapped(_commandPattern, (match) {
      final token = match[0]!;
      return _symbolMap[token] ?? token;
    });

    // Convert superscripts and subscripts into Unicode where every character maps cleanly.
    result = _replaceScripts(result, '^', _superscriptMap);
    result = _replaceScripts(result, '_', _subscriptMap);

    // Strip any leftover bare grouping braces and collapse redundant horizontal spaces.
    result = result.replaceAll('{', '').replaceAll('}', '');
    result = result
        .split('\n')
        .map((line) => line.replaceAll(_multiSpacePattern, ' ').trim())
        .join('\n')
        .trim();

    return result;
  }

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme(
      child: Builder(
        builder: (context) {
          final colors = context.streamColorScheme;
          final textTheme = context.streamTextTheme;
          final formatted = formatTeX(tex);

          final baseStyle = style ?? textTheme.bodyDefault.copyWith(color: colors.textPrimary);
          final mathStyle = baseStyle.copyWith(
            fontFamilyFallback: const ['serif', 'Georgia', 'Times New Roman', 'monospace'],
            letterSpacing: 0.2,
          );

          if (!isDisplay) {
            return Text(formatted, style: mathStyle);
          }

          final displayStyle = mathStyle.copyWith(
            fontSize: (mathStyle.fontSize ?? 15) * 1.08,
            height: 1.45,
          );

          return Container(
            width: double.infinity,
            margin: const EdgeInsets.symmetric(vertical: 6),
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
            decoration: BoxDecoration(
              color: colors.backgroundSurfaceSubtle,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: colors.borderSubtle),
            ),
            child: Center(
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Text(formatted, style: displayStyle, textAlign: TextAlign.center),
              ),
            ),
          );
        },
      ),
    );
  }

  static final RegExp _commandPattern = RegExp(r'\\[a-zA-Z]+');
  static final RegExp _multiSpacePattern = RegExp(r'[ \t]{2,}');
  static final RegExp _spacingMacroPattern = RegExp(r'\\(?:quad|qquad|[,;:!])');
  static final RegExp _sizingMacroPattern = RegExp(
    r'\\(?:left|right|displaystyle|textstyle|scriptstyle|bigl|bigr|Bigl|Bigr|biggl|biggr)\b',
  );

  static const List<String> _textWrappers = <String>[
    r'\text',
    r'\textrm',
    r'\textbf',
    r'\textit',
    r'\mathrm',
    r'\mathbf',
    r'\mathit',
    r'\mathsf',
    r'\mathtt',
    r'\operatorname',
  ];

  static String _formatFraction(String numerator, String denominator) {
    final numFormatted = formatTeX(numerator);
    final denFormatted = formatTeX(denominator);
    final numPart = _needsParens(numFormatted) ? '($numFormatted)' : numFormatted;
    final denPart = _needsParens(denFormatted) ? '($denFormatted)' : denFormatted;
    return '$numPart/$denPart';
  }

  static bool _needsParens(String expr) {
    if (expr.length <= 1) return false;
    return RegExp(r'[\s+\-*/=<>]').hasMatch(expr);
  }

  static String _unwrapSingleArgMacros(String input, List<String> macros) {
    var current = input;
    for (final macro in macros) {
      current = _replaceSingleArgMacro(current, macro, (inner) => inner);
    }
    return current;
  }

  static String _replaceSingleArgMacro(
    String input,
    String macro,
    String Function(String inner) transform,
  ) {
    final buffer = StringBuffer();
    var i = 0;
    while (i < input.length) {
      final index = input.indexOf(macro, i);
      if (index < 0) {
        buffer.write(input.substring(i));
        break;
      }
      final afterMacro = index + macro.length;
      if (afterMacro < input.length && _isAsciiLetter(input.codeUnitAt(afterMacro))) {
        buffer.write(input.substring(i, afterMacro));
        i = afterMacro;
        continue;
      }
      final arg = _readBracedArg(input, afterMacro);
      if (arg == null) {
        buffer.write(input.substring(i, afterMacro));
        i = afterMacro;
        continue;
      }
      buffer.write(input.substring(i, index));
      buffer.write(transform(arg.content));
      i = arg.nextIndex;
    }
    return buffer.toString();
  }

  static String _replaceBinaryMacro(
    String input,
    String macro,
    String Function(String first, String second) transform,
  ) {
    var current = input;
    var guard = 0;
    while (guard++ < 32) {
      final buffer = StringBuffer();
      var i = 0;
      var changed = false;
      while (i < current.length) {
        final index = current.indexOf(macro, i);
        if (index < 0) {
          buffer.write(current.substring(i));
          break;
        }
        final afterMacro = index + macro.length;
        if (afterMacro < current.length && _isAsciiLetter(current.codeUnitAt(afterMacro))) {
          buffer.write(current.substring(i, afterMacro));
          i = afterMacro;
          continue;
        }
        final first = _readBracedArg(current, afterMacro);
        final second = first == null ? null : _readBracedArg(current, first.nextIndex);
        if (first == null || second == null) {
          buffer.write(current.substring(i, afterMacro));
          i = afterMacro;
          continue;
        }
        buffer.write(current.substring(i, index));
        buffer.write(transform(first.content, second.content));
        i = second.nextIndex;
        changed = true;
      }
      current = buffer.toString();
      if (!changed) break;
    }
    return current;
  }

  static String _replaceSqrt(String input) {
    const macro = r'\sqrt';
    var current = input;
    var guard = 0;
    while (guard++ < 32) {
      final buffer = StringBuffer();
      var i = 0;
      var changed = false;
      while (i < current.length) {
        final index = current.indexOf(macro, i);
        if (index < 0) {
          buffer.write(current.substring(i));
          break;
        }
        var cursor = index + macro.length;
        if (cursor < current.length && _isAsciiLetter(current.codeUnitAt(cursor))) {
          buffer.write(current.substring(i, cursor));
          i = cursor;
          continue;
        }
        cursor = _skipSpaces(current, cursor);
        String? degree;
        if (cursor < current.length && current[cursor] == '[') {
          final closeBracket = current.indexOf(']', cursor + 1);
          if (closeBracket > cursor) {
            degree = current.substring(cursor + 1, closeBracket).trim();
            cursor = closeBracket + 1;
          }
        }
        final arg = _readBracedArg(current, cursor);
        if (arg == null) {
          buffer.write(current.substring(i, index + macro.length));
          i = index + macro.length;
          continue;
        }
        buffer.write(current.substring(i, index));
        final inner = formatTeX(arg.content);
        if (degree != null && degree.isNotEmpty) {
          final mappedDegree = _mapChars(degree, _superscriptMap);
          buffer.write(mappedDegree != null ? '$mappedDegree√($inner)' : '$degree√($inner)');
        } else {
          buffer.write('√($inner)');
        }
        i = arg.nextIndex;
        changed = true;
      }
      current = buffer.toString();
      if (!changed) break;
    }
    return current;
  }

  static String _replaceScripts(String input, String marker, Map<String, String> mapping) {
    final buffer = StringBuffer();
    var i = 0;
    while (i < input.length) {
      if (input[i] != marker || i + 1 >= input.length) {
        buffer.write(input[i]);
        i++;
        continue;
      }

      if (input[i + 1] == '{') {
        final arg = _readBracedArg(input, i + 1);
        if (arg != null) {
          final inner = arg.content.trim();
          final mapped = _mapChars(inner, mapping);
          buffer.write(mapped ?? '$marker($inner)');
          i = arg.nextIndex;
          continue;
        }
      }

      final nextChar = input[i + 1];
      final mapped = mapping[nextChar];
      if (mapped != null) {
        buffer.write(mapped);
        i += 2;
      } else {
        buffer.write(marker);
        i++;
      }
    }
    return buffer.toString();
  }

  static String? _mapChars(String input, Map<String, String> mapping) {
    if (input.isEmpty) return null;
    final buffer = StringBuffer();
    for (var i = 0; i < input.length; i++) {
      final ch = input[i];
      if (ch == ' ') continue;
      final replacement = mapping[ch];
      if (replacement == null) return null;
      buffer.write(replacement);
    }
    return buffer.toString();
  }

  static ({String content, int nextIndex})? _readBracedArg(String input, int start) {
    final open = _skipSpaces(input, start);
    if (open >= input.length || input[open] != '{') return null;
    var depth = 0;
    for (var i = open; i < input.length; i++) {
      final ch = input[i];
      if (ch == r'\' && i + 1 < input.length) {
        i++;
        continue;
      }
      if (ch == '{') {
        depth++;
      } else if (ch == '}') {
        depth--;
        if (depth == 0) {
          return (content: input.substring(open + 1, i), nextIndex: i + 1);
        }
      }
    }
    return null;
  }

  static int _skipSpaces(String input, int index) {
    var i = index;
    while (i < input.length && (input[i] == ' ' || input[i] == '\t')) {
      i++;
    }
    return i;
  }

  static bool _isAsciiLetter(int codeUnit) =>
      (codeUnit >= 0x41 && codeUnit <= 0x5A) || (codeUnit >= 0x61 && codeUnit <= 0x7A);

  static const Map<String, String> _blackboardMap = <String, String>{
    'C': 'ℂ',
    'N': 'ℕ',
    'Q': 'ℚ',
    'R': 'ℝ',
    'Z': 'ℤ',
  };

  static const Map<String, String> _symbolMap = <String, String>{
    // Lowercase Greek
    r'\alpha': 'α',
    r'\beta': 'β',
    r'\gamma': 'γ',
    r'\delta': 'δ',
    r'\epsilon': 'ε',
    r'\varepsilon': 'ε',
    r'\zeta': 'ζ',
    r'\eta': 'η',
    r'\theta': 'θ',
    r'\vartheta': 'ϑ',
    r'\iota': 'ι',
    r'\kappa': 'κ',
    r'\lambda': 'λ',
    r'\mu': 'μ',
    r'\nu': 'ν',
    r'\xi': 'ξ',
    r'\pi': 'π',
    r'\varpi': 'ϖ',
    r'\rho': 'ρ',
    r'\varrho': 'ϱ',
    r'\sigma': 'σ',
    r'\varsigma': 'ς',
    r'\tau': 'τ',
    r'\upsilon': 'υ',
    r'\phi': 'φ',
    r'\varphi': 'φ',
    r'\chi': 'χ',
    r'\psi': 'ψ',
    r'\omega': 'ω',
    // Uppercase Greek
    r'\Gamma': 'Γ',
    r'\Delta': 'Δ',
    r'\Theta': 'Θ',
    r'\Lambda': 'Λ',
    r'\Xi': 'Ξ',
    r'\Pi': 'Π',
    r'\Sigma': 'Σ',
    r'\Upsilon': 'Υ',
    r'\Phi': 'Φ',
    r'\Psi': 'Ψ',
    r'\Omega': 'Ω',
    // Calculus & big operators
    r'\sum': '∑',
    r'\prod': '∏',
    r'\int': '∫',
    r'\iint': '∬',
    r'\iiint': '∭',
    r'\oint': '∮',
    r'\partial': '∂',
    r'\nabla': '∇',
    r'\infty': '∞',
    // Binary operators
    r'\pm': '±',
    r'\mp': '∓',
    r'\times': '×',
    r'\div': '÷',
    r'\cdot': '·',
    r'\ast': '∗',
    r'\circ': '∘',
    r'\bullet': '•',
    r'\oplus': '⊕',
    r'\otimes': '⊗',
    // Relations
    r'\leq': '≤',
    r'\le': '≤',
    r'\geq': '≥',
    r'\ge': '≥',
    r'\neq': '≠',
    r'\ne': '≠',
    r'\approx': '≈',
    r'\equiv': '≡',
    r'\sim': '∼',
    r'\simeq': '≃',
    r'\cong': '≅',
    r'\propto': '∝',
    r'\ll': '≪',
    r'\gg': '≫',
    // Arrows
    r'\rightarrow': '→',
    r'\to': '→',
    r'\leftarrow': '←',
    r'\gets': '←',
    r'\leftrightarrow': '↔',
    r'\Rightarrow': '⇒',
    r'\implies': '⇒',
    r'\Leftarrow': '⇐',
    r'\Leftrightarrow': '⇔',
    r'\iff': '⇔',
    r'\mapsto': '↦',
    // Sets & logic
    r'\in': '∈',
    r'\notin': '∉',
    r'\ni': '∋',
    r'\subset': '⊂',
    r'\subseteq': '⊆',
    r'\supset': '⊃',
    r'\supseteq': '⊇',
    r'\cup': '∪',
    r'\cap': '∩',
    r'\emptyset': '∅',
    r'\varnothing': '∅',
    r'\forall': '∀',
    r'\exists': '∃',
    r'\neg': '¬',
    r'\lnot': '¬',
    r'\land': '∧',
    r'\wedge': '∧',
    r'\lor': '∨',
    r'\vee': '∨',
    r'\therefore': '∴',
    r'\because': '∵',
    // Misc
    r'\dots': '…',
    r'\ldots': '…',
    r'\cdots': '⋯',
    r'\angle': '∠',
    r'\degree': '°',
    r'\perp': '⊥',
    r'\parallel': '∥',
    r'\prime': '′',
    r'\hbar': 'ℏ',
  };

  static const Map<String, String> _superscriptMap = <String, String>{
    '0': '⁰',
    '1': '¹',
    '2': '²',
    '3': '³',
    '4': '⁴',
    '5': '⁵',
    '6': '⁶',
    '7': '⁷',
    '8': '⁸',
    '9': '⁹',
    '+': '⁺',
    '-': '⁻',
    '=': '⁼',
    '(': '⁽',
    ')': '⁾',
    'a': 'ᵃ',
    'b': 'ᵇ',
    'c': 'ᶜ',
    'd': 'ᵈ',
    'e': 'ᵉ',
    'f': 'ᶠ',
    'g': 'ᵍ',
    'h': 'ʰ',
    'i': 'ⁱ',
    'j': 'ʲ',
    'k': 'ᵏ',
    'l': 'ˡ',
    'm': 'ᵐ',
    'n': 'ⁿ',
    'o': 'ᵒ',
    'p': 'ᵖ',
    'r': 'ʳ',
    's': 'ˢ',
    't': 'ᵗ',
    'u': 'ᵘ',
    'v': 'ᵛ',
    'w': 'ʷ',
    'x': 'ˣ',
    'y': 'ʸ',
    'z': 'ᶻ',
  };

  static const Map<String, String> _subscriptMap = <String, String>{
    '0': '₀',
    '1': '₁',
    '2': '₂',
    '3': '₃',
    '4': '₄',
    '5': '₅',
    '6': '₆',
    '7': '₇',
    '8': '₈',
    '9': '₉',
    '+': '₊',
    '-': '₋',
    '=': '₌',
    '(': '₍',
    ')': '₎',
    'a': 'ₐ',
    'e': 'ₑ',
    'h': 'ₕ',
    'i': 'ᵢ',
    'j': 'ⱼ',
    'k': 'ₖ',
    'l': 'ₗ',
    'm': 'ₘ',
    'n': 'ₙ',
    'o': 'ₒ',
    'p': 'ₚ',
    'r': 'ᵣ',
    's': 'ₛ',
    't': 'ₜ',
    'u': 'ᵤ',
    'v': 'ᵥ',
    'x': 'ₓ',
  };
}
