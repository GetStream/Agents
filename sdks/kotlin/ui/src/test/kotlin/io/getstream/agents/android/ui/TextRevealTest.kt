package io.getstream.agents.android.ui

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class TextRevealTest {

    @Test
    fun chunksSplitWordsAndWhitespaceAndKeepLineBreaks() {
        val text = "Hello  world\n\n- item one\n"
        val chunks = revealChunks(text)
        assertEquals(text, chunks.joinToString(""))
        assertEquals(listOf("Hello", "  ", "world", "\n", "\n", "-", " ", "item", " ", "one", "\n"), chunks)
    }

    @Test
    fun revealTypesOnFromWhatIsAlreadyShown() = runTest {
        val updates = ArrayList<String>()
        revealText("Hello", "Hello big world", chunkDelayMs = 30) { updates += it }
        assertEquals(listOf("Hello ", "Hello big", "Hello big ", "Hello big world"), updates)
    }

    @Test
    fun continuationWhileWritingStartsFromTheShownText() {
        assertEquals(
            "Hel",
            revealStart(previousText = "Hello", displayedText = "Hel", text = "Hello world", writing = true, stoppedWriting = false),
        )
    }

    @Test
    fun newTextWhileWritingStartsFromTheBeginning() {
        assertEquals(
            "",
            revealStart(previousText = "Hello", displayedText = "Hello", text = "Goodbye", writing = true, stoppedWriting = false),
        )
        assertEquals(
            "",
            revealStart(previousText = "", displayedText = "", text = "First words", writing = true, stoppedWriting = false),
        )
    }

    @Test
    fun stoppingMidwayFinishesTheTypingButNotWritingShowsAtOnce() {
        assertEquals(
            "Hello",
            revealStart(previousText = "Hello world", displayedText = "Hello", text = "Hello world", writing = false, stoppedWriting = true),
        )
        assertNull(
            revealStart(previousText = "", displayedText = "", text = "From history", writing = false, stoppedWriting = false),
        )
        assertNull(
            revealStart(previousText = "Hello", displayedText = "Hello", text = "Other text", writing = false, stoppedWriting = true),
        )
    }

    @Test
    fun reasoningIsOpenWhileStreamingAndFoldsUnlessThePersonChose() {
        assertTrue(reasoningOpens(choice = null, isStreaming = true))
        assertFalse(reasoningOpens(choice = null, isStreaming = false))
        assertTrue(reasoningOpens(choice = true, isStreaming = false))
        assertFalse(reasoningOpens(choice = false, isStreaming = true))
    }
}
