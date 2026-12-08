@file:Suppress("MagicNumber")

package io.getstream.agents.android.defaultui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DarkMode
import androidx.compose.material.icons.outlined.LightMode
import androidx.compose.material.icons.rounded.CallEnd
import androidx.compose.material.icons.rounded.Mic
import androidx.compose.material.icons.rounded.MicOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedIconButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.agents.android.voice.AgentVoiceScreen
import io.getstream.agents.android.voice.CallConnectionState
import io.getstream.agents.android.voice.LocalVoiceComponentFactory
import io.getstream.agents.android.voice.VoiceCaption
import io.getstream.agents.android.voice.VoiceCaptionsParams
import io.getstream.agents.android.voice.VoiceComponentFactory
import io.getstream.agents.android.voice.VoiceControlsParams
import io.getstream.agents.android.voice.VoiceIndicatorParams
import io.getstream.agents.android.voice.VoiceState
import io.getstream.agents.android.voice.VoiceTopBarParams
import kotlin.math.PI
import kotlin.math.sin

/**
 * Barebone voice screen built directly on top of [AgentVoiceScreen] and [VoiceState].
 *
 * Mirrors the LIX voice screen flow (status subtitle, audio-reactive center visual, live
 * transcript, and three-button call controls) using plain Material 3 surfaces and minimal
 * monochrome Canvas graphics with no shaders or custom brand styling.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun BareboneVoiceScreen(
    voiceState: VoiceState,
    darkTheme: Boolean,
    onToggleTheme: () -> Unit,
    onBackToChat: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val phase by voiceState.phase.collectAsStateWithLifecycle()
    val isMuted by voiceState.isMuted.collectAsStateWithLifecycle()

    val leaveVoice: () -> Unit = {
        voiceState.hangUp()
        onBackToChat()
    }

    BackHandler(onBack = leaveVoice)

    val componentFactory = remember(phase, isMuted, darkTheme, voiceState, onToggleTheme, onBackToChat) {
        object : VoiceComponentFactory {
            @OptIn(ExperimentalMaterial3Api::class)
            @Composable
            override fun TopBar(params: VoiceTopBarParams) {
                TopAppBar(
                    title = {
                        Column {
                            Text("Voice")
                            Text(
                                text = voiceSubtitle(phase = phase, isMuted = isMuted),
                                style = MaterialTheme.typography.bodySmall,
                                color = if (isMuted) {
                                    MaterialTheme.colorScheme.error
                                } else {
                                    MaterialTheme.colorScheme.onSurfaceVariant
                                },
                            )
                        }
                    },
                    actions = {
                        IconButton(onClick = onToggleTheme) {
                            Icon(
                                imageVector = if (darkTheme) Icons.Outlined.LightMode else Icons.Outlined.DarkMode,
                                contentDescription = "Toggle theme",
                            )
                        }
                        IconButton(onClick = leaveVoice) {
                            Icon(Icons.Outlined.Close, contentDescription = "Back to chat")
                        }
                    },
                )
            }

            @Composable
            override fun Indicator(params: VoiceIndicatorParams) {
                val indicatorPhase = params.phase
                val audioLevel = params.audioLevel
                BareboneVoiceIndicator(
                    phase = indicatorPhase,
                    isMuted = isMuted,
                    audioLevel = audioLevel,
                )
            }

            @Composable
            override fun Captions(params: VoiceCaptionsParams) {
                val caption = params.caption
                BareboneVoiceTranscript(
                    caption = caption,
                    phase = phase,
                    isMuted = isMuted,
                )
            }

            @Composable
            override fun Controls(params: VoiceControlsParams) {
                val state = params.state
                val onStart = params.onStart
                BareboneVoiceControls(
                    state = state,
                    onStart = onStart,
                    onOpenChat = leaveVoice,
                    onHangUp = leaveVoice,
                )
            }
        }
    }

    CompositionLocalProvider(LocalVoiceComponentFactory provides componentFactory) {
        AgentVoiceScreen(
            state = voiceState,
            modifier = modifier,
            autoStart = true,
        )
    }
}

/**
 * Minimalist flat monochrome voice indicator: an outer wireframe ring and 5 equalizer bars
 * driven directly by [CallConnectionState] and 10 ms [audioLevel] updates in draw phase.
 */
