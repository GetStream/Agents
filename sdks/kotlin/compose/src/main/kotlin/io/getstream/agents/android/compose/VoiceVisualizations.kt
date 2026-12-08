@file:Suppress("MagicNumber")

package io.getstream.agents.android.compose

import android.graphics.RuntimeShader
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.compose.foundation.Canvas
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.ShaderBrush
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.lerp
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin

/** Internal visual animation bucket mapped from [CallConnectionState]. */
@Immutable
private enum class VoiceVisualState {
    Idle,
    Connecting,
    Listening,
    Thinking,
    Speaking,
}

private fun CallConnectionState.toVisualState(): VoiceVisualState = when (this) {
    CallConnectionState.Idle, CallConnectionState.Ready, CallConnectionState.Failed -> VoiceVisualState.Idle
    CallConnectionState.Connecting -> VoiceVisualState.Connecting
    CallConnectionState.Listening -> VoiceVisualState.Listening
    CallConnectionState.Thinking, is CallConnectionState.Working -> VoiceVisualState.Thinking
    CallConnectionState.Speaking -> VoiceVisualState.Speaking
}

/** Default color palettes and tuning constants for [VoiceGlow] and [VoiceWave]. */
public object VoiceVisualizationDefaults {
    private val DefaultColors: List<Color> = listOf(
        Color(0xFF005FFF),
        Color(0xFF339CFF),
        Color(0xFF6366F1),
    )

    /** Rich Stream-blue, cyan, and indigo default palette for voice visualizations. */
    @Composable
    public fun colors(): List<Color> = DefaultColors
}

/**
 * Audio-reactive glowing orb visualization driven by a native AGSL [RuntimeShader] on Android 13+
 * (API 33+) with a smooth multi-layered radial-gradient Canvas fallback on API 24–32 and devices
 * without AGSL support.
 *
 * Frame updates are read exclusively inside the draw phase so rendering runs at display refresh
 * rate with zero Compose recompositions per frame.
 */
@Composable
public fun VoiceGlow(
    phase: CallConnectionState,
    audioLevel: () -> Float?,
    modifier: Modifier = Modifier,
    colors: List<Color> = VoiceVisualizationDefaults.colors(),
) {
    val motion = rememberVoiceMotionState(
        state = phase.toVisualState(),
        audioLevel = audioLevel,
        colors = colors,
    )

    val shaderHolder = remember {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            createGlowShaderHolder()
        } else {
            null
        }
    }

    Canvas(modifier = modifier) {
        val time = motion.phaseTime
        if (size.width <= 0f || size.height <= 0f) return@Canvas

        if (shaderHolder != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            drawGlowShader(
                holder = shaderHolder,
                time = time,
                level = motion.level,
                energy = motion.energy,
                swirl = motion.swirl,
                ripple = motion.ripple,
                color0 = motion.color0,
                color1 = motion.color1,
                color2 = motion.color2,
            )
        } else {
            drawGlowCanvasFallback(
                time = time,
                level = motion.level,
                envelope = motion.envelope,
                energy = motion.energy,
                swirl = motion.swirl,
                ripple = motion.ripple,
                color0 = motion.color0,
                color1 = motion.color1,
                color2 = motion.color2,
            )
        }
    }
}

/**
 * Audio-reactive flowing wave and multi-bar visualization.
 *
 * Animates gently during [CallConnectionState.Idle], [CallConnectionState.Connecting], and
 * [CallConnectionState.Thinking], and responds dynamically to [audioLevel] during
 * [CallConnectionState.Listening] and [CallConnectionState.Speaking] with zero per-frame recompositions.
 */
