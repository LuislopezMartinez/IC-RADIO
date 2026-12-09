package radio.ic.mobile

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RxAudioBufferTest {
    @Test
    fun waitsForPrefillThenReturnsCompleteBlocksInOrder() {
        val buffer = RxAudioBuffer(32)
        buffer.setEnabled(true)
        val start = buffer.read(0, 8, 1)
        buffer.offer(byteArrayOf(1, 2, 3, 4), 4)
        assertNull(buffer.read(start.generation, 8, 1).pcm)
        buffer.offer(byteArrayOf(5, 6, 7, 8), 4)
        assertArrayEquals(byteArrayOf(1, 2, 3, 4), buffer.read(start.generation, 8, 1).pcm)
        assertArrayEquals(byteArrayOf(5, 6, 7, 8), buffer.read(start.generation, 1, 1).pcm)
    }

    @Test
    fun limitsLagAndDiscardsOldAudioWhenReturningToRx() {
        val buffer = RxAudioBuffer(4)
        buffer.setEnabled(true)
        val rx = buffer.read(0, 1, 1).generation
        repeat(3) { buffer.offer(byteArrayOf(it.toByte(), 0), 2) }
        assertArrayEquals(byteArrayOf(1, 0), buffer.read(rx, 1, 1).pcm)
        buffer.setEnabled(false)
        buffer.offer(byteArrayOf(9, 0), 2)
        buffer.setEnabled(true)
        val resumed = buffer.read(rx, 1, 1)
        assertNotEquals(rx, resumed.generation)
        assertNull(buffer.read(resumed.generation, 1, 1).pcm)
        buffer.close()
        assertTrue(buffer.read(resumed.generation, 1, 1).closed)
    }
}
