package radio.ic.console

import android.annotation.SuppressLint
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.util.Log

internal class TxMicrophone {
    private var recorder: AudioRecord? = null
    private var enabled = false

    @Synchronized
    fun setEnabled(value: Boolean) {
        enabled = value
        if (!value) stop()
    }

    @Synchronized
    @SuppressLint("MissingPermission") // The activity checks RECORD_AUDIO before calling start.
    fun start(): Boolean {
        if (!enabled) return false
        stop()
        var input: AudioRecord? = null
        return try {
            val minSize = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
            check(minSize > 0) { "Formato de micrófono no disponible: $minSize" }
            input = AudioRecord(MediaRecorder.AudioSource.VOICE_RECOGNITION, RATE,
                AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(minSize, RATE / 5))
            check(input.state == AudioRecord.STATE_INITIALIZED)
            input.startRecording()
            check(input.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            recorder = input
            true
        } catch (error: RuntimeException) {
            input?.release()
            Log.w("ICRadioTX", "No se pudo iniciar el micrófono", error)
            false
        }
    }

    @Synchronized
    fun read(samples: ShortArray): Int {
        val input = recorder ?: return AudioRecord.ERROR_INVALID_OPERATION
        return try {
            input.read(samples, 0, samples.size, AudioRecord.READ_NON_BLOCKING)
        } catch (error: RuntimeException) {
            Log.w("ICRadioTX", "Se interrumpió el micrófono", error)
            AudioRecord.ERROR
        }
    }

    @Synchronized
    fun stop() {
        val input = recorder ?: return
        recorder = null
        try {
            input.stop()
        } catch (_: IllegalStateException) {
            // The input can disappear when Android changes the audio route.
        } finally {
            input.release()
        }
    }

    private companion object {
        const val RATE = 48000
    }
}
