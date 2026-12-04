import 'dart:convert';
import 'dart:typed_data';

import 'package:meta/meta.dart';

import 'errors.dart';

/// A voice note or audio clip handed to the model alongside or instead of a question.
///
/// The router transcribes the audio and answers what was said, after any written text when both
/// are sent. Pass a public HTTP(S) URL or encode local bytes with [AudioNotes.fromBytes].
@immutable
final class AgentAudio {
  /// Creates an audio attachment from [url].
  const AgentAudio(this.url);

  /// A public HTTP(S) URL or a base64 audio data URI (such as `data:audio/mp4;base64,...`),
  /// at most [AudioNotes.maxBytes] in size.
  final String url;

  /// Returns a copy of this audio attachment with [url] optionally replaced.
  AgentAudio copyWith({String? url}) => AgentAudio(url ?? this.url);

  @override
  bool operator ==(Object other) =>
      identical(this, other) || other is AgentAudio && other.url == url;

  @override
  int get hashCode => url.hashCode;

  @override
  String toString() => 'AgentAudio($url)';
}

/// Pure-Dart helpers for encoding voice notes as inline audio data URIs for the router.
abstract final class AudioNotes {
  /// Maximum audio payload size accepted by the router (8 MiB).
  static const int maxBytes = 8 * 1024 * 1024;

  static const _defaultMimeType = 'audio/mp4';

  static final _validMime = RegExp(r'^[a-z0-9][a-z0-9!#$&^_.+-]*/[a-z0-9][a-z0-9!#$&^_.+-]*$');
  static final _queryOrFragment = RegExp(r'[?#]');
  static final _pathSeparator = RegExp(r'[/\\]');

  static const _mimeTypes = <String, String>{
    'm4a': 'audio/mp4',
    'mp4': 'audio/mp4',
    'mp3': 'audio/mpeg',
    'wav': 'audio/wav',
    'ogg': 'audio/ogg',
    'opus': 'audio/ogg',
    'webm': 'audio/webm',
    'aac': 'audio/aac',
  };

  /// Encodes raw audio [bytes] as a base64 data URI [AgentAudio] (`data:<mime>;base64,...`).
  ///
  /// Parameters appended to [mimeType] (such as `; codecs=opus`) are stripped and the type is
  /// normalized to lowercase; an empty [mimeType] defaults to `audio/mp4`.
  ///
  /// Throws a [ConfigurationException] if [bytes] is empty, exceeds [maxBytes], or [mimeType] is
  /// not a valid MIME type.
  static AgentAudio fromBytes(Uint8List bytes, {String mimeType = _defaultMimeType}) {
    if (bytes.isEmpty) {
      throw const ConfigurationException('audio note is empty');
    }
    if (bytes.length > maxBytes) {
      throw ConfigurationException(
        'audio note exceeds the ${maxBytes ~/ (1024 * 1024)} MiB limit (${bytes.length} bytes)',
      );
    }
    final base = mimeType.split(';').first.trim().toLowerCase();
    final cleanMime = base.isEmpty ? _defaultMimeType : base;
    if (!_validMime.hasMatch(cleanMime)) {
      throw ConfigurationException('invalid audio MIME type: $mimeType');
    }
    return AgentAudio('data:$cleanMime;base64,${base64Encode(bytes)}');
  }

  /// Infers an audio MIME type from the file extension of [pathOrName], or returns null when the
  /// extension is unrecognized.
  ///
  /// Supports `.m4a`, `.mp4` (`audio/mp4`), `.mp3` (`audio/mpeg`), `.wav` (`audio/wav`), `.ogg`,
  /// `.opus` (`audio/ogg`), `.webm` (`audio/webm`), and `.aac` (`audio/aac`).
  static String? inferMimeType(String pathOrName) {
    var cleaned = pathOrName.trim();
    if (cleaned.isEmpty) return null;
    final queryOrFragment = cleaned.indexOf(_queryOrFragment);
    if (queryOrFragment >= 0) {
      cleaned = cleaned.substring(0, queryOrFragment);
    }
    final lastSlash = cleaned.lastIndexOf(_pathSeparator);
    final fileName = lastSlash >= 0 ? cleaned.substring(lastSlash + 1) : cleaned;
    final dot = fileName.lastIndexOf('.');
    if (dot <= 0 || dot == fileName.length - 1) return null;
    return _mimeTypes[fileName.substring(dot + 1).toLowerCase()];
  }

  /// Returns whether [pathOrName] has a recognized audio file extension supported by
  /// [inferMimeType].
  static bool isAudioPath(String pathOrName) => inferMimeType(pathOrName) != null;
}
