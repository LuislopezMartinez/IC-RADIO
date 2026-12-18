package radio.ic.mobile

import android.media.MediaCodec
import android.media.MediaFormat
import java.nio.ByteBuffer
import java.nio.ByteOrder

internal class OpusFrames private constructor(private val codec: MediaCodec) : AutoCloseable {
    private val info = MediaCodec.BufferInfo()
    private var timestampUs = 0L

    fun process(frame: ByteArray, output: (ByteArray) -> Unit) {
        drain(output)
        val index = codec.dequeueInputBuffer(5_000)
        if (index >= 0) {
            val input = checkNotNull(codec.getInputBuffer(index))
            input.clear()
            input.put(frame)
            codec.queueInputBuffer(index, 0, frame.size, timestampUs, 0)
            timestampUs += 20_000
            drain(output)
        }
    }

    private fun drain(output: (ByteArray) -> Unit) {
        while (true) {
            val index = codec.dequeueOutputBuffer(info, 0)
            if (index == MediaCodec.INFO_TRY_AGAIN_LATER) return
            if (index < 0) continue
            val frame = try {
                if (info.size > 0 && info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0) {
                    val buffer = checkNotNull(codec.getOutputBuffer(index))
                    buffer.position(info.offset)
                    buffer.limit(info.offset + info.size)
                    ByteArray(info.size).also { buffer.get(it) }
                } else {
                    null
                }
            } finally {
                codec.releaseOutputBuffer(index, false)
            }
            frame?.let(output)
        }
    }

    override fun close() {
        codec.release()
    }

    companion object {
        private const val MIME = "audio/opus"

        fun open(encode: Boolean): OpusFrames {
            val format = MediaFormat.createAudioFormat(MIME, 48_000, 1)
            if (encode) {
                format.setInteger(MediaFormat.KEY_BIT_RATE, 24_000)
            } else {
                val header = ByteBuffer.allocate(19).order(ByteOrder.LITTLE_ENDIAN)
                header.put("OpusHead".toByteArray(Charsets.US_ASCII))
                header.put(1).put(1).putShort(0).putInt(48_000).putShort(0).put(0)
                header.flip()
                format.setByteBuffer("csd-0", header)
                format.setByteBuffer("csd-1", longBuffer(0))
                format.setByteBuffer("csd-2", longBuffer(80_000_000))
            }
            val codec = if (encode) MediaCodec.createEncoderByType(MIME) else MediaCodec.createDecoderByType(MIME)
            try {
                codec.configure(format, null, null, if (encode) MediaCodec.CONFIGURE_FLAG_ENCODE else 0)
                codec.start()
                return OpusFrames(codec)
            } catch (error: Exception) {
                codec.release()
                throw error
            }
        }

        private fun longBuffer(value: Long): ByteBuffer =
            ByteBuffer.allocate(8).order(ByteOrder.nativeOrder()).apply { putLong(value); flip() }
    }
}
