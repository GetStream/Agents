import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

/// Interactive mock camera viewfinder for previewing [AIVoiceView.cameraPreviewBuilder] without
/// opening a real WebRTC session or hardware camera.
class MockCameraSurface extends StatelessWidget {
  const MockCameraSurface({super.key, required this.voice, required this.snapshot});

  final AIVoiceController voice;
  final AIVoiceSnapshot snapshot;

  @override
  Widget build(BuildContext context) {
    if (!snapshot.isCameraEnabled) return const SizedBox.shrink();

    final isFront = snapshot.cameraFacing == CameraFacing.front;
    final colors = isFront
        ? const [Color(0xFF0F172A), Color(0xFF1D4ED8), Color(0xFF38BDF8)]
        : const [Color(0xFF111827), Color(0xFF0F766E), Color(0xFF2DD4BF)];

    return SizedBox(
      height: 220,
      width: double.infinity,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(16),
        child: Stack(
          fit: StackFit.expand,
          children: [
            DecoratedBox(
              decoration: BoxDecoration(
                gradient: LinearGradient(
                  begin: Alignment.topLeft,
                  end: Alignment.bottomRight,
                  colors: colors,
                ),
              ),
            ),
            Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                spacing: 8,
                children: [
                  const Icon(Icons.videocam_rounded, color: Colors.white70, size: 36),
                  Text(
                    isFront ? 'Mock Front Camera' : 'Mock Back Camera',
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 14,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  const Text(
                    'Preview camera feed (zero WebRTC)',
                    style: TextStyle(color: Colors.white70, fontSize: 12),
                  ),
                ],
              ),
            ),
            Positioned(
              top: 10,
              left: 10,
              child: DecoratedBox(
                decoration: BoxDecoration(
                  color: Colors.black.withValues(alpha: 0.55),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: const Padding(
                  padding: EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    spacing: 6,
                    children: [
                      Icon(Icons.circle, size: 8, color: Color(0xFF22C55E)),
                      Text(
                        'LIVE PREVIEW',
                        style: TextStyle(
                          color: Colors.white,
                          fontSize: 10,
                          fontWeight: FontWeight.w600,
                          letterSpacing: 0.6,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            Positioned(
              top: 8,
              right: 8,
              child: Material(
                color: Colors.black.withValues(alpha: 0.55),
                shape: const CircleBorder(),
                clipBehavior: Clip.antiAlias,
                child: IconButton(
                  tooltip: 'Switch camera',
                  icon: const Icon(Icons.cameraswitch_rounded, color: Colors.white, size: 20),
                  onPressed: () => unawaited(voice.switchCamera()),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
