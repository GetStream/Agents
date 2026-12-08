/// Structural equality for immutable value models, recursing into [Map], [List], and [Set] values.
bool deepEquals(Object? a, Object? b) {
  if (identical(a, b)) return true;
  if (a is Map && b is Map) {
    if (a.length != b.length) return false;
    for (final MapEntry(:key, :value) in a.entries) {
      if (!b.containsKey(key) || !deepEquals(value, b[key])) return false;
    }
    return true;
  }
  if (a is List && b is List) {
    if (a.length != b.length) return false;
    // Compare from the end first: streaming turns/lists typically differ at the tail.
    for (var i = a.length - 1; i >= 0; i--) {
      if (!deepEquals(a[i], b[i])) return false;
    }
    return true;
  }
  if (a is Set && b is Set) {
    return a.length == b.length && a.containsAll(b);
  }
  return a == b;
}

/// Structural hash code matching [deepEquals].
int deepHash(Object? value) {
  if (value is Map) {
    return Object.hashAllUnordered([
      for (final MapEntry(:key, :value) in value.entries)
        Object.hash(deepHash(key), deepHash(value)),
    ]);
  }
  if (value is List) {
    return Object.hashAll([for (final item in value) deepHash(item)]);
  }
  if (value is Set) {
    return Object.hashAllUnordered([for (final item in value) deepHash(item)]);
  }
  return value.hashCode;
}
