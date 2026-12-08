package io.getstream.agents.android.voice

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import io.getstream.agents.android.core.AgentSession
import kotlinx.coroutines.flow.StateFlow

/**
 * Remembers a [VoiceState] across configuration changes (rotation, dark mode, split screen)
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

/**
 * Remembers a [VoiceState] bound to an existing [session] flow (for example,
 * `sessionState.session` from `stream-agents-android-ui`) so a chat screen and a voice screen
 * share one conversation.
 */
@Composable
public fun rememberVoiceState(
    session: StateFlow<AgentSession?>,
    key: String = "stream-ai-session-voice",
    context: Context? = null,
): VoiceState {
    val appContext = context?.applicationContext ?: LocalContext.current.applicationContext
    val holder = viewModel<RetainedSessionVoiceHolder>(key = key) {
        RetainedSessionVoiceHolder(session = session, appContext = appContext)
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

internal class RetainedSessionVoiceHolder(
    session: StateFlow<AgentSession?>,
    appContext: Context,
) : ViewModel() {
    val state: VoiceState = VoiceState.forSession(
        scope = viewModelScope,
        session = session,
        context = appContext,
    )

    override fun onCleared() {
        state.close()
    }
}
