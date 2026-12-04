package io.getstream.agents.android.compose

import androidx.compose.runtime.Composable
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import io.getstream.agents.android.core.VoiceSession

/**
 * Remembers an [AIVoiceState] across configuration changes (rotation, dark mode, split screen)
 * and leaves any active call cleanly when the screen leaves the back stack.
 *
 * Connects directly to your voice session setup:
 *
 * ```kotlin
 * val voiceState = rememberAIVoiceState {
 *     VoiceSession.start(context, agents, SessionOptions(agent = "my-agent"))
 * }
 * AIVoiceScreen(voiceState)
 * ```
 *
 * Internally backed by a private `ViewModel` so standalone voice screens need zero `ViewModel`
 * boilerplate, while production apps can own [AIVoiceState.create] directly in their own
 * `ViewModel`.
 */
@Composable
public fun rememberAIVoiceState(
    key: String = "stream-ai-voice",
    createVoiceSession: suspend () -> VoiceSession,
): AIVoiceState {
    val holder = viewModel<RetainedAIVoiceHolder>(key = key) {
        RetainedAIVoiceHolder(createVoiceSession = createVoiceSession)
    }
    return holder.state
}

internal class RetainedAIVoiceHolder(
    createVoiceSession: suspend () -> VoiceSession,
) : ViewModel() {
    val state: AIVoiceState = AIVoiceState.create(
        scope = viewModelScope,
        createVoiceSession = createVoiceSession,
    )

    override fun onCleared() {
        state.close()
    }
}
