package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class TextRevealTest {

    @Test
    fun eachFrameShowsASixthOfTheBacklogAndAtLeastOneCharacter() {
        val target = "a".repeat(60)
        assertEquals(10, revealStep("", target).length)
        assertEquals(51, revealStep("a".repeat(50), target).length)
        assertEquals(target, revealStep("a".repeat(59), target))
        assertEquals(target, revealStep(target, target))
    }

    @Test
    fun aLongBacklogCatchesUpWithinAboutASecond() {
        // About 300 words that arrived at once.
        val target = "word ".repeat(300)
        var shown = ""
        var frames = 0
        while (shown != target) {
            shown = revealStep(shown, target)
            frames++
        }
        assertTrue(frames <= 45, "took $frames frames")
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
}
