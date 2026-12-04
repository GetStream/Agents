# Official Flutter SDK for Stream Agents

> Add AI chat and real-time voice agents to your Flutter app in minutes — powered by unified
> Flutter state controllers, drop-in Material widgets, headless builders, Stream Chat persistence,
> and Stream Video voice calls.

[![Pub](https://img.shields.io/pub/v/stream_agents.svg)](https://pub.dev/packages/stream_agents)

**Quick Links**

- [Register](https://dashboard.getstream.io/signup/) to get a Stream API key
- [Agent Skills](https://getstream.io/agent-skills/) to build with Stream from your AI coding agent
- [`stream_agents_core`](https://pub.dev/packages/stream_agents_core) for pure-Dart CLI, server, and headless apps

---

## Quickstart

Add `stream_agents` to your `pubspec.yaml`:

```yaml
dependencies:
  stream_agents: ^0.8.0
```

Initialize the Flutter platform hooks, configure `StreamAgents`, create an `AISessionController`,
and drop `AgentChatView` + `AgentVoiceView` straight into a plain `MaterialApp`:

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

> [!TIP]
> Omit `agent:` on `AISessionController(agents: agents)` to use your app's default agent. When
> disposing a screen-owned controller, call `session.dispose()` and `await agents.dispose()` on
> teardown (see [`example/main.dart`](example/main.dart) for a complete `StatefulWidget` example).

### Platform setup

A text-only conversation requires no extra permissions. For voice calls (and optional camera
vision), declare microphone and camera permissions:

- **Android** (`AndroidManifest.xml`): `RECORD_AUDIO`, `MODIFY_AUDIO_SETTINGS`, `CAMERA`,
  `BLUETOOTH_CONNECT`, `INTERNET`, and `ACCESS_NETWORK_STATE`.
- **iOS** (`Info.plist`): `NSMicrophoneUsageDescription` and `NSCameraUsageDescription`.

See [Stream Video's Flutter setup](https://getstream.io/video/docs/flutter/) for full native
configuration.

---

## Custom UI & State Layer

Every drop-in widget in `stream_agents` is a thin layer over Flutter `ChangeNotifier` /
`ValueListenable` state holders. You can customize individual slots, theme the built-in views, or
build a completely bespoke UI without ever wiring raw WebSockets, Stream Chat channels, or timers.

### `AISessionController`

`AISessionController` owns the full lifecycle of a conversation and exposes `conversation`
(`AIConversation<AgentMessage>`) and `composer` (`ChatComposerController`) synchronously on frame 1:

- **Eager mode** (`lazy: false`, default): opens the session on construction (set `autoOpen: false`
  to defer until `open()` is called explicitly).
- **Lazy mode** (`lazy: true`): waits until the user starts drafting in `composer`, sends a
  message, triggers `sendUIAction`, or starts `voice`. If closed/disposed unused, any pre-opened
  session is automatically deleted so empty chats never pollute history.
- **Progressive attach** (`sessionId: existingId`): attaches with `start: false` so Stream Chat
  message history renders immediately while the live session socket opens in parallel.
- **Chat → Voice handoff**: `session.voice` is a first-class `AIVoiceController` attached to the
  same session, keeping one socket, one transcript, and one tool approval flow across modes.

```dart
final session = AISessionController(
  agents: agents,
  agent: 'support',
  lazy: true,
  options: SessionOptions(
    tools: [lookupOrder],
    returnUrl: 'com.example.app:/connected',
  ),
  onSignIn: (url) => launchOAuthBrowser(url),
  onRate: (reply, rating) => analytics.trackRating(reply.id, rating),
  requestBuilder: (request) => AgentRequestOptions(
    reasoningEffort: request.chatOption?.id == 'deep' ? 'high' : null,
  ),
);

// Trigger an interactive generated UI action once the agent is idle:
await session.sendUIAction(action);
```

Granular `ValueListenable`s on `AISessionController`:
`activeSessionId`, `isOpening`, `isConnected`, `isReconnecting`, `error`, and `pendingApprovals`
(plus `canSend`, `open()`, `retryOpen()`, `send(...)`, `stop()`, `close()`, and `dispose()`).

### `AIVoiceController`

Access `session.voice` for seamless chat-to-voice handoff, or create a standalone voice controller
with `AIVoiceController.standalone(agents: agents, agent: 'support')`:

```dart
final voice = AIVoiceController.standalone(agents: agents, agent: 'support');

// Single-step start + Stream Video call join (errors publish to voice.failure):
await voice.start(camera: true, facing: CameraFacing.back);

// Device controls:
await voice.toggleMute();
await voice.toggleCamera();
await voice.switchCamera();
await voice.setSpeakerEnabled(true);

// Tool call approvals during a voice call:
if (voice.pendingApproval.value case final request?) {
  await voice.approve(request); // or await voice.decline(request);
}

// Leave the call (keeps an attached chat session alive) or end the session outright:
await voice.leave();
await voice.end();
```

Granular `ValueListenable`s on `AIVoiceController`:
`presence` (`VoicePresence`: `agentState`, `statusLabel`, smoothed `speaker`, `audioLevel`,
`isUserSpeaking`, `activeSkills`), `caption` (`VoiceCaption?`), `isStarting`, `isJoined`,
`isMuted`, `isCameraEnabled`, `cameraFacing`, `failure`, `call`, `localParticipant`, `liveUITurn`,
`pendingApproval`, and `approvalState`.

### `AIConversationListController`

Build conversation history drawers and search screens with race-safe debounced search, cursor
pagination, optimistic delete with automatic rollback on failure, and pin/rename mutations:

```dart
final history = AIConversationListController(
  sessions: agents.agent('support').sessions,
  sort: const [SessionSort.pinned, SessionSort.lastMessageAt()],
  pageSize: 25,
);

await history.reload();
history.setQuery('refund'); // debounced; reloads immediately when cleared
if (history.hasMore) await history.loadMore();

await history.pin(sessionRecord);
await history.unpin(sessionRecord);
await history.rename(sessionRecord, 'Order A-1042 Refund');
await history.delete(sessionRecord); // optimistic removal with automatic rollback on error
```

### Headless Builders & `LiveValue` Adapters

Build completely custom UIs with immutable snapshots (`AISessionSnapshot`, `AIVoiceSnapshot`) or
bind any core `LiveValue<T>` directly into Flutter's `ValueListenable` ecosystem:

```dart
AgentVoiceBuilder(
  controller: session.voice,
  builder: (context, snapshot, _) => Column(
    children: [
      Text(snapshot.statusLabel),
      if (snapshot.caption case final caption?) Text(caption.text),
      IconButton(
        icon: Icon(snapshot.isMuted ? Icons.mic_off : Icons.mic),
        onPressed: session.voice.toggleMute,
      ),
    ],
  ),
);

AgentSessionBuilder(
  controller: session,
  builder: (context, snapshot, _) => Text('${snapshot.messages.length} messages'),
);

// Adapt any core LiveValue<T> to Flutter without manual StreamBuilder boilerplate:
LiveValueBuilder<bool>(
  value: rawSession.isConnected,
  builder: (context, connected, _) => Icon(connected ? Icons.cloud_done : Icons.cloud_off),
);

// Or convert to a self-cleaning ValueListenable<T> (auto-cancels when listeners detach):
final ValueListenable<Conversation> listenable = rawSession.conversation.toValueListenable();
```

### Slot Overrides, Building Blocks & Theming

Both `AgentChatView` and `AgentVoiceView` work inside a plain `MaterialApp` and let you override
individual regions without rewriting the screen:

- **`AgentChatView` slots**: `topBarBuilder`, `emptyBuilder`, `connectingBuilder`,
  `connectionFailedBuilder`, `headerBuilder`, `footerBuilder`, `errorBuilder`, `composerBuilder`,
  `reconnectingBuilder`, plus `starters`, `starterCards` (`AgentStarter`), `showToolCalls`,
  `componentBuilders`, `backgroundColor`, `uiHost`, `enableSpeechToText`, `onAttachmentTap`, and
  `onTapLink`.
- **`AgentVoiceView` slots**: `topBarBuilder`, `visualizerBuilder`, `captionBuilder`,
  `controlsBuilder`, `cameraPreviewBuilder`, `approvalBuilder`, `errorBuilder`, plus `style`
  (`AgentVoiceStyle.orb` or `AgentVoiceStyle.wave`), `captionStyle` (`AgentCaptionStyle.pill` or
  `AgentCaptionStyle.fading`), `autoStart`, `onRequestPermission`, `backgroundColor`, and
  visibility flags (`showCameraPreview`, `showCaptions`, `showApprovalBanner`, `showStatusLabel`).
- **Composable widgets**: assemble custom screens from `AgentMessageList`, `AgentComposer`,
  `AgentVoiceIndicator`, `AgentVoiceControls`, `AgentCameraPreview`, `AgentCaptionView`,
  `AgentApprovalBanner`, `AgentToolCallsPanel`, `AgentAudioNoteBubble`, `AgentStarterGrid`,
  `AgentMathView`, `AgentOfflineBanner`, and `AgentErrorView`.
- **Zero-network previews & tests**: instantiate `AISessionController.preview(...)` and
  `AIVoiceController.preview(...)` to drive any chat or voice widget in Flutter `@Preview` entries
  and widget tests without a backend.
- **Unified theming (`StreamAgentsTheme` & `AgentVoiceTheme`)**: wrap your app (or pass
  `StreamAgentsThemeData.light()` / `.dark()` / `.brand(accent: ...)` to `MaterialApp.theme`) to
  configure Material, `StreamTheme`, `AITheme`, and `AgentVoiceTheme` in one place:

```dart
MaterialApp(
  theme: StreamAgentsThemeData.brand(
    accent: const Color(0xFF005FFF),
  ).toThemeData(),
  darkTheme: StreamAgentsThemeData.brand(
    accent: const Color(0xFF337FFF),
    brightness: Brightness.dark,
  ).toThemeData(),
  home: myHome,
);
```

---

## Client Tools & Approvals

Declare device-side tools with strongly typed JSON decoding (`AgentTool.typed<T>` and
`AgentTool.typedWithPictures<T>`), optional user confirmation prompts (`ToolApproval`), error
redaction (`onToolError`), and automatic IANA timezone resolution (`defaultTimezone`):

```dart
class OrderLookup {
  OrderLookup.fromJson(Map<String, Object?> json) : orderId = json['order_id']! as String;
  final String orderId;
}

final lookupOrder = AgentTool.typed<OrderLookup>(
  name: 'lookup_order',
  description: "Look up one of the caller's orders by order number.",
  parameters: AgentTool.strings({'order_id': 'The order number'}, required: ['order_id']),
  displayTitle: 'Checking order status',
  executor: ToolExecutor.client,
  approval: const ToolApproval(
    title: 'Look up your order?',
    message: 'Shares order details from this device with the assistant.',
    allowTitle: 'Allow',
    declineTitle: 'Not now',
  ),
  fromJson: OrderLookup.fromJson,
  run: (args) async => orders.find(args.orderId),
);

final inspectReceipt = AgentTool.typedWithPictures<OrderLookup>(
  name: 'inspect_receipt',
  description: 'Capture and send a photo of the paper receipt.',
  parameters: AgentTool.strings({'order_id': 'The order number'}, required: ['order_id']),
  fromJson: OrderLookup.fromJson,
  run: (args) async => ToolOutput(
    text: 'Receipt for ${args.orderId}',
    images: [AgentImage(await camera.captureJpegDataUri())],
  ),
);

final agents = StreamAgents(
  apiKey: 'your_api_key',
  user: const StreamUser(id: 'jlahey', name: 'Jim Lahey'),
  token: () => yourBackend.agentToken(),
  // Redact internal exceptions before they reach the LLM or transcript:
  onToolError: (call, error) => 'Could not run ${call.name}. Please try again.',
  // Automatically attach the device's IANA timezone (e.g., via flutter_timezone):
  defaultTimezone: () => FlutterTimezone.getLocalTimezone(),
);
```

Inside a tool's `run` callback, check `AgentTool.isCancelled` or pass `AgentTool.cancelled` to an
abortable HTTP request to stop work early if the user interrupts or the call times out.

---

## Guest Sessions & Persistence

Let unauthenticated users start talking immediately and keep the same guest identity (and history)
across launches with `GuestStore`:

```dart
final store = FileGuestStore('${appDocsDir.path}/stream_guest.json');
final guest = await agents.guestUser(
  options: const GuestOptions(name: 'Ada'),
  store: store,
);
agents.setGuest(guest);

// Sign the guest out and clear stored credentials:
await agents.forgetGuest(store);
```

- `FileGuestStore` performs atomic UTF-8 file writes on `dart:io` platforms (and is safely stubbed
  on web). Use `MemoryGuestStore` for ephemeral or in-memory sessions.
- **Production mobile security:** a `GuestStore` persists both the guest token and its one-time
  refresh secret. For production iOS/Android apps, back `GuestStore` with a platform keystore such
  as `flutter_secure_storage` using `guestStorageKey`:

```dart
final class SecureGuestStore implements GuestStore {
  SecureGuestStore(this.storage);
  final FlutterSecureStorage storage;

  @override
  Future<String?> read() => storage.read(key: guestStorageKey);

  @override
  Future<void> write(String value) => storage.write(key: guestStorageKey, value: value);

  @override
  Future<void> clear() => storage.delete(key: guestStorageKey);
}
```

---

## Sharing Existing Stream Clients & Lower-Level Integration

`StreamAgents` lazily creates and shares one `StreamChatClient` and one `StreamVideo` instance per
signed-in user across all sessions. If your app already manages its own clients, hand them over:

```dart
agents.useChat(yourStreamChatClient);
agents.useVideo(yourStreamVideoClient);
```

Host-owned clients are never disconnected by the SDK. Call `await agents.dispose()` when tearing
down `StreamAgents` to disconnect SDK-managed Stream clients and close its HTTP client.

If you are integrating directly with `stream_chat` / `stream_chat_flutter_ai` or
`stream_video_flutter` without `AISessionController`, lower-level primitives remain exported:
`session.chat()`, `aiConversation(session)` / `session.toAIConversation()`, `AgentTransport`,
`LiveReasoning`, `LiveUI`, and `VoiceSession`.

---

## Headless / Pure-Dart Core

`package:stream_agents/stream_agents.dart` re-exports everything from
[`stream_agents_core`](https://pub.dev/packages/stream_agents_core). For CLI tools, Dart servers,
background isolates, or non-UI workflows, depend directly on `stream_agents_core` (zero Flutter
dependencies) and drive sessions via `responses.create(...)`:

```dart
import 'package:stream_agents_core/stream_agents_core.dart';

final agents = StreamAgents(
  apiKey: 'your_api_key',
  user: const StreamUser(id: 'cli-user'),
  token: () => yourBackend.agentToken(),
);

final session = await agents.agent('support').chat();
await session.responses.create('What are your opening hours?');

await for (final conversation in session.conversation.stream) {
  if (conversation.turns.isNotEmpty) {
    print(conversation.turns.last.text);
  }
  if (conversation.state is Idle && conversation.turns.length >= 2) break;
}

await session.close();
await agents.dispose();
```

---

## License

Apache License 2.0. See [LICENSE](LICENSE).
