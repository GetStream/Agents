package io.getstream.agents.android.ui

import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class TextRevealTest {

    @Test
    fun eachStepShowsHalfOfTheBacklogAndAtLeastOneCharacter() {
        val target = "a".repeat(60)
        assertEquals(30, revealStep("", target).length)
        assertEquals(55, revealStep("a".repeat(50), target).length)
        assertEquals(59, revealStep("a".repeat(58), target).length)
        assertEquals(target, revealStep("a".repeat(59), target))
        assertEquals(target, revealStep(target, target))
    }

    @Test
    fun aLongBacklogCatchesUpWithinAboutASecond() {
        // About 300 words that arrived at once.
        val target = "word ".repeat(300)
        var shown = ""
        var steps = 0
        while (shown != target) {
            shown = revealStep(shown, target)
            steps++
        }
        // Ten steps a second.
        assertTrue(steps <= 15, "took $steps steps")
    }

    @Test
    fun aSurrogatePairIsNeverSplit() {
        val target = "😀".repeat(12)
        var shown = ""
        while (shown != target) {
            shown = revealStep(shown, target)
            assertFalse(Character.isHighSurrogate(shown.last()))
        }
    }

    @Test
    fun reasoningIsOpenWhileStreamingAndFoldsUnlessThePersonChose() {
        assertTrue(reasoningOpens(choice = null, isStreaming = true))
        assertFalse(reasoningOpens(choice = null, isStreaming = false))
        assertTrue(reasoningOpens(choice = true, isStreaming = false))
        assertFalse(reasoningOpens(choice = false, isStreaming = true))
    }

    @Test
    fun theThinkingClockCountsWholeSecondsOnceOneHasPassed() {
        assertNull(thinkingElapsedText(0L))
        assertNull(thinkingElapsedText(999L))
        assertEquals("1s", thinkingElapsedText(1_000L))
        assertEquals("7s", thinkingElapsedText(7_900L))
        assertEquals("59s", thinkingElapsedText(59_999L))
        assertEquals("1m 05s", thinkingElapsedText(65_000L))
        assertEquals("2m 30s", thinkingElapsedText(150_400L))
    }

    @Test
    fun liveReasoningFollowsOnlyWhileTheReaderIsNearItsEnd() {
        assertTrue(isAtScrollEnd(value = 500, maxValue = 500, slop = 24))
        assertTrue(isAtScrollEnd(value = 480, maxValue = 500, slop = 24))
        assertFalse(isAtScrollEnd(value = 300, maxValue = 500, slop = 24))
        assertTrue(isAtScrollEnd(value = 0, maxValue = 0, slop = 24))
    }

    @Test
    fun reasoningShowsItsInlineMarkdownAndKeepsTheMarkersItCannotClose() {
        val code = SpanStyle(fontFamily = FontFamily.Monospace)
        val link = SpanStyle(textDecoration = TextDecoration.Underline)

        val styled = inlineMarkdown("**Plan** the *answer* with `grep` and [docs](https://getstream.io)", code, link)
        assertEquals("Plan the answer with grep and docs", styled.text)
        val bold = styled.spanStyles.single { it.item.fontWeight == FontWeight.SemiBold }
        assertEquals("Plan", styled.text.substring(bold.start, bold.end))
        val italic = styled.spanStyles.single { it.item.fontStyle == FontStyle.Italic }
        assertEquals("answer", styled.text.substring(italic.start, italic.end))
        val codeSpan = styled.spanStyles.single { it.item.fontFamily == FontFamily.Monospace }
        assertEquals("grep", styled.text.substring(codeSpan.start, codeSpan.end))
        val linkRange = styled.getLinkAnnotations(0, styled.length).single()
        assertEquals("https://getstream.io", (linkRange.item as LinkAnnotation.Url).url)
        assertEquals("docs", styled.text.substring(linkRange.start, linkRange.end))

        // Still streaming, snake_case, and arithmetic stay as they are.
        assertEquals("**Plan the", inlineMarkdown("**Plan the", code, link).text)
        assertEquals("read snake_case_name", inlineMarkdown("read snake_case_name", code, link).text)
        assertEquals("2 * 3 * 4", inlineMarkdown("2 * 3 * 4", code, link).text)
        // Emphasis never runs across lines.
        assertEquals("*one\ntwo*", inlineMarkdown("*one\ntwo*", code, link).text)
    }

    @Test
    fun aLinkThatCannotOpenShowsItsTextWithoutALink() {
        val styled = inlineMarkdown("[run](javascript:alert(1))", SpanStyle(), SpanStyle())
        assertTrue(styled.getLinkAnnotations(0, styled.length).isEmpty())
    }
}
