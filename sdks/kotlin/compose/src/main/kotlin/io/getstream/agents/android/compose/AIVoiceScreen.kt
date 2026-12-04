package io.getstream.agents.android.compose

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CallEnd
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MicOff
import androidx.compose.material3.Button
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.getstream.chat.android.ai.compose.parts.AIToolApproval
import io.getstream.chat.android.ai.compose.ui.component.AIToolApprovalCard
import io.getstream.chat.android.ai.compose.ui.component.AIToolApprovalState
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceGlow
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceVisualizationDefaults
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceWave

/**
 * Drop-in, edge-to-edge voice session screen backed by Stream's audio-reactive [AIVoiceGlow] /
 * [AIVoiceWave], synchronized two-line [VoiceCaptions], inline [AIToolApprovalCard], automatic
 * `RECORD_AUDIO` permission handling, and circular [VoiceControls].
 */
@Composable
public fun AIVoiceScreen(
    state: AIVoiceState,
    modifier: Modifier = Modifier,
    visual: AIVoiceVisual = AIVoiceVisual.Glow,
    autoStart: Boolean = false,
    contentWindowInsets: WindowInsets = WindowInsets.safeDrawing,
    containerColor: Color = MaterialTheme.colorScheme.background,
    indicatorColors: List<Color> = AIVoiceVisualizationDefaults.colors(),
    listeningColors: List<Color> = UserSpeakingColors,
    topBar: @Composable () -> Unit = {},
    indicator: @Composable (AIVoicePhase, () -> Float?) -> Unit = { phase, level ->
        VoiceIndicator(
            phase = phase,
            audioLevel = level,
            visual = visual,
            colors = indicatorColors,
            listeningColors = listeningColors,
        )
    },
    captions: @Composable (VoiceCaption?) -> Unit = { caption ->
        VoiceCaptions(caption = caption)
    },
    controls: @Composable (AIVoiceUIState, onStart: () -> Unit) -> Unit = { ui, onStart ->
        VoiceControls(
            ui = ui,
            onStart = onStart,
            onToggleMute = state::toggleMute,
            onHangUp = state::hangUp,
        )
    },
) {
    val ui by state.uiState.collectAsStateWithLifecycle()
    val audioLevel by state.audioLevel.collectAsStateWithLifecycle()
    val context = LocalContext.current
    var permissionDenied by rememberSaveable { mutableStateOf(false) }
    var autoStarted by rememberSaveable { mutableStateOf(false) }

    val requestMicrophone = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        permissionDenied = !granted
        if (granted) state.start()
    }

    val startWithPermission: () -> Unit = {
        val granted = ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.RECORD_AUDIO,
        ) == PackageManager.PERMISSION_GRANTED
        if (granted) {
            permissionDenied = false
            state.start()
        } else {
            requestMicrophone.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    val currentStartWithPermission by rememberUpdatedState(startWithPermission)
    LaunchedEffect(state, autoStart) {
        if (autoStart && !autoStarted && !state.uiState.value.isActive) {
            autoStarted = true
            currentStartWithPermission()
        }
    }

    Scaffold(
        modifier = modifier,
        containerColor = containerColor,
        contentWindowInsets = contentWindowInsets,
        topBar = topBar,
        bottomBar = {
            controls(ui, startWithPermission)
        },
    ) { innerPadding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding)
                .padding(horizontal = 16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Spacer(Modifier.weight(1f))

            indicator(ui.phase) { audioLevel }

            if (permissionDenied) {
                Spacer(Modifier.height(12.dp))
                Text(
                    text = "Microphone permission is required to talk to the agent.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    textAlign = TextAlign.Center,
                )
            }

            ui.error?.let { message ->
                Spacer(Modifier.height(12.dp))
                Text(
                    text = message,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                    textAlign = TextAlign.Center,
                )
            }

            ui.pendingApproval?.let { request ->
                Spacer(Modifier.height(16.dp))
                AIToolApprovalCard(
                    approval = AIToolApproval(
                        title = request.approval.title,
                        message = request.approval.message,
                        reason = request.reason.ifEmpty { null },
                        allowTitle = request.approval.allowTitle,
                        declineTitle = request.approval.declineTitle,
                    ),
                    state = AIToolApprovalState(
                        isSending = ui.isSubmittingApproval,
                        failed = ui.approvalFailed,
                    ),
                    decide = { allowed -> state.decideTool(request.id, allowed) },
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            Spacer(Modifier.weight(1f))
            captions(ui.caption)
        }
    }
}

/**
 * Audio-reactive voice visualization backed by Stream's [AIVoiceGlow] and [AIVoiceWave],
 * paired with a smooth animated status label.
 */
@Composable
public fun VoiceIndicator(
    phase: AIVoicePhase,
    audioLevel: () -> Float?,
    modifier: Modifier = Modifier,
    visual: AIVoiceVisual = AIVoiceVisual.Glow,
    colors: List<Color> = AIVoiceVisualizationDefaults.colors(),
    listeningColors: List<Color> = UserSpeakingColors,
    showStatusLabel: Boolean = true,
) {
    val agentState = phase.toAgentState()
    val activeColors = if (phase == AIVoicePhase.Listening) listeningColors else colors
    val visualModifier = Modifier
        .widthIn(max = 300.dp)
        .fillMaxWidth()
        .aspectRatio(1f)

    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        when (visual) {
            AIVoiceVisual.Glow -> AIVoiceGlow(
                state = agentState,
                colors = activeColors,
                audioLevel = audioLevel,
                modifier = visualModifier,
            )
            AIVoiceVisual.Wave -> AIVoiceWave(
                state = agentState,
                colors = activeColors,
                audioLevel = audioLevel,
                modifier = visualModifier,
            )
        }

        if (showStatusLabel) {
            AnimatedContent(
                targetState = phase.statusLabel(),
                transitionSpec = { fadeIn(tween(200)) togetherWith fadeOut(tween(200)) },
                label = "voice-phase-status",
            ) { label ->
                Text(
                    text = label.ifEmpty { " " },
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** Circular Material 3 call controls for starting, muting, and hanging up a voice call. */
@Composable
public fun VoiceControls(
    ui: AIVoiceUIState,
    onStart: () -> Unit,
    onToggleMute: () -> Unit,
    onHangUp: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(horizontal = 24.dp, vertical = 20.dp),
        horizontalArrangement = Arrangement.spacedBy(24.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (!ui.isActive) {
            Button(onClick = onStart) {
                Icon(Icons.Filled.Mic, contentDescription = null)
                Spacer(Modifier.size(8.dp))
                Text("Talk")
            }
        } else {
            FilledTonalIconButton(
                onClick = onToggleMute,
                enabled = ui.isCallJoined,
                modifier = Modifier.size(56.dp),
            ) {
                Icon(
                    imageVector = if (ui.isMuted) Icons.Filled.MicOff else Icons.Filled.Mic,
                    contentDescription = if (ui.isMuted) "Unmute" else "Mute",
                )
            }
            FilledIconButton(
                onClick = onHangUp,
                modifier = Modifier.size(56.dp),
                colors = IconButtonDefaults.filledIconButtonColors(
                    containerColor = MaterialTheme.colorScheme.error,
                    contentColor = MaterialTheme.colorScheme.onError,
                ),
            ) {
                Icon(Icons.Filled.CallEnd, contentDescription = "Hang up")
            }
        }
    }
}

private val UserSpeakingColors = listOf(Color.hsv(0f, 0.85f, 1f))
