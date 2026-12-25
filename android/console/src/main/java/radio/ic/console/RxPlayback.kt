package radio.ic.console

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.os.Process
import android.util.Log

internal class RxPlayback {
    private val lock = Object()
    private val queue = ArrayDeque<FloatArray>()
    private var track: AudioTrack? = null
    private var foreground = false
    private var closed = false
    private var queuedSamples = 0
    private var generation = 0
    private var worker: Thread? = null

    fun setForeground(value: Boolean) = synchronized(lock) {
        foreground = value
        if (!value) flush()
    }

    fun write(samples: FloatArray): Boolean = synchronized(lock) {
        if (!foreground || closed || samples.size !in 1..MAX_BUFFER) return false
        while (queuedSamples + samples.size > MAX_BUFFER) {
            queuedSamples -= queue.removeFirst().size
        }
        queue.addLast(samples)
        queuedSamples += samples.size
        if (worker == null) {
            worker = Thread(::playbackLoop, "IC-RADIO RX").apply {
                isDaemon = true
                start()
            }
        }
        lock.notifyAll()
        true
    }

    fun stop() = synchronized(lock) { flush() }

    fun close() = synchronized(lock) {
        closed = true
        flush()
    }

    private fun flush() {
        generation++
        queue.clear()
        queuedSamples = 0
        releaseTrack()
        lock.notifyAll()
    }

    private fun playbackLoop() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
        var currentGeneration = -1
        var current: FloatArray? = null
        var offset = 0
        while (true) synchronized(lock) {
            if (closed) return
            if (currentGeneration != generation) {
                currentGeneration = generation
                current = null
                offset = 0
            }
            if (current == null) {
                val minimum = if (track == null) PREBUFFER else 1
                if (!foreground || queuedSamples < minimum) {
                    lock.wait()
                    return@synchronized
                }
                current = queue.removeFirst().also { queuedSamples -= it.size }
                offset = 0
            }
            val block = checkNotNull(current)
            try {
                val output = track ?: openTrack().also { track = it }
                val written = output.write(block, offset, block.size - offset, AudioTrack.WRITE_NON_BLOCKING)
                check(written >= 0) { "AudioTrack.write: $written" }
                offset += written
                // A full AudioTrack buffer can accept only part of a packet.
                // Keep its tail and retry before playing the next packet.
                if (offset == block.size) {
                    current = null
                } else if (written == 0) {
                    lock.wait(4)
                }
            } catch (error: RuntimeException) {
                flush()
                Log.w("ICRadioRX", "No se pudo reproducir el audio RX", error)
                lock.wait(150)
            }
        }
    }

    private fun releaseTrack() {
        val output = track ?: return
        track = null
        try {
            output.pause()
            output.flush()
        } catch (_: IllegalStateException) {
            // Android may already have invalidated the track after a route change.
        } finally {
            output.release()
        }
    }

    private fun openTrack(): AudioTrack {
        val minimum = AudioTrack.getMinBufferSize(
            SAMPLE_RATE, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_FLOAT
        )
        check(minimum > 0) { "Formato de audio RX no disponible: $minimum" }
        val output = AudioTrack.Builder()
            .setAudioAttributes(AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                .build())
            .setAudioFormat(AudioFormat.Builder()
                .setSampleRate(SAMPLE_RATE)
                .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                .setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
                .build())
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setBufferSizeInBytes(maxOf(minimum, PREBUFFER * Float.SIZE_BYTES))
            .build()
        try {
            check(output.state == AudioTrack.STATE_INITIALIZED)
            output.play()
            return output
        } catch (error: RuntimeException) {
            output.release()
            throw error
        }
    }

    private companion object {
        const val SAMPLE_RATE = 48000
        const val PREBUFFER = SAMPLE_RATE * 60 / 1000
        const val MAX_BUFFER = SAMPLE_RATE * 160 / 1000
    }
}
