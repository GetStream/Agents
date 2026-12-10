import 'package:flutter/foundation.dart';
import 'package:markdown/markdown.dart' as md;

/// Which images in the agent's Markdown replies load.
///
/// A model writes the replies, so an image can point at any address, and loading it sends a
/// request there. So no image loads by default. Each one shows as a link to its address instead,
/// which opens only when tapped.
///
/// ```dart
/// AgentSessionView(
///   controller: controller,
///   imageLoading: AIMarkdownImageLoading.hosts({'images.example.com'}),
/// )
/// ```
@immutable
final class AIMarkdownImageLoading {
  /// Loads the images served over HTTPS whose address [shouldLoad] accepts. Other images show as
  /// links.
  const AIMarkdownImageLoading.custom(bool Function(Uri url) shouldLoad)
    : _shouldLoad = shouldLoad,
      _hosts = null;

  /// Loads the images served over HTTPS by these [hosts], such as `images.example.com`. Images
  /// from other hosts show as links.
  AIMarkdownImageLoading.hosts(Set<String> hosts)
    : _hosts = {for (final host in hosts) host.toLowerCase()},
      _shouldLoad = null;

  /// No image loads: each shows as a link to its address. The default.
  static const never = AIMarkdownImageLoading.custom(_loadsNone);

  final bool Function(Uri url)? _shouldLoad;
  final Set<String>? _hosts;

  bool _loads(Uri url) {
    if (url.scheme.toLowerCase() != 'https' || url.host.isEmpty) return false;
    if (_hosts case final hosts?) return hosts.contains(url.host.toLowerCase());
    return _shouldLoad!(url);
  }

  // Equal by what it loads, so a policy made again on each build, such as `hosts` written inline,
  // does not make every reply parse again.
  @override
  bool operator ==(Object other) =>
      other is AIMarkdownImageLoading &&
      setEquals(_hosts, other._hosts) &&
      _shouldLoad == other._shouldLoad;

  @override
  int get hashCode =>
      Object.hash(_hosts == null ? null : Object.hashAllUnordered(_hosts), _shouldLoad);
}

bool _loadsNone(Uri _) => false;

/// Reads `![description](address)` as the image only when [loading] loads it. Otherwise it is a
/// link to its address, or plain text when that is not a web address, so that nothing in a reply
/// is fetched before the person taps it.
///
/// It goes before Markdown's own image syntax, which never sees an image.
@internal
md.InlineSyntax imageLoadingSyntax(AIMarkdownImageLoading Function() loading) =>
    _ImageLoadingSyntax(loading);

final class _ImageLoadingSyntax extends md.LinkSyntax {
  _ImageLoadingSyntax(this._loading) : super(pattern: r'!\[', startCharacter: 0x21);

  final AIMarkdownImageLoading Function() _loading;
  final _image = md.ImageSyntax();

  @override
  md.Node createNode(
    String destination,
    String? title, {
    required List<md.Node> Function() getChildren,
  }) {
    final image = _image.createNode(destination, title, getChildren: getChildren);
    final source = image.attributes['src']!;
    final url = Uri.tryParse(source);
    if (url != null && _loading()._loads(url)) return image;
    final description = image.attributes['alt'] ?? '';
    final host = url?.host ?? '';
    final label =
        'Image: ${description.isNotEmpty ? description : (host.isNotEmpty ? host : source)}';
    final scheme = url?.scheme.toLowerCase();
    if (scheme != 'http' && scheme != 'https') return md.Text(label);
    return md.Element('a', [md.Text(label)])..attributes['href'] = source;
  }
}
