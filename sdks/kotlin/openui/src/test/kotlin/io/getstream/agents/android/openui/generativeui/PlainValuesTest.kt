package io.getstream.agents.android.openui.generativeui

import io.getstream.agents.android.openui.lang.OpenUIObject
import io.getstream.agents.android.openui.lang.OpenUIValue
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

internal class PlainValuesTest {

    @Test
    fun `OpenUI values read as plain Kotlin values`() {
        val value = OpenUIValue.obj(
            "name" to OpenUIValue.Str("Ohrid"),
            "count" to OpenUIValue.Num(3.0),
            "rating" to OpenUIValue.Num(4.5),
            "big" to OpenUIValue.Num(1e12),
            "open" to OpenUIValue.True,
            "tags" to OpenUIValue.Arr(listOf(OpenUIValue.Str("lake"), OpenUIValue.Null)),
            "infinite" to OpenUIValue.Num(Double.POSITIVE_INFINITY),
        )

        assertEquals(
            mapOf(
                "name" to "Ohrid",
                "count" to 3,
                "rating" to 4.5,
                "big" to 1_000_000_000_000L,
                "open" to true,
                "tags" to listOf("lake", null),
                "infinite" to null,
            ),
            value.plainValue,
        )
        assertNull(OpenUIValue.Null.plainValue)
    }

    @Test
    fun `plain Kotlin values read as OpenUI values`() {
        val plain = mapOf("count" to 3, "tags" to listOf("a", true), "nested" to mapOf("x" to null))

        assertEquals(
            OpenUIValue.Obj(
                OpenUIObject.of(
                    "count" to OpenUIValue.Num(3.0),
                    "tags" to OpenUIValue.Arr(listOf(OpenUIValue.Str("a"), OpenUIValue.True)),
                    "nested" to OpenUIValue.obj("x" to OpenUIValue.Null),
                ),
            ),
            openUIValue(plain),
        )
    }
}
