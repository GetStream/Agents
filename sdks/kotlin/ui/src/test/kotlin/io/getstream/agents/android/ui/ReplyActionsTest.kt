package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ReplyActionsTest {

    @Test
    fun tappingTheSelectedThumbClearsTheRatingAndTheOtherSwitchesIt() {
        assertEquals(MessageRating.Positive, toggledRating(null, MessageRating.Positive))
        assertNull(toggledRating(MessageRating.Positive, MessageRating.Positive))
        assertEquals(MessageRating.Negative, toggledRating(MessageRating.Positive, MessageRating.Negative))
        assertNull(toggledRating(MessageRating.Negative, MessageRating.Negative))
    }

    @Test
    fun copiedTextIsTheMessageTextOrItsTextPartsJoined() {
        val withText = AIMessage(id = "1", role = MessageRole.Assistant, text = "Answer", parts = listOf(MessagePart.Text("ignored")))
        assertEquals("Answer", replyText(withText))

        val partsOnly = AIMessage(
            id = "2",
            role = MessageRole.Assistant,
            parts = listOf(MessagePart.Text("First"), MessagePart.Text("Second")),
        )
        assertEquals("First\nSecond", replyText(partsOnly))
    }
}
