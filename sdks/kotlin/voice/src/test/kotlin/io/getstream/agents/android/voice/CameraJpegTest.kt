package io.getstream.agents.android.voice

import java.nio.ByteBuffer
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class Nv21Test {
    /** A 4x2 picture whose luma counts 0..7 along its rows, with 2x1 chroma planes. */
    private val y = plane(byteArrayOf(0, 1, 2, 3, 4, 5, 6, 7), stride = 4)
    private val u = plane(byteArrayOf(10, 11), stride = 2)
    private val v = plane(byteArrayOf(20, 21), stride = 2)

    private fun plane(bytes: ByteArray, stride: Int) = Plane(ByteBuffer.wrap(bytes), stride)

    private fun luma(picture: Nv21) = picture.bytes.take(picture.width * picture.height).map { it.toInt() }

    private fun chroma(picture: Nv21) = picture.bytes.drop(picture.width * picture.height).map { it.toInt() }

    @Test
    fun `an upright frame is copied as it is, with V before U`() {
        val picture = assertNotNull(nv21(4, 2, y, u, v, rotation = 0))

        assertEquals(4 to 2, picture.width to picture.height)
        assertEquals((0..7).toList(), luma(picture))
        assertEquals(listOf(20, 10, 21, 11), chroma(picture))
    }

    @Test
    fun `a frame the camera took sideways is turned upright`() {
        // Turned a quarter clockwise, the bottom row becomes the left column.
        val clockwise = assertNotNull(nv21(4, 2, y, u, v, rotation = 90))
        assertEquals(2 to 4, clockwise.width to clockwise.height)
        assertEquals(listOf(4, 0, 5, 1, 6, 2, 7, 3), luma(clockwise))

        val upsideDown = assertNotNull(nv21(4, 2, y, u, v, rotation = 180))
        assertEquals(listOf(7, 6, 5, 4, 3, 2, 1, 0), luma(upsideDown))

        val counterClockwise = assertNotNull(nv21(4, 2, y, u, v, rotation = 270))
        assertEquals(listOf(3, 7, 2, 6, 1, 5, 0, 4), luma(counterClockwise))
        assertEquals(listOf(21, 11, 20, 10), chroma(counterClockwise))
    }

    @Test
    fun `a large frame is scaled so its longest side fits, keeping both sides even`() {
        val width = 1920
        val height = 1080
        val luma = plane(ByteArray(width * height), stride = width)
        val half = plane(ByteArray(width / 2 * height / 2), stride = width / 2)

        val landscape = assertNotNull(nv21(width, height, luma, half, half, rotation = 0))
        assertEquals(1024 to 576, landscape.width to landscape.height)

        val portrait = assertNotNull(nv21(width, height, luma, half, half, rotation = 90))
        assertEquals(576 to 1024, portrait.width to portrait.height)
        assertEquals(576 * 1024 * 3 / 2, portrait.bytes.size)
    }

    @Test
    fun `a picture too small to encode is none`() {
        assertNull(nv21(1, 1, plane(byteArrayOf(0), 1), plane(byteArrayOf(0), 1), plane(byteArrayOf(0), 1), rotation = 0))
    }
}
