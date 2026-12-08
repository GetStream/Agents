package io.getstream.agents.android.ui

import org.junit.Assert.assertEquals
import org.junit.Test

internal class AIUICascadeTest {

    @Test
    fun `parts that come in at once follow one another, waiting at most a moment`() {
        var now = 1_000L
        val cascade = AIUICascade { now }

        val waits = List(7) { cascade.delay() }

        assertEquals(listOf(0L, 100L, 200L, 300L, 400L, 400L, 400L), waits)
    }

    @Test
    fun `a part that comes in after the others have gone in waits for nothing`() {
        var now = 1_000L
        val cascade = AIUICascade { now }
        cascade.delay()
        cascade.delay()

        now += 1_000L

        assertEquals(0L, cascade.delay())
        assertEquals(100L, cascade.delay())
    }
}
