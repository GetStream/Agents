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
import androidx.compose.runtime.getValue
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
import io.getstream.agents.android.compose.AIVoicePhase
import io.getstream.agents.android.compose.AIVoiceScreen
import io.getstream.agents.android.compose.AIVoiceState
import io.getstream.agents.android.compose.AIVoiceUIState
import io.getstream.agents.android.compose.AIVoiceVisual
import io.getstream.agents.android.compose.VoiceCaption
import io.getstream.agents.android.compose.VoiceIndicator

/**
 * Implements Screen 2 ("Speaking to LIX") directly on top of [AIVoiceScreen]:
 * - Auto-requests `RECORD_AUDIO` permission and joins the voice call on entry
 * - Uses Stream's real audio-reactive `AIVoiceGlow` tinted with LIX's purple-magenta-pink palette
 * - Replaces `captions` slot with LIX's large centered gradient-fading live transcript
 * - Replaces `controls` slot with LIX's 3-button voice bar (Camera | Halo Black Mic | Close X)
 * - Keeps 10ms WebRTC audio metering and rotation survival for free!
 */
@Composable
fun LixVoiceScreen(
    voiceState: AIVoiceState,
    onSwitchToChat: () -> Unit,
    onMenuClick: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val ui by voiceState.uiState.collectAsStateWithLifecycle()

    val leaveAndReturnToChat: () -> Unit = {
        voiceState.hangUp()
        onSwitchToChat()
    }

    BackHandler(onBack = leaveAndReturnToChat)

    AIVoiceScreen(
        state = voiceState,
        modifier = modifier,
        visual = AIVoiceVisual.Glow,
        autoStart = true,
        containerColor = LixColors.White,
        indicatorColors = LixColors.OrbColors,
        listeningColors = LixColors.OrbListeningColors,
        topBar = {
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
                    text = lixVoiceSubtitle(ui),
                    style = MaterialTheme.typography.bodySmall,
                    color = if (ui.isMuted) LixColors.Magenta else LixColors.Muted,
                )
            }
        },
        indicator = { phase, level ->
            VoiceIndicator(
                phase = phase,
                audioLevel = level,
                visual = AIVoiceVisual.Glow,
                colors = LixColors.OrbColors,
                listeningColors = LixColors.OrbListeningColors,
                showStatusLabel = false,
            )
        },
        captions = { caption ->
            LixFadingTranscript(
                caption = caption,
                ui = ui,
            )
        },
        controls = { controlUi, onStart ->
            LixVoiceControlBar(
                ui = controlUi,
                onStart = onStart,
                onToggleMute = voiceState::toggleMute,
                onClose = leaveAndReturnToChat,
            )
        },
    )
}

private fun lixVoiceSubtitle(ui: AIVoiceUIState): String = when {
    ui.isMuted -> "Microphone muted"
    ui.phase == AIVoicePhase.Connecting -> "Connecting to LIX…"
    ui.phase == AIVoicePhase.Listening -> "Listening…"
    ui.phase == AIVoicePhase.Thinking -> "Thinking…"
    ui.phase is AIVoicePhase.Working -> ui.phase.statusLabel()
    ui.phase == AIVoicePhase.Speaking -> "Speaking…"
    ui.phase == AIVoicePhase.Ready -> "Say it — I'm listening"
    ui.phase == AIVoicePhase.Failed -> "Tap the mic to reconnect"
    else -> "Tap the mic to start talking"
}

/** Centered multi-line transcript that fades gracefully to soft grey on the bottom lines. */
@Composable
private fun LixFadingTranscript(
    caption: VoiceCaption?,
    ui: AIVoiceUIState,
    modifier: Modifier = Modifier,
) {
    val displayText = caption?.text ?: when {
        ui.phase == AIVoicePhase.Connecting -> "Joining voice session…"
        ui.isMuted -> "Microphone is muted — tap the mic to unmute"
        ui.phase == AIVoicePhase.Ready || ui.phase == AIVoicePhase.Listening ->
            "Go ahead and speak — I'm listening"
        ui.phase == AIVoicePhase.Thinking || ui.phase is AIVoicePhase.Working ->
            "Thinking…"
        ui.phase == AIVoicePhase.Failed ->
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
    ui: AIVoiceUIState,
    onStart: () -> Unit,
    onToggleMute: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val isConnecting = ui.phase == AIVoicePhase.Connecting
    val haloColor = when {
        ui.isMuted -> Color(0xFFDC2626).copy(alpha = 0.18f)
        ui.isCallJoined -> LixColors.Purple.copy(alpha = 0.24f)
        else -> LixColors.Ink.copy(alpha = 0.14f)
    }
    val buttonColor = when {
        ui.isMuted -> Color(0xFFDC2626)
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
                        ui.isActive -> onToggleMute()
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
                            imageVector = if (ui.isMuted) Icons.Rounded.MicOff else Icons.Rounded.Mic,
                            contentDescription = when {
                                !ui.isActive -> "Start voice"
                                ui.isMuted -> "Unmute"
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
