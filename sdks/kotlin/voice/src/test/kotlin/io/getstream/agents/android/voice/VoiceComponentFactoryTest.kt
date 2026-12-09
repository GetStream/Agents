package io.getstream.agents.android.voice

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
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import io.getstream.agents.android.core.AgentEvent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlin.test.Test
import kotlin.test.assertEquals

class VoiceComponentFactoryTest {

    // Takes the nodes the screen's spacers emit and keeps none of them.
    private object NoOpApplier : AbstractApplier<Any>(Unit) {
        override fun insertTopDown(index: Int, instance: Any) = Unit
        override fun insertBottomUp(index: Int, instance: Any) = Unit
        override fun remove(index: Int, count: Int) = Unit
        override fun move(from: Int, to: Int, count: Int) = Unit
        override fun onClear() = Unit
    }

    private object ResumedOwner : LifecycleOwner {
        override val lifecycle: Lifecycle = LifecycleRegistry.createUnsafe(this).apply {
            currentState = Lifecycle.State.RESUMED
        }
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
                CompositionLocalProvider(
                    LocalLifecycleOwner provides ResumedOwner,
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
    fun `a pending tool call is drawn by the factory's ToolApproval`() {
        val decided = mutableListOf<Pair<String, Boolean>>()
        val approval = VoiceToolApproval(id = "call-1", title = "Book a table")
        val state = VoiceState.preview(
            pendingApproval = approval,
            onDecideTool = { id, allowed -> decided += id to allowed },
        )
        val drawn = mutableListOf<VoiceToolApproval>()
        val factory = object : VoiceComponentFactory {
            @Composable
            override fun ToolApproval(params: VoiceToolApprovalParams) {
                drawn += params.approval
                params.onDecide(true)
            }
        }

        compose { VoiceFeedbackSlot(state = state, factory = factory) }

        assertEquals(listOf(approval), drawn)
        assertEquals(listOf("call-1" to true), decided)
    }

    @Test
    fun `the agent's tool calls are drawn by the factory's ToolCalls, and nothing for none`() {
        val calls = listOf(
            VoiceToolCall(id = "c1", title = "Look up order", status = AgentEvent.ToolCallState.Status.Success, durationMs = 840),
            VoiceToolCall(id = "c2", title = "Check stock", status = AgentEvent.ToolCallState.Status.InProgress),
        )
        val drawn = mutableListOf<List<VoiceToolCall>>()
        val factory = object : VoiceComponentFactory {
            @Composable
            override fun ToolCalls(params: VoiceToolCallsParams) {
                drawn += params.toolCalls
            }
        }

        compose { VoiceFeedbackSlot(state = VoiceState.preview(toolCalls = calls), factory = factory) }
        compose { VoiceFeedbackSlot(state = VoiceState.preview(), factory = factory) }

        assertEquals(listOf(calls), drawn)
    }

    @Test
    fun `the screen's componentFactory wins over the local one, which stays when it is null`() {
        val local = object : VoiceComponentFactory {}
        val given = object : VoiceComponentFactory {}
        val seen = mutableListOf<VoiceComponentFactory>()

        compose {
            CompositionLocalProvider(LocalVoiceComponentFactory provides local) {
                WithVoiceComponentFactory(given) { seen += LocalVoiceComponentFactory.current }
                WithVoiceComponentFactory(null) { seen += LocalVoiceComponentFactory.current }
            }
        }

        assertEquals(listOf(given, local), seen)
    }
}
