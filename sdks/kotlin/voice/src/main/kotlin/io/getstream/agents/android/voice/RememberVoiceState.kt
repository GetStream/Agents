package io.getstream.agents.android.voice

import android.app.Activity
import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.rememberViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.viewModel
import io.getstream.agents.android.core.AgentSession
import kotlinx.coroutines.flow.StateFlow

/**
 * Remembers a [VoiceState] across configuration changes (rotation, dark mode, split screen)
 * and leaves any active call cleanly when the screen goes away.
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
 * Where the state is kept decides when the screen goes away:
 * - In a navigation back stack entry (Navigation Compose's `NavHost`), a fragment, or any other
 *   `ViewModelStoreOwner` you provide, it is kept under [key] until that owner is cleared, as when
 *   the entry is popped.
 * - Directly under the Activity, it belongs to the composable that calls this: kept across
 *   configuration changes, and its call left when that composable leaves the composition. Two
 *   voice screens never share one; to start another in the same place, pass a new [key].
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
    val owner = rememberHolderOwner(key)
    val holder = viewModel<RetainedVoiceHolder>(viewModelStoreOwner = owner, key = key) {
        RetainedVoiceHolder(createVoiceSession = createVoiceSession)
    }
    return holder.state
}

/**
 * Remembers a [VoiceState] bound to an existing [session] flow (for example,
 * `sessionState.session` from `stream-agents-android-ui`) so a chat screen and a voice screen
 * share one conversation. Kept the same way as the other [rememberVoiceState].
 */
@Composable
public fun rememberVoiceState(
    session: StateFlow<AgentSession?>,
    key: String = "stream-ai-session-voice",
    context: Context? = null,
): VoiceState {
    val appContext = context?.applicationContext ?: LocalContext.current.applicationContext
    val owner = rememberHolderOwner(key)
    val holder = viewModel<RetainedSessionVoiceHolder>(viewModelStoreOwner = owner, key = key) {
        RetainedSessionVoiceHolder(session = session, appContext = appContext)
    }
    return holder.state
}

/**
 * The owner a remembered holder is kept in. A navigation entry, a fragment or an owner the app
 * provides clears it when its screen goes away. The Activity's own store is cleared only when the
 * Activity finishes, so there each call gets a store of its own, which survives a configuration
 * change and is cleared when its caller leaves the composition or [scope] changes.
 */
@Composable
private fun rememberHolderOwner(scope: String): ViewModelStoreOwner {
    val owner = checkNotNull(LocalViewModelStoreOwner.current) {
        "No ViewModelStoreOwner was provided via LocalViewModelStoreOwner"
    }
    if (owner !is Activity) return owner
    return key(scope) {
        rememberViewModelStoreOwner(parent = owner, savedStateRegistryOwner = null)
    }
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
