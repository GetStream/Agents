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
    fun `connecting again with messages keeps the conversation under the connecting content`() {
        val factory = RecordingFactory()
        var readyDrawn = false
        compose {
            SessionPhaseContent(
                SessionConnectionState.Connecting,
                isOffline = false,
                onRetry = {},
                factory = factory,
                hasMessages = true,
            ) {
                readyDrawn = true
            }
        }
        assertEquals(listOf("connecting"), factory.calls)
        assertTrue(readyDrawn)
    }

    @Test
    fun `the conversation and composer show once connected, or while connecting with messages`() {
        assertTrue(showsConversation(SessionConnectionState.Ready, hasMessages = false))
        assertTrue(showsConversation(SessionConnectionState.Connecting, hasMessages = true))
        assertTrue(!showsConversation(SessionConnectionState.Connecting, hasMessages = false))
        assertTrue(!showsConversation(SessionConnectionState.Failed(message = "boom"), hasMessages = true))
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

    private fun sessionState() = AgentSessionState(
        connection = MutableStateFlow<SessionConnectionState>(SessionConnectionState.Ready),
        messages = MutableStateFlow(emptyList()),
        parentMessages = MutableStateFlow(emptyList()),
        status = MutableStateFlow<ThinkingStatus>(ThinkingStatus.Idle),
        hasMessages = MutableStateFlow(false),
        hasOlderMessages = MutableStateFlow(false),
        isOffline = MutableStateFlow(false),
        activeToolCalls = MutableStateFlow(emptyList()),
        session = MutableStateFlow(null),
        sendAction = { _, _, _ -> },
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
