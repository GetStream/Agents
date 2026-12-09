// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// Paginated, race-safe state holder for listing, searching, and managing conversation history.
///
/// Tracks [items], [query], loading/pagination flags, and [error], and protects against stale
/// search responses overwriting newer queries via a monotonic request counter.
final class AIConversationListController extends ChangeNotifier {
  /// Creates a conversation list controller backed by [sessions].
  AIConversationListController({
    required this._sessions,
    int pageSize = 25,
    this._filter,
    List<SessionSort>? sort,
    this._chatOnly = true,
    this._searchDebounce = const Duration(milliseconds: 300),
  }) : assert(pageSize > 0, 'pageSize must be positive'),
       _pageSize = pageSize,
       _sort = sort == null ? null : List.unmodifiable(sort);

  final Sessions _sessions;
  final int _pageSize;
  final SessionFilter? _filter;
  final List<SessionSort>? _sort;
  final bool _chatOnly;
  final Duration _searchDebounce;

  List<Session> _items = const [];
  String _query = '';
  bool _isLoading = false;
  bool _isLoadingMore = false;
  bool _hasMore = false;
  String? _nextCursor;
  AgentsException? _error;

  int _requestId = 0;
  Timer? _debounce;
  bool _disposed = false;

  /// Conversations currently loaded, in server order.
  List<Session> get items => _items;

  /// Current search query, or empty string when showing all conversations.
  String get query => _query;

  /// Whether the first page is currently loading.
  bool get isLoading => _isLoading;

  /// Whether a subsequent page is currently loading via [loadMore].
  bool get isLoadingMore => _isLoadingMore;

  /// Whether another page of conversations can be loaded.
  bool get hasMore => _hasMore;

  /// Last error encountered while loading, deleting, pinning, or renaming, or null.
  AgentsException? get error => _error;

  /// Reloads the first page for the current [query].
  Future<void> reload() async {
    if (_disposed) return;
    _debounce?.cancel();
    _debounce = null;

    final requestId = ++_requestId;
    _isLoading = true;
    _isLoadingMore = false;
    _error = null;
    notifyListeners();

    try {
      final page = await _fetchPage();
      if (_disposed || requestId != _requestId) return;
      _items = List.unmodifiable(_filterChatOnly(page.items));
      _nextCursor = page.nextCursor;
      _hasMore = page.hasMore && page.nextCursor != null;
      _error = null;
      _isLoading = false;
      notifyListeners();
    } on Object catch (error) {
      if (_disposed || requestId != _requestId) return;
      _error = AgentsException.reporting(error);
      _isLoading = false;
      notifyListeners();
    }
  }

  /// Loads the next page of results if [hasMore] is true and no load is already in flight.
  Future<void> loadMore() async {
    if (_disposed || _isLoading || _isLoadingMore || !_hasMore) return;
    final cursor = _nextCursor;
    if (cursor == null) return;

    final requestId = _requestId;
    _isLoadingMore = true;
    _error = null;
    notifyListeners();

    try {
      final page = await _fetchPage(cursor: cursor);
      if (_disposed || requestId != _requestId) return;
      final existingIds = {for (final item in _items) item.id};
      final appended = [
        for (final item in _filterChatOnly(page.items))
          if (existingIds.add(item.id)) item,
      ];
      _items = List.unmodifiable([..._items, ...appended]);
      _nextCursor = page.nextCursor;
      _hasMore = page.hasMore && page.nextCursor != null;
      _error = null;
      _isLoadingMore = false;
      notifyListeners();
    } on Object catch (error) {
      if (_disposed || requestId != _requestId) return;
      _error = AgentsException.reporting(error);
      _isLoadingMore = false;
      notifyListeners();
    }
  }

  /// Updates the search [text] and schedules a reload.
  ///
  /// Reloads immediately when [text] is empty; otherwise debounces by `searchDebounce`.
  void setQuery(String text) {
    if (_disposed || text == _query) return;
    _query = text;
    _debounce?.cancel();
    _debounce = null;
    notifyListeners();

    if (text.isEmpty || _searchDebounce <= Duration.zero) {
      unawaited(reload());
    } else {
      _debounce = Timer(_searchDebounce, () => unawaited(reload()));
    }
  }

  /// Optimistically removes [session] from [items] and deletes it on the router.
  ///
  /// Rolls the item back into [items] and populates [error] if deletion fails.
  Future<void> delete(Session session) async {
    if (_disposed) return;
    // Invalidate any in-flight reload/loadMore so it cannot resurrect the deleted session.
    _requestId += 1;
    final index = _items.indexWhere((item) => item.id == session.id);
    final removed = index >= 0 ? _items[index] : null;
    if (index >= 0) {
      _items = List.unmodifiable([
        for (final item in _items)
          if (item.id != session.id) item,
      ]);
    }
    _error = null;
    notifyListeners();

    try {
      await _sessions.delete(session.id);
    } on Object catch (error) {
      if (_disposed) return;
      if (removed != null && !_items.any((item) => item.id == removed.id)) {
        final restored = List<Session>.of(_items);
        final insertAt = index.clamp(0, restored.length);
        restored.insert(insertAt, removed);
        _items = List.unmodifiable(restored);
      }
      _error = AgentsException.reporting(error);
      notifyListeners();
    }
  }

  /// Pins [session] and updates its entry in [items].
  Future<Session> pin(Session session) => _mutate(session, () => _sessions.pin(session.id));

  /// Unpins [session] and updates its entry in [items].
  Future<Session> unpin(Session session) => _mutate(session, () => _sessions.unpin(session.id));

  /// Renames [session] to [title] and updates its entry in [items].
  Future<Session> rename(Session session, String title) =>
      _mutate(session, () => _sessions.update(session.id, title: title));

  Future<Session> _mutate(Session session, Future<Session> Function() action) async {
    try {
      final updated = await action();
      if (!_disposed) {
        final index = _items.indexWhere((item) => item.id == session.id);
        if (index >= 0) {
          final next = List<Session>.of(_items);
          next[index] = updated;
          _items = List.unmodifiable(next);
        }
        _error = null;
        notifyListeners();
      }
      return updated;
    } on Object catch (error) {
      if (!_disposed) {
        _error = AgentsException.reporting(error);
        notifyListeners();
      }
      rethrow;
    }
  }

  Future<ListPage<Session>> _fetchPage({String? cursor}) => _query.isEmpty
      ? _sessions.query(filter: _filter, sort: _sort, limit: _pageSize, cursor: cursor)
      : _sessions.search(_query, filter: _filter, limit: _pageSize, cursor: cursor);

  List<Session> _filterChatOnly(List<Session> sessions) => _chatOnly
      ? [
          for (final session in sessions)
            if (session.conversationId.isNotEmpty) session,
        ]
      : sessions;

  @override
  void dispose() {
    if (_disposed) return;
    _disposed = true;
    _debounce?.cancel();
    _debounce = null;
    super.dispose();
  }
}