@Composable
private fun BareboneVoiceIndicator(
    phase: CallConnectionState,
    isMuted: Boolean,
    audioLevel: () -> Float?,
    modifier: Modifier = Modifier,
) {
    val transition = rememberInfiniteTransition(label = "barebone-voice-pulse")
    val pulse by transition.animateFloat(
        initialValue = 0f,
        targetValue = (2.0 * PI).toFloat(),
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 1600, easing = LinearEasing),
            repeatMode = RepeatMode.Restart,
        ),
        label = "pulse-angle",
    )

    val ringColor = when {
        isMuted -> MaterialTheme.colorScheme.error
        phase == CallConnectionState.Failed -> MaterialTheme.colorScheme.error
        phase == CallConnectionState.Speaking -> MaterialTheme.colorScheme.primary
        phase == CallConnectionState.Listening -> MaterialTheme.colorScheme.onSurface
        else -> MaterialTheme.colorScheme.outline
    }
    val trackColor = MaterialTheme.colorScheme.outlineVariant
    val barColor = if (isMuted) {
        MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
    } else {
        ringColor
    }

    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Canvas(modifier = Modifier.size(180.dp)) {
            val level = if (isMuted) 0f else (audioLevel() ?: 0f).coerceIn(0f, 1f)
            val center = Offset(size.width / 2f, size.height / 2f)
            val baseRadius = size.minDimension * 0.34f
            val idleWave = ((sin(pulse) + 1f) * 0.5f)
            val outerRadius = when (phase) {
                CallConnectionState.Speaking,
                CallConnectionState.Listening -> baseRadius + (10.dp.toPx() + 26.dp.toPx() * level)
                CallConnectionState.Connecting,
                CallConnectionState.Thinking,
                is CallConnectionState.Working -> baseRadius + 14.dp.toPx() * idleWave
                else -> baseRadius + 4.dp.toPx()
            }

            // Outer reactive wireframe ring
            drawCircle(
                color = ringColor.copy(alpha = if (level > 0.02f) 0.45f else 0.25f),
                radius = outerRadius,
                center = center,
                style = Stroke(width = 1.5.dp.toPx()),
            )

            // Inner static wireframe circle
            drawCircle(
                color = trackColor,
                radius = baseRadius,
                center = center,
                style = Stroke(width = 1.5.dp.toPx()),
            )

            // 5 flat minimalist audio level bars centered inside the ring
            val barCount = 5
            val barWidth = 5.dp.toPx()
            val barGap = 7.dp.toPx()
            val totalWidth = barCount * barWidth + (barCount - 1) * barGap
            val startX = center.x - totalWidth / 2f
            val minBarHeight = 8.dp.toPx()
            val maxBarHeight = 46.dp.toPx()
            val corner = CornerRadius(barWidth / 2f, barWidth / 2f)

            for (i in 0 until barCount) {
                val weight = 1f - kotlin.math.abs(i - 2) * 0.22f
                val animatedFraction = when {
                    isMuted -> 0.05f
                    phase == CallConnectionState.Speaking || phase == CallConnectionState.Listening -> {
                        val ripple = 0.2f * ((sin(pulse * 2f + i * 0.9f) + 1f) * 0.5f)
                        (level * weight + ripple * (0.3f + level)).coerceIn(0.08f, 1f)
                    }
                    phase == CallConnectionState.Connecting ||
                        phase == CallConnectionState.Thinking ||
                        phase is CallConnectionState.Working -> {
                        (0.18f + 0.32f * ((sin(pulse + i * 0.8f) + 1f) * 0.5f)) * weight
                    }
                    else -> 0.1f * weight
                }
                val height = minBarHeight + (maxBarHeight - minBarHeight) * animatedFraction
                val x = startX + i * (barWidth + barGap)
                val y = center.y - height / 2f
                drawRoundRect(
                    color = barColor,
                    topLeft = Offset(x, y),
                    size = Size(barWidth, height),
                    cornerRadius = corner,
                )
            }
        }

        Spacer(Modifier.height(12.dp))
        Text(
            text = phase.statusLabel().ifEmpty { "Ready" },
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun BareboneVoiceTranscript(
    caption: VoiceCaption?,
    phase: CallConnectionState,
    isMuted: Boolean,
    modifier: Modifier = Modifier,
) {
    val text = caption?.text ?: when {
        phase == CallConnectionState.Connecting -> "Joining voice session..."
        isMuted -> "Microphone is muted"
        phase == CallConnectionState.Ready || phase == CallConnectionState.Listening ->
            "Go ahead and speak - I'm listening"
        phase == CallConnectionState.Thinking || phase is CallConnectionState.Working ->
            "Thinking..."
        phase == CallConnectionState.Failed ->
            "Couldn't connect - tap the mic to try again"
        else ->
            "Tap the mic below to start talking"
    }

    Text(
        text = text,
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 24.dp, vertical = 16.dp),
        style = MaterialTheme.typography.bodyLarge,
        color = if (caption?.text != null) {
            MaterialTheme.colorScheme.onSurface
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant
        },
        textAlign = TextAlign.Center,
        maxLines = 4,
    )
}

