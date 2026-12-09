// ignore: deprecated_member_use
import 'package:flutter/material.dart';

/// A screen's whole content when there is nothing else to show: an icon, a title and a line
/// saying why.
class Notice extends StatelessWidget {
  const Notice({
    super.key,
    required this.icon,
    required this.title,
    required this.message,
  });

  final IconData icon;
  final String title;
  final String message;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        spacing: 8,
        children: [
          Icon(icon, size: 56, color: colors.onSurfaceVariant),
          Text(
            title,
            style: theme.textTheme.titleLarge?.copyWith(
              color: colors.onSurface,
            ),
            textAlign: TextAlign.center,
          ),
          Text(
            message,
            style: theme.textTheme.bodyMedium?.copyWith(
              color: colors.onSurfaceVariant,
            ),
            textAlign: TextAlign.center,
          ),
        ],
      ),
    );
  }
}
