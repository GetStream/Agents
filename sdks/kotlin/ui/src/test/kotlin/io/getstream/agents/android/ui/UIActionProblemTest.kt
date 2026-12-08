package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class UIActionProblemTest {

    private val action = AIUIAction("m1", AIUIFormat.OpenUI, "submit", "Send", mapOf("form" to "trip")).json

    @Test
    fun anActionTheRouterTakesHasNoProblem() {
        assertNull(uiActionProblem(action))
    }

    @Test
    fun anActionNamesItsReplyItsFormatAndWhatHappened() {
        assertEquals("an action names the reply it came from", uiActionProblem(action + ("message_id" to "")))
        assertEquals("an action names the format of its UI", uiActionProblem(action - "format"))
        assertEquals("an action names what happened", uiActionProblem(action + ("name" to null)))
    }

    @Test
    fun anActionTakesAtMost8KbAsJson() {
        val large = action + ("payload" to mapOf("notes" to "x".repeat(UI_ACTION_MAX_BYTES)))
        assertTrue(uiActionProblem(large)!!.startsWith("an action takes at most 8192 bytes as JSON"))
    }
}
