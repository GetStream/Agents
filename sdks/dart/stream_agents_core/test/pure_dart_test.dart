// stream_agents_core is strictly pure Dart and portable across VM, CLI, server, and web targets:
// lib/ may only import portable dart:* libraries plus http, meta, and web_socket (never dart:io,
// never Flutter, and never stream_agents).
import 'dart:io';

import 'package:test/test.dart';

/// What lib/ may import besides its own relative files: libraries available on every Dart platform
/// (browsers included), and the portable packages stream_agents_core depends on.
const _portable = [
  'dart:async',
  'dart:collection',
  'dart:convert',
  'dart:math',
  'dart:typed_data',
  'package:http/',
  'package:meta/',
  'package:web_socket/',
];

/// What tests keep out so the entire test suite runs with plain `dart test` (no Flutter).
const _notInPureTests = ['package:flutter/', 'package:flutter_test/', 'package:stream_agents/'];

final _directive = RegExp(r'^\s*(?:import|export|part)\b[^;]*;', multiLine: true);
final _quoted = RegExp(r'''['"]([^'"]+)['"]''');

final _root = Directory.current.absolute.uri;

Map<String, List<String>> _directives(String directory) => {
  for (final file in Directory.fromUri(_root.resolve(directory)).listSync(recursive: true))
    if (file is File && file.path.endsWith('.dart'))
      file.absolute.uri.path.substring(_root.path.length): [
        for (final directive in _directive.allMatches(file.readAsStringSync()))
          for (final uri in _quoted.allMatches(directive[0]!)) uri[1]!,
      ],
};

void main() {
  test('lib/ imports only portable dart:* libraries and core dependencies', () {
    final wrong = [
      for (final MapEntry(key: path, value: uris) in _directives('lib/').entries)
        for (final uri in uris)
          if (uri.contains(':') && !_portable.any(uri.startsWith)) '$path: $uri',
    ];
    expect(wrong, isEmpty);
  });

  test('tests run without Flutter or stream_agents', () {
    final wrong = [
      for (final MapEntry(key: path, value: uris) in _directives('test/').entries)
        for (final uri in uris)
          if (_notInPureTests.any(uri.startsWith)) '$path: $uri',
    ];
    expect(wrong, isEmpty);
  });
}
