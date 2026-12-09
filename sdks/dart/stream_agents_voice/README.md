# Official Flutter Voice SDK for Stream Agents

> Add real-time AI voice calls and camera vision to your Flutter app — powered by Stream Video
> WebRTC, unified `VoiceController` state, seamless chat-to-voice handoff (`session.voice`), and
> drop-in voice UI widgets.

[![Pub](https://img.shields.io/pub/v/stream_agents_voice.svg)](https://pub.dev/packages/stream_agents_voice)

`stream_agents_voice` re-exports everything from [`stream_agents_ui`](https://pub.dev/packages/stream_agents_ui)
(and [`stream_agents_core`](https://pub.dev/packages/stream_agents_core)), so voice and chat+voice
apps only need a single dependency and a single import. For text-only Flutter apps with zero WebRTC
native binaries, depend on `stream_agents_ui` directly.

---

## Quickstart

Add `stream_agents_voice` to your `pubspec.yaml`:

```yaml
dependencies:
  stream_agents_voice: ^0.9.0
```

Initialize the Flutter platform hooks, configure `StreamAgents`, create an `AgentSessionController`,
and drop `AgentSessionView` + `VoiceView` straight into a plain `MaterialApp`:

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
  final session = AgentSessionController(agents: agents, agent: 'support');

  runApp(
    MaterialApp(
      home: Builder(
        builder: (context) => Scaffold(
          appBar: AppBar(title: const Text('Support')),
          body: AgentSessionView(
            controller: session,
            suggestions: const ['Where is order A-1042?', 'I need a refund'],
            onVoicePressed: () {
              session.voice.start();
              Navigator.of(context)
                  .push<void>(
                    MaterialPageRoute(
                      builder: (route) => Scaffold(
                        body: VoiceView(
                          voice: session.voice,
                          visual: VoiceVisual.glow,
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

### Platform setup

Declare microphone and camera permissions for voice calls and optional camera vision:

- **Android** (`AndroidManifest.xml`): `RECORD_AUDIO`, `MODIFY_AUDIO_SETTINGS`, `CAMERA`,
  `BLUETOOTH_CONNECT`, `INTERNET`, and `ACCESS_NETWORK_STATE`.
- **iOS** (`Info.plist`): `NSMicrophoneUsageDescription` and `NSCameraUsageDescription`.

See [Stream Video's Flutter setup](https://getstream.io/video/docs/flutter/) for full native
configuration.

---

## Voice State & UI Components

### Chat-to-Voice Handoff & Standalone Voice (`VoiceController`)

Access `session.voice` (from `AgentSessionVoice`) on any `AgentSessionController` for zero-boilerplate
chat-to-voice handoff on the same socket and transcript, or create a standalone voice controller
with `VoiceController.standalone(agents: agents, agent: 'support')`:

```dart
final voice = VoiceController.standalone(agents: agents, agent: 'support');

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

### Drop-in & Headless Voice Widgets

- **`VoiceView`**: Full voice call screen with GLSL orb (`VoiceVisual.glow` / `VoiceGlow`)
  or waveform (`VoiceVisual.wave` / `VoiceWave`) visualizer, live captions, camera preview,
  the latest reply's generated UI (`ui:`, the `AIUIHost` the chat's `AgentSessionView` takes,
  or a `uiBuilder`, asked first), tool approvals, permission & error banners, and slot
  overrides (`topBarBuilder`, `visualizerBuilder`, `captionBuilder`, `controlsBuilder`,
  `cameraPreviewBuilder`, `approvalBuilder`, `errorBuilder`).
- **`VoiceBuilder` / `VoiceSnapshot`**: Headless builder exposing immutable voice snapshots
  for bespoke voice UIs.
- **Building blocks**: `VoiceGlow`, `VoiceWave`, `VoiceIndicator`, `VoiceControls`,
  `VoiceCameraPreview`, `VoiceCaptions`, and `VoiceToolApprovalCard`.
- **Zero-network previews & tests**: instantiate `VoiceController.preview(...)` (or access
  `previewSession.voice` on `AgentSessionController.preview(...)`).
- **Unified theming**: `VoiceTheme.of(context)` automatically inherits brand colors from
  `AITheme.brand(primary: ...).toThemeData()` (re-exported from `stream_agents_ui`),
  and you can pass explicit `VoiceTheme` overrides via `toThemeData(extensions: const [VoiceTheme(...)])`
  or `ThemeData.extensions`.

### Lower-Level RTC Primitives

For direct Stream Video integration without `VoiceController`, `stream_agents_voice` exports:
`VoiceSession` (`start`, `attach`, `of`), `agents.useVideo(client)`, `CameraFacing`,
`VoicePresence`, `describeAgentWork`, `VoiceCaption`, `VoiceCaptionTracker`, `VoiceSpeaker`, and
`VoiceSpeakerTracker`.

---

## License

Apache License 2.0. See [LICENSE](LICENSE).
