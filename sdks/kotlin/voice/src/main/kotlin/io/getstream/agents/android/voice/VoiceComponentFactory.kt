package io.getstream.agents.android.voice

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.Stable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color

/** Parameters passed to [VoiceComponentFactory.TopBar]. */
@Stable
public data class VoiceTopBarParams(
    public val state: VoiceState,
)

/** Parameters passed to [VoiceComponentFactory.Indicator]. */
@Immutable
public data class VoiceIndicatorParams(
    public val phase: CallConnectionState,
    public val audioLevel: () -> Float?,
    public val visual: VoiceVisual,
    public val colors: List<Color>,
    public val listeningColors: List<Color>,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [VoiceComponentFactory.Captions]. */
@Immutable
public data class VoiceCaptionsParams(
    public val caption: VoiceCaption?,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [VoiceComponentFactory.Controls]. */
@Stable
public data class VoiceControlsParams(
    public val state: VoiceState,
    public val onStart: () -> Unit,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [VoiceComponentFactory.ToolCalls]. */
@Immutable
public data class VoiceToolCallsParams(
    public val toolCalls: List<VoiceToolCall>,
    public val modifier: Modifier = Modifier,
)

/** Parameters passed to [VoiceComponentFactory.ToolApproval]. */
@Immutable
public data class VoiceToolApprovalParams(
    public val approval: VoiceToolApproval,
    public val onDecide: (allowed: Boolean) -> Unit,
    public val modifier: Modifier = Modifier,
)

/**
 * Factory for the pieces of [AgentVoiceScreen]: the top bar, the audio-reactive indicator, the
 * captions, the call controls, the tools the agent calls, and the tool approval prompt.
 *
 * Every method has a default; override only the ones you want to replace, and provide the factory
 * with `AgentVoiceScreen(componentFactory = ...)` or [LocalVoiceComponentFactory].
 */
@Stable
public interface VoiceComponentFactory {
    /** The screen's top bar. Empty by default. */
    @Composable
    public fun TopBar(params: VoiceTopBarParams) {
    }

    /** The audio-reactive indicator in the middle of the screen. */
    @Composable
    public fun Indicator(params: VoiceIndicatorParams) {
        VoiceIndicator(
            phase = params.phase,
            audioLevel = params.audioLevel,
            modifier = params.modifier,
            visual = params.visual,
            colors = params.colors,
            listeningColors = params.listeningColors,
        )
    }

    /** The live captions at the bottom of the content. */
    @Composable
    public fun Captions(params: VoiceCaptionsParams) {
        VoiceCaptions(caption = params.caption, modifier = params.modifier)
    }

    /** The call controls in the bottom bar. */
    @Composable
    public fun Controls(params: VoiceControlsParams) {
        VoiceControls(state = params.state, onStart = params.onStart, modifier = params.modifier)
    }

    /**
     * The tools the agent calls for its latest answer on the call, as the chat's rows show them.
     * Shown only while there is one.
     */
    @Composable
    public fun ToolCalls(params: VoiceToolCallsParams) {
        VoiceToolCalls(toolCalls = params.toolCalls, modifier = params.modifier)
    }

    /** The prompt to allow or decline a tool call the agent raised during the call. */
    @Composable
    public fun ToolApproval(params: VoiceToolApprovalParams) {
        VoiceToolApprovalCard(approval = params.approval, onDecide = params.onDecide, modifier = params.modifier)
    }

    public companion object {
        public val Default: VoiceComponentFactory = object : VoiceComponentFactory {}
    }
}

/** Provides the active [VoiceComponentFactory] down the composition tree. */
public val LocalVoiceComponentFactory: ProvidableCompositionLocal<VoiceComponentFactory> =
    staticCompositionLocalOf { VoiceComponentFactory.Default }
