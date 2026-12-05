import 'dart:async';
import 'dart:convert';

import 'package:fake_async/fake_async.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

typedef _RequestHandler = Future<http.Response> Function(http.Request request);

final class _FakeHttpClient extends http.BaseClient {
  _FakeHttpClient(this._handler);

  final _RequestHandler _handler;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final req = request as http.Request;
    final response = await _handler(req);
    return http.StreamedResponse(
      Stream<List<int>>.value(response.bodyBytes),
      response.statusCode,
      headers: response.headers,
      request: request,
    );
  }
}

Map<String, Object?> _sessionJson(
  String id, {
  String title = '',
  String conversationId = 'messaging:agent-c',
  String? pinnedAt,
}) => {
  'id': id,
  'agent': 'support',
  'agent_id': 'a1',
  'call_id': '',
  'call_type': '',
  'config_id': 'c1',
  'conversation_id': conversationId,
  'created_at': '2026-09-24T09:54:56Z',
  'modality': 'text',
  'mode': 'text',
  'state': 'live',
  'text': true,
  'title': title,
  'user_id': 'ada',
  'pinned_at': ?pinnedAt,
};

http.Response _jsonResponse(Object payload, {int status = 200}) =>
    http.Response(jsonEncode(payload), status, headers: const {'content-type': 'application/json'});

