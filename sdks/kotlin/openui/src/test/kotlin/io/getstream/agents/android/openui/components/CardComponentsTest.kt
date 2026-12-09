package io.getstream.agents.android.openui.components

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

internal class CardComponentsTest {

    @Test
    fun `image sizes stay between 8 and 200`() {
        assertEquals(40.0, imageTextSize(null))
        assertEquals(40.0, imageTextSize(Double.POSITIVE_INFINITY))
        assertEquals(8.0, imageTextSize(-5.0))
        assertEquals(200.0, imageTextSize(1e9))
        assertEquals(64.0, imageTextSize(64.0))
    }

    @Test
    fun `card block gaps stay between 0 and 48`() {
        assertEquals(48.0, cardBlockGap(100_000_000.0))
        assertEquals(0.0, cardBlockGap(-8.0))
        assertEquals(12.0, cardBlockGap(12.0))
        assertNull(cardBlockGap(Double.POSITIVE_INFINITY))
        assertNull(cardBlockGap(Double.NaN))
    }
}
