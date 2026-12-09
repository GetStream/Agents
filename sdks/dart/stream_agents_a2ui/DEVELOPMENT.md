# Developing stream_agents_a2ui

## Source

The package is a copy of Stream Chat's `stream_chat_flutter_ai_a2ui` 0.3.0, from
[`GetStream/stream-chat-flutter-ai`](https://github.com/GetStream/stream-chat-flutter-ai) at commit
`01fa8b1f0ad96bc10153a563fc20bdde27df7119` (`packages/stream_chat_flutter_ai_a2ui`). Its conformance suites are in
`../stream_agents_a2ui_conformance`, copied from `stream_chat_flutter_ai_a2ui_conformance` at the same commit.

The copy was made by a script, not by hand, and committed on its own:

```bash
cd sdks/dart
tool/copy_genui_sources.sh /path/to/stream-chat-flutter-ai
```

It copies `lib`, `test`, `doc`, `dart_test.yaml` and `README.md`, renames the barrel to `stream_agents_a2ui.dart`, and
replaces the package names (`stream_chat_flutter_ai_a2ui` → `stream_agents_a2ui`, the Chat AI barrel →
`package:stream_agents_ui/stream_agents_ui.dart`). Every later change is a commit of its own, and every file it
touches is listed below, so the diff against the source reads as this list.

## Files that differ from the source

Host rewiring (the host contract of `stream_agents_ui`, `AIToolDefinition` → `AIUIToolDefinition`, the link rule):

- `lib/stream_agents_a2ui.dart`: library docs name this SDK and `AITheme`.
- `lib/src/a2ui_renderer.dart`: `capabilities` takes `AIUIToolDefinition`; docs.
- `lib/src/engine/a2ui_instructions.dart`: `toolLine` reads `AIUIToolDefinition.inputSchema` (nullable).
- `lib/src/core/a2ui_adapter.dart`, `lib/src/core/a2ui_catalogs.dart`: `openUrl` no longer checks
  `AIUILinkSchemes`; the core's own scheme check stays, and the host's `open` opens only what `canOpen` allows.
- `lib/src/catalog/a2ui_catalog.dart`, `lib/src/catalog/a2ui_node_view.dart`, `lib/src/surface/a2ui_surface_view.dart`:
  docs no longer name the Stream design system or `StreamComponentFactory`.
- `lib/src/catalog/a2ui_component_scope.dart`, `lib/src/engine/a2ui_engine.dart`,
  `lib/src/engine/a2ui_app_components.dart`: imports sorted after the rename.
- `test/src/engine/a2ui_reply_test_support.dart`: replies are shown through `TestHost`, a small host implementing
  `AIUIHosting` as the SDK's `AIUIHost` behaves, and `TestReplyView`; tools are `TestHostTool`s.
- `test/src/engine/*_test.dart`: on `TestHost`, `TestReplyView` and `TestToolCompleted` / `TestToolFailed`; no
  `StreamTheme`. `a2ui_instructions_test.dart` gives the real `AIUIHost` an `AgentTool` with `readOnlyTools`.
- `test/src/surface/a2ui_entrance_test.dart`: no `StreamTheme`. `test/src/a2ui_renderer_test.dart`,
  `test/src/engine/a2ui_app_components_test.dart`, `test/src/examples/a2ui_examples_test.dart`: imports sorted.
- `lib/src/catalog/basic/a2ui_image.dart`, `a2ui_video.dart`: `AINetworkImage` in place of `StreamNetworkImage`, given
  the same `cacheWidth` (`a2uiDecodeWidth`) and logging the same error text; the image is kept out of the semantics
  tree by `ExcludeSemantics`.
- `lib/src/catalog/basic/a2ui_modal.dart`: sheet is `a2uiSheetRoute` and `A2UISheetHeader`; no `StreamComponentFactory`.
- `test/src/catalog/basic/a2ui_{image,video,modal}_test.dart`: on `AINetworkImage`, `BottomSheet`, `A2UISheetHeader`;
  the app-builder tests are gone.
- `lib/src/catalog/basic/a2ui_{button,check_box,choice_picker,text_field,date_time_input}.dart`: on the control kit
  (`a2uiButton`, `Checkbox` in `a2uiCheckboxTheme`, `TextField` in `a2uiInputDecoration`, `A2UIFieldFrame`); a
  text field draws its label above itself for every variant and reads its placeholder as the node's hint.
- `lib/src/catalog/basic/a2ui_input.dart`: `a2uiStreamFieldDecoration` and `A2UIStreamFieldFrame` are gone (the kit has them).
- `test/src/catalog/basic/a2ui_{button,check_box,choice_picker,text_field,date_time_input,flex_fills}_test.dart`: on
  `FilledButton`, `IconButton`, `Checkbox`, `TextField`, `A2UIFieldFrame`; the app-builder and text-input-theme tests are gone.
  A date and time input has no fill, as the source's had none.
- `lib/src/catalog/a2ui_theme.dart`: `A2UIThemeData.fromAITheme(AITheme, ThemeData)`; docs name `AITheme` defaults.
- `lib/src/catalog/a2ui_resolved_theme.dart`: `resolve` fills unset fields from `fromAITheme(AITheme.of, Theme.of)`, so
  dark mode follows; `fromData(data, defaults)` takes a complete `A2UIThemeData` in place of a `StreamTheme`.
- `lib/src/surface/a2ui_surface_view.dart`: a private Material 3 `Theme` with the resolved colors replaces `A2UIStreamTheme`.
- `lib/src/surface/a2ui_stream_theme.dart` and its test: deleted.
- `test/src/a2ui_test_app.dart`: apps carry an `AITheme` (`aiTheme:`) in place of a `StreamTheme` and component
  builders; `lightTheme()` is `fromAITheme(AITheme.light())`.
- `test/src/catalog/a2ui_resolved_theme_test.dart`, `test/src/surface/a2ui_surface_view_test.dart`: on `AITheme`.
- `test/src/a2ui_docs_test.dart`: the example app was not copied, so links into `../example` are not followed (a test
  checks they are only the gallery and its assets); the per-component gallery file, `example/pubspec.yaml` and
  `docs/a2ui` checks are gone.
- `test/src/examples/a2ui_component_examples_test.dart`: reads the gallery's component examples from
  `test/fixtures/components/` (copied unchanged from the source's `example/assets/components/`).
- `test/fixtures/README.md`: names `components/`.
- Golden tests removed: `test/src/a2ui_components_golden_test.dart`, `a2ui_inputs_golden_test.dart`,
  `a2ui_media_golden_test.dart`, `test/src/goldens/`, `test/flutter_test_config.dart` and `dart_test.yaml` (its only
  tag was `golden`).
- `test/src/surface/a2ui_surface_view_test.dart`: the deleted theme test's Material color scheme, theme extension
  and Material 3 tests, and its field and sheet corner tests, on the kit.
- `lib/src/catalog/basic/a2ui_text.dart`, `test/src/surface/a2ui_interactive_accessibility_test.dart`: comments no
  longer name `stream_chat_flutter_ai` or the Stream design system.

New:

- `lib/src/catalog/a2ui_theme_ai_theme.dart`: the counterpart of Swift's `A2UITheme+AIAppearance.swift`. The styles it
  takes from the Material `TextTheme` drop their letter spacing, as the source's had none. A card is the `AITheme`'s
  `surfaceSubtleColor` and the subtle surface its `surfaceColor`, as the source's card and surface tokens, so the dark
  theme's border and chips show on a card.
- `test/src/catalog/a2ui_theme_ai_theme_test.dart`: a card under `AITheme.brand`, overrides, dark mode, no null field.
- `lib/src/catalog/controls/`: the control kit, below.
- `DEVELOPMENT.md`: this file.

## Control kit

`lib/src/catalog/controls/a2ui_controls.dart` (import it; not exported from the barrel). Material 3 controls styled
from an `A2UIResolvedTheme`; every symbol is `@internal`.

- `enum A2UIButtonKind { filled, tonal, outlined, text }`; `enum A2UIButtonSize { small, medium, large }` (32/40/48).
- `ButtonStyle a2uiButtonStyle(A2UIResolvedTheme theme, {A2UIButtonKind kind = filled, A2UIButtonSize size = medium, EdgeInsetsGeometry? padding})`
- `Widget a2uiButton({required A2UIButtonKind kind, required ButtonStyle style, required VoidCallback? onPressed, required Widget child})`:
  `FilledButton` (filled, tonal), `OutlinedButton` or `TextButton`.
- `Widget a2uiIconButton(A2UIResolvedTheme theme, {A2UIButtonKind kind = tonal, A2UIButtonSize size = medium, required VoidCallback? onPressed, String? tooltip, required Widget icon})`
- `InputDecoration a2uiInputDecoration(A2UIResolvedTheme theme, {String? hintText, bool readsHint = true, String? labelText, String? helperText, String? errorText, bool hasError = false, Widget? suffixIcon})`
- `a2uiFieldPadding`; `A2UIFieldFrame({required A2UIResolvedTheme theme, bool hasError = false, required Widget child})`: a field's
  outline, drawn over the padding as a text field's, so both are as tall. Fields have no fill.
- `CheckboxThemeData a2uiCheckboxTheme(theme)`, `SwitchThemeData a2uiSwitchTheme(theme)`,
  `ListTileThemeData a2uiListTileTheme(theme)`: give them through `CheckboxTheme` / `SwitchTheme` / `ListTileTheme`.
- `ModalBottomSheetRoute<T> a2uiSheetRoute<T>(BuildContext context, {required A2UIResolvedTheme theme, required A2UISheetBuilder builder, CapturedThemes? capturedThemes})`,
  `typedef A2UISheetBuilder = Widget Function(BuildContext, ScrollController)`; push it, close it with `removeRoute`. A drag
  down past the top of content scrolled by the controller drags the sheet, as the source's sheet did.
- `A2UISheetHeader({required A2UIResolvedTheme theme, String? title})`: title and a close button that pops.
- `Route<void> a2uiMediaViewerRoute({required Widget child, String? semanticLabel})`: full-screen `InteractiveViewer`.
- `A2UIProgress({required Color color, A2UIProgressSize size = medium})`; `enum A2UIProgressSize { small, medium, large }` (16/20/32).
- Network images: `AINetworkImage` from `package:stream_agents_ui/internal.dart`.
