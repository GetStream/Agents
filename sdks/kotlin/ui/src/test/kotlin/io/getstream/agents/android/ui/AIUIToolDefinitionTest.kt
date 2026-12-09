package io.getstream.agents.android.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

internal class AIUIToolDefinitionTest {

    private val schema = mapOf(
        "type" to "object",
        "properties" to mapOf("day" to mapOf("type" to "string")),
        "required" to listOf("day"),
    )

    @Test
    fun `a tool that only names itself describes nothing and is not read-only`() {
        val definition = AIUIToolDefinition("calendar")

        assertEquals("", definition.description)
        assertNull(definition.inputSchema)
        assertEquals(false, definition.isReadOnly)
        assertEquals(
            mapOf("name" to "calendar", "annotations" to mapOf("readOnlyHint" to false)),
            definition.toJson(),
        )
    }

    @Test
    fun `a tool's definition has its name, description, schema and read-only hint`() {
        val definition = AIUIToolDefinition("calendar", "The person's events on a day.", schema, isReadOnly = true)

        assertEquals(
            mapOf(
                "name" to "calendar",
                "description" to "The person's events on a day.",
                "inputSchema" to schema,
                "annotations" to mapOf("readOnlyHint" to true),
            ),
            definition.toJson(),
        )
    }

    @Test
    fun `a definition reads back what it writes, and a tool described for MCP`() {
        val definition = AIUIToolDefinition("calendar", "Events.", schema, isReadOnly = true)

        assertEquals(definition, AIUIToolDefinition.fromJsonString(definition.toJsonString()))
        assertEquals(
            AIUIToolDefinition("search", "Finds things."),
            AIUIToolDefinition.fromJsonString("""{"name":"search","description":"Finds things.","title":"Search"}"""),
        )
        assertNull(AIUIToolDefinition.fromJson(mapOf("description" to "No name")))
        assertNull(AIUIToolDefinition.fromJsonString("not json"))
    }
}
