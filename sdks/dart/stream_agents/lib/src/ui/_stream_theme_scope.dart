// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'stream_agents_theme.dart';

/// Ensures a [StreamTheme] extension is registered on the ambient [ThemeData].
///
/// If an ancestor [Theme] already carries a [StreamTheme], [child] is returned directly.
/// Otherwise, a default [StreamTheme] matching the ambient brightness is attached alongside any
/// existing theme extensions so drop-in Stream AI widgets work inside a plain [MaterialApp].
@internal
class EnsureStreamTheme extends StatelessWidget {
  /// Creates an [EnsureStreamTheme] wrapper around [child].
  const EnsureStreamTheme({super.key, required Widget this.child}) : builder = null;

  /// Creates an [EnsureStreamTheme] that builds its child with a [BuildContext] guaranteed to have
  /// [StreamTheme] registered.
  const EnsureStreamTheme.builder({super.key, required WidgetBuilder this.builder}) : child = null;

  /// The subtree that reads [StreamTheme], when constructed with the default constructor.
  final Widget? child;

  /// Builder invoked with a [BuildContext] carrying [StreamTheme], when constructed with
  /// [EnsureStreamTheme.builder].
  final WidgetBuilder? builder;

  @override
  Widget build(BuildContext context) {
    final content = builder != null ? Builder(builder: builder!) : child!;
    final theme = Theme.of(context);
    final hasStream = theme.extension<StreamTheme>() != null;
    final hasAi = theme.extension<AITheme>() != null;
    if (hasStream && hasAi) return content;

    final defaults = theme.brightness == Brightness.dark
        ? StreamAgentsThemeData.dark()
        : StreamAgentsThemeData.light();
    return Theme(
      data: theme.copyWith(
        extensions: [
          ...theme.extensions.values,
          if (!hasStream) defaults.resolvedStreamTheme,
          if (!hasAi) defaults.resolvedAiTheme,
        ],
      ),
      child: content,
    );
  }
}

/// Wraps [child] in a [StreamComponentFactory] merging [defaults], any enclosing
/// [StreamComponentFactory] extensions, and [overrides] (with later layers taking precedence).
///
/// Returns [child] directly when neither [defaults] nor [overrides] supply any extensions.
Widget wrapMergedComponentFactory(
  BuildContext context, {
  Iterable<StreamComponentBuilderExtension<Object>>? defaults,
  Iterable<StreamComponentBuilderExtension<Object>>? overrides,
  required Widget child,
}) {
  final defaultList = defaults?.toList(growable: false);
  final overrideList = overrides?.toList(growable: false);
  final hasDefaults = defaultList != null && defaultList.isNotEmpty;
  final hasOverrides = overrideList != null && overrideList.isNotEmpty;
  if (!hasDefaults && !hasOverrides) return child;

  final existing = context.dependOnInheritedWidgetOfExactType<StreamComponentFactory>()?.builders;
  final mergedExtensions = <Object, StreamComponentBuilderExtension<Object>>{
    if (hasDefaults)
      for (final ext in defaultList) ext.type: ext,
    ...?existing?.extensions,
    if (hasOverrides)
      for (final ext in overrideList) ext.type: ext,
  };
  final mergedBuilders = existing != null
      ? existing.copyWith(extensions: mergedExtensions)
      : StreamComponentBuilders(extensions: mergedExtensions.values);
  return StreamComponentFactory(builders: mergedBuilders, child: child);
}
