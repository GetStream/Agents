/// Shader motion driver for [AIVoiceGlowView] and [AIVoiceWaveView].
library;

import 'dart:math' as math;
import 'dart:ui';

import 'package:flutter/animation.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/painting.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';

/// Maximum number of palette colors accepted by the voice shaders.
@internal
const kVoiceMaxColors = 5;

/// Motion pattern weights for each [AIVoiceAgentState].
@internal
@immutable
final class VoiceMotion {
  /// Creates a [VoiceMotion].
  const VoiceMotion({
    required this.speed,
    required this.bright,
    required this.sat,
    required this.load,
    required this.flow,
    required this.react,
  });

  /// Returns the target motion weights for [state].
  factory VoiceMotion.of(AIVoiceAgentState state) => switch (state) {
    AIVoiceAgentState.idle => const VoiceMotion(
      speed: 0.4,
      bright: 1,
      sat: 1,
      load: 0,
      flow: 0,
      react: 0.12,
    ),
    AIVoiceAgentState.connecting => const VoiceMotion(
      speed: 1,
      bright: 1,
      sat: 1,
      load: 1,
      flow: 0,
      react: 0,
    ),
    AIVoiceAgentState.listening => const VoiceMotion(
      speed: 0.9,
      bright: 1,
      sat: 1,
      load: 0,
      flow: 0,
      react: 0.45,
    ),
    AIVoiceAgentState.thinking => const VoiceMotion(
      speed: 1.25,
      bright: 1,
      sat: 1,
      load: 0,
      flow: 1,
      react: 0,
    ),
    AIVoiceAgentState.speaking => const VoiceMotion(
      speed: 1.25,
      bright: 1,
      sat: 1,
      load: 0,
      flow: 0,
      react: 1,
    ),
  };

  /// Time speed multiplier.
  final double speed;

  /// Brightness multiplier.
  final double bright;

  /// Saturation multiplier.
  final double sat;

  /// Connecting pattern weight.
  final double load;

  /// Thinking pattern weight.
  final double flow;

  /// Listening/speaking reactivity weight.
  final double react;
}

/// How closely a visualization tracks a live audio level.
@internal
enum VoiceLevelResponse {
  /// Tracks level closely in both directions (used by glow orb).
  steady(0.35, 0.35),

  /// VU-meter style smoothing (used by wave line).
  smooth(0.16, 0.05);

  const VoiceLevelResponse(this.rise, this.fall);

  /// Easing rate toward louder audio.
  final double rise;

  /// Easing rate toward quieter audio.
  final double fall;
}

/// Snapshot of inputs driving [VoiceVisualizationDriver].
@internal
@immutable
final class VoiceInput {
  /// Creates a [VoiceInput].
  const VoiceInput({
    required this.state,
    required this.colors,
    required this.expressivity,
    required this.audioLevel,
    required this.reduceMotion,
  });

  /// Current voice agent state.
  final AIVoiceAgentState state;

  /// One to five colors as `(h, s, v)` where `h` is in `[0, 1)`.
  final List<(double, double, double)> colors;

  /// Expressivity in `[0, 2]`.
  final double expressivity;

  /// Live audio level in `[0, 1]`, or `null` for synthetic speech motion.
  final double? audioLevel;

  /// Whether reduced motion is active.
  final bool reduceMotion;
}

/// Converts [color] to `(h, s, v)` with hue normalized to `[0, 1)`.
@internal
(double, double, double) voiceHsv(Color color) {
  final hsv = HSVColor.fromColor(color);
  return (hsv.hue / 360 % 1, hsv.saturation, hsv.value);
}

/// Clamps [expressivity] to `[0, 2]`, falling back to `1` when non-finite.
@internal
double voiceExpressivity(double expressivity) =>
    expressivity.isFinite ? expressivity.clamp(0, 2).toDouble() : 1;

/// Clamps [level] to `[0, 1]`, or returns `null` when null or non-finite.
@internal
double? voiceAudioLevel(double? level) =>
    level != null && level.isFinite ? level.clamp(0, 1).toDouble() : null;

/// Resolves the shader asset key for [shader] across app packages and package-local tests.
@internal
String voiceShaderAssetKey(String shader, Iterable<String> assets) {
  final packaged = 'packages/stream_agents_voice/shaders/$shader.frag';
  final local = 'shaders/$shader.frag';
  return !assets.contains(packaged) && assets.contains(local) ? local : packaged;
}

/// Eases voice shader state frame by frame and applies uniforms to a [FragmentShader].
@internal
final class VoiceVisualizationDriver {
  /// Starts settled on [input].
  VoiceVisualizationDriver(this._input, {this.levelResponse = VoiceLevelResponse.steady}) {
    final motion = VoiceMotion.of(_input.state);
    final scales = _scales(_input.expressivity);
    _speed = motion.speed * scales.speed;
    _bright = motion.bright;
    _sat = motion.sat;
    _load = motion.load * scales.amplitude;
    _flow = motion.flow * scales.amplitude;
    _react = motion.react * scales.amplitude;
    _expressivity = _input.expressivity;
    _colors = _slots(_input.colors);
    _count = _input.colors.length.toDouble();
  }

  /// Audio level smoothing curve.
  final VoiceLevelResponse levelResponse;

  VoiceInput _input;

  /// Current target inputs.
  VoiceInput get input => _input;

  set input(VoiceInput value) {
    _input = value;
    if (value.reduceMotion) _isHovering = false;
  }

