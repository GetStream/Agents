import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/src/a2ui_error.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_catalog.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_theme.dart';
import 'package:stream_agents_a2ui/src/core/a2ui_action_event.dart';
import 'package:stream_agents_a2ui/src/core/a2ui_adapter.dart';
import 'package:stream_agents_a2ui/src/localization/a2ui_translations.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_scope.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_view.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_core_flutter/core.dart';

// Shows a surface of [components] and [data], the way a reply shows it, in a
// box at most [width] wide, and returns the processor, disposed when the test
// ends. The events of the surface's actions go to [events], and the links
// they open to [onOpenLink]. With [translations], the app sits under an
// [A2UITranslationsScope] of them.
Future<A2UIProcessor> pumpSurface(
  WidgetTester tester, {
  required List<Map<String, Object?>> components,
  Map<String, Object?> data = const {},
  A2UICatalog catalog = A2UICatalog.basic,
  A2UIThemeData? theme,
  A2UIMediaUrl mediaUrl = a2uiWebMediaUrl,
  List<A2UIError>? errors,
  List<A2UIActionEvent>? events,
  A2UIOpenLink? onOpenLink,
  TextDirection direction = TextDirection.ltr,
  double width = 400,
  Brightness brightness = Brightness.light,
  StreamComponentBuilders? builders,
  StreamTheme? streamTheme,
  AITheme? aiTheme,
  A2UITranslations? translations,
}) async {
  final processor = A2UIProcessor(catalogs: A2UICatalogs(), onError: errors?.add, onAction: events?.add);
  addTearDown(processor.dispose);
  processor.apply([createSurface(components, data: data)]);
  final app = surfaceApp(
    processor.surface('s')!,
    catalog: catalog,
    theme: theme,
    mediaUrl: mediaUrl,
    onOpenLink: onOpenLink,
    direction: direction,
    width: width,
    brightness: brightness,
    builders: builders,
    streamTheme: streamTheme,
    aiTheme: aiTheme,
  );
  await tester.pumpWidget(translations == null ? app : A2UITranslationsScope(translations: translations, child: app));
  return processor;
}

// An app that shows [surface] at the top of a box at most [width] wide, under
// a Stream theme of [brightness], or [streamTheme], and the app's [aiTheme],
// with the component [builders] of the app, if any.
Widget surfaceApp(
  A2UISurface surface, {
  A2UICatalog catalog = A2UICatalog.basic,
  A2UIThemeData? theme,
  A2UIMediaUrl mediaUrl = a2uiWebMediaUrl,
  A2UIOpenLink? onOpenLink,
  TextDirection direction = TextDirection.ltr,
  double width = 400,
  Brightness brightness = Brightness.light,
  StreamComponentBuilders? builders,
  StreamTheme? streamTheme,
  AITheme? aiTheme,
}) {
  return MaterialApp(
    theme: ThemeData(
      brightness: streamTheme?.colorScheme.brightness ?? brightness,
      extensions: [
        streamTheme ?? StreamTheme(brightness: brightness),
        ?aiTheme,
      ],
    ),
    builder: (context, child) => StreamComponentFactory(builders: builders ?? StreamComponentBuilders(), child: child!),
    home: Directionality(
      textDirection: direction,
      child: Material(
        child: Align(
          alignment: AlignmentDirectional.topStart,
          child: ConstrainedBox(
            constraints: BoxConstraints(maxWidth: width),
            child: SingleChildScrollView(
              child: A2UISurfaceView(
                surface: surface,
                catalog: catalog,
                theme: theme,
                mediaUrl: mediaUrl,
                onOpenLink: onOpenLink,
              ),
            ),
          ),
        ),
      ),
    ),
  );
}

// The message that creates surface `s` with [components], if any, and [data].
String createSurface(List<Map<String, Object?>> components, {Map<String, Object?> data = const {}}) {
  return jsonEncode({
    'version': '1.0',
    'createSurface': {
      'surfaceId': 's',
      'catalogId': A2UICatalogs.defaultCatalogId,
      'dataModel': data,
      if (components.isNotEmpty) 'components': components,
    },
  });
}

// The message that adds [components] to surface `s`.
String updateComponents(List<Map<String, Object?>> components) {
  return jsonEncode({
    'version': '1.0',
    'updateComponents': {'surfaceId': 's', 'components': components},
  });
}

// The message that sets [path] of surface `s`'s data model to [value].
String updateData(String path, Object? value) {
  return jsonEncode({
    'version': '1.0',
    'updateDataModel': {'surfaceId': 's', 'path': path, 'value': value},
  });
}

// The theme a surface under a light Stream theme is drawn with.
A2UIResolvedTheme lightTheme() => A2UIResolvedTheme.fromData(const A2UIThemeData.empty(), StreamTheme.light());

// A root column of [children], each given as a component.
List<Map<String, Object?>> inColumn(List<Map<String, Object?>> children) => [
  {
    'id': 'root',
    'component': 'Column',
    'children': [for (final child in children) child['id']],
  },
  ...children,
];
