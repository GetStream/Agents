import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Attachment kind string used to identify audio-note [AIMessageAttachment] payloads.
const String kAgentAudioNoteAttachmentKind = 'audio';

/// Typed representation of a recorded voice/audio note attachment.
///
/// Serializes cleanly to and from [AIMessageAttachment] via [toAttachment] and
/// [tryFromAttachment], carrying duration and normalized waveform bars in
/// [AIMessageAttachment.extraData].
@immutable
final class AgentAudioNote {
  /// Creates an [AgentAudioNote].
  const AgentAudioNote({
    required this.duration,
    this.waveform = defaultWaveform,
    this.url,
    this.mimeType,
    this.title,
  });

  /// Pleasing normalized fallback bar heights used when no waveform samples are supplied.
  static const List<double> defaultWaveform = <double>[
    0.28,
    0.52,
    0.84,
    0.66,
    0.94,
    0.48,
    0.76,
    0.38,
    0.90,
    0.62,
    0.44,
    0.78,
    0.56,
    0.34,
    0.68,
    0.42,
  ];

  /// Total duration of the audio note.
  final Duration duration;

  /// Normalized amplitude samples in `[0.0, 1.0]` rendered as waveform bars.
  final List<double> waveform;

  /// Optional remote or local URL for audio playback.
  final String? url;

  /// Optional MIME type (for example `'audio/mp4'` or `'audio/mpeg'`).
  final String? mimeType;

  /// Optional display title or file name.
  final String? title;

  /// Converts this audio note into an [AIMessageAttachment] with kind
  /// [kAgentAudioNoteAttachmentKind].
  AIMessageAttachment toAttachment({String? name}) {
    final parsedUrl = url != null && url!.isNotEmpty ? Uri.tryParse(url!) : null;
    return AIMessageAttachment(
      kind: const AIMessageAttachmentKind(kAgentAudioNoteAttachmentKind),
      url: parsedUrl,
      name: name ?? title,
      mimeType: mimeType,
      extraData: <String, Object?>{
        'duration_ms': duration.inMilliseconds,
        'waveform': List<double>.unmodifiable(waveform),
        if (title != null) 'title': title,
        if (url != null) 'url': url,
      },
    );
  }

  /// Extracts an [AgentAudioNote] from [attachment], or returns `null` if [attachment] is not an
  /// audio attachment.
  static AgentAudioNote? tryFromAttachment(AIMessageAttachment attachment) {
    final isAudioKind = attachment.kind == kAgentAudioNoteAttachmentKind;
    final isAudioMime = attachment.mimeType?.toLowerCase().startsWith('audio/') ?? false;
    if (!isAudioKind && !isAudioMime) return null;

    final extra = attachment.extraData;
    final Duration parsedDuration;
    if (extra['duration_ms'] case final num ms) {
      parsedDuration = Duration(milliseconds: ms.round().clamp(0, 1 << 52));
    } else if (extra['duration'] case final num seconds) {
      parsedDuration = Duration(milliseconds: (seconds * 1000).round().clamp(0, 1 << 52));
    } else {
      parsedDuration = Duration.zero;
    }

    List<double> parsedWaveform = defaultWaveform;
    if (extra['waveform'] case final List<Object?> rawSamples when rawSamples.isNotEmpty) {
      final samples = <double>[
        for (final sample in rawSamples)
          if (sample is num && sample.isFinite) sample.toDouble().clamp(0.0, 1.0),
      ];
      if (samples.isNotEmpty) {
        parsedWaveform = List<double>.unmodifiable(samples);
      }
    }

    final parsedUrl =
        attachment.url?.toString() ?? (extra['url'] is String ? extra['url']! as String : null);
    final parsedTitle =
        (extra['title'] is String ? extra['title']! as String : null) ?? attachment.name;

    return AgentAudioNote(
      duration: parsedDuration,
      waveform: parsedWaveform,
      url: parsedUrl,
      mimeType: attachment.mimeType,
      title: parsedTitle,
    );
  }

