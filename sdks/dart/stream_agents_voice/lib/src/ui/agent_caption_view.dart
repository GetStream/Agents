// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';

/// Visual presentation style for [AgentCaptionView].
enum AgentCaptionStyle {
  /// Compact rounded dark pill container holding tail-fitted captions.
  pill,

  /// Borderless centered multi-line transcript with a smooth vertical fade toward the bottom edge.
  fading,
}

/// Closed-caption overlay for spoken agent and user turns.
///
/// Long live transcripts are tail-fitted to [maxLines] using [LayoutBuilder] and [TextPainter] so
/// the most recently spoken words stay visible without vertical layout jumps.
///
/// Renders [SizedBox.shrink] when the active caption is `null` or blank, and smoothly fades out
/// when [VoiceCaption.isVisible] becomes `false`.
class AgentCaptionView extends StatefulWidget {
  /// Creates an [AgentCaptionView] displaying a single [caption].
  const AgentCaptionView({
    super.key,
    required this.caption,
    this.style = AgentCaptionStyle.pill,
    int? maxLines,
    this.textStyle,
    this.speakerStyle,
    this.backgroundColor,
    this.padding,
    this.showSpeaker = true,
    this.userLabel = 'You',
    this.agentLabel = 'Agent',
  }) : voice = null,
       maxLines = maxLines ?? (style == AgentCaptionStyle.fading ? 4 : 2),
       assert(maxLines == null || maxLines >= 1, 'maxLines must be at least 1');

  /// Creates an [AgentCaptionView] bound directly to [voice]'s [AIVoiceController.caption].
  const AgentCaptionView.controller(
    AIVoiceController this.voice, {
    super.key,
    this.style = AgentCaptionStyle.pill,
    int? maxLines,
    this.textStyle,
    this.speakerStyle,
    this.backgroundColor,
    this.padding,
    this.showSpeaker = true,
    this.userLabel = 'You',
    this.agentLabel = 'Agent',
  }) : caption = null,
       maxLines = maxLines ?? (style == AgentCaptionStyle.fading ? 4 : 2),
       assert(maxLines == null || maxLines >= 1, 'maxLines must be at least 1');

  /// The caption to display when constructed directly.
  final VoiceCaption? caption;

  /// The voice controller whose [AIVoiceController.caption] is observed when constructed via
  /// [AgentCaptionView.controller].
  final AIVoiceController? voice;

  /// Presentation style for the caption transcript. Defaults to [AgentCaptionStyle.pill].
  final AgentCaptionStyle style;

  /// Maximum number of lines shown for the caption transcript.
  ///
  /// Defaults to `2` for [AgentCaptionStyle.pill] and `4` for [AgentCaptionStyle.fading].
  final int maxLines;

  /// Optional override for the caption transcript text style.
  final TextStyle? textStyle;

  /// Optional override for the speaker label text style.
  final TextStyle? speakerStyle;

  /// Optional override for the caption surface background color.
  final Color? backgroundColor;

  /// Inner padding around the caption text.
  final EdgeInsetsGeometry? padding;

  /// Whether to show the speaker label ([userLabel] or [agentLabel]) above the transcript.
  final bool showSpeaker;

  /// Label shown when [VoiceCaption.isUser] is `true` and [showSpeaker] is `true`.
  final String userLabel;

  /// Label shown when [VoiceCaption.isUser] is `false` and [showSpeaker] is `true`.
  final String agentLabel;

  /// Returns the trailing portion of [text] that fits within [maxLines] at [maxWidth] in [style],
  /// prefixed with an ellipsis (`…`) when earlier words are omitted.
  static String fitTail(
    String text, {
    required TextStyle? style,
    required double maxWidth,
    int maxLines = 2,
    TextScaler textScaler = TextScaler.noScaling,
    TextDirection textDirection = TextDirection.ltr,
  }) {
    if (text.isEmpty || maxLines < 1 || !maxWidth.isFinite || maxWidth <= 0) {
      return text;
    }

    final painter = TextPainter(
      textAlign: TextAlign.center,
      textDirection: textDirection,
      textScaler: textScaler,
      maxLines: maxLines,
    );
    try {
      bool fits(String candidate) {
        painter
          ..text = TextSpan(text: candidate, style: style)
          ..layout(maxWidth: maxWidth);
        return !painter.didExceedMaxLines;
      }

      if (fits(text)) return text;

      final words = text.split(RegExp(r'\s+'));
      if (words.length <= 1) return text;

      String from(int start) => '…${words.sublist(start).join(' ')}';

      var low = 1;
      var high = words.length - 1;
      while (low < high) {
        final middle = (low + high) ~/ 2;
        if (fits(from(middle))) {
          high = middle;
        } else {
          low = middle + 1;
        }
      }
      return from(low);
    } finally {
      painter.dispose();
    }
  }

  @override
  State<AgentCaptionView> createState() => _AgentCaptionViewState();
}