@Composable
public fun VoiceWave(
    phase: CallConnectionState,
    audioLevel: () -> Float?,
    modifier: Modifier = Modifier,
    colors: List<Color> = VoiceVisualizationDefaults.colors(),
) {
    val motion = rememberVoiceMotionState(
        state = phase.toVisualState(),
        audioLevel = audioLevel,
        colors = colors,
    )
    val ribbonPathA = remember { Path() }
    val ribbonPathB = remember { Path() }
    val barHeights = remember { FloatArray(WAVE_BAR_COUNT) { 0.1f } }

    Canvas(modifier = modifier) {
        val time = motion.phaseTime
        if (size.width <= 0f || size.height <= 0f) return@Canvas

        drawVoiceWave(
            time = time,
            dt = motion.lastDt,
            state = motion.visualState,
            level = motion.level,
            envelope = motion.envelope,
            energy = motion.energy,
            color0 = motion.color0,
            color1 = motion.color1,
            color2 = motion.color2,
            ribbonPathA = ribbonPathA,
            ribbonPathB = ribbonPathB,
            barHeights = barHeights,
        )
    }
}

private data class ResolvedPalette(
    val color0: Color,
    val color1: Color,
    val color2: Color,
)

private fun resolvePalette(colors: List<Color>): ResolvedPalette {
    if (colors.isEmpty()) {
        return ResolvedPalette(
            color0 = Color(0xFF005FFF),
            color1 = Color(0xFF339CFF),
            color2 = Color(0xFF6366F1),
        )
    }
    val c0 = colors[0].convert(ColorSpaces.Srgb)
    if (colors.size == 1) {
        val lighter = lerp(c0, Color.White, 0.34f)
        val deeper = Color(
            red = (c0.red * 0.72f + 0.08f).coerceIn(0f, 1f),
            green = (c0.green * 0.62f + 0.04f).coerceIn(0f, 1f),
            blue = (c0.blue * 0.85f + 0.14f).coerceIn(0f, 1f),
            alpha = 1f,
        )
        return ResolvedPalette(color0 = c0, color1 = lighter, color2 = deeper)
    }
    val c1 = colors[1].convert(ColorSpaces.Srgb)
    val c2 = if (colors.size >= 3) {
        colors[2].convert(ColorSpaces.Srgb)
    } else {
        lerp(c0, c1, 0.5f)
    }
    return ResolvedPalette(color0 = c0, color1 = c1, color2 = c2)
}

private data class StateMotionTarget(
    val speed: Float,
    val energy: Float,
    val swirl: Float,
    val ripple: Float,
    val audioGain: Float,
)

private fun VoiceVisualState.motionTarget(): StateMotionTarget = when (this) {
    VoiceVisualState.Idle -> StateMotionTarget(
        speed = 0.48f,
        energy = 0.22f,
        swirl = 0.28f,
        ripple = 0.0f,
        audioGain = 0.15f,
    )
    VoiceVisualState.Connecting -> StateMotionTarget(
        speed = 1.05f,
        energy = 0.42f,
        swirl = 0.85f,
        ripple = 0.42f,
        audioGain = 0.15f,
    )
    VoiceVisualState.Listening -> StateMotionTarget(
        speed = 0.95f,
        energy = 0.54f,
        swirl = 0.55f,
        ripple = 0.78f,
        audioGain = 1.0f,
    )
    VoiceVisualState.Thinking -> StateMotionTarget(
        speed = 1.55f,
        energy = 0.62f,
        swirl = 1.38f,
        ripple = 0.45f,
        audioGain = 0.20f,
    )
    VoiceVisualState.Speaking -> StateMotionTarget(
        speed = 1.35f,
        energy = 0.76f,
        swirl = 0.96f,
        ripple = 0.65f,
        audioGain = 1.15f,
    )
}

@Stable
private class VoiceMotionState(
    initialState: VoiceVisualState,
    initialPalette: ResolvedPalette,
) {
    /** Single snapshot state updated per frame; read only inside DrawScope to avoid recomposition. */
    var phaseTime: Float by mutableFloatStateOf(0f)

    var visualState: VoiceVisualState = initialState
    var lastDt: Float = 1f / 60f
    var level: Float = 0f
    var envelope: Float = 0f
    var energy: Float = initialState.motionTarget().energy
    var swirl: Float = initialState.motionTarget().swirl
    var ripple: Float = initialState.motionTarget().ripple
    var color0: Color = initialPalette.color0
    var color1: Color = initialPalette.color1
    var color2: Color = initialPalette.color2
}