  /// Formats [duration] as `m:ss` (for example `'0:05'` or `'1:24'`).
  static String formatDuration(Duration duration) {
    final totalSeconds = duration.isNegative ? 0 : duration.inSeconds;
    final minutes = totalSeconds ~/ 60;
    final seconds = totalSeconds % 60;
    return '$minutes:${seconds.toString().padLeft(2, '0')}';
  }

  /// Returns a copy of this audio note with the provided fields replaced.
  AgentAudioNote copyWith({
    Duration? duration,
    List<double>? waveform,
    String? url,
    String? mimeType,
    String? title,
  }) => AgentAudioNote(
    duration: duration ?? this.duration,
    waveform: waveform ?? this.waveform,
    url: url ?? this.url,
    mimeType: mimeType ?? this.mimeType,
    title: title ?? this.title,
  );

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is AgentAudioNote &&
        other.duration == duration &&
        listEquals(other.waveform, waveform) &&
        other.url == url &&
        other.mimeType == mimeType &&
        other.title == title;
  }

  @override
  int get hashCode => Object.hash(duration, Object.hashAll(waveform), url, mimeType, title);

  @override
  String toString() =>
      'AgentAudioNote(duration: $duration, bars: ${waveform.length}, url: $url, '
      'mimeType: $mimeType, title: $title)';
}

/// Sleek playable waveform pill for rendering an [AgentAudioNote] inside a chat bubble or preview.
///
/// Displays a circular play/pause button, a normalized vertical-bar waveform reflecting playback
/// [progress], and an optional formatted duration label. When [onPlayToggle] is `null`, renders
/// cleanly as a static preview pill.
class AgentAudioNoteBubble extends StatelessWidget {
  /// Creates an [AgentAudioNoteBubble].
  const AgentAudioNoteBubble({
    super.key,
    required this.note,
    this.isPlaying = false,
    this.progress = 0.0,
    this.onPlayToggle,
    this.showDuration = true,
    this.backgroundColor,
    this.foregroundColor,
    this.activeBarColor,
    this.inactiveBarColor,
    this.padding = const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
  });

  /// Audio note metadata and waveform samples to render.
  final AgentAudioNote note;

  /// Whether the audio note is currently playing.
  final bool isPlaying;

  /// Playback progress in `[0.0, 1.0]` used to highlight played waveform bars.
  final double progress;

  /// Called when the user taps the play/pause button.
  ///
  /// When `null`, the pill renders as a non-interactive display preview.
  final VoidCallback? onPlayToggle;

  /// Whether to show the formatted duration label at the trailing edge. Defaults to `true`.
  final bool showDuration;

  /// Optional pill background color. Defaults to a sleek dark-ink surface.
  final Color? backgroundColor;

  /// Optional foreground color for the button icon and duration text. Defaults to [Colors.white].
  final Color? foregroundColor;

  /// Optional color for waveform bars up to [progress]. Defaults to [foregroundColor].
  final Color? activeBarColor;

  /// Optional color for unplayed waveform bars. Defaults to [foregroundColor] at 38% opacity.
  final Color? inactiveBarColor;

  /// Inner padding of the rounded pill.
  final EdgeInsetsGeometry padding;

