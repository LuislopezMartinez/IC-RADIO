package radio.ic.mobile

import android.annotation.SuppressLint
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioDeviceInfo
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaRecorder
import android.os.Build
import android.os.Process
import android.os.SystemClock
import android.util.Log
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Socket
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

internal enum class RadioState {
    UNAVAILABLE, RX, STARTING, TX, RX_ONLY, STARTING_PC, TX_PC, RX_PC;

    val needsMic get() = this == STARTING || this == TX
    val playsRx get() = this == RX || this == RX_ONLY || this == RX_PC
    val pttEnabled get() = this != UNAVAILABLE && this != RX_ONLY
    val pttNeedsMic get() = this == RX || needsMic
    val transmitting get() = this == TX || this == TX_PC
}

internal data class RadioRoute(val radioConnected: Boolean, val androidMic: Boolean) {
    companion object {
        fun decode(flags: Int) = RadioRoute(flags and 1 != 0, flags and 2 != 0)
    }
}

internal class RadioLink(
    context: Context,
    private val host: String,
    private val port: Int,
    private val key: String,
    private val onAuthenticated: () -> Unit,
    private val onState: (RadioState, RadioRoute?) -> Unit,
    private val onClosed: (String) -> Unit,
    private val onMicFailure: () -> Unit
) {
    private val audio = context.getSystemService(AudioManager::class.java)
    @Volatile private var socket = Socket()
    @Volatile private var opus = false
    private val closed = AtomicBoolean()
    private val capture = AtomicBoolean()
    private val interactive = AtomicBoolean()
    private val wakeMic = Object()
    private val rxAudio = RxAudioBuffer(BLOCK_BYTES * 8)
    private data class Frame(val type: Int, val pcm: ByteArray = ByteArray(0))

    private val outgoing = ArrayBlockingQueue<Frame>(8)

    fun start() {
        Thread(::receive, "IC-RADIO RX").start()
    }

    fun ptt(event: Int) {
        if (!closed.get() && !outgoing.offer(Frame(event))) close()
    }

    fun setInteractive(value: Boolean) {
        if (interactive.getAndSet(value) && !value) {
            capture.set(false)
            outgoing.clear()
            ptt(CANCEL)
        }
    }

    fun close() {
        if (closed.compareAndSet(false, true)) {
            runCatching { socket.close() }
            rxAudio.close()
            synchronized(wakeMic) { wakeMic.notifyAll() }
        }
    }

    private fun receive() {
        var message = "Se perdió la conexión con IC-RADIO"
        var confirmed = false
        var decoder: OpusFrames? = null
        try {
            decoder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) runCatching {
                OpusFrames.open(true).close()
                OpusFrames.open(false)
            }.getOrNull() else null
            val (input, output) = negotiate(decoder != null)
            if (!opus) {
                decoder?.close()
                decoder = null
            }
            Thread({ send(output) }, "IC-RADIO control").start()
            Thread(::captureMic, "IC-RADIO TX").start()
            Thread(::playRx, "IC-RADIO altavoz").start()

            var state: RadioState? = null
            var route: RadioRoute? = null
            val buffer = ByteArray(MAX_PCM)
            while (!closed.get()) {
                val type = input.readUnsignedByte()
                val size = input.readUnsignedShort()
                if (size > buffer.size) throw IOException("Trama de audio inválida")
                input.readFully(buffer, 0, size)
                when (type) {
                    STATUS -> {
                        if (size !in 1..2) throw IOException("Estado de radio inválido")
                        val next = RadioState.entries.getOrNull(buffer[0].toInt())
                            ?: throw IOException("Estado de radio inválido")
                        val nextRoute = if (size == 2) RadioRoute.decode(buffer[1].toInt()) else null
                        if (!confirmed) {
                            confirmed = true
                            onAuthenticated()
                        }
                        if (state == next && route == nextRoute) continue
                        if (state != next) {
                            rxAudio.setEnabled(next.playsRx)
                            capture.set(next.needsMic && interactive.get())
                            if (capture.get()) {
                                synchronized(wakeMic) { wakeMic.notifyAll() }
                            } else {
                                outgoing.removeIf { isMicAudio(it.type) }
                                if (next.needsMic) ptt(CANCEL)
                            }
                        }
                        state = next
                        route = nextRoute
                        onState(next, nextRoute)
                    }
                    RADIO_AUDIO -> {
                        if (opus || size == 0 || size % 2 != 0) throw IOException("Audio RX inválido")
                        if (state?.playsRx == true) {
                            rxAudio.offer(buffer, size)
                        }
                    }
                    RADIO_OPUS -> {
                        if (!opus || size == 0 || size > 1275) throw IOException("Audio Opus inválido")
                        if (state?.playsRx == true) {
                            checkNotNull(decoder).process(buffer.copyOf(size)) { pcm ->
                                rxAudio.offer(pcm, pcm.size)
                            }
                        }
                    }
                    else -> throw IOException("Respuesta incompatible")
                }
            }
        } catch (_: IOException) {
            if (!confirmed) message = "Sin respuesta. Revisa la dirección, la clave y la conexión Wi-Fi."
        } catch (_: IllegalStateException) {
            message = "No se pudo iniciar el audio del teléfono"
        } finally {
            close()
            decoder?.close()
            onClosed(message)
        }
    }

    private fun negotiate(supportsOpus: Boolean): Pair<DataInputStream, DataOutputStream> {
        val protocols = if (supportsOpus) listOf("4 OPUS", "3") else listOf("4 PCM")
        for (protocol in protocols) {
            try {
                val streams = openStreams(protocol)
                val input = streams.first
                if (input.readUnsignedByte() != AUDIO_CODEC || input.readUnsignedShort() != 1) {
                    throw IOException("El servidor no anuncia el códec")
                }
                opus = when (input.readUnsignedByte()) {
                    0 -> false
                    1 -> if (supportsOpus) true else throw IOException("Opus no disponible")
                    else -> throw IOException("Códec de audio desconocido")
                }
                return streams
            } catch (_: IOException) {
                socket.close()
                socket = Socket()
            }
        }
        return openStreams("2")
    }

    private fun openStreams(version: String): Pair<DataInputStream, DataOutputStream> {
        val active = socket
        if (closed.get()) {
            active.close()
            throw IOException("Conexión cerrada")
        }
        active.tcpNoDelay = true
        active.soTimeout = 1500
        active.connect(InetSocketAddress(host, port), 3000)
        val input = DataInputStream(BufferedInputStream(active.getInputStream()))
        val output = DataOutputStream(BufferedOutputStream(active.getOutputStream()))
        output.frame(HELLO, "IC-RADIO/$version $key".toByteArray(Charsets.UTF_8))
        return input to output
    }

    private fun playRx() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
        var playback: AudioTrack? = null
        var generation = 0
        var playing = false
        var underruns = 0
        try {
            while (!closed.get()) {
                val current = playback
                if (playing && current != null && current.underrunCount != underruns) {
                    current.pause()
                    current.flush()
                    playing = false
                }
                // Buffer four 20 ms blocks before starting or recovering from an underrun.
                val next = rxAudio.read(generation, if (playing) 1 else BLOCK_BYTES * 4, if (playing) 20 else 0)
                if (next.closed) break
                if (next.generation != generation) {
                    playback?.pause()
                    playback?.flush()
                    playing = false
                    generation = next.generation
                    continue
                }
                val pcm = next.pcm ?: continue
                val track = playback ?: openSpeaker().also { playback = it }
                var written = 0
                if (!playing) {
                    written = track.write(pcm, 0, pcm.size, AudioTrack.WRITE_NON_BLOCKING)
                    check(written > 0)
                    underruns = track.underrunCount
                    track.play()
                    playing = true
                }
                while (written < pcm.size && !closed.get()) {
                    val count = track.write(pcm, written, pcm.size - written, AudioTrack.WRITE_BLOCKING)
                    check(count > 0)
                    written += count
                }
            }
        } catch (_: RuntimeException) {
            close()
        } finally {
            playback?.release()
        }
    }

    private fun send(output: DataOutputStream) {
        try {
            while (!closed.get()) {
                val frame = outgoing.poll(150, TimeUnit.MILLISECONDS)
                if (frame == null) {
                    output.frame(HEARTBEAT)
                } else if (frame.type == CANCEL || interactive.get() &&
                    (!isMicAudio(frame.type) || capture.get())) {
                    output.frame(frame.type, frame.pcm)
                }
            }
        } catch (_: IOException) {
            close()
        }
    }

    @SuppressLint("MissingPermission")
    private fun captureMic() {
        Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
        val sources = intArrayOf(MediaRecorder.AudioSource.VOICE_RECOGNITION, MediaRecorder.AudioSource.MIC)
        var preferred = 0
        while (!closed.get()) {
            synchronized(wakeMic) {
                while (!capture.get() && !closed.get()) wakeMic.wait()
            }
            if (closed.get()) return
            var failure: Exception? = null
            for (attempt in sources.indices) {
                if (!capture.get() || closed.get()) break
                val index = (preferred + attempt) % sources.size
                try {
                    recordMic(sources[index])
                    preferred = index
                    failure = null
                    break
                } catch (error: Exception) {
                    Log.w("ICRadioMic", "No se pudo mantener AudioRecord con la fuente ${sources[index]}", error)
                    failure = error
                }
            }
            if (failure != null && !closed.get() && capture.getAndSet(false)) {
                outgoing.removeIf { isMicAudio(it.type) }
                ptt(CANCEL)
                onMicFailure()
            }
        }
    }

    @SuppressLint("MissingPermission")
    private fun recordMic(source: Int) {
        val minimum = AudioRecord.getMinBufferSize(
            SAMPLE_RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT
        )
        check(minimum > 0)
        val recorder = AudioRecord(
            source, SAMPLE_RATE, AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT, maxOf(minimum, BLOCK_BYTES * 3)
        )
        var encoder: OpusFrames? = null
        try {
            if (opus) encoder = OpusFrames.open(true)
            check(recorder.state == AudioRecord.STATE_INITIALIZED)
            audio.getDevices(AudioManager.GET_DEVICES_INPUTS)
                .firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_MIC }
                ?.let(recorder::setPreferredDevice)
            recorder.startRecording()
            check(recorder.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            val block = ByteArray(BLOCK_BYTES)
            var filled = 0
            var lastSample = SystemClock.elapsedRealtime()
            while (capture.get() && !closed.get()) {
                val size = recorder.read(block, filled, block.size - filled, AudioRecord.READ_NON_BLOCKING)
                check(size >= 0) { "AudioRecord read: $size" }
                if (size == 0) {
                    check(SystemClock.elapsedRealtime() - lastSample < 350) { "AudioRecord stalled" }
                    SystemClock.sleep(5)
                    continue
                }
                lastSample = SystemClock.elapsedRealtime()
                filled += size
                if (filled == block.size) {
                    if (capture.get() && interactive.get() && outgoing.size < 3) {
                        if (encoder != null) {
                            encoder.process(block) { encoded ->
                                if (encoded.size <= 1275 && outgoing.size < 3) outgoing.offer(Frame(MIC_OPUS, encoded))
                            }
                        } else {
                            outgoing.offer(Frame(MIC_AUDIO, block.copyOf()))
                        }
                    }
                    filled = 0
                }
            }
        } finally {
            encoder?.close()
            recorder.release()
        }
    }

    private fun isMicAudio(type: Int) = type == MIC_AUDIO || type == MIC_OPUS

    private fun openSpeaker(): AudioTrack {
        val minimum = AudioTrack.getMinBufferSize(
            SAMPLE_RATE, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT
        )
        check(minimum > 0)
        val track = AudioTrack.Builder()
            .setAudioAttributes(AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                .build())
            .setAudioFormat(AudioFormat.Builder()
                .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                .setSampleRate(SAMPLE_RATE)
                .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                .build())
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setBufferSizeInBytes(maxOf(minimum, BLOCK_BYTES * 4))
            .build()
        if (track.state != AudioTrack.STATE_INITIALIZED) {
            track.release()
            error("Altavoz no disponible")
        }
        audio.getDevices(AudioManager.GET_DEVICES_OUTPUTS)
            .firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_SPEAKER }
            ?.let(track::setPreferredDevice)
        return track
    }

    private fun DataOutputStream.frame(type: Int, bytes: ByteArray = ByteArray(0)) {
        writeByte(type)
        writeShort(bytes.size)
        write(bytes)
        flush()
    }

    companion object {
        const val PRESS = 2
        const val RELEASE = 3
        const val CANCEL = 4
        private const val HELLO = 1
        private const val HEARTBEAT = 5
        private const val MIC_AUDIO = 6
        private const val RADIO_AUDIO = 7
        private const val STATUS = 8
        private const val AUDIO_CODEC = 9
        private const val MIC_OPUS = 10
        private const val RADIO_OPUS = 11
        private const val MAX_PCM = 4096
        private const val SAMPLE_RATE = 48000
        private const val BLOCK_BYTES = SAMPLE_RATE / 50 * 2
    }
}
