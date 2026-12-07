// chat, flutter, rtc, state and ui are kept apart inside the package: each area is self-contained
// under lib/src/<area> and test/<area>, and the only way in from another area is its barrel.
// These tests keep that true: they read the directives of every file under lib/ and test/ and
// fail on one that reaches where it should not.
import 'dart:io';

import 'package:test/test.dart';

const _areas = ['chat', 'flutter', 'rtc', 'state', 'ui'];

/// What each area may import from another: chat, flutter and rtc nothing from siblings; state
/// coordinates chat, flutter and rtc through their barrels; ui builds Flutter widgets on top of
/// chat, flutter, rtc and state. All areas may import `package:stream_agents_core`.
const _reaches = {
  'chat': <String>[],
  'flutter': <String>[],
  'rtc': <String>[],
  'state': ['chat', 'flutter', 'rtc'],
  'ui': ['chat', 'flutter', 'rtc', 'state'],
};

/// The third-party packages only the areas listing them use. A package in no list is shared.
const _owned = {
  'chat': ['stream_chat', 'image'],
  'flutter': ['connectivity_plus'],
  'rtc': ['stream_video_flutter', 'image'],
  'state': ['stream_video_flutter'],
  'ui': ['stream_video_flutter', 'url_launcher'],
};

/// One directive, across lines, up to its semicolon: every quoted URI in it counts, so a
/// conditional import's alternatives are read too.
final _directive = RegExp(r'^\s*(?:import|export|part)\b[^;]*;', multiLine: true);
final _quoted = RegExp(r'''['"]([^'"]+)['"]''');
final _areaUri = RegExp(r'^package:stream_agents/src/(\w+)/');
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

/// The area a package:stream_agents URI is in, or null for the public library.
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

    expect(_directives('lib/')['lib/stream_agents.dart'], [
      'package:stream_agents_core/stream_agents_core.dart',
      'src/chat/chat.dart',
      'src/flutter/flutter.dart',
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
                uri != 'package:stream_agents/src/$other/$other.dart') {
              violations.add('[lib/$area forbidden cross-area import] $path: $uri');
            }
          }
          if (_areaOf(uri) == area ||
              uri.startsWith('package:stream_agents/stream_agents.dart') ||
              // A relative path out of the area is another area without its barrel.
              _leavesArea(path, uri, area)) {
            violations.add('[lib/$area non-relative, public, or escaping import] $path: $uri');
          }
          if (_ownersOf(uri) case final owners when owners.isNotEmpty && !owners.contains(area)) {
            violations.add('[lib/$area foreign third-party package] $path: $uri');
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
            !_areas.any((area) => path.startsWith('test/$area/')))
          '[stray test file] $path',
    ];

    for (final area in _areas) {
      final files = _directives('test/$area/');
      for (final MapEntry(key: path, value: uris) in files.entries) {
        for (final uri in uris) {
          if ((_packageOf(uri) == 'stream_agents' &&
                  uri != 'package:stream_agents/stream_agents.dart' &&
                  _areaOf(uri) != area &&
                  !_reaches[area]!.any(
                    (other) => uri == 'package:stream_agents/src/$other/$other.dart',
                  )) ||
              _leavesArea(path, uri, area)) {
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
}

/// The areas that own the package [uri] is from, empty when none does.
Set<String> _ownersOf(String uri) {
  final package = _packageOf(uri);
  return {
    for (final MapEntry(key: area, value: packages) in _owned.entries)
      if (packages.contains(package)) area,
  };
}

/// Whether a relative [uri] in the file at [path] climbs out of [area]'s directory.
bool _leavesArea(String path, String uri, String area) {
  if (uri.contains(':')) return false;
  final root = path.startsWith('lib/') ? 'lib/src/$area' : 'test/$area';
  final resolved = Uri.parse(path).resolve(uri).path;
  return !resolved.startsWith('$root/');
}
