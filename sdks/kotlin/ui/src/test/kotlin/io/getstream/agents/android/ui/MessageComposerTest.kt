package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals

class MessageComposerTest {

    @Test
    fun pickedPhotosAreDedupedAndCappedAtTheLimit() {
        assertEquals(listOf("a", "b", "c"), mergeAttachments(listOf("a"), listOf("a", "b", "c", "d"), max = 3))
        assertEquals(listOf("a", "b"), mergeAttachments(listOf("a", "b"), listOf("b"), max = 3))
        assertEquals(listOf("a", "b", "c"), mergeAttachments(listOf("a", "b", "c"), listOf("d"), max = 3))
        assertEquals(listOf("a"), mergeAttachments(emptyList(), listOf("a", "a"), max = 3))
    }
}
