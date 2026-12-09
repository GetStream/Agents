// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_openui/stream_agents_openui.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

/// Brand presets: the accent the app's [AITheme] gives OpenUI and A2UI cards and the app's own
/// components, and the corners the cards are drawn with.
enum BrandProfile {
  stream(
    title: 'Stream Default',
    subtitle: 'Electric blue accent · 16pt rounded cards',
    accent: Color(0xFF005FFF),
    cornerRadius: 16,
  ),
  ember(
    title: 'Ember Hospitality',
    subtitle: 'Warm terracotta accent · 10pt compact cards',
    accent: Color(0xFFD95D24),
    cornerRadius: 10,
  ),
  nordic(
    title: 'Nordic Mobility',
    subtitle: 'Crisp teal accent · 6pt architectural edges',
    accent: Color(0xFF0F766E),
    cornerRadius: 6,
  );

  const BrandProfile({
    required this.title,
    required this.subtitle,
    required this.accent,
    required this.cornerRadius,
  });

  final String title;
  final String subtitle;
  final Color accent;
  final double cornerRadius;

  // The accent reaches the cards through the app's AITheme; only the corners are the brand's own.
  A2UIThemeData get a2uiTheme => A2UIThemeData(
    cornerRadius: cornerRadius,
    buttonCornerRadius: cornerRadius * 0.75,
    controlCornerRadius: cornerRadius / 2,
  );

  OpenUIThemeData get openUITheme => OpenUIThemeData(
    cornerRadius: cornerRadius,
    mediumCornerRadius: cornerRadius * 0.75,
    smallCornerRadius: cornerRadius / 2,
  );

  VoiceTheme get voiceTheme =>
      VoiceTheme(agentColors: [accent], userColors: VoiceTheme.defaultUserColors);

  /// The brand chosen in Settings, kept between launches once [load] has run.
  static final ValueNotifier<BrandProfile> active = ValueNotifier(BrandProfile.stream);

  /// Where the chosen brand is kept, by its name.
  static const _storageKey = 'brand';

  /// Reads the brand chosen at an earlier launch into [active], and keeps each one chosen from
  /// now on.
  ///
  /// A brand that can't be read leaves the default in place: the app opens all the same.
  static Future<void> load() async {
    try {
      final stored = await SharedPreferencesAsync().getString(_storageKey);
      active.value = values.asNameMap()[stored] ?? active.value;
    } on Exception catch (error) {
      debugPrint('Reading the chosen brand failed: $error');
    }
    if (_keeping) return;
    _keeping = true;
    active.addListener(_save);
  }

  /// Whether [active] is saved as it changes, which it is once [load] has run.
  static bool _keeping = false;

  static Future<void> _save() async {
    try {
      await SharedPreferencesAsync().setString(_storageKey, active.value.name);
    } on Exception catch (error) {
      debugPrint('Saving the chosen brand failed: $error');
    }
  }
}

/// Inherited brand tokens read by the app's own components.
class BrandThemeData extends InheritedWidget {
  const BrandThemeData({super.key, required this.profile, required super.child});

  final BrandProfile profile;

  static BrandProfile of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<BrandThemeData>()?.profile ??
      BrandProfile.active.value;

  @override
  bool updateShouldNotify(BrandThemeData oldWidget) => oldWidget.profile != profile;
}

/// Applies the active [BrandProfile]'s corners to OpenUI and A2UI subtrees.
class BrandThemeScope extends StatelessWidget {
  const BrandThemeScope({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<BrandProfile>(
      valueListenable: BrandProfile.active,
      builder: (context, profile, _) => BrandThemeData(
        profile: profile,
        child: A2UITheme(
          data: profile.a2uiTheme,
          child: OpenUITheme(data: profile.openUITheme, child: child),
        ),
      ),
    );
  }
}
