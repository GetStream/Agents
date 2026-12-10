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
- `lib/src/view/openui_view_scope.dart`, `openui_view.dart`, `lib/src/engine/openui_engine.dart`,
  `lib/src/library/components/openui_card.dart`: the host decides which links open. The view
  takes the host's `canOpen` as `canOpenLink`, and a link is offered when it is well formed and
  `canOpenLink` lets it; `isOpenableLink` decides only for a view with no `canOpenLink`. So a
  `tel` link opens when the host's `linkSchemes` has `tel`, as in Kotlin, and not by default.
- `lib/src/library/openui_translations.dart`: gains `uiActionUntitled` (`Continue`), which was
  Chat AI's `AITranslations.uiActionUntitled`; `lib/src/view/openui_view.dart` reads it there.
- `lib/src/view/openui_stream_theme.dart`: gains `openUIStreamThemeOf(context)`, the Stream theme
  the components are drawn with: the design system's default for the app's Material brightness, with the colors
  the app's `AITheme` sets over it (accent, text on it, the three text colors, background, card and surface, both
  borders, error, success and warning). `OpenUIStreamTheme` installs it, restyled by the renderer's theme, around the card's
  subtree only, in place of any `StreamTheme` the app has, so `AITheme` is the only theme an app sets and an app's
  own `StreamTheme` (as `flutter_assistant` has) does not reach the cards. A card is `surfaceSubtleColor` and what
  is set into it `surfaceColor`, as the SDK's own cards. The precedence is the renderer's theme (`theme:`, the
  nearest `OpenUITheme`), then the `AITheme`, then the design system's defaults. Nothing of `stream_core_flutter` or `stream_core` is exported.
- `lib/src/library/support/openui_support.dart`: `OpenUIMarkdownText` draws the SDK's
  `AIMarkdownBody` under an `AITheme` made from the OpenUI's tokens, since the SDK's markdown
  reads `AITheme` where Chat AI's read the Stream theme.
- `lib/src/library/components/openui_buttons.dart`: an `IconButton` keeps its own size, at the
  start, instead of stretching across a card's column, as on Android; the source's
  `StreamButton.icon` stretched too. Tested in `openui_form_components_test.dart`.
- `lib/src/library/openui_component_scope.dart`, `openui_resolved_theme.dart`,
  `lib/src/library/support/openui_support.dart`: imports sorted; `stream_core_flutter` imported
  where the Chat AI barrel re-exported it.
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
  style as the chart's `defaults`, and `OpenUITranslations`' chart texts as its `strings`. With
  no `chartPalette` (and no enclosing `ChartTheme` palette), a chart's series take iOS's and
  Android's eight fixed colors rather than the chart's own default palette
  (`lib/src/library/openui_theme.dart` documents them).
- `lib/src/library/openui_translations.dart`: gains `unnamedChartSeries`, `unnamedChartSlice`
  and `chartLegendMore`. The chart's spoken summary stays English (`DefaultChartStrings`).
- `lib/src/chart/chart_semantics.dart`, `uspec.dart`: doc references to `AITranslations` are to
  `ChartStrings`; `uspec.dart`'s `chart_theme.dart` import sits under the comment that explains it.
- Chart tests, `test/src/chart/{chart_semantics_kinds,chart_semantics,chart_theme,chart_view_curve,
  chart_view_horizontal_bar,chart_view_intrinsics,chart_view_pie_shape,chart_view_radar,
  chart_view_radial,chart_view_single_stacked_bar,chart_view_stacked_bar,uspec_equality,uspec}_test.dart`:
  on `defaults:` and `strings:` in place of `AITheme` and `AITranslations`, the Material
  fallbacks in place of `StreamTheme`'s, goldens out. `openui_chart_components_test.dart`: the
  default palette.
- Golden tests removed: `test/src/chart/chart_view_kinds_golden_test.dart`, the `golden` and
  `golden themed` groups of `chart_view_test.dart`, `test/src/chart/goldens/` and
  `test/flutter_test_config.dart`.
