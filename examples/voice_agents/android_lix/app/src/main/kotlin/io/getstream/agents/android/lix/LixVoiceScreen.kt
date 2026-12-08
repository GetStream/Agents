@file:Suppress("MagicNumber")

package io.getstream.agents.android.lix

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Mic
import androidx.compose.material.icons.rounded.MicOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.agents.android.voice.AgentVoiceScreen
import io.getstream.agents.android.voice.CallConnectionState
import io.getstream.agents.android.voice.LocalVoiceComponentFactory
import io.getstream.agents.android.voice.VoiceCaption
import io.getstream.agents.android.voice.VoiceCaptionsParams
import io.getstream.agents.android.voice.VoiceComponentFactory
import io.getstream.agents.android.voice.VoiceControlsParams
import io.getstream.agents.android.voice.VoiceIndicator
import io.getstream.agents.android.voice.VoiceIndicatorParams
import io.getstream.agents.android.voice.VoiceState
import io.getstream.agents.android.voice.VoiceTopBarParams
import io.getstream.agents.android.voice.VoiceVisual

/**
 * Implements Screen 2 ("Speaking to LIX") directly on top of [AgentVoiceScreen]:
 * - Auto-requests `RECORD_AUDIO` permission and joins the voice call on entry
 * - Uses Stream's real audio-reactive `AIVoiceGlow` tinted with LIX's purple-magenta-pink palette
 * - Overrides `VoiceComponentFactory.Captions` with LIX's large centered gradient-fading live transcript
 * - Overrides `VoiceComponentFactory.Controls` with LIX's 3-button voice bar (Camera | Halo Black Mic | Close X)
 * - Keeps 10ms WebRTC audio metering and rotation survival for free!
 */
@Composable
fun LixVoiceScreen(
    voiceState: VoiceState,
    onSwitchToChat: () -> Unit,
    onMenuClick: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val phase by voiceState.phase.collectAsStateWithLifecycle()
    val isMuted by voiceState.isMuted.collectAsStateWithLifecycle()

    val leaveAndReturnToChat: () -> Unit = {
        voiceState.hangUp()
        onSwitchToChat()
    }

    BackHandler(onBack = leaveAndReturnToChat)

    val componentFactory = remember(phase, isMuted, voiceState, onMenuClick, onSwitchToChat) {
        object : VoiceComponentFactory {
            @Composable
            override fun TopBar(params: VoiceTopBarParams) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    LixTopBar(
                        title = "Speaking to LIX",
                        trailingIcon = Icons.Outlined.Description,
                        trailingContentDescription = "View transcript",
                        onMenuClick = {
                            voiceState.hangUp()
                            onMenuClick()
                        },
                        onTrailingClick = leaveAndReturnToChat,
                    )
                    Text(
                        text = lixVoiceSubtitle(phase = phase, isMuted = isMuted),
                        style = MaterialTheme.typography.bodySmall,
                        color = if (isMuted) LixColors.Magenta else LixColors.Muted,
                    )
                }
            }

            @Composable
            override fun Indicator(params: VoiceIndicatorParams) {
                val indicatorPhase = params.phase
                val level = params.audioLevel
                VoiceIndicator(
                    phase = indicatorPhase,
                    audioLevel = level,
                    visual = VoiceVisual.Glow,
                    colors = LixColors.OrbColors,
                    listeningColors = LixColors.OrbListeningColors,
                    showStatusLabel = false,
                )
            }

            @Composable
            override fun Captions(params: VoiceCaptionsParams) {
                val caption = params.caption
                LixFadingTranscript(
                    caption = caption,
                    phase = phase,
                    isMuted = isMuted,
                )
            }

            @Composable
            override fun Controls(params: VoiceControlsParams) {
                val state = params.state
                val onStart = params.onStart
                LixVoiceControlBar(
                    state = state,
                    onStart = onStart,
                    onToggleMute = state::toggleMute,
                    onClose = leaveAndReturnToChat,
                )
            }
        }
    }

    CompositionLocalProvider(LocalVoiceComponentFactory provides componentFactory) {
        AgentVoiceScreen(
            state = voiceState,
            modifier = modifier,
            visual = VoiceVisual.Glow,
            autoStart = true,
            containerColor = LixColors.White,
            indicatorColors = LixColors.OrbColors,
            listeningColors = LixColors.OrbListeningColors,
        )
    }
}

