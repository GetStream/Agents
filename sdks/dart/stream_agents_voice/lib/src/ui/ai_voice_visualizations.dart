import 'dart:async';
import 'dart:ui' as ui;

import 'package:flutter/gestures.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/services.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';

import 'voice_visualization_driver.dart';

/// A soft, airy globe of drifting color rendered via GLSL fragment shader (`voice_glow.frag`)
/// showing what a voice agent is doing.
class AIVoiceGlowView extends StatelessWidget {
  /// Creates an [AIVoiceGlowView].
  const AIVoiceGlowView({
    super.key,
    required this.state,
    this.colors,
    this.expressivity = 1,
    this.audioLevel,
  });

  /// Current voice agent state driving motion.
  final AIVoiceAgentState state;

  /// One to five colors to paint the orb with. Defaults to [AITheme.primaryColor].
  final List<Color>? colors;

  /// Motion liveliness from `0` (calm) through `1` (default) to `2` (highly expressive).
  final double expressivity;

  /// Optional live audio level in `[0, 1]`. When `null`, animates synthetic speech motion.
  final double? audioLevel;

  @override
  Widget build(BuildContext context) => _VoiceVisualization(
    style: _VoiceShaderStyle.glow,
    state: state,
    colors: colors,
    expressivity: expressivity,
    audioLevel: audioLevel,
  );
}

/// A flowing audio waveform line rendered via GLSL fragment shader (`voice_wave.frag`) showing
/// what a voice agent is doing.
class AIVoiceWaveView extends StatelessWidget {
  /// Creates an [AIVoiceWaveView].
  const AIVoiceWaveView({
    super.key,
    required this.state,
    this.colors,
    this.expressivity = 1,
    this.audioLevel,
  });

  /// Current voice agent state driving motion.
  final AIVoiceAgentState state;

  /// One to five colors to paint the wave with. Defaults to [AITheme.primaryColor].
  final List<Color>? colors;

  /// Motion liveliness from `0` (calm) through `1` (default) to `2` (highly expressive).
  final double expressivity;

  /// Optional live audio level in `[0, 1]`. When `null`, animates synthetic speech motion.
  final double? audioLevel;

  @override
  Widget build(BuildContext context) => _VoiceVisualization(
    style: _VoiceShaderStyle.wave,
    state: state,
    colors: colors,
    expressivity: expressivity,
    audioLevel: audioLevel,
  );
}

enum _VoiceShaderStyle {
  glow('voice_glow', VoiceLevelResponse.steady),
  wave('voice_wave', VoiceLevelResponse.smooth);

  const _VoiceShaderStyle(this.shader, this.levelResponse);

  final String shader;
  final VoiceLevelResponse levelResponse;

  bool contains(Offset point) => switch (this) {
    _VoiceShaderStyle.glow => point.distance < 0.32,
    _VoiceShaderStyle.wave => point.dx.abs() < 0.5 && point.dy.abs() < 0.14,
  };

  static final _programs = <_VoiceShaderStyle, ui.FragmentProgram>{};
  static final _loading = <_VoiceShaderStyle, Future<ui.FragmentProgram>>{};

  ui.FragmentProgram? get loaded => _programs[this];

  Future<ui.FragmentProgram> load() {
    if (_programs[this] case final program?) return Future<ui.FragmentProgram>.value(program);
    return _loading[this] ??= _load()
        .then((program) {
          _programs[this] = program;
          unawaited(_loading.remove(this));
          return program;
        })
        .catchError((Object error, StackTrace stack) {
          unawaited(_loading.remove(this));
          Error.throwWithStackTrace(error, stack);
        });
  }

  Future<ui.FragmentProgram> _load() async {
    final manifest = await AssetManifest.loadFromAssetBundle(rootBundle);
    return ui.FragmentProgram.fromAsset(voiceShaderAssetKey(shader, manifest.listAssets()));
  }
}

class _VoiceVisualization extends StatefulWidget {
  const _VoiceVisualization({
    required this.style,
    required this.state,
    required this.colors,
    required this.expressivity,
    required this.audioLevel,
  });

  final _VoiceShaderStyle style;
  final AIVoiceAgentState state;
  final List<Color>? colors;
  final double expressivity;
  final double? audioLevel;

  @override
  State<_VoiceVisualization> createState() => _VoiceVisualizationState();
}