  late double _speed;
  late double _bright;
  late double _sat;
  late double _load;
  late double _flow;
  late double _react;
  late double _expressivity;
  late List<(double, double, double)> _colors;
  late double _count;
  double _time = 0;
  double _flowSpin = 0;
  double _orbSpin = 0;
  Offset _tapPoint = Offset.zero;
  double _tapAge = 100;
  Offset _hoverPoint = Offset.zero;
  bool _isHovering = false;
  double _hoverAmount = 0;
  double _micLevel = 0;
  double _voiceAmount = 0;
  double _bounceAge = double.infinity;

  /// Current integrated shader clock.
  double get time => _time;

  /// Triggers a tap ripple and scale bounce at normalized [point].
  void tap(Offset point) {
    if (_input.reduceMotion) return;
    _tapPoint = point;
    _tapAge = 0;
    _bounceAge = 0;
  }

  /// Updates pointer hover ripple position, or clears it when `null`.
  void hover(Offset? point) {
    if (point == null || _input.reduceMotion) {
      _isHovering = false;
      return;
    }
    _hoverPoint = point;
    _isHovering = true;
  }

  /// Advances the animation state by [seconds].
  void advance(double seconds) {
    final dt = seconds.clamp(0, 0.05).toDouble();
    final motion = VoiceMotion.of(_input.state);
    final scales = _scales(_input.expressivity);
    final drivers = ease(0.08, dt);
    _speed += (motion.speed * scales.speed - _speed) * drivers;
    _bright += (motion.bright - _bright) * drivers;
    _sat += (motion.sat - _sat) * drivers;
    _load += (motion.load * scales.amplitude - _load) * drivers;
    _flow += (motion.flow * scales.amplitude - _flow) * drivers;
    _react += (motion.react * scales.amplitude - _react) * drivers;
    _expressivity += (_input.expressivity - _expressivity) * drivers;

    final step = dt * (_input.reduceMotion ? 0.07 : 1) * _speed;
    _time += step;
    _flowSpin += step * _flow;
    _orbSpin += step * (1 + 0.5 * _flow + 0.1 * _react);

    _tapAge += dt;
    _bounceAge += dt;

    final gentle = ease(0.12, dt);
    _hoverAmount += ((_isHovering ? 1 : 0) - _hoverAmount) * gentle;
    _voiceAmount += ((_input.audioLevel == null ? 0 : 1) - _voiceAmount) * ease(0.1, dt);
    final level = _input.audioLevel ?? 0;
    final response = level > _micLevel ? levelResponse.rise : levelResponse.fall;
    _micLevel += (level - _micLevel) * ease(response, dt);

    final targets = _slots(_input.colors);
    for (var i = 0; i < _colors.length; i++) {
      _colors[i] = easeHsv(_colors[i], targets[i], gentle);
    }
    _count += (_input.colors.length - _count) * gentle;
  }

  /// Writes all uniform values to [shader] in the exact order declared in `voice_common.glsl`.
  void apply(FragmentShader shader, Size size, {required bool dark, required double pixelRatio}) {
    var i = 0;
    void put(double value) => shader.setFloat(i++, value);
    put(size.width);
    put(size.height);
    for (final (h, s, v) in _colors) {
      put(h);
      put(s);
      put(v);
    }
    put(_tapPoint.dx);
    put(_tapPoint.dy);
    put(_hoverPoint.dx);
    put(_hoverPoint.dy);
    put(_time);
    put(_count);
    put(_bright);
    put(_sat);
    put(_load);
    put(_flow);
    put(_flowSpin);
    put(_orbSpin);
    put(_react + (math.max(_react, _micLevel) - _react) * _voiceAmount);
    put(_expressivity);
    put(dark ? 1 : 0);
    put(_tapAge);
    put(_hoverAmount);
    put(_micLevel);
    put(_voiceAmount);
    put(bounceScale(_bounceAge));
    put(pixelRatio);
  }

  static ({double amplitude, double speed}) _scales(double expressivity) =>
      (amplitude: 0.15 + 0.85 * expressivity, speed: 0.6 + 0.4 * expressivity);

  /// Frame-rate independent exponential ease normalized to 60 Hz.
  static double ease(double perFrame, double dt) => 1 - math.pow(1 - perFrame, dt * 60).toDouble();

  /// Shortest-arc HSV color interpolation.
  static (double, double, double) easeHsv(
    (double, double, double) color,
    (double, double, double) target,
    double t,
  ) {
    final (h, s, v) = color;
    final (th, ts, tv) = target;
    final hueStep = (((th - h + 1.5) % 1) - 0.5) * t;
    return ((h + hueStep + 1) % 1, s + (ts - s) * t, v + (tv - v) * t);
  }

  static List<(double, double, double)> _slots(List<(double, double, double)> colors) {
    final first = colors.isEmpty ? (0.0, 0.0, 0.0) : colors.first;
    return [
      for (var i = 0; i < kVoiceMaxColors; i++)
        if (i < colors.length) colors[i] else first,
    ];
  }

  /// Duration of tap bounce animation in seconds.
  static const bounceDuration = 0.34;

  /// Tap bounce scale factor at [age] seconds.
  static double bounceScale(double age) {
    if (age >= bounceDuration) return 1;
    final progress = Curves.easeOut.transform(math.max(age, 0) / bounceDuration);
    const keyframes = [(0.0, 1.0), (0.3, 0.93), (0.62, 1.03), (1.0, 1.0)];
    for (var k = 1; k < keyframes.length; k++) {
      final (endOffset, endScale) = keyframes[k];
      if (progress <= endOffset) {
        final (startOffset, startScale) = keyframes[k - 1];
        return startScale +
            (endScale - startScale) * (progress - startOffset) / (endOffset - startOffset);
      }
    }
    return 1;
  }
}
