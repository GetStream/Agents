# Stream Agents Dart & Flutter SDK

A two-package Dart pub workspace for connecting Dart and Flutter applications to
[Stream Agents](https://github.com/GetStream/Agents).

## Packages

| Package | Runtime | Dependencies | Purpose |
| --- | --- | --- | --- |
| [`stream_agents_core`](stream_agents_core) | Pure Dart (CLI, server, web, isolates, tests) | `http`, `web_socket`, `meta` | Generated client wrapper, resumable session WebSocket, `Conversation` / `LiveValue` state, client tools, guests, sessions, and search router. Zero Flutter or connectivity imports (enforced by `test/pure_dart_test.dart`). |
| [`stream_agents`](stream_agents) | Flutter (iOS, Android, web, desktop) | `stream_agents_core`, `stream_chat`, `stream_chat_flutter_ai`, `stream_video_flutter`, `connectivity_plus`, `image` | Re-exports `stream_agents_core` and adds Flutter lifecycle/connectivity signals, Stream Chat sync, Stream Video voice calls, `ChangeNotifier`/`ValueListenable` state controllers, and drop-in/headless UI widgets. |

Inside `stream_agents`, five internal areas are strictly separated under `lib/src/<area>/` and
checked by [`test/area_boundaries_test.dart`](stream_agents/test/area_boundaries_test.dart):

| Area | Role |
| --- | --- |
| `chat` | Stream Chat channel sync (`session.chat()`), `AgentTransport`, `AgentMessage`, `LiveReasoning`, `LiveUI`, and `aiConversation` |
| `flutter` | Flutter app-lifecycle + connectivity reconnection (`StreamAgentsFlutter.ensureInitialized()`) and `FileGuestStore` |
| `rtc` | Stream Video call lifecycle (`VoiceSession`), camera capture, smoothed speaker detection, `VoicePresence`, and paced `VoiceCaptionTracker` |
| `state` | Unified Flutter state holders (`AISessionController`, `AIVoiceController`, `AIConversationListController`) and `LiveValueBuilder` / `.toValueListenable()` |
| `ui` | Drop-in screens (`AgentChatView`, `AgentVoiceView`), headless builders (`AgentSessionBuilder`, `AgentVoiceBuilder`), building blocks (`AgentCameraPreview`, `AgentCaptionView`, `AgentApprovalBanner`), and `AgentVoiceTheme` |

## Getting Started

- **Flutter apps (chat + voice UI in ~15 lines):** see [`stream_agents/README.md`](stream_agents/README.md).
- **Pure-Dart apps (CLI, server, headless):** see [`stream_agents_core/README.md`](stream_agents_core/README.md).

```yaml
# Flutter apps
dependencies:
  stream_agents: ^0.8.0

# Pure-Dart apps (no Flutter)
dependencies:
  stream_agents_core: ^0.8.0
```

### Flutter UI-first Quickstart

```dart
import 'package:flutter/material.dart';
import 'package:stream_agents/stream_agents.dart';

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
          body: AgentChatView(
            controller: session,
            starters: const ['Where is order A-1042?', 'I need a refund'],
            onVoicePressed: () {
              session.voice.start();
              Navigator.of(context)
                  .push<void>(
                    MaterialPageRoute(
                      builder: (route) => Scaffold(
                        body: AgentVoiceView(
                          voice: session.voice,
                          style: AgentVoiceStyle.orb,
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
  `Stream-Auth-Type: jwt` (and WebSockets send `stream-auth-type=jwt`).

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

# Flutter package: static analysis and full widget/unit/boundary tests
(cd stream_agents && flutter analyze && flutter test)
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
