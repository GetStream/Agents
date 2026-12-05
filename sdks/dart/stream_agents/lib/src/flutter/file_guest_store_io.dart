import 'dart:io';

import 'package:stream_agents_core/stream_agents_core.dart';

/// A [GuestStore] backed by a UTF-8 file on `dart:io` platforms.
///
/// Writes are atomic (written to a sibling temporary file and renamed into place), and missing
/// parent directories are created automatically. For production mobile apps, prefer a platform
/// keystore-backed [GuestStore] (such as `flutter_secure_storage`) when persisting refresh
/// secrets.
final class FileGuestStore implements GuestStore {
  /// Creates a file-backed [GuestStore] reading and writing [path].
  FileGuestStore(this.path);

  /// The path to the file where the guest credential payload is stored.
  final String path;

  static int _tempCounter = 0;

  @override
  Future<String?> read() async {
    final file = File(path);
    try {
      return await file.readAsString();
    } on PathNotFoundException {
      return null;
    } on FileSystemException {
      if (!await file.exists()) {
        return null;
      }
      rethrow;
    }
  }

  @override
  Future<void> write(String value) async {
    final file = File(path);
    await file.parent.create(recursive: true);
    final tempFile = File('$path.tmp.$pid.${++_tempCounter}');
    try {
      await tempFile.writeAsString(value, flush: true);
      await tempFile.rename(path);
    } catch (_) {
      try {
        if (await tempFile.exists()) {
          await tempFile.delete();
        }
      } on FileSystemException {
        // Best-effort cleanup of temporary file.
      }
      rethrow;
    }
  }

  @override
  Future<void> clear() async {
    final file = File(path);
    try {
      await file.delete();
    } on PathNotFoundException {
      // Nothing to clear.
    } on FileSystemException {
      if (await file.exists()) {
        rethrow;
      }
    }
  }
}
