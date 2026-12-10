/// The sort key `@Sort` compares text by, folding case and accents.
///
/// Internal to the package.
@internal
library;

import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/core/runtime/sort_key_table.g.dart';

const _maxAscii = 0x7F;
const _apostrophe = 0x0027;

/// The key [value] sorts by: lower case, its accents and ligatures folded
/// (`Łukasz` → `lukasz`, `Ægon` → `aegon`), and trimmed of the `'` at either end,
/// then of white space.
///
/// Japanese, Thai and the letters only Vietnamese writes keep their marks, as
/// Stream's API orders names. Other Latin letters fold by [sortKeyFolds], a
/// table generated from Unicode's data by `sdks/dart/tool/generate_sort_key_table.py`.
String openUISortKey(String value) {
  if (value.isEmpty) return value;

  // `_foldRune` is the identity below U+0080, so ASCII is already folded.
  final folded = _isAscii(value) ? value : value.runes.map(_foldRune).join();
  return _trimApostropheEdges(folded.toLowerCase()).trim();
}

bool _isAscii(String value) {
  for (var index = 0; index < value.length; index++) {
    if (value.codeUnitAt(index) > _maxAscii) return false;
  }
  return true;
}

// The sort form of `rune`: ASCII and the preserved scripts pass through, a
// combining mark drops, and a Latin letter folds to the ASCII letters it is
// built from.
String _foldRune(int rune) {
  if (rune <= _maxAscii) return String.fromCharCode(rune);
  if (rune >= 0x3040 && rune <= 0x30FF) return String.fromCharCode(rune); // Hiragana and Katakana.
  if (rune >= 0x0E00 && rune <= 0x0E7F) return String.fromCharCode(rune); // Thai.
  if (_isVietnameseSpecificRune(rune)) return String.fromCharCode(rune);
  if (rune >= 0x0300 && rune <= 0x036F) return ''; // Combining Diacritical Marks.
  return sortKeyFolds[rune] ?? String.fromCharCode(rune);
}

// Trims the U+0027 apostrophes at either end; the curly ones stay, as the
// API's own `IsApostrophe` leaves them.
String _trimApostropheEdges(String value) {
  var start = 0;
  var end = value.length;
  while (start < end && value.codeUnitAt(start) == _apostrophe) {
    start += 1;
  }
  while (end > start && value.codeUnitAt(end - 1) == _apostrophe) {
    end -= 1;
  }
  if (start == 0 && end == value.length) return value;
  return value.substring(start, end);
}

// The tone-marked Latin block and Đ/đ, Ơ/ơ, Ư/ư.
bool _isVietnameseSpecificRune(int rune) =>
    (rune >= 0x1EA0 && rune <= 0x1EF1) ||
    rune == 0x0110 ||
    rune == 0x0111 ||
    rune == 0x01A0 ||
    rune == 0x01A1 ||
    rune == 0x01AF ||
    rune == 0x01B0;