- Tests: the gallery test reads the example gallery from `test/fixtures/gallery/` (this package
  has no example app) and draws it in an `AIUIView`; `tel` links are not offered by default (see
  above) in `openui_components_test.dart` and `openui_content_components_test.dart`.
- Tests: `test/src/openui_renderer_test.dart` (a test host that implements `AIUIHosting`, the
  link rule, `OpenUITranslations`, the conversation test on `AIUIHost` and `AIUIView`, an
  `AITheme`'s brand on a card and an `OpenUIThemeData` over it; a `tel` link opens from a button,
  markdown and a source under an `AIUIHost` whose `linkSchemes` has `tel`),
  `test/src/library/openui_translations_test.dart`.
- `lib/src/openui_renderer.dart`, `lib/src/library/openui_theme.dart`, `lib/src/view/openui_view.dart`: docs say
  the defaults come from the `AITheme` and the app's brightness.
- `test/src/openui_test_app.dart`: `testApp` and `pumpOpenUI` take the app's `aiTheme`; the app's
  brightness is its `stream` theme's.
- `test/src/view/openui_view_test.dart`: an `AITheme`'s colors reach the design system's
  components, an `OpenUIThemeData` wins over them, and an `AITheme`'s brand and dark mode reach
  them under an app's own red dark `StreamTheme`; without a theme the components get the design
  system's defaults (the source compared them with the app's `StreamTheme`); the partial text
  style test reads the installed `StreamTheme` rather than `StreamTheme.of`, which since
  `stream_core_flutter` 0.5.5 adds the app's Material font.
- `test/src/library/openui_theme_test.dart`: the spacing and radius token test resolves with
  `fromData`, since an app's own `StreamTheme` is no longer read.
- `test/src/library/components/openui_form_components_test.dart`: `containsSemantics` is
  `isSemantics`, as the deprecation asks.
- `test/fixtures/README.md`: lists `gallery/`, the source example gallery's programs.

- `lib/src/library/openui_theme.dart`: gains `OpenUIThemeData.fromAITheme(AITheme, ThemeData)`, the SDK's card look,
  from `openui_theme_ai_theme.dart` (new, a part of it, as in GetStream/Agents#3277 with its own text-style helper,
  so it returns the same values; tested in `test/src/library/openui_theme_ai_theme_test.dart`). A reply does not
  default to it: an app passes it as the renderer's `theme:` for that look. The source's
  `OpenUIThemeData.defaults(StreamTheme)` is the internal top-level `openUIStreamDefaults(StreamTheme)`, so no
  public signature names a `stream_core_flutter` type; the public docs name none either.

The public API (every name the barrel exports, with each public member's signature) is identical to
GetStream/Agents#3277's, so either implementation can replace the other without a breaking change.

## Stream's design system

The components are drawn with Stream's design system, `stream_core_flutter`, as in the source:
`StreamButton`, `StreamTextInput`, `StreamCheckbox`, `StreamSwitch`, `StreamListTile`,
`StreamSheetRoute`, `StreamNetworkImage`, `StreamMediaViewer`, `StreamLoadingSpinner`,
`context.streamIcons` (the Lucide icon table maps to them) and the theme tokens, with
`OpenUIStreamTheme` restyling the design system's components below a view. An app's
`StreamComponentFactory` builders apply to them. `@Sort` orders text by `stream_core`'s
`normalizeStringForSort`, as the source does. `tool/check_boundaries.dart` lets the renderers (and
only them) depend on `stream_core_flutter` and `stream_core`; `stream_agents_ui`,
`stream_agents_core` and `stream_agents_voice` stay free of both. The chart area stays free of the
design system too.

This is one of two implementations. The other (GetStream/Agents#3277) replaces the design system
with a private Material 3 control kit, a Material icon table and its own Unicode sort key, and
themes the cards with `OpenUIThemeData.fromAITheme`.
