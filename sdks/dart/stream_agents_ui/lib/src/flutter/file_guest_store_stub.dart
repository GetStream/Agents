import 'package:stream_agents_core/stream_agents_core.dart';

/// Unsupported web stub for [FileGuestStore].
///
/// File-based guest storage is only available on `dart:io` platforms. On web, use a
/// browser-storage-backed [GuestStore] (or [MemoryGuestStore]) instead.
final class FileGuestStore implements GuestStore {
  /// Throws [UnsupportedError] on web platforms where `dart:io` files are unavailable.
  FileGuestStore(this.path) {
    throw UnsupportedError(
      'FileGuestStore is not supported on web; use a storage-backed GuestStore instead',
    );
  }

  /// The path to the file where the guest credential payload would be stored.
  final String path;

  @override
  Future<String?> read() => throw UnsupportedError(
    'FileGuestStore is not supported on web; use a storage-backed GuestStore instead',
  );

  @override
  Future<void> write(String value) => throw UnsupportedError(
    'FileGuestStore is not supported on web; use a storage-backed GuestStore instead',
  );

  @override
  Future<void> clear() => throw UnsupportedError(
    'FileGuestStore is not supported on web; use a storage-backed GuestStore instead',
  );
}
