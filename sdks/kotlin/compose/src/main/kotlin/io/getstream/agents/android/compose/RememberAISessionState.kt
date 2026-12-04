package io.getstream.agents.android.compose

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import io.getstream.agents.android.core.AgentSession

/**
 * Remembers an [AISessionState] across configuration changes (rotation, dark mode, split screen)
 * and automatically closes (or detaches) the session when the screen leaves the back stack.
 *
 * Connects directly to your session creation code:
 *
 * ```kotlin
 * val state = rememberAISessionState {
 *     agents.agent("my-agent").sessions.create()
 * }
 * AISessionScreen(state)
 * ```
 *
 * Internally uses a private `ViewModel` purely as a retention bucket so standalone screens need
 * zero `ViewModel` boilerplate, while production screens with app-level business logic can own
 * [AISessionState.connect] directly inside their own `ViewModel`.
 */
@Composable
public fun rememberAISessionState(
    key: String = "stream-ai-session",
    closeOnDispose: Boolean = true,
    signIn: (suspend (url: String) -> Boolean)? = null,
    createSession: suspend () -> AgentSession,
): AISessionState {
    val appContext = LocalContext.current.applicationContext
    val holder = viewModel<RetainedAISessionHolder>(key = key) {
        RetainedAISessionHolder(
            appContext = appContext,
            closeOnDispose = closeOnDispose,
            signIn = signIn,
            createSession = createSession,
        )
    }
    return holder.state
}

internal class RetainedAISessionHolder(
    appContext: Context,
    closeOnDispose: Boolean,
    signIn: (suspend (url: String) -> Boolean)?,
    createSession: suspend () -> AgentSession,
) : ViewModel() {
    val state: AISessionState = AISessionState.connect(
        scope = viewModelScope,
        context = appContext,
        closeOnDispose = closeOnDispose,
        signIn = signIn,
        createSession = createSession,
    )

    override fun onCleared() {
        state.close()
    }
}
