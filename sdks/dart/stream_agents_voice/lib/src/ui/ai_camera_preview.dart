import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

import 'ai_voice_builder.dart';

/// Displays the local camera preview for an active [AIVoiceController] call.
class AICameraPreview extends StatelessWidget {
  /// Creates an [AICameraPreview] bound to [voice].
  const AICameraPreview({
    super.key,
    required this.voice,
    this.borderRadius,
    this.fit,
    this.placeholder,
    this.overlayBuilder,
    this.showFlipButton = true,
  });

  /// The voice controller whose local video feed is displayed.
  final AIVoiceController voice;

  /// Corner radius clipping applied around the preview surface. Defaults to `16`.
  final BorderRadiusGeometry? borderRadius;

  /// How the camera video fits within the preview bounds.
  final video.VideoFit? fit;

  /// Widget shown when the camera is off or no local participant is joined.
  final Widget? placeholder;

  /// Optional custom overlay placed above the live video feed inside a [Stack].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot)? overlayBuilder;

  /// Whether to show a default flip-camera button overlay when [overlayBuilder] is `null`.
  final bool showFlipButton;

  @override
  Widget build(BuildContext context) {
    final resolvedRadius = borderRadius ?? BorderRadius.circular(16);
    final voiceTheme = AIVoiceTheme.of(context);

    Widget buildFeed(
      BuildContext context, {
      required bool isCameraEnabled,
      required video.Call? call,
      required video.CallParticipantState? participant,
      required Widget? overlay,
    }) {
      if (!isCameraEnabled || call == null || participant == null) {
        return placeholder ?? const SizedBox.shrink();
      }
      return Semantics(
        label: 'Camera preview',
        child: ClipRRect(
          borderRadius: resolvedRadius,
          child: Stack(
            fit: StackFit.expand,
            children: [
              video.StreamVideoRenderer(
                key: ValueKey(participant.uniqueParticipantKey),
                call: call,
                participant: participant,
                videoTrackType: video.SfuTrackType.video,
                videoFit: fit,
                placeholderBuilder: (_) =>
                    placeholder ??
                    ColoredBox(color: voiceTheme.controlBackgroundColor ?? Colors.black12),
              ),
              ?overlay,
            ],
          ),
        ),
      );
    }

    if (overlayBuilder case final buildOverlay?) {
      return AIVoiceBuilder(
        controller: voice,
        builder: (context, snapshot, _) => buildFeed(
          context,
          isCameraEnabled: snapshot.isCameraEnabled,
          call: snapshot.call,
          participant: snapshot.localParticipant,
          overlay: buildOverlay(context, snapshot),
        ),
      );
    }

    final defaultOverlay = showFlipButton
        ? Positioned(
            top: 8,
            right: 8,
            child: Material(
              color: voiceTheme.captionBackgroundColor ?? Colors.black.withValues(alpha: 0.6),
              shape: const CircleBorder(),
              clipBehavior: Clip.antiAlias,
              child: IconButton(
                tooltip: 'Switch camera',
                icon: const Icon(Icons.cameraswitch_rounded, color: Colors.white, size: 20),
                onPressed: () => unawaited(voice.switchCamera()),
              ),
            ),
          )
        : null;

    return ListenableBuilder(
      listenable: Listenable.merge([voice.isCameraEnabled, voice.call, voice.localParticipant]),
      builder: (context, _) => buildFeed(
        context,
        isCameraEnabled: voice.isCameraEnabled.value,
        call: voice.call.value,
        participant: voice.localParticipant.value,
        overlay: defaultOverlay,
      ),
    );
  }
}
