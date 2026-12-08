// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/fixtures.dart';
import '../support/preview_host.dart';

WidgetbookFolder buildVoiceFolder() => WidgetbookFolder(
  name: '05 · Voice & Shaders',
  children: [
    _buildVoiceIndicatorComponent(),
    _buildVoiceGlowComponent(),
    _buildVoiceWaveComponent(),
    _buildVoiceControlsComponent(),
    _buildCaptionViewComponent(),
    _buildVoiceApprovalBannerComponent(),
    _buildCameraPreviewComponent(),
  ],
);

enum _ShaderPalettePreset { themeDefault, streamBlue, sunsetCoral, emeraldAurora }

List<Color>? _resolvePalette(_ShaderPalettePreset preset) => switch (preset) {
  _ShaderPalettePreset.themeDefault => null,
  _ShaderPalettePreset.streamBlue => const [
    Color(0xFF005FFF),
    Color(0xFF4586FF),
    Color(0xFFA5C5FF),
  ],
  _ShaderPalettePreset.sunsetCoral => const [
    Color(0xFFEA580C),
    Color(0xFFF43F5E),
    Color(0xFFF59E0B),
  ],
  _ShaderPalettePreset.emeraldAurora => const [
    Color(0xFF059669),
    Color(0xFF14B8A6),
    Color(0xFF38BDF8),
  ],
};

