/// Internal APIs shared between `stream_agents_core` and the sibling `stream_agents_ui` and
/// `stream_agents_voice` Flutter packages.
///
/// Not part of the public API; may change without notice between releases.
library;

export 'src/agent_session.dart' show CameraHandler, CameraPicture;
export 'src/device_watch.dart' show DeviceSignals, NoopDeviceSignals, deviceSignals;
export 'src/live_value.dart' show LiveValueController;
export 'src/recovery.dart'
    show
        Background,
        DeviceSignal,
        Foreground,
        GraceOver,
        NetworkAvailable,
        NetworkLost,
        Settled,
        Watching;
