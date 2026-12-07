# Official Flutter Voice SDK for Stream Agents

> Add real-time AI voice calls and camera vision to your Flutter app — powered by Stream Video
> WebRTC, unified `AIVoiceController` state, seamless chat-to-voice handoff (`session.voice`), and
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
  stream_agents_voice: ^0.8.0
```

Initialize the Flutter platform hooks, configure `StreamAgents`, create an `AISessionController`,
and drop `AIChatView` + `AIVoiceView` straight into a plain `MaterialApp`:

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

### Platform setup

Declare microphone and camera permissions for voice calls and optional camera vision:

- **Android** (`AndroidManifest.xml`): `RECORD_AUDIO`, `MODIFY_AUDIO_SETTINGS`, `CAMERA`,
  `BLUETOOTH_CONNECT`, `INTERNET`, and `ACCESS_NETWORK_STATE`.
- **iOS** (`Info.plist`): `NSMicrophoneUsageDescription` and `NSCameraUsageDescription`.

See [Stream Video's Flutter setup](https://getstream.io/video/docs/flutter/) for full native
configuration.

---

## Voice State & UI Components

### Chat-to-Voice Handoff & Standalone Voice (`AIVoiceController`)

Access `session.voice` (from `AISessionVoice`) on any `AISessionController` for zero-boilerplate
chat-to-voice handoff on the same socket and transcript, or create a standalone voice controller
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

### Drop-in & Headless Voice Widgets

- **`AIVoiceView`**: Full voice call screen with GLSL orb (`AIVoiceStyle.orb` / `AIVoiceGlowView`)
  or waveform (`AIVoiceStyle.wave` / `AIVoiceWaveView`) visualizer, live captions, camera preview,
  live generative UI slot (`uiBuilder`), tool approvals, permission & error banners, and slot
  overrides (`topBarBuilder`, `visualizerBuilder`, `captionBuilder`, `controlsBuilder`,
  `cameraPreviewBuilder`, `approvalBuilder`, `errorBuilder`).
- **`AIVoiceBuilder` / `AIVoiceSnapshot`**: Headless builder exposing immutable voice snapshots
  for bespoke voice UIs.
- **Building blocks**: `AIVoiceGlowView`, `AIVoiceWaveView`, `AIVoiceIndicator`, `AIVoiceControls`,
  `AICameraPreview`, `AICaptionView`, and `AIVoiceApprovalBanner`.
- **Zero-network previews & tests**: instantiate `AIVoiceController.preview(...)` (or access
  `previewSession.voice` on `AISessionController.preview(...)`).
- **Unified theming**: `AIVoiceTheme.of(context)` automatically inherits brand colors from
  `StreamAgentsThemeData.brand(primary: ...).toThemeData()` (re-exported from `stream_agents_ui`),
  and `StreamAgentsThemeData.toVoiceThemeData(...)` attaches explicit `AIVoiceTheme` overrides.

### Lower-Level RTC Primitives

For direct Stream Video integration without `AIVoiceController`, `stream_agents_voice` exports:
`VoiceSession` (`start`, `attach`, `of`), `agents.useVideo(client)`, `CameraFacing`,
`VoicePresence`, `describeAgentWork`, `VoiceCaption`, `VoiceCaptionTracker`, `VoiceSpeaker`, and
`VoiceSpeakerTracker`.

---

## License

Apache License 2.0. See [LICENSE](LICENSE).
