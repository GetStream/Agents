package io.getstream.agents.android.compose

import android.os.SystemClock
import io.getstream.video.android.core.call.audio.InputAudioFilter
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlin.math.min
import kotlin.math.sqrt
import org.webrtc.AudioTrackSink

/**
 * Measures 10ms RMS audio levels from both the remote agent's WebRTC audio track ([sink])
 * and the local microphone ([filter]) so `AIVoiceGlow` and `AIVoiceWave` react smoothly to
 * each syllable rather than waiting for coarse server-side speaker events.
 */
internal class VoiceMeter(private val audible: Float) {
    private val lock = Any()
    private var sumOfSquares = 0f
    private var samples = 0
    private var lastAudible = Long.MIN_VALUE / 2

    val sink = AudioTrackSink { audio, bitsPerSample, _, _, _, _ ->
        if (bitsPerSample == 16) measure(audio)
    }

    val filter = InputAudioFilter { _, _, _, audio -> measure(audio) }

    fun read(): Float? {
        val now = SystemClock.elapsedRealtime()
        synchronized(lock) {
            try {
                if (now - lastAudible >= HOLD_MILLIS) return null
                if (samples == 0) return 0f
                return level(sumOfSquares, samples)
            } finally {
                sumOfSquares = 0f
                samples = 0
            }
        }
    }

    private fun measure(audio: ByteBuffer) {
        val pcm = audio.duplicate().order(ByteOrder.nativeOrder()).asShortBuffer()
        val count = pcm.remaining()
        if (count == 0) return
        var sum = 0f
        for (index in 0 until count) {
            val value = pcm.get(index) / 32768f
            sum += value * value
        }
        val now = SystemClock.elapsedRealtime()
        synchronized(lock) {
            sumOfSquares += sum
            samples += count
            if (level(sum, count) > audible) lastAudible = now
        }
    }

    private companion object {
        const val HOLD_MILLIS = 600L

        fun level(sumOfSquares: Float, samples: Int): Float =
            min(1f, sqrt(sumOfSquares / samples) * 4.2f)
    }
}
