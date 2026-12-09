package io.getstream.agents.android.ui

import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import io.getstream.agents.android.core.StreamAgents
import java.util.concurrent.TimeUnit
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNotSame
import kotlin.test.assertNull
import kotlin.test.assertSame
import org.junit.After
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Where [rememberAgentSessionState] keeps a conversation, in a real Activity with a real
 * composition, against a loopback router that records what it was told.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class RememberAgentSessionStateTest {

    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private val server = LocalAgentServer()
    private val agents = StreamAgents(url = server.url, customerId = "acme")

    @After
    fun tearDown() {
        agents.close()
        server.close()
    }

    @Test
    fun twoChatsOnOneActivityKeepStatesOfTheirOwn() {
        var first: AgentSessionState? = null
        var second: AgentSessionState? = null
        compose.setContent {
            Chat { first = it }
            Chat { second = it }
        }

        until { first?.session?.value != null && second?.session?.value != null }
        assertNotSame(first, second)
        assertNotSame(first!!.session.value, second!!.session.value)
    }

    @Test
    fun chatsDrawnFromOneCallSiteKeepStatesOfTheirOwn() {
        val states = arrayOfNulls<AgentSessionState>(2)
        compose.setContent {
            repeat(2) { index -> Chat { states[index] = it } }
        }

        until { states.all { it?.session?.value != null } }
        assertNotSame(states[0], states[1])
    }

    @Test
    fun aChatThatLeavesTheCompositionClosesItsSession() {
        var shown by mutableStateOf(true)
        var state: AgentSessionState? = null
        compose.setContent {
            if (shown) Chat { state = it }
        }
        until { state?.session?.value != null }

        shown = false

        until { stops() == 1 }
        assertNull(state!!.session.value)
    }

    @Test
    fun aConfigurationChangeKeepsTheChatOpen() {
        var state: AgentSessionState? = null
        var disposed = 0
        val content: @Composable () -> Unit = {
            DisposableEffect(Unit) { onDispose { disposed += 1 } }
            Chat { state = it }
        }
        compose.setContent(content)
        until { state?.session?.value != null }
        val before = state!!
        state = null

        compose.activityRule.scenario.recreate()
        compose.activityRule.scenario.onActivity { it.setContent(content = content) }

        until { state != null }
        assertEquals(1, disposed, "the composition was not torn down, so this tested nothing")
        assertSame(before, state)
        assertNotNull(before.session.value)
        assertEquals(0, stops())
    }

    @Test
    fun anOwnerBetweenTheChatAndTheActivityKeepsTheChatUntilItIsCleared() {
        // What a navigation back stack entry is to the screen it holds.
        val entry = object : ViewModelStoreOwner {
            override val viewModelStore = ViewModelStore()
        }
        var shown by mutableStateOf(true)
        var left = false
        var state: AgentSessionState? = null
        compose.setContent {
            CompositionLocalProvider(LocalViewModelStoreOwner provides entry) {
                if (shown) {
                    DisposableEffect(Unit) { onDispose { left = true } }
                    Chat { state = it }
                }
            }
        }
        until { state?.session?.value != null }
        val first = state!!

        // Navigating on from the entry leaves it on the back stack, and back to it shows it again.
        shown = false
        until { left }
        assertNotNull(first.session.value)
        state = null
        shown = true
        until { state != null }
        assertSame(first, state)

        // Popping the entry clears its store.
        entry.viewModelStore.clear()
        assertNull(first.session.value)
        until { stops() == 1 }
    }

    @Test
    fun aNewKeyInTheSamePlaceClosesTheOldChatAndOpensAnother() {
        var key by mutableStateOf("a")
        var state: AgentSessionState? = null
        compose.setContent {
            Chat(key) { state = it }
        }
        until { state?.session?.value != null }
        val first = state!!

        key = "b"

        until { state !== first && state.session.value != null }
        assertNull(first.session.value)
        until { stops() == 1 }
    }

    @Composable
    private fun Chat(key: String = "stream-ai-session", onState: (AgentSessionState) -> Unit) {
        onState(rememberAgentSessionState(key = key) { agents.agent("concierge").chat() })
    }

    /** How many times the router was told to stop a session: on its socket, or over HTTP. */
    private fun stops(): Int = server.requests.count {
        (it.method == "SOCKET" && it.body.contains("\"type\":\"close\"")) ||
            (it.method == "POST" && it.path.endsWith("/stop"))
    }

    /**
     * Waits up to five seconds for [condition], letting the main looper and the composition run
     * in between: `waitUntil` advances only the composition's clock, while the state's coroutines
     * resume on the main looper.
     */
    private fun until(condition: () -> Boolean) {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
        while (!condition()) {
            check(System.nanoTime() < deadline) { "Timed out" }
            compose.waitForIdle()
            Thread.sleep(10)
        }
    }
}
