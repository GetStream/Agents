package io.getstream.agents.android.voice

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CallEnd
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MicOff
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * Drop-in, edge-to-edge voice session screen backed by Stream's audio-reactive [VoiceGlow] /
 * [VoiceWave], synchronized two-line [VoiceCaptions], the tools the agent calls
 * ([VoiceToolCalls]), inline [VoiceToolApprovalCard], automatic `RECORD_AUDIO` permission
 * handling, and circular [VoiceControls].
 *
 * The top bar, indicator, captions, controls, tool calls, and tool approval prompt come from
 * [componentFactory], or [LocalVoiceComponentFactory] when it is `null`; override the
 * [VoiceComponentFactory] methods you want to replace. [visual], [indicatorColors], and
 * [listeningColors] reach the indicator through [VoiceIndicatorParams].
 */
@Composable
public fun AgentVoiceScreen(
    state: VoiceState,
    modifier: Modifier = Modifier,
    visual: VoiceVisual = VoiceVisual.Glow,
    autoStart: Boolean = false,
    componentFactory: VoiceComponentFactory? = null,
    contentWindowInsets: WindowInsets = WindowInsets.safeDrawing,
    containerColor: Color = MaterialTheme.colorScheme.background,
    indicatorColors: List<Color> = VoiceVisualizationDefaults.colors(),
    listeningColors: List<Color> = UserSpeakingColors,
) {
    val readAudioLevel: () -> Float? = remember(state) { { state.audioLevel.value } }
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
        if (autoStart && !autoStarted && !state.isActive.value) {
            autoStarted = true
            currentStartWithPermission()
        }
    }

    WithVoiceComponentFactory(componentFactory) {
        val factory = LocalVoiceComponentFactory.current
        Scaffold(
            modifier = modifier,
            containerColor = containerColor,
            contentWindowInsets = contentWindowInsets,
            topBar = { factory.TopBar(VoiceTopBarParams(state = state)) },
            bottomBar = {
                factory.Controls(VoiceControlsParams(state = state, onStart = startWithPermission))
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

                VoiceIndicatorSlot(
                    state = state,
                    readAudioLevel = readAudioLevel,
                    factory = factory,
                    visual = visual,
                    colors = indicatorColors,
                    listeningColors = listeningColors,
                )

                if (permissionDenied) {
                    Spacer(Modifier.height(12.dp))
                    Text(
                        text = stringResource(R.string.stream_ai_voice_mic_permission_required),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                    )
                }

                VoiceFeedbackSlot(state = state, factory = factory)

                Spacer(Modifier.weight(1f))
                VoiceCaptionsSlot(state = state, factory = factory)
            }
        }
    }
}

/** Provides [factory] as [LocalVoiceComponentFactory] to [content], or the current one when it is `null`. */
@Composable
internal fun WithVoiceComponentFactory(
    factory: VoiceComponentFactory?,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(
        LocalVoiceComponentFactory provides (factory ?: LocalVoiceComponentFactory.current),
        content = content,
    )
}

@Composable
private fun VoiceIndicatorSlot(
    state: VoiceState,
    readAudioLevel: () -> Float?,
    factory: VoiceComponentFactory,
    visual: VoiceVisual,
    colors: List<Color>,
    listeningColors: List<Color>,
) {
    val phase by state.phase.collectAsStateWithLifecycle()
    factory.Indicator(
        VoiceIndicatorParams(
            phase = phase,
            audioLevel = readAudioLevel,
            visual = visual,
            colors = colors,
            listeningColors = listeningColors,
        ),
    )
}

@Composable
internal fun VoiceFeedbackSlot(
    state: VoiceState,
    factory: VoiceComponentFactory,
) {
    val error by state.error.collectAsStateWithLifecycle()
    val toolCalls by state.toolCalls.collectAsStateWithLifecycle()
    val pendingApproval by state.pendingApproval.collectAsStateWithLifecycle()

    error?.let { trouble ->
        Spacer(Modifier.height(12.dp))
        Text(
            text = trouble.message(),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.error,
            textAlign = TextAlign.Center,
            modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        )
    }

    if (toolCalls.isNotEmpty()) {
        Spacer(Modifier.height(16.dp))
        factory.ToolCalls(VoiceToolCallsParams(toolCalls = toolCalls, modifier = Modifier.fillMaxWidth()))
    }

    pendingApproval?.let { approval ->
        Spacer(Modifier.height(16.dp))
        factory.ToolApproval(
            VoiceToolApprovalParams(
                approval = approval,
                onDecide = { allowed -> state.decideTool(approval.id, allowed) },
                modifier = Modifier.fillMaxWidth(),
            ),
        )
    }
}

@Composable
private fun VoiceCaptionsSlot(
    state: VoiceState,
    factory: VoiceComponentFactory,
) {
    val caption by state.caption.collectAsStateWithLifecycle()
    factory.Captions(VoiceCaptionsParams(caption = caption))
}

