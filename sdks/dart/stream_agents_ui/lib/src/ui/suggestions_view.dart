// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import 'ai_theme.dart';

/// Horizontal scrollable strip of quick-reply suggestion chips.
class SuggestionsView extends StatelessWidget {
  /// Creates an [SuggestionsView].
  const SuggestionsView({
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
