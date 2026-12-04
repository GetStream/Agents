import 'dart:convert';
import 'dart:typed_data';

import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:test/test.dart';

import 'support/fixtures.dart';
import 'support/router.dart';

void main() {
  test(
    'AudioNotes encodes bytes, infers MIME types, validates bounds, and AgentAudio has value semantics',
    () {
      expect(AudioNotes.maxBytes, 8 * 1024 * 1024);

      final sample = Uint8List.fromList([0, 1, 2, 3, 255]);
      final defaultAudio = AudioNotes.fromBytes(sample);
      expect(defaultAudio.url, 'data:audio/mp4;base64,${base64Encode(sample)}');

      final cleaned = AudioNotes.fromBytes(sample, mimeType: '  AUDIO/WEBM; codecs=opus ');
      expect(cleaned.url, 'data:audio/webm;base64,${base64Encode(sample)}');

      final fallback = AudioNotes.fromBytes(sample, mimeType: '   ');
      expect(fallback, defaultAudio);

      expect(() => AudioNotes.fromBytes(Uint8List(0)), throwsA(isA<ConfigurationException>()));
      expect(
        () => AudioNotes.fromBytes(Uint8List(AudioNotes.maxBytes + 1)),
        throwsA(isA<ConfigurationException>()),
      );
      expect(
        () => AudioNotes.fromBytes(sample, mimeType: 'not a mime'),
        throwsA(isA<ConfigurationException>()),
      );

      // Exact limit is accepted.
      expect(
        AudioNotes.fromBytes(Uint8List(AudioNotes.maxBytes)).url,
        startsWith('data:audio/mp4;base64,'),
      );

      const expected = {
        'voice.m4a': 'audio/mp4',
        '/tmp/clip.MP4': 'audio/mp4',
        r'C:\audio\note.mp3': 'audio/mpeg',
        'recording.WAV': 'audio/wav',
        'memo.ogg': 'audio/ogg',
        'https://cdn.example.com/notes/voice.opus?sig=1#t=2': 'audio/ogg',
        'browser.webm': 'audio/webm',
        'stream.aac': 'audio/aac',
      };
      for (final MapEntry(key: path, value: mime) in expected.entries) {
        expect(AudioNotes.inferMimeType(path), mime, reason: path);
        expect(AudioNotes.isAudioPath(path), isTrue, reason: path);
      }

      for (final path in ['', 'photo.jpg', '/dir.m4a/readme', '.mp3', 'note.', 'notes.pdf']) {
        expect(AudioNotes.inferMimeType(path), isNull, reason: path);
        expect(AudioNotes.isAudioPath(path), isFalse, reason: path);
      }

      final same = AgentAudio(defaultAudio.url);
      final updated = defaultAudio.copyWith(url: 'https://cdn.example.com/a.m4a');
      expect(same, defaultAudio);
      expect(same.hashCode, defaultAudio.hashCode);
      expect(updated, isNot(defaultAudio));
      expect(updated.url, 'https://cdn.example.com/a.m4a');
      expect(defaultAudio.copyWith(), defaultAudio);
      expect(updated.toString(), 'AgentAudio(https://cdn.example.com/a.m4a)');
    },
  );

  test('Responses.create sends audio payload with or without text', () async {
    final router = await TestRouter.start();
    final agents = StreamAgents(url: router.url, customerId: 'acme');
    try {
      router
        ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()))
        ..answer(
          'POST /v1/agents/sessions/s1/responses',
          Answer(202, responseJson('r1', status: 'running')),
        );
      final responses = agents.sessions.responses('s1');
      final requestId = matches(RegExp(r'^[0-9a-f]{32}$'));
      final note = AudioNotes.fromBytes(Uint8List.fromList([10, 20, 30]), mimeType: 'audio/ogg');

      await responses.create('Summarize this', audio: note);
      expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
        'audio': {'url': note.url},
        'request_id': requestId,
        'text': 'Summarize this',
      });

      const remote = AgentAudio('https://cdn.example.com/voice.m4a');
      await responses.create('', audio: remote);
      expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
        'audio': {'url': remote.url},
        'request_id': requestId,
        'text': '',
      });

      final session = await agents.sessions.attach('s1');
      try {
        await session.responses.create('', audio: note);
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'audio': {'url': note.url},
          'request_id': requestId,
          'text': '',
        });
        expect(session.turns, isEmpty);
      } finally {
        await session.close();
      }
    } finally {
      agents.close();
      await router.close();
    }
  });
}