class _AgentCaptionViewState extends State<AgentCaptionView> {
  ({
    String text,
    TextStyle style,
    double width,
    int maxLines,
    TextScaler scaler,
    TextDirection direction,
  })?
  _cachedKey;
  String _cachedText = '';

  String _tailFor({
    required String text,
    required TextStyle style,
    required double width,
    required int maxLines,
    required TextScaler scaler,
    required TextDirection direction,
  }) {
    final key = (
      text: text,
      style: style,
      width: width,
      maxLines: maxLines,
      scaler: scaler,
      direction: direction,
    );
    if (_cachedKey == key) return _cachedText;
    _cachedKey = key;
    return _cachedText = AgentCaptionView.fitTail(
      text,
      style: style,
      maxWidth: width,
      maxLines: maxLines,
      textScaler: scaler,
      textDirection: direction,
    );
  }

  Widget _buildCaption(BuildContext context, VoiceCaption? caption) {
    if (caption == null || caption.text.trim().isEmpty) {
      return const SizedBox.shrink();
    }

    final voiceThemeOverride = AgentVoiceTheme.maybeOf(context);
    final voiceTheme = AgentVoiceTheme.of(context);
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    final isFading = widget.style == AgentCaptionStyle.fading;
    final onSurface = Theme.of(context).colorScheme.onSurface;

    final baseTextStyle = isFading
        ? (widget.textStyle ??
              voiceThemeOverride?.captionTextStyle ??
              TextStyle(color: onSurface, fontSize: 16, fontWeight: FontWeight.w500, height: 1.4))
        : (widget.textStyle ??
              voiceTheme.captionTextStyle ??
              const TextStyle(color: Colors.white, fontSize: 15, fontWeight: FontWeight.w500));
    final effectiveTextStyle = widget.textStyle?.fontStyle != null
        ? baseTextStyle
        : baseTextStyle.copyWith(fontStyle: caption.isUser ? FontStyle.italic : FontStyle.normal);
    final effectiveSpeakerStyle = isFading
        ? (widget.speakerStyle ??
              voiceThemeOverride?.captionSpeakerStyle ??
              TextStyle(
                color: onSurface.withValues(alpha: 0.65),
                fontSize: 12,
                fontWeight: FontWeight.w600,
              ))
        : (widget.speakerStyle ??
              voiceTheme.captionSpeakerStyle ??
              const TextStyle(color: Colors.white70, fontSize: 12, fontWeight: FontWeight.w600));
    final speakerLabel = caption.isUser ? widget.userLabel : widget.agentLabel;

    final content = LayoutBuilder(
      builder: (context, constraints) {
        final textDirection = Directionality.of(context);
        final textScaler = MediaQuery.textScalerOf(context);
        final fitted = _tailFor(
          text: caption.text.trim(),
          style: effectiveTextStyle,
          width: constraints.maxWidth,
          maxLines: widget.maxLines,
          scaler: textScaler,
          direction: textDirection,
        );
        return Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (widget.showSpeaker && speakerLabel.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: 2),
                child: Text(
                  speakerLabel,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  textAlign: TextAlign.center,
                  style: effectiveSpeakerStyle,
                ),
              ),
            Text(
              fitted,
              maxLines: widget.maxLines,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: effectiveTextStyle,
            ),
          ],
        );
      },
    );

    final Widget surface;
    if (isFading) {
      surface = Padding(
        padding: widget.padding ?? const EdgeInsets.symmetric(horizontal: 20, vertical: 6),
        child: ShaderMask(
          blendMode: BlendMode.dstIn,
          shaderCallback: (bounds) => const LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [Color(0xFFFFFFFF), Color(0xFFFFFFFF), Color(0x99FFFFFF), Color(0x33FFFFFF)],
            stops: [0.0, 0.45, 0.78, 1.0],
          ).createShader(bounds),
          child: content,
        ),
      );
    } else {
      final background =
          widget.backgroundColor ??
          voiceTheme.captionBackgroundColor ??
          Colors.black.withValues(alpha: 0.7);
      surface = Container(
        padding: widget.padding ?? const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        decoration: BoxDecoration(color: background, borderRadius: BorderRadius.circular(10)),
        child: content,
      );
    }

    return AnimatedOpacity(
      opacity: caption.isVisible ? 1 : 0,
      duration: reduceMotion ? Duration.zero : const Duration(milliseconds: 300),
      curve: Curves.easeOut,
      child: Semantics(
        liveRegion: caption.isVisible,
        label: widget.showSpeaker ? '$speakerLabel: ${caption.text}' : caption.text,
        child: surface,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final voice = widget.voice;
    if (voice == null) {
      return _buildCaption(context, widget.caption);
    }
    return ValueListenableBuilder<VoiceCaption?>(
      valueListenable: voice.caption,
      builder: (context, caption, _) => _buildCaption(context, caption),
    );
  }
}