class _VoiceVisualizationState extends State<_VoiceVisualization>
    with SingleTickerProviderStateMixin {
  late final Ticker _ticker = createTicker(_tick);
  final _frame = ValueNotifier<int>(0);
  VoiceVisualizationDriver? _driver;
  ui.FragmentShader? _shader;
  Duration _last = Duration.zero;
  (int, Offset)? _press;

  @override
  void initState() {
    super.initState();
    _loadShader(widget.style);
    unawaited(_ticker.start());
  }

  @override
  void didUpdateWidget(covariant _VoiceVisualization oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.style != widget.style) {
      _shader?.dispose();
      _shader = null;
      _driver = null;
      _loadShader(widget.style);
    }
  }

  void _loadShader(_VoiceShaderStyle style) {
    if (style.loaded case final program?) {
      _shader = program.fragmentShader();
      return;
    }
    unawaited(
      style
          .load()
          .then((program) {
            if (!mounted || widget.style != style) return;
            _shader?.dispose();
            setState(() => _shader = program.fragmentShader());
          })
          .catchError((Object error, StackTrace stack) {
            FlutterError.reportError(
              FlutterErrorDetails(
                exception: error,
                stack: stack,
                library: 'stream_agents_voice',
                context: ErrorDescription('while loading the voice visualization shader'),
              ),
            );
          }),
    );
  }

  @override
  void dispose() {
    _ticker.dispose();
    _shader?.dispose();
    _frame.dispose();
    super.dispose();
  }

  void _tick(Duration elapsed) {
    _driver?.advance((elapsed - _last).inMicroseconds / Duration.microsecondsPerSecond);
    _last = elapsed;
    if (_shader != null) _frame.value++;
  }

  VoiceInput _input(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final colors = widget.colors;
    final palette = colors == null || colors.isEmpty
        ? [aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary]
        : colors;
    return VoiceInput(
      state: widget.state,
      colors: [for (final color in palette.take(kVoiceMaxColors)) voiceHsv(color)],
      expressivity: voiceExpressivity(widget.expressivity),
      audioLevel: voiceAudioLevel(widget.audioLevel),
      reduceMotion: MediaQuery.maybeDisableAnimationsOf(context) ?? false,
    );
  }

  static Size _sizeIn(BoxConstraints constraints) {
    if (constraints.hasBoundedWidth && constraints.hasBoundedHeight) return constraints.biggest;
    final side = constraints.hasBoundedWidth
        ? constraints.maxWidth
        : constraints.hasBoundedHeight
        ? constraints.maxHeight
        : 240.0;
    return constraints.constrain(Size.square(side));
  }

  Offset _normalized(Offset local, Size size) {
    final m = size.shortestSide;
    return Offset((local.dx - size.width / 2) / m, (size.height / 2 - local.dy) / m);
  }

  String _stateLabel() => switch (widget.state) {
    AIVoiceAgentState.idle => 'Idle',
    AIVoiceAgentState.connecting => 'Connecting',
    AIVoiceAgentState.listening => 'Listening',
    AIVoiceAgentState.thinking => 'Thinking',
    AIVoiceAgentState.speaking => 'Speaking',
  };

  @override
  Widget build(BuildContext context) {
    final input = _input(context);
    final driver = (_driver ??= VoiceVisualizationDriver(
      input,
      levelResponse: widget.style.levelResponse,
    ))..input = input;
    final dark = Theme.of(context).brightness == Brightness.dark;
    final pixelRatio = MediaQuery.maybeDevicePixelRatioOf(context) ?? 1;

    return Semantics(
      label: 'Voice agent',
      value: _stateLabel(),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final size = _sizeIn(constraints);
          return MouseRegion(
            onHover: (event) {
              final point = _normalized(event.localPosition, size);
              driver.hover(widget.style.contains(point) ? point : null);
            },
            onExit: (_) => driver.hover(null),
            child: Listener(
              behavior: HitTestBehavior.translucent,
              onPointerDown: (event) {
                if (event.buttons == kPrimaryButton) _press = (event.pointer, event.localPosition);
              },
              onPointerMove: (event) {
                if (_press case (final pointer, final down)
                    when pointer == event.pointer &&
                        (event.localPosition - down).distance > kTouchSlop) {
                  _press = null;
                }
              },
              onPointerUp: (event) {
                if (_press case (final pointer, _) when pointer == event.pointer) {
                  _press = null;
                  final point = _normalized(event.localPosition, size);
                  if (widget.style.contains(point)) driver.tap(point);
                }
              },
              onPointerCancel: (_) => _press = null,
              child: RepaintBoundary(
                child: CustomPaint(
                  size: size,
                  painter: _VoicePainter(
                    shader: _shader,
                    driver: driver,
                    dark: dark,
                    pixelRatio: pixelRatio,
                    repaint: _frame,
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _VoicePainter extends CustomPainter {
  _VoicePainter({
    required this.shader,
    required this.driver,
    required this.dark,
    required this.pixelRatio,
    required Listenable repaint,
  }) : super(repaint: repaint);

  final ui.FragmentShader? shader;
  final VoiceVisualizationDriver driver;
  final bool dark;
  final double pixelRatio;

  @override
  void paint(Canvas canvas, Size size) {
    final shader = this.shader;
    if (shader == null || size.isEmpty) return;
    driver.apply(shader, size, dark: dark, pixelRatio: pixelRatio);
    canvas.drawRect(Offset.zero & size, Paint()..shader = shader);
  }

  @override
  bool shouldRepaint(_VoicePainter oldDelegate) =>
      oldDelegate.shader != shader ||
      oldDelegate.dark != dark ||
      oldDelegate.pixelRatio != pixelRatio;
}