WidgetbookComponent _buildVoiceIndicatorComponent() => WidgetbookComponent(
  name: 'VoiceIndicator',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Indicator',
      builder: (context) {
        final state = context.knobs.object.dropdown<VoiceAgentState>(
          label: 'Agent State',
          options: VoiceAgentState.values,
          initialOption: VoiceAgentState.speaking,
          labelBuilder: (value) => value.name,
        );
        final style = context.knobs.object.segmented<VoiceVisual>(
          label: 'Style',
          options: VoiceVisual.values,
          initialOption: VoiceVisual.glow,
          labelBuilder: (value) => value.name,
        );
        final isUserSpeaking = context.knobs.boolean(label: 'User Speaking Palette');
        final showStatusLabel = context.knobs.boolean(
          label: 'Show Status Label',
          initialValue: true,
        );
        final audioLevel = context.knobs.doubleOrNull.slider(
          label: 'Audio Level',
          min: 0,
          max: 1,
          initialValue: 0.55,
          precision: 2,
        );
        final size = context.knobs.double.slider(
          label: 'Size (px)',
          min: 140,
          max: 360,
          initialValue: 260,
        );
        final statusLabel = switch (state) {
          VoiceAgentState.idle => 'Ready',
          VoiceAgentState.connecting => 'Connecting…',
          VoiceAgentState.listening => 'Listening',
          VoiceAgentState.thinking => 'Thinking',
          VoiceAgentState.speaking => 'Speaking',
        };
        return WidgetbookSurface(
          child: VoiceIndicator(
            state: state,
            visual: style,
            audioLevel: audioLevel,
            statusLabel: statusLabel,
            isUserSpeaking: isUserSpeaking,
            showStatusLabel: showStatusLabel,
            size: size,
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildVoiceGlowComponent() => WidgetbookComponent(
  name: 'VoiceGlow (GLSL)',
  useCases: [
    WidgetbookUseCase(
      name: 'Shader Playground (Tap / Hover for Ripples)',
      builder: (context) {
        final state = context.knobs.object.dropdown<VoiceAgentState>(
          label: 'Agent State',
          options: VoiceAgentState.values,
          initialOption: VoiceAgentState.speaking,
          labelBuilder: (value) => value.name,
        );
        final expressivity = context.knobs.double.slider(
          label: 'Expressivity',
          min: 0,
          max: 2,
          initialValue: 1,
          precision: 2,
        );
        final audioLevel = context.knobs.doubleOrNull.slider(
          label: 'Audio Level (null = synthetic)',
          min: 0,
          max: 1,
          initialValue: null,
          defaultToNull: true,
          precision: 2,
        );
        final palette = context.knobs.object.dropdown<_ShaderPalettePreset>(
          label: 'Color Palette',
          options: _ShaderPalettePreset.values,
          initialOption: _ShaderPalettePreset.themeDefault,
          labelBuilder: (value) => value.name,
        );
        return WidgetbookSurface(
          child: SizedBox.square(
            dimension: 280,
            child: VoiceGlow(
              state: state,
              expressivity: expressivity,
              audioLevel: audioLevel,
              colors: _resolvePalette(palette) ?? VoiceTheme.of(context).agentColors,
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildVoiceWaveComponent() => WidgetbookComponent(
  name: 'VoiceWave (GLSL)',
  useCases: [
    WidgetbookUseCase(
      name: 'Shader Playground (Tap / Hover for Ripples)',
      builder: (context) {
        final state = context.knobs.object.dropdown<VoiceAgentState>(
          label: 'Agent State',
          options: VoiceAgentState.values,
          initialOption: VoiceAgentState.speaking,
          labelBuilder: (value) => value.name,
        );
        final expressivity = context.knobs.double.slider(
          label: 'Expressivity',
          min: 0,
          max: 2,
          initialValue: 1,
          precision: 2,
        );
        final audioLevel = context.knobs.doubleOrNull.slider(
          label: 'Audio Level (null = synthetic)',
          min: 0,
          max: 1,
          initialValue: null,
          defaultToNull: true,
          precision: 2,
        );
        final palette = context.knobs.object.dropdown<_ShaderPalettePreset>(
          label: 'Color Palette',
          options: _ShaderPalettePreset.values,
          initialOption: _ShaderPalettePreset.themeDefault,
          labelBuilder: (value) => value.name,
        );
        return WidgetbookSurface(
          child: SizedBox(
            width: 320,
            height: 220,
            child: VoiceWave(
              state: state,
              expressivity: expressivity,
              audioLevel: audioLevel,
              colors: _resolvePalette(palette) ?? VoiceTheme.of(context).agentColors,
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildVoiceControlsComponent() => WidgetbookComponent(
  name: 'VoiceControls',
  useCases: [
    WidgetbookUseCase(
      name: 'Active Call Controls (Interactive)',
      builder: (context) {
        final isMuted = context.knobs.boolean(label: 'Initial Muted');
        final isCameraEnabled = context.knobs.boolean(label: 'Initial Camera Enabled');
        final showCamera = context.knobs.boolean(label: 'Show Camera Controls', initialValue: true);
        final config = (isMuted: isMuted, isCameraEnabled: isCameraEnabled);

        return WidgetbookSurface(
          child: PreviewControllerHost<VoiceController, Object>(
            config: config,
            create: (_) => VoiceController.preview(
              isJoined: true,
              isMuted: isMuted,
              isCameraEnabled: isCameraEnabled,
            ),
            builder: (context, voice) => VoiceControls(
              voice: voice,
              showCamera: showCamera,
              onClose: () => showPreviewAction(context, 'End call tapped'),
            ),
          ),
        );
      },
    ),
    WidgetbookUseCase(
      name: 'Idle Start CTA (showStartWhenIdle)',
      builder: (context) {
        final startLabel = context.knobs.string(label: 'Start Label', initialValue: 'Talk');
        return WidgetbookSurface(
          child: PreviewControllerHost<VoiceController, String>(
            config: 'voice-controls-idle',
            create: (_) => VoiceController.preview(isJoined: false),
            builder: (context, voice) => VoiceControls(
              voice: voice,
              showStartWhenIdle: true,
              startLabel: startLabel,
              onClose: () => showPreviewAction(context, 'Close tapped'),
            ),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildCaptionViewComponent() => WidgetbookComponent(
  name: 'VoiceCaptions',
  useCases: [
    WidgetbookUseCase(
      name: 'Interactive Captions (Pill & Fading)',
      builder: (context) {
        final style = context.knobs.object.segmented<VoiceCaptionStyle>(
          label: 'Caption Style',
          options: VoiceCaptionStyle.values,
          initialOption: VoiceCaptionStyle.pill,
          labelBuilder: (value) => value.name,
        );
        final isUser = context.knobs.boolean(label: 'User Speaking (Italic)');
        final showSpeaker = context.knobs.boolean(label: 'Show Speaker Label', initialValue: true);
        final isVisible = context.knobs.boolean(label: 'Visible', initialValue: true);
        final longText = context.knobs.boolean(label: 'Long Tail-Fit Transcript');
        final text = longText
            ? 'I ordered two ceramic mugs last Tuesday and one of them arrived cracked in the box, '
                  'could you check whether a replacement can ship out tomorrow morning before noon?'
            : 'Your order A-1042 is out for delivery and should arrive before 5:00 PM today.';

        return WidgetbookSurface(
          maxWidth: 360,
          child: VoiceCaptions(
            caption: VoiceCaption(text: text, isUser: isUser, isVisible: isVisible),
            style: style,
            showSpeaker: showSpeaker,
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildVoiceApprovalBannerComponent() => WidgetbookComponent(
  name: 'VoiceToolApprovalCard',
  useCases: [
    WidgetbookUseCase(
      name: 'Pending Voice Tool Approval (Interactive)',
      builder: (context) => WidgetbookSurface(
        child: PreviewControllerHost<VoiceController, String>(
          config: 'voice-approval-banner',
          create: (_) =>
              VoiceController.preview(isJoined: true, pendingApproval: previewToolApprovalRequest),
          builder: (context, voice) => Column(
            mainAxisSize: MainAxisSize.min,
            spacing: 12,
            children: [
              VoiceToolApprovalCard(voice: voice),
              ValueListenableBuilder<ToolApprovalRequest?>(
                valueListenable: voice.pendingApproval,
                builder: (context, pending, _) => pending == null
                    ? Text(
                        'Approval answered (banner dismissed). Toggle theme or re-select use case '
                        'to reset.',
                        textAlign: TextAlign.center,
                        style: TextStyle(color: AITheme.of(context).textSecondaryColor),
                      )
                    : const SizedBox.shrink(),
              ),
            ],
          ),
        ),
      ),
    ),
  ],
);

WidgetbookComponent _buildCameraPreviewComponent() => WidgetbookComponent(
  name: 'VoiceCameraPreview',
  useCases: [
    WidgetbookUseCase(
      name: 'Placeholder Fallback (Preview Mode)',
      builder: (context) {
        final aiTheme = AITheme.of(context);
        return WidgetbookSurface(
          child: PreviewControllerHost<VoiceController, String>(
            config: 'camera-placeholder',
            create: (_) => VoiceController.preview(isJoined: true, isCameraEnabled: false),
            builder: (context, voice) => SizedBox(
              height: 220,
              width: double.infinity,
              child: VoiceCameraPreview(
                voice: voice,
                placeholder: DecoratedBox(
                  decoration: BoxDecoration(
                    color: aiTheme.surfaceSubtleColor,
                    borderRadius: BorderRadius.circular(16),
                    border: Border.all(color: aiTheme.borderColor ?? Colors.grey),
                  ),
                  child: Center(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      spacing: 8,
                      children: [
                        Icon(
                          Icons.videocam_off_outlined,
                          size: 32,
                          color: aiTheme.textSecondaryColor,
                        ),
                        Text(
                          'Camera off / no active WebRTC call',
                          style: TextStyle(
                            color: aiTheme.textPrimaryColor,
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                        Text(
                          'See 01 · Screens → VoiceView for interactive mock camera layout.',
                          style: TextStyle(color: aiTheme.textSecondaryColor, fontSize: 12),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
      },
    ),
  ],
);