@Composable
private fun rememberVoiceMotionState(
    state: VoiceVisualState,
    audioLevel: () -> Float?,
    colors: List<Color>,
): VoiceMotionState {
    val animationsEnabled = rememberAnimationsEnabled()
    val currentState by rememberUpdatedState(state)
    val currentAudioLevel by rememberUpdatedState(audioLevel)
    val currentColors by rememberUpdatedState(colors)

    val motion = remember {
        VoiceMotionState(
            initialState = state,
            initialPalette = resolvePalette(colors),
        )
    }

    if (!animationsEnabled) {
        LaunchedEffect(state, colors) {
            val target = state.motionTarget()
            val palette = resolvePalette(colors)
            motion.visualState = state
            motion.level = 0f
            motion.envelope = 0f
            motion.energy = target.energy
            motion.swirl = target.swirl
            motion.ripple = 0f
            motion.color0 = palette.color0
            motion.color1 = palette.color1
            motion.color2 = palette.color2
            motion.phaseTime = 0f
        }
        return motion
    }

    LaunchedEffect(Unit) {
        var lastFrameNanos = 0L
        var accumulatedTime = 0f
        while (true) {
            withFrameNanos { frameNanos ->
                val dt = if (lastFrameNanos == 0L) {
                    1f / 60f
                } else {
                    ((frameNanos - lastFrameNanos) / 1_000_000_000f).coerceIn(0f, 0.05f)
                }
                lastFrameNanos = frameNanos

                motion.lastDt = dt
                val activeState = currentState
                val target = activeState.motionTarget()
                val rawLevel = (currentAudioLevel() ?: 0f).coerceIn(0f, 1f)
                val scaledLevel = (rawLevel * target.audioGain).coerceIn(0f, 1f)

                val levelRate = if (scaledLevel > motion.level) 22f else 7.5f
                val levelAlpha = 1f - exp(-dt * levelRate)
                motion.level += (scaledLevel - motion.level) * levelAlpha

                val envAlpha = 1f - exp(-dt * 4.5f)
                motion.envelope += (motion.level - motion.envelope) * envAlpha

                val paramAlpha = 1f - exp(-dt * 5.0f)
                motion.energy += (target.energy - motion.energy) * paramAlpha
                motion.swirl += (target.swirl - motion.swirl) * paramAlpha
                motion.ripple += (target.ripple - motion.ripple) * paramAlpha
                motion.visualState = activeState

                val targetPalette = resolvePalette(currentColors)
                val colorAlpha = 1f - exp(-dt * 6.5f)
                motion.color0 = lerp(motion.color0, targetPalette.color0, colorAlpha)
                motion.color1 = lerp(motion.color1, targetPalette.color1, colorAlpha)
                motion.color2 = lerp(motion.color2, targetPalette.color2, colorAlpha)

                val speedBoost = 1f + motion.level * 0.75f
                accumulatedTime = (accumulatedTime + dt * target.speed * speedBoost) % 3600f
                motion.phaseTime = accumulatedTime
            }
        }
    }

    return motion
}

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private class GlowShaderHolder(
    val shader: RuntimeShader,
    val brush: ShaderBrush,
)

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private fun createGlowShaderHolder(): GlowShaderHolder? = runCatching {
    val shader = RuntimeShader(VOICE_GLOW_AGSL)
    GlowShaderHolder(shader = shader, brush = ShaderBrush(shader))
}.getOrNull()