/** Three-button barebone Material 3 footer mirroring LIX: Chat | Mic / Mute | Hang up. */
@Composable
private fun BareboneVoiceControls(
    state: VoiceState,
    onStart: () -> Unit,
    onOpenChat: () -> Unit,
    onHangUp: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val phase by state.phase.collectAsStateWithLifecycle()
    val isActive by state.isActive.collectAsStateWithLifecycle()
    val isMuted by state.isMuted.collectAsStateWithLifecycle()
    val isCallJoined by state.isCallJoined.collectAsStateWithLifecycle()
    val isConnecting = phase == CallConnectionState.Connecting

    Row(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(horizontal = 32.dp, vertical = 20.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OutlinedIconButton(
            onClick = onOpenChat,
            modifier = Modifier.size(48.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.ChatBubbleOutline,
                contentDescription = "Back to chat",
            )
        }

        val micContainerColor: Color
        val micContentColor: Color
        when {
            isMuted -> {
                micContainerColor = MaterialTheme.colorScheme.errorContainer
                micContentColor = MaterialTheme.colorScheme.onErrorContainer
            }
            isActive -> {
                micContainerColor = MaterialTheme.colorScheme.primary
                micContentColor = MaterialTheme.colorScheme.onPrimary
            }
            else -> {
                micContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh
                micContentColor = MaterialTheme.colorScheme.onSurface
            }
        }

        Surface(
            onClick = {
                when {
                    isConnecting -> Unit
                    isActive -> if (isCallJoined) state.toggleMute()
                    else -> onStart()
                }
            },
            modifier = Modifier.size(64.dp),
            shape = CircleShape,
            color = micContainerColor,
            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        ) {
            Box(contentAlignment = Alignment.Center) {
                if (isConnecting) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(22.dp),
                        color = micContentColor,
                        strokeWidth = 2.dp,
                    )
                } else {
                    Icon(
                        imageVector = if (isMuted) Icons.Rounded.MicOff else Icons.Rounded.Mic,
                        contentDescription = when {
                            !isActive -> "Start voice"
                            isMuted -> "Unmute"
                            else -> "Mute"
                        },
                        tint = micContentColor,
                        modifier = Modifier.size(26.dp),
                    )
                }
            }
        }

        OutlinedIconButton(
            onClick = onHangUp,
            modifier = Modifier.size(48.dp),
        ) {
            Icon(
                imageVector = Icons.Rounded.CallEnd,
                contentDescription = "Hang up",
                tint = MaterialTheme.colorScheme.error,
            )
        }
    }
}

@Composable
private fun voiceSubtitle(phase: CallConnectionState, isMuted: Boolean): String = when {
    isMuted -> "Microphone muted"
    phase == CallConnectionState.Connecting -> "Connecting..."
    phase == CallConnectionState.Listening -> "Listening..."
    phase == CallConnectionState.Thinking -> "Thinking..."
    phase is CallConnectionState.Working -> phase.statusLabel()
    phase == CallConnectionState.Speaking -> "Speaking..."
    phase == CallConnectionState.Ready -> "Connected"
    phase == CallConnectionState.Failed -> "Disconnected"
    else -> "Tap mic to start"
}
