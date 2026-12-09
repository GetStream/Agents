import 'package:collection/collection.dart';
import 'package:flutter/foundation.dart';

import 'json_fields.dart';

/// One of the app's tools that a reply's UI can run on this device, as a renderer tells the agent
/// about it.
@immutable
final class AIUIToolDefinition {
  /// Creates an [AIUIToolDefinition].
  const AIUIToolDefinition({
    required this.name,
    this.description = '',
    this.inputSchema,
    this.isReadOnly = false,
  });

  /// The tool's name.
  final String name;

  /// What the tool does, for the agent.
  final String description;

  /// The JSON Schema of the tool's arguments, or `null` when it takes none.
  final Map<String, Object?>? inputSchema;

  /// Whether the tool only reads, so a reply's UI may run it without the person asking.
  final bool isReadOnly;

  /// The definition as its portable JSON. An empty description and a missing schema are left out.
  Map<String, Object?> toJson() => <String, Object?>{
    'name': name,
    if (description.isNotEmpty) 'description': description,
    if (inputSchema case final schema?) 'inputSchema': deepCopy(schema),
    'annotations': <String, Object?>{'readOnlyHint': isReadOnly},
  };

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIUIToolDefinition &&
          other.name == name &&
          other.description == description &&
          other.isReadOnly == isReadOnly &&
          const DeepCollectionEquality().equals(other.inputSchema, inputSchema);

  @override
  int get hashCode =>
      Object.hash(name, description, isReadOnly, const DeepCollectionEquality().hash(inputSchema));

  @override
  String toString() => 'AIUIToolDefinition($name, isReadOnly: $isReadOnly)';
}