@RequiresApi(Build.VERSION_CODES.TIRAMISU)
private fun DrawScope.drawGlowShader(
    holder: GlowShaderHolder,
    time: Float,
    level: Float,
    energy: Float,
    swirl: Float,
    ripple: Float,
    color0: Color,
    color1: Color,
    color2: Color,
) {
    val shader = holder.shader
    shader.setFloatUniform("uResolution", size.width, size.height)
    shader.setFloatUniform("uTime", time)
    shader.setFloatUniform("uLevel", level)
    shader.setFloatUniform("uEnergy", energy)
    shader.setFloatUniform("uSwirl", swirl)
    shader.setFloatUniform("uRipple", ripple)
    shader.setFloatUniform("uColor0", color0.red, color0.green, color0.blue)
    shader.setFloatUniform("uColor1", color1.red, color1.green, color1.blue)
    shader.setFloatUniform("uColor2", color2.red, color2.green, color2.blue)
    drawRect(brush = holder.brush)
}

private fun DrawScope.drawGlowCanvasFallback(
    time: Float,
    level: Float,
    envelope: Float,
    energy: Float,
    swirl: Float,
    ripple: Float,
    color0: Color,
    color1: Color,
    color2: Color,
) {
    val minDim = min(size.width, size.height)
    val center = Offset(size.width * 0.5f, size.height * 0.5f)
    val breath = sin(time * 1.4f) * 0.022f * (0.6f + energy)
    val baseRadius = minDim * (0.26f + envelope * 0.075f + energy * 0.025f + breath)

    // Outer atmospheric bloom fading cleanly before the canvas edge
    val bloomRadius = (minDim * (0.42f + envelope * 0.06f)).coerceAtMost(minDim * 0.495f)
    drawCircle(
        brush = Brush.radialGradient(
            colorStops = arrayOf(
                0.0f to color1.copy(alpha = 0.28f + energy * 0.14f + level * 0.16f),
                0.55f to color0.copy(alpha = 0.14f + level * 0.10f),
                1.0f to Color.Transparent,
            ),
            center = center,
            radius = bloomRadius,
        ),
        radius = bloomRadius,
        center = center,
    )

    // Concentric state/audio ripple ring
    if (ripple > 0.04f) {
        val ringPhase = (time * (0.45f + energy * 0.35f)) % 1f
        val ringRadius = (baseRadius * (1.02f + ringPhase * 0.55f)).coerceAtMost(minDim * 0.47f)
        val ringAlpha = ((1f - ringPhase) * ripple * (0.28f + level * 0.45f)).coerceIn(0f, 0.7f)
        drawCircle(
            color = lerp(color1, color2, ringPhase).copy(alpha = ringAlpha),
            radius = ringRadius,
            center = center,
            style = Stroke(width = minDim * (0.012f + level * 0.01f)),
        )
    }

    // Main luminous body
    drawCircle(
        brush = Brush.radialGradient(
            colorStops = arrayOf(
                0.0f to lerp(color1, Color.White, 0.25f).copy(alpha = 0.92f),
                0.52f to color0.copy(alpha = 0.85f),
                0.84f to color2.copy(alpha = 0.45f),
                1.0f to Color.Transparent,
            ),
            center = center,
            radius = baseRadius * 1.16f,
        ),
        radius = baseRadius * 1.16f,
        center = center,
    )

    // Three orbiting translucent liquid lobes
    val orbitRadius = baseRadius * (0.26f + swirl * 0.08f + level * 0.06f)
    for (i in 0 until 3) {
        val angle = time * (0.85f + swirl * 0.45f + i * 0.17f) + i * (2f * PI.toFloat() / 3f)
        val lobeCenter = Offset(
            x = center.x + cos(angle) * orbitRadius,
            y = center.y + sin(angle * 1.12f) * orbitRadius * 0.88f,
        )
        val lobeRadius = baseRadius * (0.72f + 0.12f * sin(time * 1.6f + i * 2.1f) + level * 0.16f)
        val lobeColor = when (i) {
            0 -> color0
            1 -> color1
            else -> color2
        }
        drawCircle(
            brush = Brush.radialGradient(
                colorStops = arrayOf(
                    0.0f to lobeColor.copy(alpha = 0.55f + level * 0.20f),
                    0.62f to lobeColor.copy(alpha = 0.20f),
                    1.0f to Color.Transparent,
                ),
                center = lobeCenter,
                radius = lobeRadius,
            ),
            radius = lobeRadius,
            center = lobeCenter,
        )
    }

    // Soft iridescent inner highlight core
    val highlightOffset = Offset(
        x = center.x + cos(time * 0.9f) * baseRadius * 0.14f,
        y = center.y - baseRadius * 0.12f + sin(time * 1.1f) * baseRadius * 0.10f,
    )
    val highlightRadius = baseRadius * (0.58f + level * 0.14f)
    drawCircle(
        brush = Brush.radialGradient(
            colorStops = arrayOf(
                0.0f to Color.White.copy(alpha = (0.34f + level * 0.28f).coerceAtMost(0.72f)),
                0.48f to color1.copy(alpha = 0.22f + level * 0.14f),
                1.0f to Color.Transparent,
            ),
            center = highlightOffset,
            radius = highlightRadius,
        ),
        radius = highlightRadius,
        center = highlightOffset,
    )
}

