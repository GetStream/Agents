package io.getstream.agents.android.openui.rendering

import androidx.compose.ui.text.LinkAnnotation
import io.getstream.agents.android.openui.utils.OpenUILink
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

internal class InlineMarkdownTest {

    @Test
    fun `bare web links are tappable`() {
        val text = inlineMarkdown("Docs at https://getstream.io/chat today")
        val links = text.getLinkAnnotations(0, text.length).map { (it.item as LinkAnnotation.Url).url }
        assertEquals(listOf("https://getstream.io/chat"), links)
    }

    @Test
    fun `plain text stays plain`() {
        val text = inlineMarkdown("Just a title")
        assertEquals("Just a title", text.text)
        assertTrue(text.getLinkAnnotations(0, text.length).isEmpty())
    }

    @Test
    fun `links that can't open show their text`() {
        val text = inlineMarkdown("[call](tel:123) or [site](https://getstream.io)")
        assertEquals("call or site", text.text)
        val links = text.getLinkAnnotations(0, text.length).map { (it.item as LinkAnnotation.Url).url }
        assertEquals(listOf("https://getstream.io"), links)
    }

    @Test
    fun `a host handler's links show as links`() {
        val text = inlineMarkdown("[call](tel:123)", canOpen = OpenUILink::isWellFormed)
        val links = text.getLinkAnnotations(0, text.length).map { (it.item as LinkAnnotation.Url).url }
        assertEquals(listOf("tel:123"), links)
    }
}
