import 'dart:convert';

import 'package:meta/meta.dart';

import 'generated/api.dart' as api;
import 'models.dart';
import 'wire.dart';

/// Somewhere to remember a guest between launches.
///
/// Narrow on purpose, so an app passes whatever it already persists with. What it keeps is a
/// token and the secret that refreshes it, so keep it in the platform's keystore rather than
/// in plain preferences. With `flutter_secure_storage` it is three lines:
///
///     final class SecureGuestStore implements GuestStore {
///       SecureGuestStore(this.storage);
///       final FlutterSecureStorage storage;
///       Future<String?> read() => storage.read(key: guestStorageKey);
///       Future<void> write(String value) => storage.write(key: guestStorageKey, value: value);
///       Future<void> clear() => storage.delete(key: guestStorageKey);
///     }
abstract interface class GuestStore {
  /// Reads the serialized guest payload, or returns null when nothing is stored.
  Future<String?> read();

  /// Persists the serialized guest payload [value].
  Future<void> write(String value);

  /// Removes any stored guest payload.
  Future<void> clear();
}

/// The key a guest is kept under.
///
/// It is fixed: changing it forgets every guest already stored.
const guestStorageKey = 'stream-vision-agents-guest';

/// A guest held in memory, which is remembered for as long as the process runs.
final class MemoryGuestStore implements GuestStore {
  String? _value;

  @override
  Future<String?> read() async => _value;

  @override
  Future<void> write(String value) async => _value = value;

  @override
  Future<void> clear() async => _value = null;
}

/// Which store each guest handed out came from, so their token can be renewed through it, and
/// what each refresh secret was spent on.
final class Guests {
  final _stores = <String, GuestStore>{};

  /// How many completed renewals are kept at most, so spent refresh secrets and old guest tokens
  /// are not retained forever while still covering callers that read a secret just before the
  /// store was updated.
  static const _maxRetainedRenewals = 16;

  /// The renewals under way or done, by the secret spent.
  ///
  /// One is kept once it succeeded: a caller that read the secret before the store was written
  /// gets what it was spent on rather than spending it again. Completed entries past
  /// [_maxRetainedRenewals] are evicted oldest first.
  final _renewals = <String, _Renewal>{};

  /// Number of renewal entries currently retained in memory, for testing eviction bounds.
  @visibleForTesting
  int get retainedRenewalCount => _renewals.length;

  /// The count each store is at: a new one each time it is cleared or handed a new guest here.
  final _generations = <GuestStore, int>{};

  /// The last count handed out, to any store, so no count is handed out twice.
  var _counted = 0;

  /// Counts a failed clear took back, each to the count it replaced.
  final _undone = <int, int>{};

  /// Associates guest [id] with [store] so token renewals update that store.
  void remember(GuestStore store, String id) => _stores[id] = store;

  /// Forgets every guest handed out of [store], so none is renewed through it any more.
  void forget(GuestStore store) => _stores.removeWhere((_, held) => identical(held, store));

  /// The [GuestStore] remembered for guest [id], or null if none was recorded.
  GuestStore? storeOf(String id) => _stores[id];

  /// The count [store] is at, a new one each time it is cleared or handed a new guest here.
  ///
  /// A renewal that began at another count writes nothing back, since the guest it renews is no
  /// longer the one held.
  int generationOf(GuestStore store) => _generations[store] ?? 0;

  /// Counts [store] as cleared or handed a new guest, before either happens, and answers the
  /// new count.
  int replaced(GuestStore store) => _generations[store] = ++_counted;

  /// Takes back [counted], which [replaced] answered for a clear that failed, putting [before]
  /// back, unless [store] was counted again since.
  ///
  /// A renewal that began at [counted] is then for the guest the store still holds. [counted]
  /// is never handed out again, so a later clear is not mistaken for this one.
  void restore(GuestStore store, {required int counted, required int before}) {
    if (generationOf(store) == counted) {
      _generations[store] = before;
      _undone[counted] = before;
    }
  }

  /// Whether a renewal that began when [store] was at [generation] is for the guest it holds.
  bool holds(GuestStore store, int generation) {
    var count = generation;
    while (_undone.containsKey(count)) {
      count = _undone[count]!;
    }
    return count == generationOf(store);
  }

  /// Spends [secret] with [renew], unless it already went to a renewal, which is answered
  /// instead.
  ///
  /// One that failed is forgotten, so the secret can be tried again.
  Future<api.GuestUser> renewing(String secret, Future<api.GuestUser> Function() renew) async {
    var entry = _renewals[secret];
    if (entry == null) {
      _evictCompletedRenewals(maxSize: _maxRetainedRenewals - 1);
      entry = _Renewal(renew());
      _renewals[secret] = entry;
    }
    try {
      final result = await entry.future;
      entry.completed = true;
      _evictCompletedRenewals();
      return result;
    } catch (_) {
      if (identical(_renewals[secret], entry)) {
        _renewals.remove(secret);
      }
      rethrow;
    }
  }

  void _evictCompletedRenewals({int maxSize = _maxRetainedRenewals}) {
    if (_renewals.length <= maxSize) {
      return;
    }
    var excess = _renewals.length - maxSize;
    final toRemove = <String>[];
    for (final MapEntry(:key, :value) in _renewals.entries) {
      if (excess <= 0) break;
      if (value.completed) {
        toRemove.add(key);
        excess--;
      }
    }
    toRemove.forEach(_renewals.remove);
  }
}

final class _Renewal {
  _Renewal(this.future);

  final Future<api.GuestUser> future;
  bool completed = false;
}

/// What a store holds: the guest, and the refresh secret that brings them back once their
/// token has expired.
///
/// The secret is kept here and not on [Guest]: it is a credential for coming back as this
/// guest, and nothing an app does with a guest needs it.
typedef RememberedGuest = ({Guest guest, String? refreshSecret});

/// The guest a store holds, or null for nothing or something unreadable under the key.
///
/// Unreadable is not an error: minting a fresh guest is the recoverable answer, and throwing
/// would leave the app unable to ask anything at all.
Future<RememberedGuest?> readGuest(GuestStore store) async {
  final held = await store.read();
  if (held == null) {
    return null;
  }
  try {
    final decoded = jsonDecode(held);
    if (decoded is! Map ||
        decoded['id'] is! String ||
        decoded['token'] is! String ||
        decoded['id'] == '' ||
        decoded['token'] == '') {
      return null;
    }
    final expires = decoded['expires_at'];
    final secret = decoded['refresh_secret'];
    return (
      guest: Guest(
        id: decoded['id'] as String,
        token: decoded['token'] as String,
        name: decoded['name'] is String ? decoded['name'] as String : '',
        custom: decoded['custom'] is Map
            ? Map.unmodifiable((decoded['custom'] as Map).cast<String, Object?>())
            : const {},
        expiresAt: expires is String ? parseRouterDate(expires) : null,
      ),
      refreshSecret: secret is String && secret.isNotEmpty ? secret : null,
    );
  } on FormatException {
    return null;
  }
}

/// Remembers [guest] with the refresh secret the router handed out with it, which replaces
/// the one held before: each works once.
Future<void> writeGuest(GuestStore store, Guest guest, {String? refreshSecret}) => store.write(
  jsonEncode({
    'id': guest.id,
    'token': guest.token,
    if (guest.name.isNotEmpty) 'name': guest.name,
    if (guest.custom.isNotEmpty) 'custom': guest.custom,
    if (guest.expiresAt case final expires?) 'expires_at': expires.toUtc().toIso8601String(),
    'refresh_secret': ?refreshSecret,
  }),
);
