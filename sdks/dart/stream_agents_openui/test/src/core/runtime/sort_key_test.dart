import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/runtime/sort_key.dart';
import 'package:stream_agents_openui/src/core/runtime/sort_key_table.g.dart';

void main() {
  test('folds case', () {
    expect(openUISortKey('Hello World'), 'hello world');
    expect(openUISortKey('123!@#'), '123!@#');
  });

  test('folds accents, stroked letters and ligatures', () {
    expect(openUISortKey('résumé'), 'resume');
    expect(openUISortKey('Günaydın'), 'gunaydin');
    expect(openUISortKey('Łukasz'), 'lukasz');
    expect(openUISortKey('Øystein'), 'oystein');
    expect(openUISortKey('Ægon'), 'aegon');
    expect(openUISortKey('Þór'), 'thor');
  });

  test('drops combining marks', () {
    expect(openUISortKey('éowyn'), 'eowyn');
  });

  test('folds a letter to what Unicode decomposes it into', () {
    expect(openUISortKey('Élodie'), 'elodie');
    expect(openUISortKey('Ǆemal'), 'dzemal');
    expect(openUISortKey('ﬁle'), 'file');
    expect(openUISortKey('ＡＢＣ'), 'abc');
    expect(openUISortKey('Ⓐ'), 'a');
  });

  test('folds a letter Unicode does not decompose to the base letter its name gives', () {
    expect(openUISortKey('Łódź'), 'lodz');
    expect(openUISortKey('Đorđe Ħal'), 'đorđe hal');
    expect(openUISortKey('Œuvre'), 'oeuvre');
    expect(openUISortKey('Ƒ'), 'f');
  });

  test('folds the letters neither rule reaches by the hand-written list', () {
    expect(openUISortKey('Straße'), 'strasse');
    expect(openUISortKey('STRAẞE'), 'strasse');
    expect(openUISortKey('Iıl'), 'iil');
    expect(openUISortKey('Ɛwe'), 'ewe');
    expect(openUISortKey('a\u00A0b'), 'a b');
  });

  test('leaves letters outside the folded Latin blocks as they are', () {
    expect(openUISortKey('Ωmega'), 'ωmega');
    expect(openUISortKey('Ж'), 'ж');
    expect(openUISortKey('ð'), 'ð');
  });

  // The table is generated; `uv run tool/generate_sort_key_table.py --check` in
  // `sdks/dart` says whether it is up to date. These are entries each rule makes.
  test('the generated table holds an entry of each rule', () {
    expect(sortKeyFolds[0x00E9], 'e'); // é, by decomposition.
    expect(sortKeyFolds[0x01C4], 'dz'); // Ǆ, by decomposition.
    expect(sortKeyFolds[0x24B6], 'a'); // Ⓐ, a circled letter.
    expect(sortKeyFolds[0x0141], 'l'); // Ł, by its name.
    expect(sortKeyFolds[0x00C6], 'ae'); // Æ, by its name.
    expect(sortKeyFolds[0x00DF], 'ss'); // ß, by hand.
    expect(sortKeyFolds[0x00FE], 'th'); // þ, by hand.
    expect(sortKeyFolds[0x00AA], isNull); // ª, a superscript, stays.
    expect(sortKeyFolds.values.every(RegExp(r'^([a-z]+| )$').hasMatch), isTrue);
  });

  test('keeps Japanese, Thai and the letters only Vietnamese writes', () {
    expect(openUISortKey('Hi こんにちは'), 'hi こんにちは');
    expect(openUISortKey('が'), 'が');
    expect(openUISortKey('สวัสดี'), 'สวัสดี');
    expect(openUISortKey('Tiếng Việt rất đẹp và phức tạp'), 'tiếng việt rất đẹp va phức tạp');
    expect(openUISortKey('Đăng'), 'đang');
  });

  test('trims straight apostrophes at either end, then white space', () {
    expect(openUISortKey("'Ali'"), 'ali');
    expect(openUISortKey("O'Brien"), "o'brien");
    expect(openUISortKey('’Ali'), '’ali');
    expect(openUISortKey("  'Ali'  "), "'ali'");
  });
}
