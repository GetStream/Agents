import 'ai_ui_host.dart';

/// Whether a reply's UI may open [url]: a link of one of [schemes] (web and email links by
/// default), with a host of its own when it is a web link, and no whitespace or control
/// characters.
///
/// [AIUIHost.canOpen] applies it with the host's schemes. Exported from `internal.dart` for the
/// renderers' views that have no host in reach.
bool isOpenableLink(Uri url, {Set<String> schemes = AIUIHost.defaultLinkSchemes}) {
  final scheme = url.scheme.toLowerCase();
  if (scheme.isEmpty || !schemes.any((allowed) => allowed.toLowerCase() == scheme)) return false;
  if (_hasSpaceOrControl(url.toString())) return false;
  if (scheme != 'http' && scheme != 'https') return true;
  if (!url.hasAuthority || url.host.isEmpty) return false;
  // A host the link spelled with a space is percent-encoded by `Uri`.
  try {
    return !_hasSpaceOrControl(Uri.decodeComponent(url.host));
  } on ArgumentError {
    return false;
  }
}

bool _hasSpaceOrControl(String text) => text.runes.any(
  (rune) => rune <= 0x20 || (rune >= 0x7f && rune <= 0x9f) || _spaces.contains(rune),
);

const _spaces = {
  0xa0,
  0x1680,
  0x2028,
  0x2029,
  0x202f,
  0x205f,
  0x3000,
  0xfeff,
  0x2000,
  0x2001,
  0x2002,
  0x2003,
  0x2004,
  0x2005,
  0x2006,
  0x2007,
  0x2008,
  0x2009,
  0x200a,
};
