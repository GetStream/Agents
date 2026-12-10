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
- `lib/src/surface/a2ui_stream_theme.dart`: gains `a2uiStreamThemeOf(context)`, the app's `StreamTheme.of(context)`
  with the colors the app's `AITheme` sets over it (accent, text on it, the three text colors, background, card and
  surface, both borders, error, success and warning); without an `AITheme` it is the Stream theme as is.
  `A2UIStreamTheme` builds on it. This is how an Agents app's brand reaches the cards: Chat AI's apps set a
  `StreamTheme`, the SDK's views are themed with an `AITheme`. A card is `surfaceSubtleColor` and what is set into
  it `surfaceColor`, as the SDK's own cards.
- `test/src/a2ui_test_app.dart`: `pumpSurface` and `surfaceApp` take the app's `aiTheme`.
- `test/src/surface/a2ui_surface_view_test.dart`: an `AITheme`'s colors reach the text and a `StreamButton`, what
  it leaves unset stays the Stream theme's, and an `A2UIThemeData` value wins over it.
- `test/src/catalog/basic/a2ui_audio_player_test.dart`: the caption's style is compared with the theme of the
  Stream theme as the surface reads it (`StreamTheme.of`), which since `stream_core_flutter` 0.5.5 carries the app's
  Material font.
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
