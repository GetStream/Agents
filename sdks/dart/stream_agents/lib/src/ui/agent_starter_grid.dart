// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Immutable onboarding prompt card displayed by [AgentStarterGrid].
@immutable
final class AgentStarter {
  /// Creates an [AgentStarter].
  const AgentStarter({required this.title, required this.prompt, this.subtitle, this.icon});

  /// Short headline shown on the starter card.
  final String title;

  /// Full prompt text sent when the user selects this starter.
  final String prompt;

  /// Optional secondary caption shown beneath [title].
  final String? subtitle;

  /// Optional leading icon shown in the starter card.
  final IconData? icon;

  /// Returns a copy of this starter with the provided fields replaced.
  AgentStarter copyWith({String? title, String? prompt, String? subtitle, IconData? icon}) =>
      AgentStarter(
        title: title ?? this.title,
        prompt: prompt ?? this.prompt,
        subtitle: subtitle ?? this.subtitle,
        icon: icon ?? this.icon,
      );

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is AgentStarter &&
        other.title == title &&
        other.prompt == prompt &&
        other.subtitle == subtitle &&
        other.icon == icon;
  }

  @override
  int get hashCode => Object.hash(title, prompt, subtitle, icon);

  @override
  String toString() =>
      'AgentStarter(title: $title, prompt: $prompt, subtitle: $subtitle, icon: $icon)';
}

/// Responsive multi-column grid of rich onboarding starter cards.
///
/// Lays out [starters] in rows of [crossAxisCount] (default `2`) with equal-height cards per row
/// so the grid embeds cleanly inside scrollable empty states or columns without fixed aspect-ratio
/// overflows.
class AgentStarterGrid extends StatelessWidget {
  /// Creates an [AgentStarterGrid].
  const AgentStarterGrid({
    super.key,
    required this.starters,
    required this.onSelected,
    this.crossAxisCount = 2,
    this.spacing = 12,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
    this.itemBuilder,
  }) : assert(crossAxisCount > 0, 'crossAxisCount must be greater than 0');

  /// Starter items to display.
  final List<AgentStarter> starters;

  /// Called with the selected [AgentStarter] when a card is tapped.
  final ValueChanged<AgentStarter> onSelected;

  /// Number of cards per row. Defaults to `2`.
  final int crossAxisCount;

  /// Horizontal and vertical spacing between cards. Defaults to `12`.
  final double spacing;

  /// Outer padding around the grid.
  final EdgeInsetsGeometry padding;

  /// Optional custom card builder receiving the [AgentStarter] and a ready-to-wire `onTap`
  /// callback that invokes [onSelected].
  final Widget Function(BuildContext context, AgentStarter starter, VoidCallback onTap)?
  itemBuilder;

  @override
  Widget build(BuildContext context) {
    if (starters.isEmpty) return const SizedBox.shrink();

    return EnsureStreamTheme(
      child: Builder(
        builder: (context) {
          final rows = <Widget>[];
          for (var i = 0; i < starters.length; i += crossAxisCount) {
            final rowCells = <Widget>[];
            for (var col = 0; col < crossAxisCount; col++) {
              final index = i + col;
              if (index < starters.length) {
                final starter = starters[index];
                void handleTap() => onSelected(starter);
                rowCells.add(
                  Expanded(
                    child:
                        itemBuilder?.call(context, starter, handleTap) ??
                        _DefaultStarterCard(starter: starter, onTap: handleTap),
                  ),
                );
              } else {
                rowCells.add(const Expanded(child: SizedBox.shrink()));
              }
            }
            rows.add(
              IntrinsicHeight(
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  spacing: spacing,
                  children: rowCells,
                ),
              ),
            );
          }

          return Padding(
            padding: padding,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              spacing: spacing,
              children: rows,
            ),
          );
        },
      ),
    );
  }
}

class _DefaultStarterCard extends StatelessWidget {
  const _DefaultStarterCard({required this.starter, required this.onTap});

  final AgentStarter starter;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final textTheme = context.streamTextTheme;
    final subtitle = starter.subtitle?.trim();

    return Material(
      color: colors.backgroundSurfaceCard,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(color: colors.borderSubtle),
      ),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (starter.icon case final iconData?) ...[
                Container(
                  width: 32,
                  height: 32,
                  decoration: BoxDecoration(
                    color: colors.accentPrimarySubtle,
                    borderRadius: BorderRadius.circular(10),
                  ),
                  alignment: Alignment.center,
                  child: Icon(iconData, size: 18, color: colors.accentPrimary),
                ),
                const SizedBox(height: 10),
              ],
              Text(
                starter.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: textTheme.bodyEmphasis.copyWith(color: colors.textPrimary),
              ),
              if (subtitle != null && subtitle.isNotEmpty) ...[
                const SizedBox(height: 4),
                Text(
                  subtitle,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: textTheme.captionDefault.copyWith(color: colors.textSecondary),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
