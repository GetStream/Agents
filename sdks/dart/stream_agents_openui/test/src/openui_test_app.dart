import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import 'core/runtime/fake_timers.dart';
import 'core/runtime/fake_tools.dart';

/// The runtime of a reply read with [library], its tools answered by [tools].
OpenUIRuntime testRuntime({OpenUILibrary? library, FakeTools? tools}) {
  final definition = (library ?? OpenUILibrary.chat).definition;
  return OpenUIRuntime(
    schema: definition.schema,
    isBindable: definition.isBindable,
    tools: tools ?? FakeTools(),
    timer: FakeTimers().call,
  );
}

/// The app theme of [testApp] by default: the SDK's light [AITheme], which
/// sets every value.
final ThemeData lightAppTheme = AITheme.light().toThemeData();

/// The SDK's dark [AITheme] as an app theme.
final ThemeData darkAppTheme = AITheme.dark().toThemeData();

/// The theme the components draw with under [appTheme] ([lightAppTheme] by
/// default) and no OpenUITheme.
OpenUIResolvedTheme resolvedTheme([ThemeData? appTheme]) =>
    OpenUIResolvedTheme.fromData(const OpenUIThemeData.empty(), appTheme ?? lightAppTheme);

/// [child] in an app themed with [appTheme] ([lightAppTheme] by default).
Widget testApp(Widget child, {ThemeData? appTheme}) {
  return MaterialApp(
    theme: appTheme ?? lightAppTheme,
    home: Material(
      child: Align(
        alignment: Alignment.topLeft,
        child: SizedBox(width: 360, child: child),
      ),
    ),
  );
}

/// Pumps the view of [runtime]'s program, once it has read [program] to its
/// end.
Future<void> pumpOpenUI(
  WidgetTester tester,
  OpenUIRuntime runtime, {
  String? program,
  bool isStreaming = false,
  OpenUILibrary? library,
  OpenUIThemeData? theme,
  OpenUIOpenLink? onOpenLink,
  ThemeData? appTheme,
}) async {
  if (program != null) runtime.update(program, isStreaming: isStreaming);
  await tester.pumpWidget(
    testApp(
      OpenUIView(runtime: runtime, library: library ?? OpenUILibrary.chat, theme: theme, onOpenLink: onOpenLink),
      appTheme: appTheme,
    ),
  );
}
