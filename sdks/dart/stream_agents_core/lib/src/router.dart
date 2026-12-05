import 'package:meta/meta.dart';

import 'generated/api.dart' as api;

/// What a search found.
final class SearchAnswer {
  /// Creates a search answer returned by [provider] and [model].
  const SearchAnswer({
    required this.provider,
    required this.model,
    this.answer = '',
    this.results = const [],
  });

  /// The search provider that answered the query.
  final String provider;

  /// The provider model used to generate the answer.
  final String model;

  /// The provider's own summary, where it offers one: a sentence to say rather than a page.
  final String answer;

  /// The sources behind it, most relevant first.
  final List<SearchHit> results;

  /// Returns a copy of this answer with the given fields replaced.
  SearchAnswer copyWith({
    String? provider,
    String? model,
    String? answer,
    List<SearchHit>? results,
  }) => SearchAnswer(
    provider: provider ?? this.provider,
    model: model ?? this.model,
    answer: answer ?? this.answer,
    results: results ?? this.results,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is SearchAnswer &&
          other.provider == provider &&
          other.model == model &&
          other.answer == answer &&
          _sameHits(other.results, results);

  @override
  int get hashCode => Object.hash(provider, model, answer, Object.hashAll(results));

  @override
  String toString() =>
      'SearchAnswer(provider: $provider, model: $model, answer: $answer, results: $results)';
}

/// One source a search found.
final class SearchHit {
  /// Creates a single search source hit for [url].
  const SearchHit({required this.url, this.title = '', this.text = '', this.score = 0});

  /// The URL of the source page.
  final String url;

  /// The title of the source page, if reported.
  final String title;

  /// The relevant extract, which is what a model reads.
  final String text;

  /// Relevance score assigned by the search provider.
  final double score;

  /// Returns a copy of this hit with the given fields replaced.
  SearchHit copyWith({String? url, String? title, String? text, double? score}) => SearchHit(
    url: url ?? this.url,
    title: title ?? this.title,
    text: text ?? this.text,
    score: score ?? this.score,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is SearchHit &&
          other.url == url &&
          other.title == title &&
          other.text == text &&
          other.score == score;

  @override
  int get hashCode => Object.hash(url, title, text, score);

  @override
  String toString() => 'SearchHit(url: $url, title: $title, text: $text, score: $score)';
}

bool _sameHits(List<SearchHit> a, List<SearchHit> b) {
  if (identical(a, b)) return true;
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}

/// Looking something up, configured once.
///
/// Search is the one routed modality a device may reach: a question and its answer are one
/// round trip, and the answer is for whoever asked. Transcription, a voice and a model on
/// their own run over a socket the router refuses to a device.
final class SearchRouter {
  /// Creates a search router backed by [_operations].
  @internal
  SearchRouter(this._operations, {this.config = '', this.tags = const {}});

  final api.Operations _operations;

  /// A stored router config, by name or id. Without one, every call says what it wants.
  final String config;

  /// Cost labels carried onto everything routed here, on top of the config's own.
  final Map<String, String> tags;

  /// Answers one question out of what is true now, run as [config] says, or as the app's default
  /// does. How a search is run, and so what it costs, is the app's backend's to choose.
  /// Each search counts as one message on the device's daily quota.
  Future<SearchAnswer> search(String query) async {
    final answer = await _operations.search(
      body: api.SearchRequest(
        query: query,
        configId: config.isEmpty ? null : config,
        tags: tags.isEmpty ? null : tags,
      ),
    );
    return SearchAnswer(
      provider: answer.provider,
      model: answer.model,
      answer: answer.answer ?? '',
      results: [
        for (final hit in answer.results)
          SearchHit(
            url: hit.url,
            title: hit.title ?? '',
            text: hit.text ?? '',
            score: hit.score ?? 0,
          ),
      ],
    );
  }
}
