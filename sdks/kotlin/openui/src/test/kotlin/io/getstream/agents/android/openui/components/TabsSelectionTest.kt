package io.getstream.agents.android.openui.components

import kotlin.test.Test
import kotlin.test.assertEquals

internal class TabsSelectionTest {
    @Test
    fun `the first tab shows while tabs stream in and once they are done`() {
        assertEquals("sat", activeTab(listOf("sat"), selection = null))
        assertEquals("sat", activeTab(listOf("sat", "sun"), selection = null))
        assertEquals("sat", activeTab(listOf("sat", "sun", "mon"), selection = null))
    }

    @Test
    fun `a picked tab stays as more tabs stream in`() {
        assertEquals("sun", activeTab(listOf("sat", "sun"), selection = "sun"))
        assertEquals("sun", activeTab(listOf("sat", "sun", "mon"), selection = "sun"))
    }

    @Test
    fun `a picked tab that is gone falls back to the first`() {
        assertEquals("sat", activeTab(listOf("sat", "sun"), selection = "mon"))
    }
}
