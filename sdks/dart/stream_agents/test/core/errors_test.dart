import 'dart:io';

import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';

void main() {
  group('TransportException', () {
    test('says what failed in its own words, without its type name', () {
      const failure = TransportException(HttpException('backend unavailable'));

      expect(failure.message, 'could not get through: backend unavailable');
    });
  });
}
