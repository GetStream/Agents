package io.getstream.agents.android.openui.utils

import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertEquals

internal class NumberFormattingTest {

    @Test
    fun `numbers follow the locale`() {
        assertEquals("1,234.5", NumberFormatting.decimal(1234.5, Locale.US))
        assertEquals("1.234,5", NumberFormatting.decimal(1234.5, Locale.GERMANY))
        assertEquals("12", NumberFormatting.integer(12, Locale.US))
        assertEquals("12.5%", NumberFormatting.percent(12.5, Locale.US))
    }

    @Test
    fun `numbers that aren't finite read as JavaScript writes them`() {
        assertEquals("NaN", NumberFormatting.decimal(Double.NaN, Locale.US))
        assertEquals("Infinity%", NumberFormatting.percent(Double.POSITIVE_INFINITY, Locale.US))
    }
}
