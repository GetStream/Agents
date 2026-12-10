# Developing stream_agents_a2ui

## Source

The package is a copy of Stream Chat's `stream_chat_flutter_ai_a2ui` 0.3.0, from
[`GetStream/stream-chat-flutter-ai`](https://github.com/GetStream/stream-chat-flutter-ai) at commit
`01fa8b1f0ad96bc10153a563fc20bdde27df7119` (`packages/stream_chat_flutter_ai_a2ui`). Its conformance suites are in
`../stream_agents_a2ui_conformance`, copied from `stream_chat_flutter_ai_a2ui_conformance` at the same commit.

The copy was made with `cp -R`, not by hand. It copies `lib`, `test`, `doc`, `dart_test.yaml` and `README.md`, renames the barrel to `stream_agents_a2ui.dart`, and
replaces the package names (`stream_chat_flutter_ai_a2ui` → `stream_agents_a2ui`, the Chat AI barrel →
`package:stream_agents_ui/stream_agents_ui.dart`). Every later change is a commit of its own, and every file it
touches is listed below, so the diff against the source reads as this list.

## Files that differ from the source

Host rewiring (the host contract of `stream_agents_ui`, `AIToolDefinition` → `AIUIToolDefinition`, the link rule):

- `lib/stream_agents_a2ui.dart`: library docs name this SDK, its `AIUIHost` example and the `AITheme`'s colors.
- `lib/src/a2ui_renderer.dart`: `capabilities` takes `AIUIToolDefinition`; docs.
- `lib/src/engine/a2ui_instructions.dart`: `toolLine` reads `AIUIToolDefinition.inputSchema` (nullable).
- `lib/src/core/a2ui_adapter.dart`, `lib/src/core/a2ui_catalogs.dart`: `openUrl` no longer checks
  `AIUILinkSchemes`; the core's own scheme check stays, and the host's `open` opens only what `canOpen` allows.
- `lib/src/catalog/a2ui_component_scope.dart`, `lib/src/engine/a2ui_engine.dart`,
  `lib/src/engine/a2ui_app_components.dart`: imports sorted after the rename.
- `test/src/engine/a2ui_reply_test_support.dart`: replies are shown through `TestHost`, a small host implementing
  `AIUIHosting` as the SDK's `AIUIHost` behaves, and `TestReplyView`; tools are `TestHostTool`s.
- `test/src/engine/*_test.dart`: on `TestHost`, `TestReplyView` and `TestToolCompleted` / `TestToolFailed`; no
  `StreamTheme`. `a2ui_instructions_test.dart` gives the real `AIUIHost` an `AgentTool` with `readOnlyTools`.
- `test/src/surface/a2ui_entrance_test.dart`: no `StreamTheme`. `test/src/a2ui_renderer_test.dart`,
  `test/src/engine/a2ui_app_components_test.dart`, `test/src/examples/a2ui_examples_test.dart`: imports sorted.
- `lib/src/catalog/a2ui_resolved_theme.dart`, `lib/src/surface/a2ui_surface_view.dart`: import
  `stream_core_flutter` themselves (the Chat AI barrel re-exported it); `resolve` reads the Stream theme through
  `a2uiStreamThemeOf`.
- `lib/src/surface/a2ui_stream_theme.dart`: gains `a2uiStreamThemeOf(context)`, the Stream theme
  the components are drawn with: the design system's default for the app's Material brightness, with the colors
  the app's `AITheme` sets over it (accent, text on it, the three text colors, background, card and surface, both
  borders, error, success and warning). `A2UIStreamTheme` installs it, restyled by the renderer's theme, around the card's
  subtree only, in place of any `StreamTheme` the app has, so `AITheme` is the only theme an app sets and an app's
  own `StreamTheme` (as `flutter_assistant` has) does not reach the cards. A card is `surfaceSubtleColor` and what
  is set into it `surfaceColor`, as the SDK's own cards. The precedence is the renderer's theme (`theme:`, the
  nearest `A2UITheme`), then the `AITheme`, then the design system's defaults. Nothing of `stream_core_flutter` or `stream_core` is exported.
