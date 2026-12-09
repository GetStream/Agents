package io.getstream.agents.android.openui.rendering

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

internal class OpenUIIconsTest {

    @Test
    fun `icon names read as words`() {
        assertEquals("trash", OpenUIIcons.label("trash-2"))
        assertEquals("arrow up right", OpenUIIcons.label("arrow-up-right"))
        assertEquals("calendar", OpenUIIcons.label("Calendar"))
    }

    @Test
    fun `a name longer than any icon skips the loose match`() {
        val long = List(5000) { "a" }.joinToString("-")

        assertTrue(OpenUIIcons.looseCandidates(long).isEmpty())
        assertFalse(OpenUIIcons.isKnown(long))
        assertTrue(OpenUIIcons.isKnown("trash-2"))
    }

    @Test
    fun `names without words have no label`() {
        assertNull(OpenUIIcons.label(null))
        assertNull(OpenUIIcons.label(""))
        assertNull(OpenUIIcons.label("2"))
        assertNull(OpenUIIcons.label(" - "))
    }
}
