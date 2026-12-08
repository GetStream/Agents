package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MessagePartsTest {

    @Test
    fun emitsOrderedTextReasoningToolUiAndSourceParts() {
        val parts = parseMessageParts(
            rawSteps = listOf(
                "ai_reasoning" to mapOf(
                    "id" to "r1",
                    "text" to "Checking docs and live weather.",
                    "status" to "completed",
                    "duration_ms" to 850L,
                ),
                "ai_tool_call" to mapOf(
                    "id" to "tc-1",
                    "name" to "web_search",
                    "display_title" to "Searching the web",
                    "status" to "completed",
                    "duration_ms" to 420L,
                ),
            ),
            text = "Amsterdam is 18°C and sunny.",
            customData = mapOf(
                "ai_ui" to mapOf(
                    "v" to 1,
                    "format" to "openui",
                    "version" to "1.0",
                    "status" to "complete",
                    "content" to "root = Card([hdr])",
                ),
                "support_message" to mapOf(
                    "sources" to listOf(
                        mapOf(
                            "id" to "src-1",
                            "title" to "KNMI Weather",
                            "url" to "https://www.knmi.nl/nederland-nu/weer",
                            "citation" to "18°C with clear skies",
                        ),
                    ),
                ),
            ),
        )

        assertEquals(5, parts.size)

        val reasoning = assertIs<MessagePart.Reasoning>(parts[0])
        assertEquals("r1", reasoning.id)
        assertEquals("Checking docs and live weather.", reasoning.text)
        assertFalse(reasoning.isStreaming)
        assertEquals(850L, reasoning.durationMs)

        val tool = assertIs<MessagePart.Tool>(parts[1])
        assertEquals("tc-1", tool.call.id)
        assertEquals("web_search", tool.call.name)
        assertEquals(ToolCallStatus.Completed, tool.call.status)

        val text = assertIs<MessagePart.Text>(parts[2])
        assertEquals("Amsterdam is 18°C and sunny.", text.text)

        val ui = assertIs<MessagePart.UI>(parts[3])
        assertEquals("openui", ui.format)
        assertEquals("1.0", ui.version)
        assertEquals("root = Card([hdr])", ui.content)
        assertFalse(ui.isStreaming)

        val source = assertIs<MessagePart.Source>(parts[4])
        assertEquals("src-1", source.id)
        assertEquals("KNMI Weather", source.title)
        assertEquals("https://www.knmi.nl/nederland-nu/weer", source.url)
        assertEquals("18°C with clear skies", source.citation)
    }

    @Test
    fun omitsTextPartWhenMessageTextIsEmpty() {
        val parts = parseMessageParts(
            rawSteps = emptyList(),
            text = "",
            customData = mapOf(
                "ai_ui" to mapOf(
                    "format" to "a2ui",
                    "status" to "streaming",
                    "content" to "[{\"createSurface\":{}}]",
                ),
            ),
        )

        assertEquals(1, parts.size)
        val ui = assertIs<MessagePart.UI>(parts[0])
        assertEquals("a2ui", ui.format)
        assertTrue(ui.isStreaming)
        assertNull(ui.version)
    }

    @Test
    fun ignoresUiPayloadWithoutFormat() {
        val parts = parseMessageParts(
            rawSteps = emptyList(),
            text = "Plain answer",
            customData = mapOf("ai_ui" to mapOf("status" to "completed", "content" to "root = Card([])")),
        )

        assertEquals(1, parts.size)
        assertIs<MessagePart.Text>(parts[0])
    }

    @Test
    fun ignoresUiPayloadWithoutContent() {
        val parts = parseMessageParts(
            rawSteps = emptyList(),
            text = "Plain answer",
            customData = mapOf(
                "ai_ui" to mapOf(
                    "format" to "openui",
                    "status" to "streaming",
                    "content" to "   ",
                ),
            ),
        )

        assertEquals(1, parts.size)
        assertIs<MessagePart.Text>(parts[0])
    }

    @Test
    fun keepsTheUiPayloadAsItCameWithItsVersionField() {
        val payload = mapOf(
            "v" to 2,
            "format" to "a2ui",
            "version" to "1.0",
            "status" to "complete",
            "content" to "[{\"createSurface\":{}}]",
            "layout" to mapOf("inline" to true),
        )
        val parts = parseMessageParts(
            rawSteps = emptyList(),
            text = "Here is your order.",
            customData = mapOf("ai_ui" to payload),
        )

        val ui = assertIs<MessagePart.UI>(parts.single { it is MessagePart.UI })
        assertEquals(payload, ui.raw)
    }

    @Test
    fun deduplicatesSourcesAcrossStepsAndSupportMessageAndSkipsInvalidEntries() {
        val parts = parseMessageParts(
            rawSteps = listOf(
                "ai_source" to mapOf(
                    "id" to "doc-1",
                    "title" to "Stream Agents Docs",
                    "url" to "https://getstream.io/agents/docs/",
                ),
            ),
            customData = mapOf(
                "support_message" to mapOf(
                    "sources" to listOf(
                        mapOf(
                            "id" to "doc-1",
                            "title" to "Duplicate Entry",
                            "url" to "https://getstream.io/agents/docs/",
                        ),
                        mapOf(
                            "id" to "doc-2",
                            "url" to "https://getstream.io/video/",
                        ),
                        mapOf(
                            "id" to "invalid-no-url",
                            "title" to "Missing URL",
                        ),
                    ),
                ),
            ),
        )

        assertEquals(2, parts.size)
        val first = assertIs<MessagePart.Source>(parts[0])
        assertEquals("doc-1", first.id)
        assertEquals("Stream Agents Docs", first.title)

        val second = assertIs<MessagePart.Source>(parts[1])
        assertEquals("doc-2", second.id)
        assertEquals("https://getstream.io/video/", second.title)
        assertEquals("https://getstream.io/video/", second.url)
        assertNull(second.citation)
    }
}
