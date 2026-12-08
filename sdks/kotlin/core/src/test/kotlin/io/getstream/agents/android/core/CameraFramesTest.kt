@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.time.Duration
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.seconds
import kotlin.time.Instant

class CameraFramesTest {
    private val start = Instant.fromEpochSeconds(1_800_000_000)
    private var now = start
    private val frames = CameraFrames { now }

    private fun at(offset: Duration) = start + offset

    private fun offer(offset: Duration) {
        now = at(offset)
        frames.due()?.let { frames.keep(it, byteArrayOf(1)) }
    }

    @Test
    fun `a frame is kept twice a second at most`() {
        offer(Duration.ZERO)
        offer(200.milliseconds)
        offer(600.milliseconds)

        assertEquals(2, frames.select(at(1.seconds), limit = 8).size)
    }

    @Test
    fun `only the newest eight are kept`() {
        for (i in 0 until 12) frames.record(byteArrayOf(i.toByte()), at(250.milliseconds * i))

        val kept = frames.select(at(3.seconds), limit = 8)

        assertEquals((4 until 12).map { listOf(it.toByte()) }, kept.map { it.jpeg.toList() })
    }

    @Test
    fun `the newest frames at the moment are given oldest first`() {
        for (i in 0 until 6) frames.record(byteArrayOf(i.toByte()), at(i.seconds))

        val picked = frames.select(at(2500.milliseconds), limit = 2)

        // Frames up to the moment, and the clock skew past it a phone may run ahead by.
        assertEquals(listOf(listOf<Byte>(3), listOf<Byte>(4)), picked.map { it.jpeg.toList() })
    }

    @Test
    fun `nothing recent enough is said rather than an old frame given`() {
        frames.record(byteArrayOf(1), start)

        assertFailsWith<CameraFrames.NoFrames> {
            frames.select(start + CameraFrames.FRESH_FOR + 1.seconds, limit = 1)
        }
    }

    @Test
    fun `a camera turned off forgets what it showed`() {
        frames.record(byteArrayOf(1), start)

        frames.clear()

        assertFailsWith<CameraFrames.NoFrames> { frames.select(start, limit = 1) }
    }

    @Test
    fun `a frame still encoding when the camera is turned off is not kept`() {
        val due = assertNotNull(frames.due())

        frames.clear()
        frames.keep(due, byteArrayOf(1))

        assertFailsWith<CameraFrames.NoFrames> { frames.select(start, limit = 1) }
        assertNotNull(frames.due(), "the next frame is due at once")
    }

    @Test
    fun `however many are asked for, at least one and at most eight come back`() {
        for (i in 0 until 10) frames.record(byteArrayOf(i.toByte()), at(250.milliseconds * i))

        assertEquals(1, frames.select(at(3.seconds), limit = 0).size)
        assertEquals(8, frames.select(at(3.seconds), limit = 50).size)
    }
}
