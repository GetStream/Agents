// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Lightweight, zero-dependency LaTeX math renderer designed for the `math` slot of
/// `streamAIComponentBuilders`.
///
/// Converts common LaTeX constructs (Greek letters, operators, fractions, square roots,
/// superscripts, and subscripts) into readable Unicode mathematical typography via [formatTeX].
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
  static String formatTeX(String tex) {
    var result = tex.trim();
    if (result.isEmpty) return '';

    result = result
        .replaceAll(r'\\', '\n')
        .replaceAll(_spacingMacroPattern, ' ')
        .replaceAll(_sizingMacroPattern, '');

    for (final macro in _textWrappers) {
      result = _replaceMacro(result, macro, (src, after) {
        final arg = _readBracedArg(src, after);
        return arg == null ? null : (text: arg.content, next: arg.next);
      });
    }

    result = _replaceMacro(result, r'\mathbb', (src, after) {
      final arg = _readBracedArg(src, after);
      if (arg == null) return null;
      final inner = arg.content.trim();
      return (text: _blackboardMap[inner] ?? inner, next: arg.next);
    });

    result = _replaceBinaryMacro(result, r'\binom', (a, b) => 'C($a, $b)');
    for (final frac in const [r'\frac', r'\dfrac', r'\tfrac']) {
      result = _replaceBinaryMacro(result, frac, _formatFraction);
    }
    result = _replaceMacro(result, r'\sqrt', _parseSqrt, repeat: true);

    result = result
        .replaceAll(r'\{', '{')
        .replaceAll(r'\}', '}')
        .replaceAll(r'\%', '%')
        .replaceAll(r'\$', r'$')
        .replaceAll(r'\&', '&')
        .replaceAll(r'\_', '_');

    result = result.replaceAllMapped(_commandPattern, (m) => _symbolMap[m[0]!] ?? m[0]!);
    result = _replaceScripts(result, '^', _superscriptMap);
    result = _replaceScripts(result, '_', _subscriptMap);

    return result
        .replaceAll('{', '')
        .replaceAll('}', '')
        .split('\n')
        .map((line) => line.replaceAll(_multiSpacePattern, ' ').trim())
        .join('\n')
        .trim();
  }

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme.builder(
      builder: (context) {
        final colors = context.streamColorScheme;
        final textTheme = context.streamTextTheme;
        final formatted = formatTeX(tex);
        final mathStyle = (style ?? textTheme.bodyDefault.copyWith(color: colors.textPrimary))
            .copyWith(
              fontFamilyFallback: const ['serif', 'Georgia', 'Times New Roman', 'monospace'],
              letterSpacing: 0.2,
            );

        if (!isDisplay) return Text(formatted, style: mathStyle);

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
              child: Text(
                formatted,
                style: mathStyle.copyWith(
                  fontSize: (mathStyle.fontSize ?? 15) * 1.08,
                  height: 1.45,
                ),
                textAlign: TextAlign.center,
              ),
            ),
          ),
        );
      },
    );
  }

  static final RegExp _commandPattern = RegExp(r'\\[a-zA-Z]+');
  static final RegExp _multiSpacePattern = RegExp(r'[ \t]{2,}');
  static final RegExp _spacingMacroPattern = RegExp(r'\\(?:quad|qquad|[,;:!])');
  static final RegExp _sizingMacroPattern = RegExp(
    r'\\(?:left|right|displaystyle|textstyle|scriptstyle|bigl|bigr|Bigl|Bigr|biggl|biggr)\b',
  );
  static final RegExp _opPattern = RegExp(r'[\s+\-*/=<>]');

  static const List<String> _textWrappers = [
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

  static String _formatFraction(String numSrc, String denSrc) {
    final n = formatTeX(numSrc);
    final d = formatTeX(denSrc);
    String wrap(String e) => e.length > 1 && _opPattern.hasMatch(e) ? '($e)' : e;
    return '${wrap(n)}/${wrap(d)}';
  }

  static String _replaceBinaryMacro(
    String input,
    String macro,
    String Function(String a, String b) transform,
  ) => _replaceMacro(input, macro, (src, after) {
    final first = _readBracedArg(src, after);
    final second = first == null ? null : _readBracedArg(src, first.next);
    if (first == null || second == null) return null;
    return (text: transform(first.content, second.content), next: second.next);
  }, repeat: true);

  static ({String text, int next})? _parseSqrt(String src, int after) {
    var cursor = _skipSpaces(src, after);
    String? degree;
    if (cursor < src.length && src[cursor] == '[') {
      final close = src.indexOf(']', cursor + 1);
      if (close > cursor) {
        degree = src.substring(cursor + 1, close).trim();
        cursor = close + 1;
      }
    }
    final arg = _readBracedArg(src, cursor);
    if (arg == null) return null;
    final inner = formatTeX(arg.content);
    final prefix = degree != null && degree.isNotEmpty
        ? (_mapChars(degree, _superscriptMap) ?? degree)
        : '';
    return (text: '$prefix√($inner)', next: arg.next);
  }

  static String _replaceMacro(
    String input,
    String macro,
    ({String text, int next})? Function(String src, int afterMacro) parse, {
    bool repeat = false,
  }) {
    var current = input;
    for (var pass = 0; pass < (repeat ? 32 : 1); pass++) {
      final buf = StringBuffer();
      var i = 0;
      var changed = false;
      while (i < current.length) {
        final idx = current.indexOf(macro, i);
        if (idx < 0) {
          buf.write(current.substring(i));
          break;
        }
        final after = idx + macro.length;
        final isPrefixOfLonger =
            after < current.length && _isAsciiLetter(current.codeUnitAt(after));
        final parsed = isPrefixOfLonger ? null : parse(current, after);
        if (parsed == null) {
          buf.write(current.substring(i, after));
          i = after;
          continue;
        }
        buf
          ..write(current.substring(i, idx))
          ..write(parsed.text);
        i = parsed.next;
        changed = true;
      }
      current = buf.toString();
      if (!changed) break;
    }
    return current;
  }

  static String _replaceScripts(String input, String marker, Map<String, String> mapping) {
    final buf = StringBuffer();
    var i = 0;
    while (i < input.length) {
      if (input[i] != marker || i + 1 >= input.length) {
        buf.write(input[i++]);
        continue;
      }
      if (input[i + 1] == '{') {
        final arg = _readBracedArg(input, i + 1);
        if (arg != null) {
          final inner = arg.content.trim();
          buf.write(_mapChars(inner, mapping) ?? '$marker($inner)');
          i = arg.next;
          continue;
        }
      }
      final mapped = mapping[input[i + 1]];
      if (mapped != null) {
        buf.write(mapped);
        i += 2;
      } else {
        buf.write(input[i++]);
      }
    }
    return buf.toString();
  }

  static String? _mapChars(String input, Map<String, String> mapping) {
    if (input.isEmpty) return null;
    final buf = StringBuffer();
    for (var i = 0; i < input.length; i++) {
      final ch = input[i];
      if (ch == ' ') continue;
      final mapped = mapping[ch];
      if (mapped == null) return null;
      buf.write(mapped);
    }
    return buf.toString();
  }

  static ({String content, int next})? _readBracedArg(String input, int start) {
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
      } else if (ch == '}' && --depth == 0) {
        return (content: input.substring(open + 1, i), next: i + 1);
      }
    }
    return null;
  }

  static int _skipSpaces(String s, int i) {
    while (i < s.length && (s[i] == ' ' || s[i] == '\t')) {
      i++;
    }
    return i;
  }

  static bool _isAsciiLetter(int c) => (c >= 0x41 && c <= 0x5A) || (c >= 0x61 && c <= 0x7A);

  static Map<String, String> _charPairs(String keys, String values) => {
    for (var i = 0; i < keys.length; i++) keys[i]: values[i],
  };

  static final Map<String, String> _superscriptMap = _charPairs(
    '0123456789+-=()abcdefghijklmnoprstuvwxyz',
    '⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖʳˢᵗᵘᵛʷˣʸᶻ',
  );

  static final Map<String, String> _subscriptMap = _charPairs(
    '0123456789+-=()aehijklmnoprstuvx',
    '₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓ',
  );

  static const Map<String, String> _blackboardMap = {
    'C': 'ℂ',
    'N': 'ℕ',
    'Q': 'ℚ',
    'R': 'ℝ',
    'Z': 'ℤ',
  };

  static Map<String, String> _parsePairs(String pairs) {
    final map = <String, String>{};
    for (final entry in pairs.split(' ')) {
      final sep = entry.indexOf(':');
      if (sep > 0) map[r'\' + entry.substring(0, sep)] = entry.substring(sep + 1);
    }
    return map;
  }

  static final Map<String, String> _symbolMap = _parsePairs(
    'alpha:α beta:β gamma:γ delta:δ epsilon:ε varepsilon:ε zeta:ζ eta:η theta:θ vartheta:ϑ '
    'iota:ι kappa:κ lambda:λ mu:μ nu:ν xi:ξ pi:π varpi:ϖ rho:ρ varrho:ϱ sigma:σ varsigma:ς '
    'tau:τ upsilon:υ phi:φ varphi:φ chi:χ psi:ψ omega:ω '
    'Gamma:Γ Delta:Δ Theta:Θ Lambda:Λ Xi:Ξ Pi:Π Sigma:Σ Upsilon:Υ Phi:Φ Psi:Ψ Omega:Ω '
    'sum:∑ prod:∏ int:∫ iint:∬ iiint:∭ oint:∮ partial:∂ nabla:∇ infty:∞ '
    'pm:± mp:∓ times:× div:÷ cdot:· ast:∗ circ:∘ bullet:• oplus:⊕ otimes:⊗ '
    'leq:≤ le:≤ geq:≥ ge:≥ neq:≠ ne:≠ approx:≈ equiv:≡ sim:∼ simeq:≃ cong:≅ propto:∝ ll:≪ gg:≫ '
    'rightarrow:→ to:→ leftarrow:← gets:← leftrightarrow:↔ Rightarrow:⇒ implies:⇒ Leftarrow:⇐ '
    'Leftrightarrow:⇔ iff:⇔ mapsto:↦ '
    'in:∈ notin:∉ ni:∋ subset:⊂ subseteq:⊆ supset:⊃ supseteq:⊇ cup:∪ cap:∩ emptyset:∅ '
    'varnothing:∅ forall:∀ exists:∃ neg:¬ lnot:¬ land:∧ wedge:∧ lor:∨ vee:∨ therefore:∴ because:∵ '
    'dots:… ldots:… cdots:⋯ angle:∠ degree:° perp:⊥ parallel:∥ prime:′ hbar:ℏ',
  );
}
