import 'dart:typed_data';

/// Web fallback for `dart:isolate`'s [TransferableTypedData], which keeps the same bytes without
/// cross-isolate transfer.
final class TransferableTypedData {
  /// Packs [list] into a contiguous buffer that [materialize] returns.
  TransferableTypedData.fromList(List<TypedData> list) : _bytes = _pack(list);

  final ByteBuffer _bytes;

  /// Returns the packed bytes.
  ByteBuffer materialize() => _bytes;

  static ByteBuffer _pack(List<TypedData> list) {
    if (list.length == 1) {
      final only = list.first;
      if (only.offsetInBytes == 0 && only.lengthInBytes == only.buffer.lengthInBytes) {
        return only.buffer;
      }
      return Uint8List.fromList(
        only.buffer.asUint8List(only.offsetInBytes, only.lengthInBytes),
      ).buffer;
    }
    var total = 0;
    for (final chunk in list) {
      total += chunk.lengthInBytes;
    }
    final out = Uint8List(total);
    var offset = 0;
    for (final chunk in list) {
      final view = chunk.buffer.asUint8List(chunk.offsetInBytes, chunk.lengthInBytes);
      out.setRange(offset, offset + view.length, view);
      offset += view.length;
    }
    return out.buffer;
  }
}
