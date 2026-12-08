package io.getstream.agents.android.ui

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

internal class AIUIDocumentTest {

    @Test
    fun `a document reads its format, version, status and content`() {
        val document = AIUIDocument.from(
            mapOf(
                "ai_ui" to mapOf(
                    "v" to 1,
                    "format" to "openui",
                    "version" to "1.0",
                    "status" to "streaming",
                    "content" to "root = Card([title])",
                ),
                "generating" to true,
            ),
        )!!

        assertEquals(AIUIFormat.OpenUI, document.format)
        assertEquals("1.0", document.version)
        assertTrue(document.isStreaming)
        assertEquals("root = Card([title])", document.text)
    }

    @Test
    fun `a finished document in JSON has no text`() {
        val content = listOf(mapOf("deleteSurface" to mapOf("surfaceId" to "s1")))
        val document = AIUIDocument.from(
            mapOf("ai_ui" to mapOf("format" to "a2ui", "status" to "complete", "content" to content)),
        )!!

        assertEquals(AIUIFormat.A2UI, document.format)
        assertNull(document.version)
        assertFalse(document.isStreaming)
        assertNull(document.text)
        assertEquals(content, document.content)
    }

    @Test
    fun `a message without a document it can read has none`() {
        assertNull(AIUIDocument.from(emptyMap()))
        assertNull(AIUIDocument.from(mapOf("ai_ui" to "root = Card([])")))
        assertNull(AIUIDocument.from(mapOf("ai_ui" to mapOf("content" to "root = Card([])"))))
        assertNull(AIUIDocument.from(mapOf("ai_ui" to mapOf("format" to "", "content" to "x"))))
        assertNull(AIUIDocument.from(mapOf("ai_ui" to mapOf("format" to "openui", "content" to null))))
        // A newer field may mean something else.
        assertNull(AIUIDocument.from(mapOf("ai_ui" to mapOf("v" to 2, "format" to "openui", "content" to "x"))))
    }

    @Test
    fun `a format is an open set`() {
        val document = AIUIDocument.from(
            mapOf("ai_ui" to mapOf("format" to "acme-cards", "version" to "", "content" to emptyMap<String, Any?>())),
        )!!

        assertEquals(AIUIFormat("acme-cards"), document.format)
        assertEquals("acme-cards", document.format.toString())
        assertEquals(listOf("openui", "a2ui"), listOf(AIUIFormat.OpenUI, AIUIFormat.A2UI).map { it.rawValue })
        // An empty version is none, and a document without a status is finished.
        assertNull(document.version)
        assertFalse(document.isStreaming)
    }

    @Test
    fun `an action is the JSON an agent reads`() {
        val action = AIUIAction(
            messageId = "m1",
            format = AIUIFormat.OpenUI,
            name = "ask_about",
            label = "Tell me more about St. Naum",
            payload = mapOf("title" to "Monastery of Saint Naum"),
        )

        assertEquals(
            mapOf(
                "v" to 1,
                "message_id" to "m1",
                "format" to "openui",
                "name" to "ask_about",
                "payload" to mapOf("title" to "Monastery of Saint Naum"),
            ),
            action.json,
        )
        assertEquals(mapOf("ai_ui_action" to action.json), action.customData)
    }

    @Test
    fun `an action's custom data is a message's extra data`() {
        val action = AIUIAction(messageId = "m1", format = AIUIFormat.A2UI, name = "submit", label = "Send")

        // The type of Message.extraData, which this module doesn't depend on.
        val extraData: Map<String, Any> = action.customData

        assertEquals(mapOf("ai_ui_action" to action.json), extraData)
    }

    @Test
    fun `a UI part's OpenUI program stays text`() {
        val part = MessagePart.UI(format = "openui", content = "[root]", isStreaming = true, version = "1.0")

        val document = AIUIDocument.from(part)

        assertEquals(AIUIDocument(AIUIFormat.OpenUI, version = "1.0", isStreaming = true, content = "[root]"), document)
    }

    @Test
    fun `a UI part's JSON is read once while its text stays the same`() {
        // A new string each time, as each message list update brings.
        val content = { StringBuilder("{\"createSurface\":{\"surfaceId\":\"s1\"}}").toString() }

        val first = AIUIDocument.from(MessagePart.UI(format = "a2ui", content = content())).content
        val second = AIUIDocument.from(MessagePart.UI(format = "a2ui", content = content())).content

        assertEquals(mapOf("createSurface" to mapOf("surfaceId" to "s1")), first)
        assertSame(first, second)
    }

    @Test
    fun `a UI part's JSON is read whole, and anything else stays text`() {
        val list = AIUIDocument.from(MessagePart.UI(format = "a2ui", content = "[{\"deleteSurface\":{\"surfaceId\":\"s1\"}}]"))
        val stream = "{\"a\":1}\n{\"b\":2}"
        val partial = "{\"createSurface\":{"

        assertEquals(listOf(mapOf("deleteSurface" to mapOf("surfaceId" to "s1"))), list.content)
        assertEquals(stream, AIUIDocument.from(MessagePart.UI(format = "a2ui", content = stream)).content)
        assertEquals(partial, AIUIDocument.from(MessagePart.UI(format = "a2ui", content = partial)).content)
        assertNull(AIUIDocument.from(MessagePart.UI(format = "a2ui", content = "x", version = "")).version)
    }

    @Test
    fun `a message shows the UI of its last UI part`() {
        val message = AIMessage(
            id = "m1",
            role = MessageRole.Assistant,
            parts = listOf(
                MessagePart.UI(format = "openui", content = "first"),
                MessagePart.Text("Here you go"),
                MessagePart.UI(format = "openui", content = "second"),
            ),
        )

        assertEquals("second", message.uiDocument?.text)
        assertNull(message.copy(parts = listOf(MessagePart.Text("Hi"))).uiDocument)
    }
}
