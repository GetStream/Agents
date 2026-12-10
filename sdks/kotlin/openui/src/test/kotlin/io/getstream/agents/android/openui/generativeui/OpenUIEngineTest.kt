package io.getstream.agents.android.openui.generativeui

import androidx.lifecycle.Lifecycle
import io.getstream.agents.android.openui.lang.FunctionToolProvider
import io.getstream.agents.android.openui.lang.OpenUIError
import io.getstream.agents.android.openui.lang.OpenUIValue
import io.getstream.agents.android.openui.rendering.openuiChatLibrary
import io.getstream.agents.android.ui.AIUIComponentDefinition
import io.getstream.agents.android.ui.AIUIDocument
import io.getstream.agents.android.ui.AIUIFormat
import io.getstream.agents.android.ui.AIUIHost
import io.getstream.agents.android.ui.AIUIParameter
import io.getstream.agents.android.ui.AIUIParameterType
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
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

    @Test
    fun `each problem with a reply's program is reported once`() = runTest {
        val reported = mutableListOf<OpenUIError>()
        val host = AIUIHost(listOf(OpenUIRenderer())) {}
        val engine = OpenUIEngine(
            openuiChatLibrary,
            host,
            FunctionToolProvider(emptyMap()),
            onError = { error, _ -> reported += error },
            scope = backgroundScope,
        )

        engine.content(AIUIDocument(AIUIFormat.OpenUI, content = "root = Card([Ghost(\"x\")])"), "m1")
        engine.receive(AIUIDocument(AIUIFormat.OpenUI, content = "root = Card([Ghost(\"x\"), Phantom(\"y\")])"), "m1")
        assertEquals(
            listOf("Ghost", "Phantom"),
            reported.filter { it.code == "unknown-component" }.map { it.component },
        )

        // Prose has no root, so its runtime starts again each time the reply shows.
        reported.clear()
        val prose = AIUIDocument(AIUIFormat.OpenUI, content = "just some text")
        assertNull(engine.content(prose, "m2"))
        val first = reported.toList()
        assertNull(engine.content(prose, "m2"))
        assertEquals(1, first.count { it.code == "parse-failed" })
        assertEquals(first, reported)
    }

    @Test
    fun `an app component's arguments fit once its required parameters are there with their types`() {
        val definition = AIUIComponentDefinition(
            name = "place_card",
            description = "A place.",
            parameters = listOf(
                AIUIParameter.required("title", AIUIParameterType.String),
                AIUIParameter.optional("rating", AIUIParameterType.Number),
                AIUIParameter.optional(
                    "place",
                    AIUIParameterType.obj(listOf(AIUIParameter.required("lat", AIUIParameterType.Number))),
                ),
            ),
        )

        assertFalse(fits(emptyMap(), definition))
        assertFalse(fits(mapOf("title" to null), definition))
        assertFalse(fits(mapOf("title" to 3), definition))
        assertTrue(fits(mapOf("title" to "Ohrid", "rating" to null), definition))
        assertTrue(fits(mapOf("title" to "Ohrid", "rating" to 4.5, "place" to mapOf("lat" to 41)), definition))
        assertFalse(fits(mapOf("title" to "Ohrid", "rating" to "high"), definition))
        assertFalse(fits(mapOf("title" to "Ohrid", "place" to emptyMap<String, Any?>()), definition))
    }

    @Test
    fun `a date parameter fits only a day or a moment the calendar has`() {
        val definition = AIUIComponentDefinition(
            name = "trip",
            description = "A trip.",
            parameters = listOf(
                AIUIParameter.required("day", AIUIParameterType.Date),
                AIUIParameter.optional("leaves", AIUIParameterType.DateTime),
            ),
        )
        fun fitsTrip(day: String, leaves: String? = null) = fits(mapOf("day" to day, "leaves" to leaves), definition)

        assertTrue(fitsTrip("2026-12-09"))
        assertTrue(fitsTrip("2028-02-29", leaves = "2026-12-09T08:30:00Z"))
        assertTrue(fitsTrip("2026-12-09", leaves = "2026-12-09 08:30:00.250+01:00"))
        assertFalse(fitsTrip("tomorrow"))
        assertFalse(fitsTrip("2026-02-29"))
        assertFalse(fitsTrip("2026-13-01"))
        assertFalse(fitsTrip("2026-12-9"))
        assertFalse(fitsTrip("2026-12-09", leaves = "2026-12-09T24:00:00Z"))
        assertFalse(fitsTrip("2026-12-09", leaves = "2026-12-09T08:30:00"))
    }

    @Test
    fun `an app component that doesn't fit a finished reply is reported once`() = runTest {
        val reported = mutableListOf<Pair<OpenUIError, String>>()
        val host = AIUIHost(listOf(OpenUIRenderer())) {}
        val engine = OpenUIEngine(
            openuiChatLibrary,
            host,
            FunctionToolProvider(emptyMap()),
            onError = { error, messageId -> reported += error to messageId },
            scope = backgroundScope,
        )

        engine.reportMisfit("place_card", "m1")
        engine.reportMisfit("place_card", "m1")
        engine.reportMisfit("place_card", "m2")

        assertEquals(listOf("m1", "m2"), reported.map { it.second })
        assertTrue(reported.all { it.first.code == "type-mismatch" && it.first.component == "place_card" })
    }
}
