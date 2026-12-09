package io.getstream.agents.android.ui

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

/**
 * Remembers an [AgentSessionState] across configuration changes (rotation, dark mode, split screen)
 * and automatically closes (or detaches) the session when the conversation goes away.
 *
 * Connects directly to your session creation code:
 *
 * ```kotlin
 * val state = rememberAgentSessionState {
 *     agents.agent("my-agent").sessions.create()
 * }
 * AgentSessionScreen(state)
 * ```
 *
 * Where the state is kept decides when the conversation goes away:
 * - In a navigation back stack entry (Navigation Compose's `NavHost`), a fragment, or any other
 *   `ViewModelStoreOwner` you provide, it is kept under [key] until that owner is cleared, as when
 *   the entry is popped.
 * - Directly under the Activity, it belongs to the composable that calls this: kept across
 *   configuration changes, and closed when that composable leaves the composition. Two
 *   conversations never share one; to start another in the same place, pass a new [key].
 *
 * Internally uses a private `ViewModel` purely as a retention bucket so standalone screens need
 * zero `ViewModel` boilerplate, while production screens with app-level business logic can own
 * [AgentSessionState.create] directly inside their own `ViewModel`.
 */
@Composable
public fun rememberAgentSessionState(
    key: String = "stream-ai-session",
    closeOnDispose: Boolean = true,
    signIn: (suspend (url: String) -> Boolean)? = null,
    createSession: suspend () -> AgentSession,
): AgentSessionState {
    val appContext = LocalContext.current.applicationContext
    val owner = rememberHolderOwner(key)
    val holder = viewModel<RetainedAgentSessionHolder>(viewModelStoreOwner = owner, key = key) {
        RetainedAgentSessionHolder(
            appContext = appContext,
            closeOnDispose = closeOnDispose,
            signIn = signIn,
            createSession = createSession,
        )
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

internal class RetainedAgentSessionHolder(
    appContext: Context,
    closeOnDispose: Boolean,
    signIn: (suspend (url: String) -> Boolean)?,
    createSession: suspend () -> AgentSession,
) : ViewModel() {
    val state: AgentSessionState = AgentSessionState.create(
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
