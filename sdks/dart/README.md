# Stream Agents Dart & Flutter SDK

A three-package Dart pub workspace for connecting Dart and Flutter applications to
[Stream Agents](https://github.com/GetStream/Agents).

## Packages

| Package | Runtime | Dependencies | Purpose |
| --- | --- | --- | --- |
| [`stream_agents_core`](stream_agents_core) | Pure Dart (CLI, server, web, isolates, tests) | `http`, `web_socket`, `meta` | Generated client wrapper, resumable session WebSocket, `Conversation` / `LiveValue` state, client tools, guests, sessions, and search router. Zero Flutter or connectivity imports (enforced by `test/pure_dart_test.dart`). |
| [`stream_agents_ui`](stream_agents_ui) | Flutter text/chat (iOS, Android, web, desktop) | `stream_agents_core`, `stream_chat`, `flutter_markdown_plus`, `markdown`, `connectivity_plus`, `image`, `url_launcher` | Re-exports `stream_agents_core` and adds Flutter lifecycle/connectivity signals, direct Stream Chat sync, chat/history state controllers, and self-contained Material 3 `AI*` chat UI widgets. **Zero WebRTC, voice UI, `stream_chat_flutter_ai`, or `stream_core_flutter` dependencies** (enforced by `test/area_boundaries_test.dart`). |
| [`stream_agents_voice`](stream_agents_voice) | Flutter voice & camera (iOS, Android, web, desktop) | `stream_agents_ui`, `stream_agents_core`, `stream_video_flutter`, `image` | Re-exports `stream_agents_ui` and adds Stream Video WebRTC calls (`VoiceSession`), `AIVoiceController`, `session.voice` handoff, GLSL voice shaders (`AIVoiceGlowView`, `AIVoiceWaveView`), camera vision, captions, `AIVoiceTheme`, and drop-in/headless `AI*` voice UI widgets. |

Inside `stream_agents_ui` and `stream_agents_voice`, internal areas are strictly separated under
`lib/src/<area>/` and checked by `test/area_boundaries_test.dart`:

| Package & Area | Role |
| --- | --- |
| `stream_agents_ui` / `chat` | Direct Stream Chat channel sync (`session.chat()`), `AIMessage`, `AIMessagePart`, `AISource`, `AIUIDocument`, `ComposerAttachment`, `ChatOption`, `LiveReasoning`, and `LiveUI` |
| `stream_agents_ui` / `flutter` | Flutter app-lifecycle + connectivity reconnection (`StreamAgentsFlutter.ensureInitialized()`) and `FileGuestStore` |
| `stream_agents_ui` / `state` | Unified Flutter state holders (`AISessionController`, `AIConversationListController`, `ChatComposerController`) and `LiveValueBuilder` / `.toValueListenable()` |
| `stream_agents_ui` / `ui` | Self-contained Material 3 chat UI: `AIChatView`, `AIConversationView`, `ChatComposer`, `AISessionBuilder`, `AIMarkdownBody`, `CodeBlockView`, `AIMathView`, `StreamingMessageView`, `StreamingReasoningView`, `AIToolApprovalCard`, `AIToolAuthorizationCard`, `AIToolCallsPanel`, `AIStarterGrid`, `AISuggestionsView`, `AISourcesRow`, `AIAudioNoteBubble`, `AIErrorView`, `AIOfflineBanner`, and `StreamAgentsTheme` / `AITheme` |
| `stream_agents_voice` / `rtc` | Stream Video call lifecycle (`VoiceSession`), camera capture, smoothed speaker detection, `AIVoiceAgentState`, `VoicePresence`, and paced `VoiceCaptionTracker` |
| `stream_agents_voice` / `state` | Unified voice state holder (`AIVoiceController`) and `session.voice` (`AISessionVoice`) handoff |
| `stream_agents_voice` / `ui` | Drop-in voice screen (`AIVoiceView`), GLSL visualizers (`AIVoiceGlowView`, `AIVoiceWaveView`), headless builder (`AIVoiceBuilder`), voice theming (`AIVoiceTheme`, `StreamAgentsVoiceThemeData`), and building blocks (`AIVoiceIndicator`, `AIVoiceControls`, `AICameraPreview`, `AICaptionView`, `AIVoiceApprovalBanner`) |

## Getting Started

- **Flutter apps (chat + voice UI in ~15 lines):** see [`stream_agents_voice/README.md`](stream_agents_voice/README.md).
- **Flutter text-only apps (zero WebRTC binaries):** see [`stream_agents_ui/README.md`](stream_agents_ui/README.md).
- **Pure-Dart apps (CLI, server, headless):** see [`stream_agents_core/README.md`](stream_agents_core/README.md).

```yaml
# Flutter apps with voice + chat (re-exports stream_agents_ui)
dependencies:
  stream_agents_voice: ^0.8.0

# Flutter text-only apps (zero WebRTC / Stream Video)
dependencies:
  stream_agents_ui: ^0.8.0

# Pure-Dart apps (no Flutter)
dependencies:
  stream_agents_core: ^0.8.0
```

### Flutter UI-first Quickstart

```dart
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  StreamAgentsFlutter.ensureInitialized();

  final agents = StreamAgents(
    apiKey: 'your_api_key',
    user: const StreamUser(id: 'jlahey', name: 'Jim Lahey'),
    token: () => yourBackend.agentToken(),
  );
  final session = AISessionController(agents: agents, agent: 'support');

  runApp(
    MaterialApp(
      home: Builder(
        builder: (context) => Scaffold(
          appBar: AppBar(title: const Text('Support')),
          body: AIChatView(
            controller: session,
            starters: const ['Where is order A-1042?', 'I need a refund'],
            onVoicePressed: () {
              session.voice.start();
              Navigator.of(context)
                  .push<void>(
                    MaterialPageRoute(
                      builder: (route) => Scaffold(
                        body: AIVoiceView(
                          voice: session.voice,
                          style: AIVoiceStyle.orb,
                          onClose: () => Navigator.pop(route),
                        ),
                      ),
                    ),
                  )
                  .whenComplete(session.voice.leave);
            },
          ),
        ),
      ),
    ),
  );
}
```

## Key Capabilities

- **Single identity across router, Chat, and Video:** pass `apiKey`, `user`, and `token` once on
  `StreamAgents` (or call `setUser` / `setGuest` / `clearUser` later). SDK-managed Stream Chat and
  Stream Video clients connect lazily and share one connection per user, or pass your own via
  `agents.useChat(...)` and `agents.useVideo(...)`. Call `await agents.dispose()` on teardown.
- **Rewind & fork:** `session.responses.rewind(responseId)` takes back every turn after
  `responseId` (and hides later turns in the Stream Chat channel as a restorable branch).
  `session.fork(ForkOptions(responseId: ...))` branches a new session while leaving the original
  untouched.
- **Client-only security posture:** only OpenAPI operations marked `x-client-accessible` are
  generated and exposed. Server-only operations (writing agent configs, minting user tokens,
  claiming guests, changing session models) stay on your backend. Every HTTP request sends
  `Authorization: Bearer <token>` (with `?api_key=`), and every WebSocket sends `stream-auth.<token>`
  beside `stream-agents.v1` in `Sec-WebSocket-Protocol`.

## Reference Apps

- [`examples/voice_agents/flutter_demo`](../../examples/voice_agents/flutter_demo) — focused chat +
  voice demo app showcasing Stream Agents widgets and client tools.
- [`examples/voice_agents/flutter_assistant`](../../examples/voice_agents/flutter_assistant) —
  full-featured multi-conversation assistant app with history drawer, search, generative UI,
  camera vision, and seamless chat↔voice handoff.

## Local Development

Run commands from `sdks/dart`:

```shell
# Resolve dependencies across the pub workspace
flutter pub get

# Pure-Dart core: static analysis, OpenAPI codegen freshness check, and unit tests
(cd stream_agents_core && dart analyze && dart run tool/generate.dart --check && dart test)

# Flutter text/chat package (zero WebRTC): static analysis and full widget/unit/boundary tests
(cd stream_agents_ui && flutter analyze && flutter test)

# Flutter voice package (Stream Video / WebRTC): static analysis and full widget/unit/boundary tests
(cd stream_agents_voice && flutter analyze && flutter test)
```

### Regenerating the OpenAPI Client

The OpenAPI spec at [`acceleration/api/openapi.yaml`](../../acceleration/api/openapi.yaml) is the
source of truth. Generated wire types live in `stream_agents_core/lib/src/generated/api.dart` and
are never exported directly — every public type is hand-written.

```shell
cd stream_agents_core
dart run tool/generate.dart          # regenerate
dart run tool/generate.dart --check  # verify generated output is up to date
```

### Live & Posture Integration Tests

Unit tests run offline against real loopback HTTP and WebSocket servers (no mocks). Optional live
tests in `stream_agents_core` exercise a running router and are skipped when their environment
variables are unset:

```shell
# Live session & tool-call tests against a local router
cd stream_agents_core
VISION_AGENTS_URL=http://localhost:8080 \
VISION_AGENTS_CUSTOMER_ID=examples \
VISION_AGENTS_AGENT=simple_voice_ai \
  dart test -t live

# Keyed-router client posture verification (see sdks/js/README.md for router setup)
INTEGRATION_ROUTER_URL=http://localhost:8099 \
INTEGRATION_ROUTER_KEY=vak_... \
INTEGRATION_ROUTER_SECRET=vas_... \
  dart test -t live test/keyed_router_posture_test.dart
```