- `lib/stream_agents_a2ui.dart`, `lib/src/a2ui_renderer.dart`, `lib/src/catalog/a2ui_theme.dart`,
  `lib/src/surface/a2ui_surface_view.dart`: docs say the defaults come from the `AITheme` and the app's brightness;
  the library's builder example reads `AITheme.of(context).borderColor`, not `context.streamColorScheme`.
- `test/src/a2ui_test_app.dart`: `pumpSurface` and `surfaceApp` take the app's `aiTheme`; the app's brightness is its
  `streamTheme`'s.
- `test/src/surface/a2ui_surface_view_test.dart`: an `AITheme`'s colors reach the text and a `StreamButton`, what
  it leaves unset stays the design system's default, an `A2UIThemeData` value wins over it, an `AITheme`'s brand and
  dark mode reach the button under an app's own red dark `StreamTheme`, and without an `AITheme` an app's own
  `StreamTheme` doesn't restyle the surface.
- `test/src/surface/a2ui_stream_theme_test.dart`: an app's own button theme, spacing and component themes in its
  `StreamTheme` don't reach a surface (the source checked that they did).
- `test/src/catalog/basic/a2ui_text_field_test.dart`: the source's two tests that an obscured field takes the app's
  text input theme are one test that it doesn't.
- `test/src/a2ui_docs_test.dart`: the example app was not copied, so links into `../example` are not followed (a test
  checks they are only the gallery and its assets); the per-component gallery file, `example/pubspec.yaml` and
  `docs/a2ui` checks are gone.
- `test/src/examples/a2ui_component_examples_test.dart`: reads the gallery's component examples from
  `test/fixtures/components/` (copied unchanged from the source's `example/assets/components/`).
- `test/fixtures/README.md`: names `components/`.
- Golden tests removed: `test/src/a2ui_components_golden_test.dart`, `a2ui_inputs_golden_test.dart`,
  `a2ui_media_golden_test.dart`, `test/src/goldens/`, `test/flutter_test_config.dart` and `dart_test.yaml` (its only
  tag was `golden`).
- `lib/src/catalog/basic/a2ui_text.dart`, `test/src/surface/a2ui_interactive_accessibility_test.dart`: comments no
  longer name `stream_chat_flutter_ai`.

- `lib/src/catalog/a2ui_theme.dart`: gains `A2UIThemeData.fromAITheme(AITheme, ThemeData)`, the SDK's card look,
  from `lib/src/catalog/a2ui_theme_ai_theme.dart` (new, as in GetStream/Agents#3277, tested in
  `test/src/catalog/a2ui_theme_ai_theme_test.dart`). A surface does not default to it: an app passes it as the
  renderer's `theme:` for that look. Its public docs name no `stream_core_flutter` type.

The public API (every name the barrel exports, with each public member's signature) is identical to
GetStream/Agents#3277's, so either implementation can replace the other without a breaking change.

New:

- `DEVELOPMENT.md`: this file.

## Stream's design system

The components are drawn with Stream's design system, `stream_core_flutter`, as in the source: `StreamButton`,
`StreamTextInput`, `StreamCheckbox`, `StreamNetworkImage`, `StreamSheetRoute`, `context.streamIcons` and the theme
tokens, with `A2UIStreamTheme` restyling the design system's components below a surface. An app's
`StreamComponentFactory` builders apply to them. `tool/check_boundaries.dart` lets the renderers (and only them)
depend on `stream_core_flutter` and `stream_core`; `stream_agents_ui`, `stream_agents_core` and `stream_agents_voice`
stay free of both.

This is one of two implementations. The other (GetStream/Agents#3277) replaces the design system with a private
Material 3 control kit and themes the cards with `A2UIThemeData.fromAITheme`.