private fun DrawScope.drawVoiceWave(
    time: Float,
    dt: Float,
    state: VoiceVisualState,
    level: Float,
    envelope: Float,
    energy: Float,
    color0: Color,
    color1: Color,
    color2: Color,
    ribbonPathA: Path,
    ribbonPathB: Path,
    barHeights: FloatArray,
) {
    val centerY = size.height * 0.5f
    val centerX = size.width * 0.5f
    val waveWidth = size.width * 0.80f
    val startX = centerX - waveWidth * 0.5f
    val maxBarHeight = min(size.height * 0.58f, waveWidth * 0.68f)

    // Subtle ambient glow behind the waveform
    val glowRadius = min(size.width, size.height) * 0.44f
    drawCircle(
        brush = Brush.radialGradient(
            colorStops = arrayOf(
                0.0f to color1.copy(alpha = 0.16f + energy * 0.08f + envelope * 0.16f),
                0.65f to color0.copy(alpha = 0.06f + envelope * 0.06f),
                1.0f to Color.Transparent,
            ),
            center = Offset(centerX, centerY),
            radius = glowRadius,
        ),
        radius = glowRadius,
        center = Offset(centerX, centerY),
    )

    // Two delicate flowing sine ribbons behind the bars
    val ribbonAmp = maxBarHeight * (0.10f + energy * 0.08f + level * 0.24f)
    drawWaveRibbon(
        path = ribbonPathA,
        startX = startX,
        width = waveWidth,
        centerY = centerY,
        amplitude = ribbonAmp,
        frequency = 2.0f,
        phase = time * 2.4f,
        brush = Brush.horizontalGradient(
            colors = listOf(
                color0.copy(alpha = 0.0f),
                color1.copy(alpha = 0.24f + level * 0.22f),
                color2.copy(alpha = 0.24f + level * 0.22f),
                color0.copy(alpha = 0.0f),
            ),
            startX = startX,
            endX = startX + waveWidth,
        ),
        strokeWidth = max(2f, size.minDimension * 0.010f),
    )
    drawWaveRibbon(
        path = ribbonPathB,
        startX = startX,
        width = waveWidth,
        centerY = centerY,
        amplitude = ribbonAmp * 0.72f,
        frequency = 3.0f,
        phase = -time * 1.9f + 1.2f,
        brush = Brush.horizontalGradient(
            colors = listOf(
                color2.copy(alpha = 0.0f),
                color0.copy(alpha = 0.16f + level * 0.16f),
                color1.copy(alpha = 0.16f + level * 0.16f),
                color2.copy(alpha = 0.0f),
            ),
            startX = startX,
            endX = startX + waveWidth,
        ),
        strokeWidth = max(1.5f, size.minDimension * 0.007f),
    )

    // Symmetrically tapered multi-bar audio-reactive pills
    val barCount = barHeights.size
    val step = waveWidth / barCount
    val barWidth = (step * 0.44f).coerceAtLeast(4f)
    val minBarHeight = barWidth * 1.35f
    val smoothAlpha = 1f - exp(-dt * 14f)
    val barBrush = Brush.horizontalGradient(
        colors = listOf(color0, color1, color2),
        startX = startX,
        endX = startX + waveWidth,
    )

    for (i in 0 until barCount) {
        val norm = (i + 0.5f) / barCount
        val bell = sin(norm * PI.toFloat()).coerceAtLeast(0.15f)
        val idleBreath = 0.5f + 0.5f * sin(time * 2.2f + i * 0.65f)
        val harmonicA = 0.5f + 0.5f * sin(time * 5.2f + i * 1.15f)
        val harmonicB = 0.5f + 0.5f * cos(time * 3.7f - i * 1.75f)
        val combinedHarmonic = harmonicA * 0.62f + harmonicB * 0.38f

        val targetFraction = when (state) {
            VoiceVisualState.Idle -> {
                0.08f + idleBreath * 0.10f * bell
            }
            VoiceVisualState.Connecting -> {
                val sweep = 0.5f + 0.5f * sin(time * 3.6f - i * 0.55f)
                0.12f + sweep * 0.28f * bell
            }
            VoiceVisualState.Thinking -> {
                val swirlWave = 0.5f + 0.5f * sin(time * 4.4f + i * 0.85f)
                val counterWave = 0.5f + 0.5f * cos(time * 2.9f - i * 1.1f)
                0.14f + (swirlWave * 0.6f + counterWave * 0.4f) * 0.36f * bell
            }
            VoiceVisualState.Listening, VoiceVisualState.Speaking -> {
                val ambient = 0.12f + idleBreath * 0.10f
                val reactive = level * (0.45f + combinedHarmonic * 0.55f)
                (ambient + reactive * 0.85f) * (0.28f + 0.72f * bell)
            }
        }.coerceIn(0.06f, 1.0f)

        val smoothed = barHeights[i] + (targetFraction - barHeights[i]) * smoothAlpha
        barHeights[i] = smoothed

        val barHeight = (minBarHeight + (maxBarHeight - minBarHeight) * smoothed)
            .coerceAtMost(maxBarHeight)
        val x = startX + i * step + (step - barWidth) * 0.5f
        val y = centerY - barHeight * 0.5f
        val radius = CornerRadius(barWidth * 0.5f, barWidth * 0.5f)

        drawRoundRect(
            brush = barBrush,
            topLeft = Offset(x, y),
            size = Size(barWidth, barHeight),
            cornerRadius = radius,
        )
    }
}

