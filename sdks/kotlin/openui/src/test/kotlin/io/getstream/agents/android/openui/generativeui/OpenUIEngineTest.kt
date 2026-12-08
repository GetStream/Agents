package io.getstream.agents.android.openui.generativeui

import androidx.lifecycle.Lifecycle
import io.getstream.agents.android.openui.lang.FunctionToolProvider
import io.getstream.agents.android.openui.lang.OpenUIValue
import io.getstream.agents.android.openui.rendering.openuiChatLibrary
import io.getstream.agents.android.ui.AIUIDocument
import io.getstream.agents.android.ui.AIUIFormat
import io.getstream.agents.android.ui.AIUIHost
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.milliseconds

internal class OpenUIEngineTest {

    @Test
    fun `a reply's queries refresh only while its view shows in the foreground`() = runTest {
        var calls = 0
        val tools = FunctionToolProvider(
            mapOf("list" to { _ -> calls++; OpenUIValue.Null }),
            minimumRefreshInterval = 10.milliseconds,
        )
        val host = AIUIHost(listOf(OpenUIRenderer())) {}
        val engine = OpenUIEngine(openuiChatLibrary, host, tools, scope = backgroundScope)
        val program = "root = Card([])\nq = Query(\"list\", {}, {rows: []}, 0.05)"

        assertNotNull(engine.content(AIUIDocument(AIUIFormat.OpenUI, content = program), "m1"))
        advanceTimeBy(500)
        runCurrent()
        // Not shown yet, or the host is gone: it fetched once and doesn't keep calling the tool.
        assertEquals(1, calls)

        val runtime = assertNotNull(engine.runtime("m1"))
        refreshWhileShown(runtime, Lifecycle.State.RESUMED)
        advanceTimeBy(160)
        runCurrent()
        assertTrue(calls >= 3)

        refreshWhileShown(runtime, Lifecycle.State.CREATED)
        val count = calls
        advanceTimeBy(500)
        runCurrent()
        assertEquals(count, calls)
    }
}
