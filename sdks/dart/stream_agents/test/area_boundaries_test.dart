// chat, flutter, state and ui are kept apart inside the package: each area is self-contained
// under lib/src/<area> and test/<area>, and the only way in from another area is its barrel.
// These tests keep that true and enforce that `stream_agents` stays completely free of WebRTC /
// Stream Video dependencies.
import 'dart:io';

import 'package:test/test.dart';
import 'package:yaml/yaml.dart';

const _areas = ['chat', 'flutter', 'state', 'ui'];

/// What each area may import from another: chat and flutter nothing from siblings; state
/// coordinates chat and flutter through their barrels; ui builds Flutter widgets on top of
/// chat, flutter and state. All areas may import `package:stream_agents_core`.
const _reaches = {
  'chat': <String>[],
  'flutter': <String>[],
  'state': ['chat', 'flutter'],
  'ui': ['chat', 'flutter', 'state'],
};

/// The third-party packages only the areas listing them use. A package in no list is shared.
const _owned = {
  'chat': ['stream_chat', 'image'],
  'flutter': ['connectivity_plus'],
  'ui': ['url_launcher'],
};

/// Voice / WebRTC packages that must never enter `stream_agents`.
const _forbiddenWebRtcPackages = {
  'stream_video_flutter',
  'stream_video',
  'stream_webrtc_flutter',
  'flutter_webrtc',
  'stream_agents_voice',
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
  test('lib/ enforces area membership, public & internal exports, barrel boundaries, and '
      'third-party ownership', () {
    final violations = <String>[
      for (final path in _directives('lib/src/').keys)
        if (!_areas.any((area) => path.startsWith('lib/src/$area/'))) '[stray lib/src file] $path',
    ];

    final topLevel = _directives('lib/');
    expect(topLevel['lib/stream_agents.dart'], [
      'package:stream_agents_core/stream_agents_core.dart',
      'src/chat/chat.dart',
      'src/flutter/flutter.dart',
      'src/state/state.dart',
      'src/ui/ui.dart',
    ]);
    expect(topLevel['lib/internal.dart'], [
      'src/state/ai_session_controller.dart',
      'src/ui/_stream_theme_scope.dart',
      'src/ui/agent_error_view.dart',
    ]);

    for (final area in _areas) {
      final files = _directives('lib/src/$area/');
      for (final MapEntry(key: path, value: uris) in files.entries) {
        for (final uri in uris) {
          if (uri.startsWith('package:stream_agents_core/src/')) {
            violations.add('[lib/$area reaches into stream_agents_core/src] $path: $uri');
          }
          if (_areaOf(uri) case final other? when other != area) {
            if (!_reaches[area]!.contains(other) ||
                uri != 'package:stream_agents/src/$other/$other.dart') {
              violations.add('[lib/$area forbidden cross-area import] $path: $uri');
            }
          }
          if (_areaOf(uri) == area ||
              uri.startsWith('package:stream_agents/stream_agents.dart') ||
              uri.startsWith('package:stream_agents/internal.dart') ||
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
            !path.startsWith('test/support/') &&
            !_areas.any((area) => path.startsWith('test/$area/')))
          '[stray test file] $path',
    ];

    for (final area in _areas) {
      final files = _directives('test/$area/');
      for (final MapEntry(key: path, value: uris) in files.entries) {
        for (final uri in uris) {
          if (uri.startsWith('package:stream_agents_core/src/')) {
            violations.add('[test/$area reaches into stream_agents_core/src] $path: $uri');
          }
          if ((_packageOf(uri) == 'stream_agents' &&
                  uri != 'package:stream_agents/stream_agents.dart' &&
                  _areaOf(uri) != area &&
                  !_reaches[area]!.any(
                    (other) => uri == 'package:stream_agents/src/$other/$other.dart',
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

  test(
    'has zero WebRTC or Stream Video dependencies in pubspec.yaml, lib/, test/, and example/',
    () {
      final pubspec =
          loadYaml(File.fromUri(_root.resolve('pubspec.yaml')).readAsStringSync()) as YamlMap;
      final violations = <String>[];

      for (final section in ['dependencies', 'dev_dependencies']) {
        final deps = pubspec[section] as YamlMap?;
        if (deps == null) continue;
        for (final dep in deps.keys.cast<String>()) {
          if (_forbiddenWebRtcPackages.contains(dep)) {
            violations.add('[pubspec.yaml $section] forbidden WebRTC dependency: $dep');
          }
        }
      }

      for (final directory in ['lib/', 'test/', 'example/']) {
        for (final MapEntry(key: path, value: uris) in _directives(directory).entries) {
          for (final uri in uris) {
            final pkg = _packageOf(uri);
            if (pkg != null && _forbiddenWebRtcPackages.contains(pkg)) {
              violations.add('[$path] forbidden WebRTC import: $uri');
            }
          }
        }
      }

      expect(violations, isEmpty);
    },
  );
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