  static const Color _defaultLightSurface = Color(0xFF171717);
  static const Color _defaultDarkSurface = Color(0xFF2B2B2B);

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme(
      child: Builder(
        builder: (context) {
          final isDark = Theme.of(context).brightness == Brightness.dark;
          final textTheme = context.streamTextTheme;
          final effectiveBg =
              backgroundColor ?? (isDark ? _defaultDarkSurface : _defaultLightSurface);
          final effectiveFg = foregroundColor ?? Colors.white;
          final effectiveActive = activeBarColor ?? effectiveFg;
          final effectiveInactive = inactiveBarColor ?? effectiveFg.withValues(alpha: 0.38);
          final clampedProgress = progress.isFinite ? progress.clamp(0.0, 1.0).toDouble() : 0.0;
          final bars = note.waveform.isEmpty ? AgentAudioNote.defaultWaveform : note.waveform;
          final formattedDuration = AgentAudioNote.formatDuration(note.duration);

          final buttonIcon = Icon(
            isPlaying ? Icons.pause_rounded : Icons.play_arrow_rounded,
            size: 20,
            color: effectiveBg,
          );

          final Widget playControl = Semantics(
            button: onPlayToggle != null,
            label: isPlaying ? 'Pause audio note' : 'Play audio note',
            child: Material(
              color: effectiveFg,
              shape: const CircleBorder(),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                onTap: onPlayToggle,
                child: SizedBox.square(dimension: 34, child: Center(child: buttonIcon)),
              ),
            ),
          );

          return DecoratedBox(
            decoration: BoxDecoration(color: effectiveBg, borderRadius: BorderRadius.circular(999)),
            child: Padding(
              padding: padding,
              child: Row(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.center,
                spacing: 12,
                children: [
                  playControl,
                  ConstrainedBox(
                    constraints: const BoxConstraints(minWidth: 96, maxWidth: 168),
                    child: SizedBox(
                      height: 26,
                      child: CustomPaint(
                        painter: _AudioWaveformPainter(
                          bars: bars,
                          progress: clampedProgress,
                          activeColor: effectiveActive,
                          inactiveColor: effectiveInactive,
                        ),
                      ),
                    ),
                  ),
                  if (showDuration)
                    Text(
                      formattedDuration,
                      style: textTheme.captionEmphasis.copyWith(
                        color: effectiveFg,
                        fontFeatures: const [FontFeature.tabularFigures()],
                      ),
                    ),
                ],
              ),
            ),
          );
        },
      ),
    );
  }
}

class _AudioWaveformPainter extends CustomPainter {
  const _AudioWaveformPainter({
    required this.bars,
    required this.progress,
    required this.activeColor,
    required this.inactiveColor,
  });

  final List<double> bars;
  final double progress;
  final Color activeColor;
  final Color inactiveColor;

  @override
  void paint(Canvas canvas, Size size) {
    if (bars.isEmpty || size.width <= 0 || size.height <= 0) return;

    final activePaint = Paint()
      ..color = activeColor
      ..style = PaintingStyle.fill;
    final inactivePaint = Paint()
      ..color = inactiveColor
      ..style = PaintingStyle.fill;

    final count = bars.length;
    const gap = 3.0;
    final totalGap = gap * (count - 1);
    final barWidth = ((size.width - totalGap) / count).clamp(2.0, 6.0);
    final contentWidth = count * barWidth + totalGap;
    final startX = (size.width - contentWidth) / 2;
    final centerY = size.height / 2;

    for (var i = 0; i < count; i++) {
      final raw = bars[i].isFinite ? bars[i].clamp(0.0, 1.0) : 0.2;
      final normalized = 0.18 + (raw * 0.82);
      final barHeight = (size.height * normalized).clamp(4.0, size.height);
      final left = startX + i * (barWidth + gap);
      final top = centerY - barHeight / 2;
      final rrect = RRect.fromRectAndRadius(
        Rect.fromLTWH(left, top, barWidth, barHeight),
        Radius.circular(barWidth / 2),
      );
      final barThreshold = (i + 1) / count;
      final isActive = progress > 0 && barThreshold <= progress + 1e-6;
      canvas.drawRRect(rrect, isActive ? activePaint : inactivePaint);
    }
  }

  @override
  bool shouldRepaint(_AudioWaveformPainter oldDelegate) =>
      oldDelegate.progress != progress ||
      oldDelegate.activeColor != activeColor ||
      oldDelegate.inactiveColor != inactiveColor ||
      !listEquals(oldDelegate.bars, bars);
}
