package radio.ic.mobile

internal class RxAudioBuffer(private val capacity: Int) {
    data class Read(val generation: Int, val pcm: ByteArray? = null, val closed: Boolean = false)

    private val lock = Object()
    private val queue = ArrayDeque<ByteArray>()
    private var bytes = 0
    private var generation = 0
    private var enabled = false
    private var closed = false

    fun setEnabled(value: Boolean) = synchronized(lock) {
        if (enabled != value) {
            enabled = value
            generation++
            queue.clear()
            bytes = 0
            lock.notifyAll()
        }
    }

    fun offer(pcm: ByteArray, size: Int) = synchronized(lock) {
        if (enabled && !closed && size in 1..capacity) {
            while (bytes + size > capacity) bytes -= queue.removeFirst().size
            queue.addLast(pcm.copyOf(size))
            bytes += size
            lock.notifyAll()
        }
    }

    fun read(previous: Int, minimum: Int, timeoutMillis: Long): Read = synchronized(lock) {
        if (!closed && generation == previous && bytes < minimum) lock.wait(timeoutMillis)
        if (closed || generation != previous || bytes < minimum) {
            return@synchronized Read(generation, closed = closed)
        }
        val pcm = queue.removeFirst()
        bytes -= pcm.size
        Read(generation, pcm)
    }

    fun close() = synchronized(lock) {
        closed = true
        queue.clear()
        bytes = 0
        lock.notifyAll()
    }
}
