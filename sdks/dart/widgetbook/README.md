# Stream Agents Flutter Widgetbook

Open-source interactive component catalog ([`package:widgetbook`](https://pub.dev/packages/widgetbook), MIT license, zero Widgetbook Cloud, zero `build_runner`) covering every public UI widget in `stream_agents_ui` and `stream_agents_voice`.

## Quickstart

```shell
cd sdks/dart/widgetbook
flutter pub get

# Run in Chrome (CanvasKit JS — zero Xcode / Android Studio required)
flutter run -d chrome

# Or run natively on macOS (Impeller Metal — matches iOS GLSL shader rendering)
flutter run -d macos
```

## Static Web Build

```shell
# CanvasKit JS bundle (do NOT pass --wasm while stream_video exports dart:io)
flutter build web --release
```

Serve `build/web/` from any static HTTP server, or pass `--base-href '/<subpath>/'` when hosting on a subpath (e.g., GitHub Pages).

## What's Included

- **6 catalog folders** covering all 32 visual public widgets + 2 headless builders + live theme token swatches across `stream_agents_ui` and `stream_agents_voice`.
- **Addons:** `ViewportAddon` (Fluid, iPhone 13, Galaxy Note 20, iPad, MacBook Pro), `MaterialThemeAddon` (Stream Light, Stream Dark, Brand Emerald Light, Brand Violet Dark, Plain Material 3 Light), `TextScaleAddon` (`1.0×–2.0×`), and `InspectorAddon`.
- **Zero network / WebRTC I/O:** Powered by `AgentSessionController.preview(...)`, `VoiceController.preview(...)`, and inline memory fixtures.
- **Smoke test:** `flutter test` walks every `WidgetbookUseCase` and pumps it in both Light and Dark themes.
