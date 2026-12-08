package io.getstream.agents.android.ui

import androidx.compose.runtime.AbstractApplier
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Composition
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Recomposer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.platform.ViewConfiguration
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow

class AgentSessionComponentFactoryTest {

    private class RecordingFactory : AgentSessionComponentFactory {
        val calls = mutableListOf<String>()
        var failed: SessionConnectionState.Failed? = null

        @Composable
        override fun ConnectingContent(params: ConnectingContentParams) {
            calls += "connecting"
        }

        @Composable
        override fun ConnectionFailedContent(params: ConnectionFailedContentParams) {
            calls += "failed"
            failed = params.failed
        }
    }

    // Takes the nodes the screen's layouts emit and keeps none of them.
    private object NoOpApplier : AbstractApplier<Any>(Unit) {
        override fun insertTopDown(index: Int, instance: Any) = Unit
        override fun insertBottomUp(index: Int, instance: Any) = Unit
        override fun remove(index: Int, count: Int) = Unit
        override fun move(from: Int, to: Int, count: Int) = Unit
        override fun onClear() = Unit
    }

    private object ViewConfig : ViewConfiguration {
        override val longPressTimeoutMillis: Long = 400
        override val doubleTapTimeoutMillis: Long = 300
        override val doubleTapMinTimeMillis: Long = 40
        override val touchSlop: Float = 8f
    }

    private fun compose(content: @Composable () -> Unit) {
        val recomposer = Recomposer(Dispatchers.Unconfined + Job())
        val composition = Composition(NoOpApplier, recomposer)
        // Not disposed: disposing traces through android.os.Trace, which is a stub on the JVM.
        try {
            composition.setContent {
                // What a layout reads where the screen's content sits.
                CompositionLocalProvider(
                    LocalDensity provides Density(1f),
                    LocalLayoutDirection provides LayoutDirection.Ltr,
                    LocalViewConfiguration provides ViewConfig,
                    content = content,
                )
            }
        } finally {
            recomposer.cancel()
        }
    }

    @Test
    fun `connecting phase uses the factory's ConnectingContent`() {
        val factory = RecordingFactory()
        var readyDrawn = false
        compose {
            SessionPhaseContent(SessionConnectionState.Connecting, isOffline = false, onRetry = {}, factory = factory) {
                readyDrawn = true
            }
        }
        assertEquals(listOf("connecting"), factory.calls)
        assertTrue(!readyDrawn)
    }

    @Test
    fun `failed phase uses the factory's ConnectionFailedContent and reads offline from the device`() {
        val factory = RecordingFactory()
        compose {
            SessionPhaseContent(
                SessionConnectionState.Failed(message = "boom"),
                isOffline = true,
                onRetry = {},
                factory = factory,
            ) {}
        }
        assertEquals(listOf("failed"), factory.calls)
        assertTrue(factory.failed!!.isOffline)
    }

    @Test
    fun `ready phase draws the ready content, not the factory states`() {
        val factory = RecordingFactory()
        var readyDrawn = false
        compose {
            SessionPhaseContent(SessionConnectionState.Ready, isOffline = false, onRetry = {}, factory = factory) {
                readyDrawn = true
            }
        }
        assertTrue(factory.calls.isEmpty())
        assertTrue(readyDrawn)
    }

    @Test
    fun `the screen's host reaches a custom MessageList`() {
        val host = AIUIHost(emptyList()) {}
        val received = mutableListOf<AIUIHost?>()
        val factory = object : AgentSessionComponentFactory {
            @Composable
            override fun MessageList(params: MessageListParams) {
                received += params.ui
            }
        }

        compose {
            SessionMessages(
                state = sessionState(),
                showToolCalls = true,
                isOffline = false,
                onRetry = {},
                ui = host,
                factory = factory,
            )
        }

        assertEquals(listOf<AIUIHost?>(host), received)
    }

    @Test
    fun `suggestions and composer forward reasoningEffort from the screen`() {
        val sent = mutableListOf<Pair<String, String?>>()
        var suggestionHandler: ((String) -> Unit)? = null
        var composerEffort: String? = null
        val factory = object : AgentSessionComponentFactory {
            @Composable
            override fun Suggestions(params: SuggestionsParams) {
                suggestionHandler = params.onSuggestionClick
            }

            @Composable
            override fun MessageComposer(params: MessageComposerParams) {
                composerEffort = params.reasoningEffort
            }
        }
        val state = sessionState { text, effort -> sent += text to effort }

        compose {
            SessionBottomBar(
                state = state,
                hasMessages = false,
                suggestions = listOf("Plan a trip"),
                reasoningEffort = "high",
                factory = factory,
            )
        }

        assertEquals("high", composerEffort)
        suggestionHandler?.invoke("Plan a trip")
        assertEquals(listOf<Pair<String, String?>>("Plan a trip" to "high"), sent)
    }

    private fun sessionState(
        onSend: (String, String?) -> Unit = { _, _ -> },
    ) = AgentSessionState(
        connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
        messages = MutableStateFlow(emptyList()),
        status = MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle),
        hasMessages = MutableStateFlow(false),
        hasOlderMessages = MutableStateFlow(false),
        isOffline = MutableStateFlow(false),
        activeToolCalls = MutableStateFlow(emptyList()),
        session = MutableStateFlow(null),
        sendAction = { text, _, _, effort -> onSend(text, effort) },
        interruptAction = {},
        retryAction = {},
        clearErrorAction = {},
        loadOlderAction = {},
        decideToolAction = { _, _ -> },
        connectToolAction = { _, _ -> },
        declineToolAuthAction = {},
        closeAction = {},
    )
}
