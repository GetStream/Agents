// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:widgetbook/widgetbook.dart';

import 'catalog/composer_onboarding_catalog.dart';
import 'catalog/errors_themes_catalog.dart';
import 'catalog/messages_content_catalog.dart';
import 'catalog/screens_catalog.dart';
import 'catalog/tools_approvals_catalog.dart';
import 'catalog/voice_catalog.dart';
import 'support/preview_host.dart';

void main() {
  runApp(const StreamAgentsWidgetbookApp());
}

/// All top-level catalog folders exposed in Widgetbook and exercised by `test/smoke_test.dart`.
List<WidgetbookNode> buildWidgetbookDirectories() => [
  buildScreensFolder(),
  buildComposerOnboardingFolder(),
  buildMessagesContentFolder(),
  buildToolsApprovalsFolder(),
  buildVoiceFolder(),
  buildErrorsThemesFolder(),
];

/// Open-source Widgetbook workbench for reviewing `stream_agents_ui` and `stream_agents_voice`.
class StreamAgentsWidgetbookApp extends StatelessWidget {
  const StreamAgentsWidgetbookApp({super.key});

  @override
  Widget build(BuildContext context) {
    return Widgetbook.material(
      directories: buildWidgetbookDirectories(),
      addons: [
        // ViewportAddon must be first so downstream addons & MediaQueries measure the simulated
        // viewport rather than the host browser window.
        ViewportAddon([
          Viewports.none,
          IosViewports.iPhone13,
          AndroidViewports.samsungGalaxyNote20,
          IosViewports.iPad,
          MacosViewports.macbookPro,
        ]),
        MaterialThemeAddon(themes: buildWidgetbookThemes()),
        TextScaleAddon(min: 1.0, max: 2.0, initialScale: 1.0, divisions: 4),
        InspectorAddon(),
      ],
    );
  }
}
