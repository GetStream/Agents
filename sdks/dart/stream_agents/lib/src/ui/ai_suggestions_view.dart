// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import 'ai_theme.dart';

/// Horizontal scrollable strip of quick-reply suggestion chips.
class AISuggestionsView extends StatelessWidget {
  /// Creates an [AISuggestionsView].
  const AISuggestionsView({
    super.key,
    required this.suggestions,
    required this.onSuggestionSelected,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
  });

  /// Suggestion prompts shown as tappable chips.
  final List<String> suggestions;

  /// Invoked with the selected suggestion string.
  final ValueChanged<String> onSuggestionSelected;

  /// Outer padding around the scrollable chip strip.
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    if (suggestions.isEmpty) return const SizedBox.shrink();

    final aiTheme = AITheme.of(context);
    final bg = aiTheme.suggestionBackgroundColor ?? aiTheme.backgroundColor ?? Colors.transparent;
    final border = aiTheme.suggestionBorderColor ?? aiTheme.borderColor ?? Colors.grey.shade300;
    final style =
        aiTheme.suggestionTextStyle ??
        TextStyle(color: aiTheme.textSecondaryColor, fontSize: 13, fontWeight: FontWeight.w400);

    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      padding: padding,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        spacing: 8,
        children: [
          for (final suggestion in suggestions)
            Material(
              color: bg,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(20),
                side: BorderSide(color: border),
              ),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                onTap: () => onSuggestionSelected(suggestion),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                  child: Text(suggestion, style: style),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

/// Immutable onboarding prompt card displayed by [AIStarterGrid].
@immutable
final class AIStarter {
  /// Creates an [AIStarter].
  const AIStarter({required this.title, required this.prompt, this.subtitle, this.icon});

  /// Short headline shown on the starter card.
  final String title;

  /// Full prompt text sent when the user selects this starter.
  final String prompt;

  /// Optional secondary caption shown beneath [title].
  final String? subtitle;

  /// Optional leading icon shown in the starter card.
  final IconData? icon;

  /// Returns a copy of this starter with the provided fields replaced.
  AIStarter copyWith({String? title, String? prompt, String? subtitle, IconData? icon}) =>
      AIStarter(
        title: title ?? this.title,
        prompt: prompt ?? this.prompt,
        subtitle: subtitle ?? this.subtitle,
        icon: icon ?? this.icon,
      );

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is AIStarter &&
        other.title == title &&
        other.prompt == prompt &&
        other.subtitle == subtitle &&
        other.icon == icon;
  }

  @override
  int get hashCode => Object.hash(title, prompt, subtitle, icon);

  @override
  String toString() =>
      'AIStarter(title: $title, prompt: $prompt, subtitle: $subtitle, icon: $icon)';
}

/// Responsive multi-column grid of rich onboarding starter cards.
class AIStarterGrid extends StatelessWidget {
  /// Creates an [AIStarterGrid].
  const AIStarterGrid({
    super.key,
    required this.starters,
    required this.onSelected,
    this.crossAxisCount = 2,
    this.spacing = 12,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
    this.itemBuilder,
  }) : assert(crossAxisCount > 0, 'crossAxisCount must be greater than 0');

  /// Starter items to display.
  final List<AIStarter> starters;

  /// Called with the selected [AIStarter] when a card is tapped.
  final ValueChanged<AIStarter> onSelected;

  /// Number of cards per row. Defaults to `2`.
  final int crossAxisCount;

  /// Horizontal and vertical spacing between cards. Defaults to `12`.
  final double spacing;

  /// Outer padding around the grid.
  final EdgeInsetsGeometry padding;

  /// Optional custom card builder receiving the [AIStarter] and a ready-to-wire `onTap` callback.
  final Widget Function(BuildContext context, AIStarter starter, VoidCallback onTap)? itemBuilder;

  @override
  Widget build(BuildContext context) {
    if (starters.isEmpty) return const SizedBox.shrink();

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
  }
}

class _DefaultStarterCard extends StatelessWidget {
  const _DefaultStarterCard({required this.starter, required this.onTap});

  final AIStarter starter;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final subtitle = starter.subtitle?.trim();

    return Material(
      color: aiTheme.surfaceSubtleColor,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(color: aiTheme.borderSubtleColor ?? Colors.transparent),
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
                    color: primary.withValues(alpha: 0.12),
                    borderRadius: BorderRadius.circular(10),
                  ),
                  alignment: Alignment.center,
                  child: Icon(iconData, size: 18, color: primary),
                ),
                const SizedBox(height: 10),
              ],
              Text(
                starter.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: aiTheme.textPrimaryColor,
                  fontSize: 14,
                  fontWeight: FontWeight.w500,
                ),
              ),
              if (subtitle != null && subtitle.isNotEmpty) ...[
                const SizedBox(height: 4),
                Text(
                  subtitle,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: aiTheme.textSecondaryColor, fontSize: 12),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