/** Inline Material 3 approval prompt for a tool call raised during a voice session. */
@Composable
public fun VoiceToolApprovalCard(
    approval: VoiceToolApproval,
    onDecide: (allowed: Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = LocalVoiceShapes.current.approvalCard,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = border,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = approval.title.ifBlank { stringResource(R.string.stream_ai_voice_tool_approve_title) },
                style = MaterialTheme.typography.titleSmall.copy(fontWeight = FontWeight.SemiBold),
                color = MaterialTheme.colorScheme.onSurface,
            )

            if (approval.message.isNotBlank()) {
                Text(
                    text = approval.message,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            val reason = approval.reason?.takeIf { it.isNotBlank() }
            if (reason != null) {
                Text(
                    text = reason,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            if (approval.failed) {
                Text(
                    text = stringResource(R.string.stream_ai_voice_tool_approval_failed),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (approval.isSending) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    Spacer(Modifier.width(4.dp))
                }
                OutlinedButton(
                    onClick = { onDecide(false) },
                    enabled = !approval.isSending,
                    contentPadding = VoiceApprovalButtonPadding,
                ) {
                    Text(approval.declineTitle.ifBlank { stringResource(R.string.stream_ai_voice_tool_action_decline) })
                }
                Button(
                    onClick = { onDecide(true) },
                    enabled = !approval.isSending,
                    contentPadding = VoiceApprovalButtonPadding,
                ) {
                    Text(approval.allowTitle.ifBlank { stringResource(R.string.stream_ai_voice_tool_action_allow) })
                }
            }
        }
    }
}

/**
 * Audio-reactive voice visualization backed by Stream's [VoiceGlow] and [VoiceWave],
 * paired with a smooth animated status label.
 */
@Composable
public fun VoiceIndicator(
    phase: CallConnectionState,
    audioLevel: () -> Float?,
    modifier: Modifier = Modifier,
    visual: VoiceVisual = VoiceVisual.Glow,
    colors: List<Color> = VoiceVisualizationDefaults.colors(),
    listeningColors: List<Color> = UserSpeakingColors,
    showStatusLabel: Boolean = true,
) {
    val activeColors = if (phase == CallConnectionState.Listening) listeningColors else colors
    val visualModifier = Modifier
        .widthIn(max = 300.dp)
        .fillMaxWidth()
        .aspectRatio(1f)

    Column(
        modifier = modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        when (visual) {
            VoiceVisual.Glow -> VoiceGlow(
                phase = phase,
                audioLevel = audioLevel,
                modifier = visualModifier,
                colors = activeColors,
            )
            VoiceVisual.Wave -> VoiceWave(
                phase = phase,
                audioLevel = audioLevel,
                modifier = visualModifier,
                colors = activeColors,
            )
        }

        if (showStatusLabel) {
            val animationsEnabled = rememberAnimationsEnabled()
            AnimatedContent(
                targetState = phase.statusLabel(),
                transitionSpec = {
                    if (animationsEnabled) {
                        fadeIn(tween(200)) togetherWith fadeOut(tween(200))
                    } else {
                        EnterTransition.None togetherWith ExitTransition.None
                    }
                },
                label = "voice-phase-status",
            ) { label ->
                Text(
                    text = label.ifEmpty { " " },
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
        }
    }
}

/** Circular Material 3 call controls for starting, muting, and hanging up a voice call. */
@Composable
public fun VoiceControls(
    state: VoiceState,
    onStart: () -> Unit,
    modifier: Modifier = Modifier,
    onToggleMute: () -> Unit = state::toggleMute,
    onHangUp: () -> Unit = state::hangUp,
) {
    val isActive by state.isActive.collectAsStateWithLifecycle()
    val isCallJoined by state.isCallJoined.collectAsStateWithLifecycle()
    val isMuted by state.isMuted.collectAsStateWithLifecycle()

    Row(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(horizontal = 24.dp, vertical = 20.dp),
        horizontalArrangement = Arrangement.spacedBy(24.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (!isActive) {
            Button(onClick = onStart) {
                Icon(Icons.Filled.Mic, contentDescription = null)
                Spacer(Modifier.size(8.dp))
                Text(stringResource(R.string.stream_ai_voice_talk))
            }
        } else {
            FilledTonalIconButton(
                onClick = onToggleMute,
                enabled = isCallJoined,
                modifier = Modifier.size(56.dp),
            ) {
                Icon(
                    imageVector = if (isMuted) Icons.Filled.MicOff else Icons.Filled.Mic,
                    contentDescription = stringResource(
                        if (isMuted) R.string.stream_ai_voice_unmute else R.string.stream_ai_voice_mute,
                    ),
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
                Icon(
                    Icons.Filled.CallEnd,
                    contentDescription = stringResource(R.string.stream_ai_voice_hang_up),
                )
            }
        }
    }
}

private val UserSpeakingColors = listOf(Color.hsv(0f, 0.85f, 1f))
private val VoiceApprovalButtonPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp)