@Composable
private fun lixVoiceSubtitle(phase: CallConnectionState, isMuted: Boolean): String = when {
    isMuted -> "Microphone muted"
    phase == CallConnectionState.Connecting -> "Connecting to LIX…"
    phase == CallConnectionState.Listening -> "Listening…"
    phase == CallConnectionState.Thinking -> "Thinking…"
    phase is CallConnectionState.Working -> phase.statusLabel()
    phase == CallConnectionState.Speaking -> "Speaking…"
    phase == CallConnectionState.Ready -> "Say it — I'm listening"
    phase == CallConnectionState.Failed -> "Tap the mic to reconnect"
    else -> "Tap the mic to start talking"
}

/** Centered multi-line transcript that fades gracefully to soft grey on the bottom lines. */
@Composable
private fun LixFadingTranscript(
    caption: VoiceCaption?,
    phase: CallConnectionState,
    isMuted: Boolean,
    modifier: Modifier = Modifier,
) {
    val displayText = caption?.text ?: when {
        phase == CallConnectionState.Connecting -> "Joining voice session…"
        isMuted -> "Microphone is muted — tap the mic to unmute"
        phase == CallConnectionState.Ready || phase == CallConnectionState.Listening ->
            "Go ahead and speak — I'm listening"
        phase == CallConnectionState.Thinking || phase is CallConnectionState.Working ->
            "Thinking…"
        phase == CallConnectionState.Failed ->
            "Couldn't connect — tap the mic below to try again"
        else ->
            "Tap the mic below to start talking to LIX"
    }

    val isPlaceholder = caption?.text == null
    val fadeBrush = Brush.verticalGradient(
        0.0f to if (isPlaceholder) LixColors.Muted else LixColors.Ink,
        0.55f to if (isPlaceholder) LixColors.Muted.copy(alpha = 0.72f) else LixColors.Ink.copy(alpha = 0.72f),
        1.0f to if (isPlaceholder) LixColors.Muted.copy(alpha = 0.25f) else LixColors.Ink.copy(alpha = 0.12f),
    )

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 20.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            text = displayText,
            style = TextStyle(
                brush = fadeBrush,
                fontSize = 18.sp,
                lineHeight = 25.sp,
                fontWeight = FontWeight.Medium,
                textAlign = TextAlign.Center,
            ),
            maxLines = 4,
        )
        Spacer(Modifier.height(8.dp))
    }
}

/** Three-button LIX voice footer: Camera | Pulsing Halo Mic | Close X. */
@Composable
private fun LixVoiceControlBar(
    state: VoiceState,
    onStart: () -> Unit,
    onToggleMute: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val phase by state.phase.collectAsStateWithLifecycle()
    val isActive by state.isActive.collectAsStateWithLifecycle()
    val isMuted by state.isMuted.collectAsStateWithLifecycle()
    val isCallJoined by state.isCallJoined.collectAsStateWithLifecycle()

    val isConnecting = phase == CallConnectionState.Connecting
    val haloColor = when {
        isMuted -> Color(0xFFDC2626).copy(alpha = 0.18f)
        isCallJoined -> LixColors.Purple.copy(alpha = 0.24f)
        else -> LixColors.Ink.copy(alpha = 0.14f)
    }
    val buttonColor = when {
        isMuted -> Color(0xFFDC2626)
        else -> LixColors.Ink
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(horizontal = 32.dp, vertical = 20.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        LixCircleIconButton(
            icon = Icons.Outlined.PhotoCamera,
            contentDescription = "Camera",
            onClick = {},
            size = 48.dp,
        )

        // Center circular mic inside state-reactive halo ring
        Box(
            modifier = Modifier
                .size(78.dp)
                .clip(CircleShape)
                .background(haloColor),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                onClick = {
                    when {
                        isConnecting -> Unit
                        isActive -> onToggleMute()
                        else -> onStart()
                    }
                },
                modifier = Modifier.size(58.dp),
                shape = CircleShape,
                color = buttonColor,
                border = BorderStroke(2.dp, LixColors.White.copy(alpha = 0.15f)),
            ) {
                Box(contentAlignment = Alignment.Center) {
                    if (isConnecting) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(22.dp),
                            color = LixColors.White,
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
                            tint = LixColors.White,
                            modifier = Modifier.size(26.dp),
                        )
                    }
                }
            }
        }

        LixCircleIconButton(
            icon = Icons.Rounded.Close,
            contentDescription = "Close voice",
            onClick = onClose,
            size = 48.dp,
        )
    }
}
