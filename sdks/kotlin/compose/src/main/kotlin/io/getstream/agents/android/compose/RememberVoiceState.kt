package io.getstream.agents.android.compose

import androidx.compose.runtime.Composable
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import io.getstream.agents.android.core.VoiceSession

/**
 * Remembers an [VoiceState] across configuration changes (rotation, dark mode, split screen)
 * and leaves any active call cleanly when the screen leaves the back stack.
 *
 * Connects directly to your voice session setup:
 *
 * ```kotlin
 * val voiceState = rememberVoiceState {
 *     VoiceSession.start(context, agents, SessionOptions(agent = "my-agent"))
 * }
 * AgentVoiceScreen(voiceState)
 * ```
 *
 * Internally backed by a private `ViewModel` so standalone voice screens need zero `ViewModel`
 * boilerplate, while production apps can own [VoiceState.create] directly in their own
 * `ViewModel`.
 */
@Composable
public fun rememberVoiceState(
    key: String = "stream-ai-voice",
    createVoiceSession: suspend () -> VoiceSession,
): VoiceState {
    val holder = viewModel<RetainedVoiceHolder>(key = key) {
        RetainedVoiceHolder(createVoiceSession = createVoiceSession)
    }
    return holder.state
}

internal class RetainedVoiceHolder(
    createVoiceSession: suspend () -> VoiceSession,
) : ViewModel() {
    val state: VoiceState = VoiceState.create(
        scope = viewModelScope,
        createVoiceSession = createVoiceSession,
    )

    override fun onCleared() {
        state.close()
    }
}
