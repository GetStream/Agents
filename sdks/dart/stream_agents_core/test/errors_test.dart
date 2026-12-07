import 'dart:io';

import 'package:http/http.dart' as http;
import 'package:test/test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

void main() {
  group('TransportException', () {
    test('formats IO, HTTP client, and plain exceptions without type names or URLs', () {
      const httpFailure = TransportException(HttpException('backend unavailable'));
      expect(httpFailure.message, 'could not get through: backend unavailable');

      final clientFailure = TransportException(
        http.ClientException('Connection closed', Uri.parse('http://router/v1?api_key=k')),
      );
      expect(clientFailure.message, 'could not get through: Connection closed');

      final plainFailure = TransportException(Exception('the token service is down'));
      expect(plainFailure.message, 'could not get through: the token service is down');
    });
  });
}
