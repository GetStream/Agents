package io.getstream.agents.android.openui.components

import io.getstream.agents.android.openui.lang.OpenUIValue
import kotlin.test.Test
import kotlin.test.assertEquals

internal class EditableTableSupportTest {

    @Test
    fun `column widths stay within what a cell can show`() {
        assertEquals(600.0, EditableTableSupport.columnWidth(100_000.0))
        assertEquals(48.0, EditableTableSupport.columnWidth(-5.0))
        assertEquals(200.0, EditableTableSupport.columnWidth(200.0))
        assertEquals(150.0, EditableTableSupport.columnWidth(null))
        assertEquals(150.0, EditableTableSupport.columnWidth(Double.POSITIVE_INFINITY))
        assertEquals(150.0, EditableTableSupport.columnWidth(Double.NaN))
    }

    @Test
    fun `number cells keep only finite numbers`() {
        assertEquals(OpenUIValue.Num(12.5), EditableTableSupport.numberCell("12.5"))
        assertEquals(OpenUIValue.Str("1e309"), EditableTableSupport.numberCell("1e309"))
        assertEquals(OpenUIValue.Str("abc"), EditableTableSupport.numberCell("abc"))
        assertEquals(OpenUIValue.Str(""), EditableTableSupport.numberCell(""))
    }

    @Test
    fun `saved rows restore unchanged`() {
        val rows = listOf(
            mapOf("id" to OpenUIValue.Str("1"), "name" to OpenUIValue.Str("Ada"), "age" to OpenUIValue.Num(36.0)),
            mapOf("id" to OpenUIValue.Str("2"), "name" to OpenUIValue.Str(""), "age" to OpenUIValue.Str("x")),
        )

        assertEquals(rows, EditableTableSupport.decode(EditableTableSupport.encode(rows)))
        assertEquals(emptyList(), EditableTableSupport.decode("not json"))
    }
}