private fun DrawScope.drawWaveRibbon(
    path: Path,
    startX: Float,
    width: Float,
    centerY: Float,
    amplitude: Float,
    frequency: Float,
    phase: Float,
    brush: Brush,
    strokeWidth: Float,
) {
    val segments = 36
    path.reset()
    for (s in 0..segments) {
        val t = s.toFloat() / segments
        val envelope = sin(t * PI.toFloat())
        val x = startX + t * width
        val y = centerY + sin(t * frequency * 2f * PI.toFloat() + phase) * amplitude * envelope
        if (s == 0) {
            path.moveTo(x, y)
        } else {
            path.lineTo(x, y)
        }
    }
    drawPath(
        path = path,
        brush = brush,
        style = Stroke(width = strokeWidth, cap = StrokeCap.Round),
    )
}

private const val WAVE_BAR_COUNT: Int = 11

private const val VOICE_GLOW_AGSL: String = """
uniform float2 uResolution;
uniform float uTime;
uniform float uLevel;
uniform float uEnergy;
uniform float uSwirl;
uniform float uRipple;
uniform float3 uColor0;
uniform float3 uColor1;
uniform float3 uColor2;

half4 main(float2 fragCoord) {
    float minDim = max(min(uResolution.x, uResolution.y), 1.0);
    float2 uv = (fragCoord - 0.5 * uResolution) / (0.5 * minDim);
    float r = length(uv);
    float angle = atan(uv.y, uv.x + 1e-5);

    float breath = sin(uTime * 1.4) * 0.025 * (0.6 + uEnergy);
    float baseRadius = 0.49 + uLevel * 0.14 + uEnergy * 0.05 + breath;

    float wobble = (
        sin(angle * 3.0 + uTime * (1.2 + uSwirl)) * 0.026 +
        cos(angle * 2.0 - uTime * (0.9 + uSwirl * 0.7)) * 0.022 +
        sin(angle * 5.0 + uTime * 2.1) * 0.011
    ) * (0.45 + uEnergy * 0.6 + uLevel * 1.15);

    float dist = r - (baseRadius + wobble);

    float swirlAngle = uTime * (0.35 + uSwirl * 0.45) + (1.0 - smoothstep(0.0, 0.95, r)) * (0.6 + uSwirl * 0.9);
    float cs = cos(swirlAngle);
    float sn = sin(swirlAngle);
    float2 p = float2(uv.x * cs - uv.y * sn, uv.x * sn + uv.y * cs);

    float2 q = p + float2(
        sin(p.y * 3.2 + uTime * 1.3) * 0.24 + cos(p.x * 2.4 - uTime * 0.9) * 0.16,
        cos(p.x * 3.0 - uTime * 1.1) * 0.24 + sin(p.y * 2.6 + uTime * 1.4) * 0.16
    );

    float f0 = 0.5 + 0.5 * sin(q.x * 2.6 + q.y * 1.8 + uTime * 0.8);
    float f1 = 0.5 + 0.5 * cos(q.y * 2.9 - q.x * 1.7 - uTime * 1.05);
    float f2 = 0.5 + 0.5 * sin((q.x - q.y) * 2.4 + uTime * 1.25);

    float3 col = mix(uColor0, uColor1, smoothstep(0.15, 0.85, f0));
    col = mix(col, uColor2, smoothstep(0.25, 0.88, f1) * 0.72);

    float core = exp(-r * r * (3.6 - uLevel * 1.3));
    float causticBase = clamp(f2 * 0.65 + (1.0 - f0) * 0.35, 0.0, 1.0);
    float caustic = causticBase * causticBase * causticBase;
    float3 highlight = mix(uColor1, float3(1.0, 1.0, 1.0), 0.62);
    col += highlight * (core * (0.28 + uLevel * 0.35) + caustic * (0.18 + uEnergy * 0.14));

    float rippleWave = sin(r * 14.0 - uTime * (3.2 + uEnergy * 2.5));
    float rd = (r - (baseRadius + 0.07)) / 0.14;
    float rippleBand = exp(-(rd * rd));
    float rippleGlow = max(0.0, rippleWave) * rippleBand * uRipple * (0.22 + uLevel * 0.55);

    float bodyAlpha = 1.0 - smoothstep(-0.08, 0.16, dist);
    float haloAlpha = exp(-max(dist, 0.0) * (4.6 - uLevel * 1.4)) * (0.38 + uEnergy * 0.20 + uLevel * 0.28);
    float edgeFade = 1.0 - smoothstep(0.76, 0.99, r);
    float alpha = clamp((bodyAlpha * 0.92 + haloAlpha * 0.65 + rippleGlow) * edgeFade, 0.0, 1.0);

    col += mix(uColor1, uColor2, 0.5) * rippleGlow * 0.6;
    col = clamp(col, 0.0, 1.0);

    return half4(half3(col * alpha), half(alpha));
}
"""