void main() {
  group('AIConversationListController', () {
    test(
      'paginates with chatOnly filtering, dedupes pages, and protects debounced search races',
      () async {
        // Reload, chatOnly filtering, and loadMore deduplication.
        final queries = <Map<String, Object?>>[];
        final paginatedAgents = StreamAgents(
          url: Uri.parse('https://agents.test'),
          customerId: 'acme',
          user: const StreamUser(id: 'ada'),
          token: () async => 'token',
          httpClient: _FakeHttpClient((request) async {
            final body = jsonDecode(request.body) as Map<String, Object?>;
            queries.add(body);
            final cursor = body['cursor'] as String?;
            if (cursor == null) {
              return _jsonResponse({
                'items': [
                  _sessionJson('s1', title: 'First', conversationId: 'messaging:s1'),
                  _sessionJson('voice-only', title: 'Voice', conversationId: ''),
                  _sessionJson('s2', title: 'Second', conversationId: 'messaging:s2'),
                ],
                'has_more': true,
                'next_cursor': 'cursor-2',
              });
            }
            return _jsonResponse({
              'items': [
                // Duplicate s2 across page boundary must be deduplicated.
                _sessionJson('s2', title: 'Second', conversationId: 'messaging:s2'),
                _sessionJson('s3', title: 'Third', conversationId: 'messaging:s3'),
              ],
              'has_more': false,
            });
          }),
        );
        addTearDown(paginatedAgents.close);

        final chatOnlyController = AIConversationListController(
          sessions: paginatedAgents.sessions,
          pageSize: 2,
          chatOnly: true,
        );
        addTearDown(chatOnlyController.dispose);

        await chatOnlyController.reload();

        expect([for (final s in chatOnlyController.items) s.id], ['s1', 's2']);
        expect(chatOnlyController.hasMore, isTrue);
        expect(chatOnlyController.isLoading, isFalse);
        expect(chatOnlyController.error, isNull);
        expect(queries.first['limit'], 2);

        await chatOnlyController.loadMore();

        expect([for (final s in chatOnlyController.items) s.id], ['s1', 's2', 's3']);
        expect(chatOnlyController.hasMore, isFalse);
        expect(chatOnlyController.isLoadingMore, isFalse);
        expect(queries.last['cursor'], 'cursor-2');

        // chatOnly: false retains sessions without a conversationId.
        final allController = AIConversationListController(
          sessions: paginatedAgents.sessions,
          chatOnly: false,
        );
        addTearDown(allController.dispose);

        await allController.reload();
        expect([for (final s in allController.items) s.id], ['s1', 'voice-only', 's2']);

        // Race-safe search ignores stale responses from slower earlier queries.
        final slowFirst = Completer<http.Response>();
        final fastSecond = Completer<http.Response>();
        var callCount = 0;

        final raceAgents = StreamAgents(
          url: Uri.parse('https://agents.test'),
          customerId: 'acme',
          user: const StreamUser(id: 'ada'),
          token: () async => 'token',
          httpClient: _FakeHttpClient((request) {
            callCount += 1;
            return callCount == 1 ? slowFirst.future : fastSecond.future;
          }),
        );
        addTearDown(raceAgents.close);

        final raceController = AIConversationListController(
          sessions: raceAgents.sessions,
          searchDebounce: Duration.zero,
        );
        addTearDown(raceController.dispose);

        raceController.setQuery('first');
        await pumpEventQueue();
        raceController.setQuery('second');
        await pumpEventQueue();

        // Second query resolves first.
        fastSecond.complete(
          _jsonResponse({
            'items': [_sessionJson('s-second', title: 'Second result')],
            'has_more': false,
          }),
        );
        await pumpEventQueue();
        expect([for (final s in raceController.items) s.id], ['s-second']);

        // Stale first query resolves later and must NOT overwrite newer results.
        slowFirst.complete(
          _jsonResponse({
            'items': [_sessionJson('s-first', title: 'Stale first result')],
            'has_more': false,
          }),
        );
        await pumpEventQueue();
        expect([for (final s in raceController.items) s.id], ['s-second']);
        expect(raceController.isLoading, isFalse);

        // setQuery debounces non-empty queries and reloads immediately when cleared.
        fakeAsync((async) {
          final debouncedQueries = <String?>[];
          final debouncedAgents = StreamAgents(
            url: Uri.parse('https://agents.test'),
            customerId: 'acme',
            user: const StreamUser(id: 'ada'),
            token: () async => 'token',
            httpClient: _FakeHttpClient((request) async {
              final body = jsonDecode(request.body) as Map<String, Object?>;
              final filter = body['filter'] as Map<String, Object?>?;
              final text = filter?['text'] as Map<String, Object?>?;
              debouncedQueries.add(text?[r'$q'] as String?);
              return _jsonResponse({'items': const <Object?>[], 'has_more': false});
            }),
          );

          final debouncedController = AIConversationListController(
            sessions: debouncedAgents.sessions,
            searchDebounce: const Duration(milliseconds: 300),
          );

          debouncedController.setQuery('fl');
          async.elapse(const Duration(milliseconds: 150));
          expect(debouncedQueries, isEmpty);

          debouncedController.setQuery('flutter');
          async.elapse(const Duration(milliseconds: 299));
          expect(debouncedQueries, isEmpty);

          async.elapse(const Duration(milliseconds: 1));
          async.flushMicrotasks();
          expect(debouncedQueries, ['flutter']);

          // Clearing query triggers an immediate reload without waiting for debounce.
          debouncedController.setQuery('');
          async.flushMicrotasks();
          expect(debouncedQueries, ['flutter', null]);

          debouncedController.dispose();
          debouncedAgents.close();
        });
      },
    );

    test(
      'optimistically deletes with rollback and handles pin, unpin, rename, and mutation errors',
      () async {
        var shouldFailDelete = true;
        var shouldFailPatch = false;
        final agents = StreamAgents(
          url: Uri.parse('https://agents.test'),
          customerId: 'acme',
          user: const StreamUser(id: 'ada'),
          token: () async => 'token',
          httpClient: _FakeHttpClient((request) async {
            if (request.method == 'DELETE') {
              if (shouldFailDelete) {
                return _jsonResponse({
                  'error': {'message': 'cannot delete', 'type': 'api_error', 'code': 'internal'},
                }, status: 500);
              }
              return http.Response('', 204);
            }
            if (request.method == 'PATCH') {
              if (shouldFailPatch) {
                return _jsonResponse({
                  'error': {'message': 'cannot update', 'type': 'api_error', 'code': 'internal'},
                }, status: 500);
              }
              final body = jsonDecode(request.body) as Map<String, Object?>;
              final pinned = body['pinned'] as bool?;
              final title = body['title'] as String? ?? 'One';
              return _jsonResponse(
                _sessionJson(
                  's1',
                  title: title,
                  pinnedAt: pinned == true ? '2026-09-25T00:00:00Z' : null,
                ),
              );
            }
            return _jsonResponse({
              'items': [
                _sessionJson('s1', title: 'One'),
                _sessionJson('s2', title: 'Two'),
                _sessionJson('s3', title: 'Three'),
              ],
              'has_more': false,
            });
          }),
        );
        addTearDown(agents.close);

        final controller = AIConversationListController(sessions: agents.sessions);
        addTearDown(controller.dispose);
        await controller.reload();

        final target = controller.items[1];
        final deleting = controller.delete(target);

        // Optimistically removed before the HTTP call completes.
        expect([for (final s in controller.items) s.id], ['s1', 's3']);

        await deleting;

        // Rolled back into its original index on failure.
        expect([for (final s in controller.items) s.id], ['s1', 's2', 's3']);
        expect(controller.error, isA<RouterException>());

        // Succeeds cleanly when backend accepts deletion.
        shouldFailDelete = false;
        await controller.delete(target);
        expect([for (final s in controller.items) s.id], ['s1', 's3']);
        expect(controller.error, isNull);

        // Pin, unpin, and rename update items in place.
        final pinned = await controller.pin(controller.items.first);
        expect(pinned.pinnedAt, isNotNull);
        expect(controller.items.first.pinnedAt, isNotNull);

        final unpinned = await controller.unpin(controller.items.first);
        expect(unpinned.pinnedAt, isNull);
        expect(controller.items.first.pinnedAt, isNull);

        final renamed = await controller.rename(controller.items.first, 'Renamed Chat');
        expect(renamed.title, 'Renamed Chat');
        expect(controller.items.first.title, 'Renamed Chat');

        // Mutation failure records error and rethrows.
        shouldFailPatch = true;
        await expectLater(
          () => controller.rename(controller.items.first, 'Should Fail'),
          throwsA(isA<RouterException>()),
        );
        expect(controller.error, isA<RouterException>());
      },
    );
  });
}
