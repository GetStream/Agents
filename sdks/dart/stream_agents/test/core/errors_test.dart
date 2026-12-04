import 'dart:io';

import 'package:http/http.dart' as http;
import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';

void main() {
  group('TransportException', () {
    test('says what failed in its own words, without its type name', () {
      const failure = TransportException(HttpException('backend unavailable'));

      expect(failure.message, 'could not get through: backend unavailable');
    });

    test('says what the HTTP client failed with, without the URL it adds', () {
      final failure = TransportException(
        http.ClientException('Connection closed', Uri.parse('http://router/v1?api_key=k')),
      );

      expect(failure.message, 'could not get through: Connection closed');
    });

    test('says what an app\'s plain Exception says, without its type name', () {
      final failure = TransportException(Exception('the token service is down'));

      expect(failure.message, 'could not get through: the token service is down');
    });
  });
}
