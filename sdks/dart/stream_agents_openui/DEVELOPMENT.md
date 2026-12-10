# Developing stream_agents_openui

## Source

This package is a copy of `stream_chat_flutter_ai_openui` from
[GetStream/stream-chat-flutter-ai](https://github.com/GetStream/stream-chat-flutter-ai), at
`01fa8b1f0ad96bc10153a563fc20bdde27df7119`. Its charts (`lib/src/chart`, `test/src/chart`) are
`stream_chat_flutter_ai`'s `lib/src/chart` and `lib/src/theme/components/chart_theme.dart`, with
their tests, at the same commit.

The copy was made with `cp -R`, renaming only package names and import paths. Every later change
is a commit of its own. The conformance suites are a package of their own,
`stream_agents_openui_conformance`.

## Files that differ from the source

Beyond the renames the copy script makes:

- `lib/src/openui_renderer.dart`, `lib/src/engine/openui_engine.dart`,
  `lib/src/view/openui_view_scope.dart`, `lib/stream_agents_openui.dart`: the host comes from
  `stream_agents_ui`. `AIToolDefinition` is `AIUIToolDefinition`, whose `parameters` is
  `inputSchema`. `AIUILinkSchemes` is gone: a link opens with `host.open` when `host.canOpen`
  lets it, and a link is offered at all only when `isOpenableLink` (from
  `stream_agents_ui/internal.dart`) lets it, so `tel` links no longer open by default.
- `lib/src/library/openui_translations.dart`: gains `uiActionUntitled` (`Continue`), which was
  Chat AI's `AITranslations.uiActionUntitled`; `lib/src/view/openui_view.dart` reads it there.
- `lib/src/core/runtime/sort_key.dart` (new) and `builtins.dart`: `@Sort`'s key,
  `openUISortKey`, is the package's own: it folds case, drops combining marks and folds Latin
  letters by `lib/src/core/runtime/sort_key_table.g.dart`, keeping Japanese, Thai and the
  letters only Vietnamese writes, as before. The table is generated from Unicode's data by
  `sdks/dart/tool/generate_sort_key_table.py` (Python's `unicodedata`, no download): run
  `uv run tool/generate_sort_key_table.py` in `sdks/dart` to regenerate it, and `--check` to
  see whether the committed one is out of date. Unlike before, `ß` folds to `ss`, `ſ` to `s`,
  `ĳ` to `ij`, more letters with a hook, curl or stroke fold to their base letter, and two
  non-Latin characters (`ԉ`, `߀`) no longer fold.
- `lib/src/library/support/openui_icon_map.dart`: Lucide names map to Material's rounded
  `Icons`, ported from Android's table (`sdks/kotlin/openui/.../icons/LucideIcons.kt`) and its
  category fallbacks, plus the names the source's table had that Android's lacks. The lookup
  keeps the source's loose matching.
- `lib/src/library/controls/` (new): the control kit below, in place of the Stream design system.
- `lib/src/library/components/openui_buttons.dart`, `openui_fields.dart`, `openui_choices.dart`,
  `openui_form.dart`, `lib/src/library/support/openui_pickers.dart`: the kit's buttons, Material
  `TextField`s with `openUIInputDecoration` (a password too), checkboxes, switches, helper text,
  list tiles and sheet, and Material icons, in place of the Stream design system.
- `lib/src/library/components/openui_tables.dart`, `openui_lists.dart`, `openui_data_display.dart`,
  `openui_metrics.dart`, `openui_card_blocks.dart`, `openui_callout.dart`, `openui_card_text.dart`,
  `openui_text_blocks.dart`:
  the kit's buttons and a Material `TextField` (table pager, reset and save, cell editor), Material
  icons, `openUIIconOf` without a `StreamIcons`, the image cards' text in the theme's `onAccent`
  (the design system's `textOnAccent`) and their scrim as fixed colors (no OpenUI token matches
  the design system's overlay colors), in place of the Stream design system.
- `lib/src/library/components/openui_disclosures.dart`, `openui_modal.dart`, `openui_images.dart`,
  `lib/src/view/openui_view.dart`, `lib/src/library/support/openui_support.dart`: the kit's pager
  button, sheet route and header, media viewer and spinner; `AINetworkImage`, still decoded at
  `openUIDecodeWidth`, and `AIMarkdownBody` drawn under an `AITheme` made from the OpenUI's tokens; no
  `OpenUIStreamTheme`; the modal no longer carries a `StreamComponentFactory`. The media viewer's close button is a
  white `IconButton`: the source's sat on a light `StreamAppBar`, which the viewer no longer has.
- `lib/src/library/openui_theme.dart`, `openui_theme_ai_theme.dart` (new, a part of it),
  `openui_resolved_theme.dart`, `openui_component_scope.dart`, `lib/src/openui_renderer.dart`:
  `OpenUIThemeData.fromAITheme(AITheme, ThemeData)` (a card is the `AITheme`'s
  `surfaceSubtleColor` and the sunken surface its `surfaceColor`, as the source's card and surface
  tokens, so the dark theme's border and chips show on a card), the counterpart of Swift's
  `OpenUITheme(appearance:)`, replaces `OpenUIThemeData.defaults(StreamTheme)`: colors from the
  `AITheme`, the body from its `assistantTextStyle`, the other styles from the Material
  `TextTheme`, spacing and radii of the SDK's own cards. `OpenUIResolvedTheme.fromData` takes a
  `ThemeData` (and an optional `AITheme`). `lib/src/view/openui_stream_theme.dart` is deleted.
- `lib/src/chart/` (Chat AI's `lib/src/chart` and `theme/components/chart_theme.dart`): its own
  area, reached only through the new barrel `chart/chart.dart`, importing nothing else from the
  package. `ChartView` and `HeatmapChartView` take `defaults` (a `ChartThemeData` layered under
  the nearest `ChartTheme` and `theme`) and `strings` (`ChartStrings`, new in
  `chart_strings.dart`, the four chart texts of Chat AI's `AITranslations`, English in
  `DefaultChartStrings`). `ChartTheme.of` no longer reads `AITheme`; what neither sets comes
  from the Material `Theme` instead of `StreamTheme`. `chart_theme_lerp.dart` (new) copies the
  `theme_lerp` helpers.
- `lib/src/chart/chart_view.dart`: the category labels under the x axis thin out, showing every
  n-th, when they don't fit side by side, and each is cut to its room, as Kotlin's charts do
  (the source drew them all, overlapping); tested in `chart_view_test.dart`'s `category labels`.
- `lib/src/library/components/openui_charts.dart`: passes the OpenUI theme's colors and body
  style as the chart's `defaults`, and `OpenUITranslations`' chart texts as its `strings`.
- `lib/src/library/openui_translations.dart`: gains `unnamedChartSeries`, `unnamedChartSlice`
  and `chartLegendMore`. The chart's spoken summary stays English (`DefaultChartStrings`).
- `lib/src/view/openui_view.dart`: draws the components under Material 3 even in a Material 2
  app, keeping the icon theme around, as `OpenUIStreamTheme` did.
- `lib/src/library/controls/openui_media_viewer.dart`: the viewer opens with `showGeneralDialog`,
  as the source's gallery did, so the reply stays built under it; its top and bottom bars are as
  tall as their content.
- `lib/src/library/support/openui_support.dart`: `OpenUIRemoteImage` passes
  `openUIDecodeWidth` to `AINetworkImage` as `cacheWidth`, as the source did to
  `StreamNetworkImage`.
- Tests: the gallery test reads the
  example gallery from `test/fixtures/gallery/` (this package has no example app) and draws it in
  an `AIUIView`; `tel` links are not offered (see above); the IconButton tests find the
  `OutlinedButton` of its default `secondary` variant; spacing, icons and the image placeholder
  come from the port's theme and icon table.
- Tests: `test/src/openui_renderer_test.dart` (a test host that implements `AIUIHosting`, the
  link rule, `OpenUITranslations`, the conversation test on `AIUIHost` and `AIUIView`),
  `test/src/library/openui_translations_test.dart`, `test/src/library/support/openui_icon_map_test.dart`,
  `test/src/core/runtime/sort_key_test.dart` (new).
- Golden tests removed: `test/src/chart/chart_view_kinds_golden_test.dart`, the `golden` and
  `golden themed` groups of `chart_view_test.dart`, `test/src/chart/goldens/` and
  `test/flutter_test_config.dart`.
- `lib/src/view/openui_view_scope.dart`, `openui_view.dart`, `lib/src/engine/openui_engine.dart`,
  `lib/src/library/components/openui_card.dart`: the host decides which links open. The view
  takes the host's `canOpen` as `canOpenLink`, and a link is offered when it is well formed and
  `canOpenLink` lets it; `isOpenableLink` decides only for a view with no `canOpenLink`. So a
  `tel` link opens when the host's `linkSchemes` has `tel`, as in Kotlin, and not by default.
- `lib/src/library/components/openui_fields.dart`, `openui_tables.dart`: every text field's
  cursor is the accent (the error color on a field with an error), as the source's
  `StreamTextInput` drew it.
- `lib/src/library/components/openui_data_display.dart`, `openui_modal.dart`,
  `lib/src/library/support/openui_support.dart`: comments no longer speak of the design system.
- `lib/src/chart/chart_semantics.dart`, `uspec.dart`: doc references to `AITranslations` are to
  `ChartStrings`; `uspec.dart`'s `chart_theme.dart` import sits under the comment that explains it.
- Chart tests, `test/src/chart/{chart_semantics_kinds,chart_semantics,chart_theme,chart_view_curve,
  chart_view_horizontal_bar,chart_view_intrinsics,chart_view_pie_shape,chart_view_radar,
  chart_view_radial,chart_view_single_stacked_bar,chart_view_stacked_bar,uspec_equality,uspec}_test.dart`:
  on `defaults:` and `strings:` in place of `AITheme` and `AITranslations`, the Material
  fallbacks in place of `StreamTheme`'s, goldens out.
- Component tests, `test/src/library/components/openui_{card,chart,components,content,form,layout}_components_test.dart`
  and `openui_choices_test.dart`: the kit's widgets in place of the design system's finders,
  Material icons; the form test checks the fields' cursor color, the card test names the
  Material icon.
- Theme tests, `test/src/library/openui_theme_test.dart` and `openui_theme_ai_theme_test.dart`
  (new): `fromAITheme`, and an `AITheme` in the test app, `test/src/openui_test_app.dart`.
- `test/src/view/openui_view_test.dart`: no `StreamComponentFactory`.
- `test/src/openui_renderer_test.dart`: a `tel` link opens from a button, markdown and a source
  under an `AIUIHost` whose `linkSchemes` has `tel`.
- `test/fixtures/README.md`: lists `gallery/`, the source example gallery's programs.
- `lib/src/library/components/openui_charts.dart`, `lib/src/library/openui_theme.dart`: with no
  `chartPalette` (and no enclosing `ChartTheme` palette), a chart's series take iOS's and Android's
  eight fixed colors rather than the chart's own default palette.

## Control kit

`lib/src/library/controls/controls.dart` exports it; nothing in it is public. Each widget reads the
theme from `OpenUIViewScope.of(context).theme`. Material 3 only.

- `enum OpenUIButtonKind { filled, outlined, text }`; `enum OpenUIButtonSize { small, medium, large }` (32, 40, 48 high).
- `ButtonStyle openUIButtonStyle(OpenUIResolvedTheme theme, {OpenUIButtonKind kind = filled, OpenUIButtonSize size = medium, bool destructive = false, bool iconOnly = false, OutlinedBorder? shape})`
- `OpenUIButton({kind, size, destructive, shape, required VoidCallback? onPressed, required Widget child})`; `OpenUIButton.icon({kind, size, destructive, shape, required onPressed, required Widget icon, String? tooltip})`
- `InputDecoration openUIInputDecoration(OpenUIResolvedTheme theme, {String? labelText, String? hintText, String? helperText, String? errorText, bool hasError = false, Widget? suffixIcon, bool small = false})`
- `TextStyle openUIFieldTextStyle(OpenUIResolvedTheme theme, {bool small = false})`; `OpenUIHelperText(String text, {bool error = false})`
- `OpenUICheckbox({required bool value, required ValueChanged<bool>? onChanged})`; `OpenUISwitch({required value, required onChanged})`
- `OpenUIListTile({required Widget title, Widget? subtitle, Widget? leading, Widget? trailing, bool selected = false, VoidCallback? onTap})`
- `typedef OpenUISheetBuilder = Widget Function(BuildContext, ScrollController)`
- `ModalBottomSheetRoute<T> openUISheetRoute<T>(BuildContext context, {required OpenUISheetBuilder builder, bool isDismissible = true})`: captures the themes at `context`
- `Future<T?> showOpenUISheet<T>(BuildContext context, {required OpenUISheetBuilder builder, String? title, bool isDismissible = true})`; `OpenUISheetHeader({required Widget title, VoidCallback? onClose})`
- `Future<void> showOpenUIMediaViewer(BuildContext context, {required WidgetBuilder builder})`: a general dialog (as the source's `showGeneralDialog`) on the root navigator, themes captured
- `OpenUIMediaViewer({required Widget child, Widget? header, Widget? footer, bool showChrome = true})`
- `enum OpenUISpinnerSize { xs, sm, md, lg }` (16, 20, 24, 32); `OpenUISpinner({OpenUISpinnerSize size = sm, Color? color})`
- Network images: `AINetworkImage` from `package:stream_agents_ui/internal.dart`.
- Icons: `IconData openUIIconOf(String name, [String? category])` and `String? openUIIconLabel(String name)` in `support/openui_icon_map.dart`.
