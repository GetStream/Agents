package io.getstream.agents.android.ui

import androidx.compose.runtime.AbstractApplier
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Composition
import androidx.compose.runtime.Recomposer
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job

class SessionComponentFactoryTest {

    private class RecordingFactory : SessionComponentFactory {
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

    private object NoOpApplier : AbstractApplier<Unit>(Unit) {
        override fun insertTopDown(index: Int, instance: Unit) = Unit
        override fun insertBottomUp(index: Int, instance: Unit) = Unit
        override fun remove(index: Int, count: Int) = Unit
        override fun move(from: Int, to: Int, count: Int) = Unit
        override fun onClear() = Unit
    }

    private fun compose(content: @Composable () -> Unit) {
        val recomposer = Recomposer(Dispatchers.Unconfined + Job())
        val composition = Composition(NoOpApplier, recomposer)
        // Not disposed: disposing traces through android.os.Trace, which is a stub on the JVM.
        try {
            composition.setContent(content)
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
}
