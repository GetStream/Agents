import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart' show AITheme;
import 'package:stream_core_flutter/core.dart';

/// Makes the Stream design system's components below [child] draw with
/// [theme]: its colors, spacing, corner radii and text styles replace the
/// tokens they default from in the design system's theme, and an accent other
/// than the design system's colors links too. A text style replaces its token
/// as a whole, except that the design system's text color stays when it sets none.
///
/// The components are drawn under Material 3 even in a Material 2 app, as the
/// design system's components that are built on Material ones, such as its
/// checkbox, draw their look only there.
///
/// The theme it starts from is the package's own ([openUIStreamThemeOf]),
/// which replaces any Stream theme the app has; a [theme] of its defaults only
/// changes nothing. Everything else of the app's themes stays, the
/// component builders the app gives the design system among it.
///
/// Internal to the package.
@internal
class OpenUIStreamTheme extends StatelessWidget {
  /// Creates an [OpenUIStreamTheme].
  const OpenUIStreamTheme({super.key, required this.theme, required this.child});

  /// The theme the design system's components are drawn with.
  final OpenUIResolvedTheme theme;

  /// The widget below this one.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    // The design system keeps its theme among the Material theme's
    // extensions, so it is replaced there.
    final material = Theme.of(context);
    return Theme(
      data: material.copyWith(
        // ThemeData's constructors can't keep the rest of the app's theme.
        // ignore: deprecated_member_use
        useMaterial3: true,
        extensions: [
          for (final extension in material.extensions.values)
            if (extension is! StreamTheme) extension,
          _streamThemeOf(openUIStreamThemeOf(context), theme),
        ],
      ),
      // A Theme sets the icon theme from its data, so the one around stays.
      child: IconTheme(data: IconTheme.of(context), child: child),
    );
  }
}

/// The Stream theme the components are drawn with at [context]: the design
/// system's default for the app's brightness, with the colors the app's
/// `AITheme` sets ([AITheme.maybeOf]) over it.
///
/// An app themes the SDK with an `AITheme` only, so the design system is the
/// package's own detail: a `StreamTheme` the app placed above is not read,
/// and the one built here replaces it below the components.
///
/// Internal to the package.
@internal
StreamTheme openUIStreamThemeOf(BuildContext context) {
  final stream = StreamTheme(brightness: Theme.of(context).brightness);
  final ai = AITheme.maybeOf(context);
  if (ai == null) return stream;
  final colors = stream.colorScheme;
  return stream.copyWith(
        colorScheme: colors.copyWith(
          accentPrimary: ai.primaryColor,
          // A focused field's outline and links take the brand too.
          borderActive: ai.primaryColor,
          borderFocus: ai.primaryColor,
          textLink: ai.primaryColor,
          textOnAccent: ai.onPrimaryColor,
          textPrimary: ai.textPrimaryColor,
          textSecondary: ai.textSecondaryColor,
          textTertiary: ai.textTertiaryColor,
          backgroundApp: ai.backgroundColor,
          // A card is the subtle surface and what is set into it the
          // surface, as the SDK's own cards are drawn.
          backgroundSurfaceCard: ai.surfaceSubtleColor,
          backgroundSurface: ai.surfaceColor,
          borderDefault: ai.borderColor,
          borderSubtle: ai.borderSubtleColor,
          accentError: ai.errorColor,
          borderError: ai.errorColor,
          accentSuccess: ai.successColor,
          accentWarning: ai.warningColor,
        ),
      )
      as StreamTheme;
}

// The design system's [stream] theme with the tokens [theme] replaces.
StreamTheme _streamThemeOf(StreamTheme stream, OpenUIResolvedTheme theme) {
  final text = stream.textTheme;
  return stream.copyWith(
        colorScheme: stream.colorScheme.copyWith(
          accentPrimary: theme.accent,
          // Links take the accent, unless it is the design system's own,
          // whose links may have their own color.
          textLink: theme.accent == stream.colorScheme.accentPrimary ? stream.colorScheme.textLink : theme.accent,
          // A focused field's outline takes the accent, as in A2UI.
          borderActive: theme.accent,
          textOnAccent: theme.onAccent,
          textPrimary: theme.text,
          textSecondary: theme.secondaryText,
          textTertiary: theme.tertiaryText,
          backgroundSurfaceCard: theme.surface,
          backgroundSurface: theme.sunkenSurface,
          backgroundSurfaceSubtle: theme.subtleFill,
          borderDefault: theme.border,
          accentSuccess: theme.success,
          accentWarning: theme.warning,
          accentError: theme.error,
          accentNeutral: theme.neutral,
        ),
        spacing: stream.spacing.copyWith(
          xxs: theme.xsSpacing,
          xs: theme.sSpacing,
          sm: theme.mSpacing,
          md: theme.lSpacing,
          xl: theme.xlSpacing,
          xxl: theme.xxlSpacing,
        ),
        radius: stream.radius.copyWith(
          md: Radius.circular(theme.smallCornerRadius),
          lg: Radius.circular(theme.mediumCornerRadius),
          xl: Radius.circular(theme.cornerRadius),
          max: Radius.circular(theme.pillCornerRadius),
        ),
        textTheme: text.copyWith(
          headingMd: _replacing(text.headingMd, theme.title),
          headingSm: _replacing(text.headingSm, theme.heading),
          bodyDefault: _replacing(text.bodyDefault, theme.body),
          bodyEmphasis: _replacing(text.bodyEmphasis, theme.body.copyWith(fontWeight: text.bodyEmphasis.fontWeight)),
          captionDefault: _replacing(text.captionDefault, theme.bodySmall),
          metadataDefault: _replacing(text.metadataDefault, theme.caption),
        ),
      )
      as StreamTheme;
}

// [style] in place of the design system's [token], which keeps its color when
// [style] sets none: the OpenUI styles are colored by the components.
TextStyle _replacing(TextStyle token, TextStyle style) {
  if (style.color != null || style.foreground != null) return style;
  return style.copyWith(color: token.color);
}
