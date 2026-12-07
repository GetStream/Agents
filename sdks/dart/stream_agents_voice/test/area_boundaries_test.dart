// rtc, state and ui are kept apart inside `stream_agents_voice`: each area is self-contained
// under lib/src/<area> and test/<area>, and the only way in from another area is its barrel.
// These tests also enforce strict cross-package encapsulation so `stream_agents_voice` only
// reaches `stream_agents` and `stream_agents_core` through their public barrels or `internal.dart`.
import 'dart:io';

import 'package:test/test.dart';

const _areas = ['rtc', 'state', 'ui'];

/// What each area may import from another: rtc nothing from siblings; state coordinates rtc
/// through its barrel; ui builds Flutter widgets on top of rtc and state.
const _reaches = {
  'rtc': <String>[],
  'state': ['rtc'],
  'ui': ['rtc', 'state'],
};

/// The third-party packages only the areas listing them use. A package in no list is shared.
const _owned = {
  'rtc': ['image'],
};

/// Packages `stream_agents_voice/lib/` must never import directly.
const _forbiddenDirectLibPackages = {'stream_chat', 'connectivity_plus'};

/// One directive, across lines, up to its semicolon: every quoted URI in it counts, so a
/// conditional import's alternatives are read too.
final _directive = RegExp(r'^\s*(?:import|export|part)\b[^;]*;', multiLine: true);
final _quoted = RegExp(r'''['"]([^'"]+)['"]''');
final _areaUri = RegExp(r'^package:stream_agents_voice/src/(\w+)/');
final _packageUri = RegExp(r'^package:([^/]+)/');

/// The package's root, which flutter test runs from.
final _root = Directory.current.absolute.uri;

/// The import, export and part URIs of every Dart file under [directory], by its path from the
/// package root with forward slashes.
Map<String, List<String>> _directives(String directory) => {
  for (final file in Directory.fromUri(_root.resolve(directory)).listSync(recursive: true))
    if (file is File && file.path.endsWith('.dart'))
      file.absolute.uri.path.substring(_root.path.length): [
        for (final directive in _directive.allMatches(file.readAsStringSync()))
          for (final uri in _quoted.allMatches(directive[0]!)) uri[1]!,
      ],
};

/// The area a package:stream_agents_voice URI is in, or null for the public library.
String? _areaOf(String uri) => _areaUri.firstMatch(uri)?[1];

/// The package a package: URI is from.
String? _packageOf(String uri) => _packageUri.firstMatch(uri)?[1];

void main() {
  test('lib/ enforces area membership, public exports, barrel boundaries, and third-party '
      'ownership', () {
    final violations = <String>[
      for (final path in _directives('lib/src/').keys)
        if (!_areas.any((area) => path.startsWith('lib/src/$area/'))) '[stray lib/src file] $path',
    ];

    expect(_directives('lib/')['lib/stream_agents_voice.dart'], [
      'package:stream_agents/stream_agents.dart',
      'src/rtc/rtc.dart',
      'src/state/state.dart',
      'src/ui/ui.dart',
    ]);

    for (final area in _areas) {
      final files = _directives('lib/src/$area/');
      for (final MapEntry(key: path, value: uris) in files.entries) {
        for (final uri in uris) {
          if (_areaOf(uri) case final other? when other != area) {
            if (!_reaches[area]!.contains(other) ||
                uri != 'package:stream_agents_voice/src/$other/$other.dart') {
              violations.add('[lib/$area forbidden cross-area import] $path: $uri');
            }
          }
          if (_areaOf(uri) == area ||
              uri.startsWith('package:stream_agents_voice/stream_agents_voice.dart') ||
              // A relative path out of the area is another area without its barrel.
              _leavesArea(path, uri, area)) {
            violations.add('[lib/$area non-relative, public, or escaping import] $path: $uri');
          }
          if (_ownersOf(uri) case final owners when owners.isNotEmpty && !owners.contains(area)) {
            violations.add('[lib/$area foreign third-party package] $path: $uri');
          }
          if (_packageOf(uri) case final pkg? when _forbiddenDirectLibPackages.contains(pkg)) {
            violations.add('[lib/$area forbidden direct dependency] $path: $uri');
          }
        }
      }
    }

    expect(violations, isEmpty);
  });

  test('test/ enforces area membership, allowed imports, and third-party ownership', () {
    const allowedTopLevel = {'test/area_boundaries_test.dart', 'test/quickstart_test.dart'};
    final violations = <String>[
      for (final path in _directives('test/').keys)
        if (!allowedTopLevel.contains(path) &&
            !path.startsWith('test/support/') &&
            !_areas.any((area) => path.startsWith('test/$area/')))
          '[stray test file] $path',
    ];

    for (final area in _areas) {
      final files = _directives('test/$area/');
      for (final MapEntry(key: path, value: uris) in files.entries) {
        for (final uri in uris) {
          if ((_packageOf(uri) == 'stream_agents_voice' &&
                  uri != 'package:stream_agents_voice/stream_agents_voice.dart' &&
                  _areaOf(uri) != area &&
                  !_reaches[area]!.any(
                    (other) => uri == 'package:stream_agents_voice/src/$other/$other.dart',
                  )) ||
              _leavesTestArea(path, uri, area)) {
            violations.add('[test/$area forbidden import] $path: $uri');
          }
          if (_ownersOf(uri) case final owners when owners.isNotEmpty && !owners.contains(area)) {
            violations.add('[test/$area foreign third-party package] $path: $uri');
          }
        }
      }
    }

    expect(violations, isEmpty);
  });

  test('never imports private src/ internals of stream_agents or stream_agents_core', () {
    final violations = <String>[];
    for (final directory in ['lib/', 'test/', 'example/']) {
      for (final MapEntry(key: path, value: uris) in _directives(directory).entries) {
        for (final uri in uris) {
          if (uri.startsWith('package:stream_agents/src/') ||
              uri.startsWith('package:stream_agents_core/src/')) {
            violations.add('[$path] forbidden cross-package src import: $uri');
          }
        }
      }
    }
    expect(violations, isEmpty);
  });
}

/// The areas that own the package [uri] is from, empty when none does.
Set<String> _ownersOf(String uri) {
  final package = _packageOf(uri);
  return {
    for (final MapEntry(key: area, value: packages) in _owned.entries)
      if (packages.contains(package)) area,
  };
}

/// Whether a relative [uri] in a `lib/src/<area>/` file climbs out of [area]'s directory.
bool _leavesArea(String path, String uri, String area) {
  if (uri.contains(':')) return false;
  final resolved = Uri.parse(path).resolve(uri).path;
  return !resolved.startsWith('lib/src/$area/');
}

/// Whether a relative [uri] in a `test/<area>/` file climbs outside [area] or `test/support/`.
bool _leavesTestArea(String path, String uri, String area) {
  if (uri.contains(':')) return false;
  final resolved = Uri.parse(path).resolve(uri).path;
  return !resolved.startsWith('test/$area/') && !resolved.startsWith('test/support/');
}
