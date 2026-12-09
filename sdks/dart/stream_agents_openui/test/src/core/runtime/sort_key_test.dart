import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/runtime/sort_key.dart';

// The cases of `stream_core`'s `normalizeStringForSort`, whose behaviour the
// key keeps.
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
