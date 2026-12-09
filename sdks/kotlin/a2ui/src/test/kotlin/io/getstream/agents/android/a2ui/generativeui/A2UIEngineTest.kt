package io.getstream.agents.android.a2ui.generativeui

import io.getstream.agents.android.a2ui.core.RendererError
import io.getstream.agents.android.ui.AIUIComponentDefinition
import io.getstream.agents.android.ui.AIUIDocument
import io.getstream.agents.android.ui.AIUIFormat
import io.getstream.agents.android.ui.AIUIHost
import io.getstream.agents.android.ui.AIUIParameter
import io.getstream.agents.android.ui.AIUIParameterType
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.SupervisorJob
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

internal class A2UIEngineTest {

    private val errors = mutableListOf<A2UIError>()
    private val renderer = A2UIRenderer()
    private val engine = A2UIEngine(
        renderer = renderer,
        host = AIUIHost(listOf(renderer)) {},
        onError = { error, _ -> errors.add(error) },
        schedule = { _, _ -> },
        scope = CoroutineScope(SupervisorJob()),
    )

    private fun surface(id: String) = mapOf(
        "version" to "1.0",
        "createSurface" to mapOf(
            "surfaceId" to id,
            "components" to listOf(mapOf("id" to "root", "component" to "Text", "text" to "Hello")),
        ),
    )

    private fun surfaceLine(id: String) =
        """{"version": "1.0", "createSurface": {"surfaceId": "$id", "components": """ +
            """[{"id": "root", "component": "Text", "text": "Hello"}]}}"""

    private fun document(content: Any?, isStreaming: Boolean = false) =
        AIUIDocument(AIUIFormat.A2UI, isStreaming = isStreaming, content = content)

    @Test
    fun `a reply's problem is reported once though a rewrite applies its messages again`() {
        engine.content(document(listOf("not an object", surface("a"))), "m1")
        engine.receive(document(listOf("not an object", surface("b"))), "m1")
        engine.receive(document(listOf("not an object", surface("a"))), "m1")

        assertEquals(
            listOf("Message 1 of the reply isn't a JSON object."),
            errors.map { it.message }.filter { it.startsWith("Message") },
        )
        assertEquals(setOf("a"), engine.reply("m1")!!.processor.surfaces.keys)
    }

    @Test
    fun `a finished reply that ends in the middle of a message reports it once`() {
        val text = surfaceLine("a") + "\n" + """{"version": "1.0", "createSurface": {"surfaceId": "b""""

        engine.content(document(text, isStreaming = true), "m1")
        assertTrue(errors.isEmpty())

        engine.receive(document(text), "m1")
        engine.content(document(text), "m1")
        engine.receive(document(text), "m1")

        assertEquals(1, errors.size)
        assertEquals(RendererError.VALIDATION_FAILED, errors.single().code)
        assertEquals("The reply ends in the middle of a message, which is left out.", errors.single().message)
        assertEquals(setOf("a"), engine.reply("m1")!!.processor.surfaces.keys)
    }

    @Test
    fun `a finished reply whose messages are complete reports nothing`() {
        engine.content(document(surfaceLine("a") + "\n"), "m1")

        assertTrue(errors.isEmpty())
    }

    @Test
    fun `a reply's text is followed as it grows`() {
        val text = surfaceLine("a") + "\n" + surfaceLine("b")

        engine.content(document(surfaceLine("a") + "\n" + surfaceLine("b").take(20), isStreaming = true), "m1")
        assertEquals(setOf("a"), engine.reply("m1")!!.processor.surfaces.keys)

        engine.receive(document(text), "m1")
        assertEquals(setOf("a", "b"), engine.reply("m1")!!.processor.surfaces.keys)

        // Text that doesn't carry on from the last starts the surfaces again.
        engine.receive(document(surfaceLine("c")), "m1")
        assertEquals(setOf("c"), engine.reply("m1")!!.processor.surfaces.keys)
        assertTrue(errors.isEmpty())
    }

    @Test
    fun `an app component's arguments fit once its required parameters are there with their types`() {
        val definition = AIUIComponentDefinition(
            name = "place_card",
            description = "A place.",
            parameters = listOf(
                AIUIParameter.required("title", AIUIParameterType.String),
                AIUIParameter.optional("rating", AIUIParameterType.Integer),
                AIUIParameter.optional("kind", AIUIParameterType.enumeration(listOf("city", "lake"))),
                AIUIParameter.optional("tags", AIUIParameterType.array(AIUIParameterType.String)),
            ),
        )

        assertFalse(PortableComponents.fits(emptyMap(), definition))
        assertFalse(PortableComponents.fits(mapOf("title" to 3L), definition))
        assertTrue(PortableComponents.fits(mapOf("title" to "Ohrid"), definition))
        assertTrue(PortableComponents.fits(mapOf("title" to "Ohrid", "rating" to 5L, "kind" to "lake"), definition))
        assertTrue(PortableComponents.fits(mapOf("title" to "Ohrid", "rating" to 5.0), definition))
        assertFalse(PortableComponents.fits(mapOf("title" to "Ohrid", "rating" to 4.5), definition))
        assertFalse(PortableComponents.fits(mapOf("title" to "Ohrid", "kind" to "sea"), definition))
        assertFalse(PortableComponents.fits(mapOf("title" to "Ohrid", "tags" to listOf("old", 2L)), definition))
        assertTrue(PortableComponents.fits(mapOf("title" to "Ohrid", "tags" to listOf("old")), definition))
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
        fun fits(day: String, leaves: String? = null) =
            PortableComponents.fits(mapOf("day" to day, "leaves" to leaves), definition)

        assertTrue(fits("2026-12-09"))
        assertTrue(fits("2028-02-29", leaves = "2026-12-09T08:30:00Z"))
        assertTrue(fits("2026-12-09", leaves = "2026-12-09 08:30:00.250+01:00"))
        assertFalse(fits("tomorrow"))
        assertFalse(fits("2026-02-29"))
        assertFalse(fits("2026-13-01"))
        assertFalse(fits("2026-12-9"))
        assertFalse(fits("2026-12-09", leaves = "2026-12-09T24:00:00Z"))
        assertFalse(fits("2026-12-09", leaves = "2026-12-09T08:30:00"))
    }

    @Test
    fun `an app component that doesn't fit a finished reply is reported once`() {
        engine.content(document(surfaceLine("a") + "\n"), "m1")
        val reply = engine.reply("m1")!!

        reply.report(A2UIEngine.misfit("PlaceCard", "card", "a"))
        reply.report(A2UIEngine.misfit("PlaceCard", "card", "a"))
        reply.report(A2UIEngine.misfit("PlaceCard", "other", "a"))

        assertEquals(listOf("card", "other"), errors.map { it.message.substringAfter("'").substringBefore("'") })
        assertTrue(errors.all { it.code == RendererError.VALIDATION_FAILED && it.surfaceId == "a" })
    }
}
