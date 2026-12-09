package io.getstream.agents.reactnative.camera

import android.util.Base64
import java.util.concurrent.ExecutorService
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.atomic.AtomicBoolean
import org.webrtc.VideoFrame
import org.webrtc.VideoSink
import org.webrtc.VideoTrack

/**
 * Reads the frames a local video track publishes and keeps one every [every] milliseconds, upright,
 * at most [longest] pixels on its longest side, as a JPEG of [quality] (0 to 100), handed to [keep]
 * as base64 with the moment it counts as taken.
 *
 * It watches the track as a renderer does rather than joining its filters, so Stream Video's own
 * filters, such as a background blur, stay as the app set them; what is sampled is what the call
 * publishes, blurred or not. A frame due while the last is still encoding is skipped rather than
 * waited for.
 */
internal class CameraFramesSink(
  private val track: VideoTrack,
  private val every: Long,
  private val longest: Int,
  private val quality: Int,
  private val encoder: ExecutorService,
  private val keep: (jpeg: String, capturedAt: Long) -> Unit,
) : VideoSink {
  private val encoding = AtomicBoolean(false)
  @Volatile private var detached = false
  private var lastKept = 0L

  fun attach() {
    track.addSink(this)
  }

  fun detach() {
    detached = true
    try {
      track.removeSink(this)
    } catch (e: IllegalStateException) {
      // The track was disposed with the camera, and its sinks with it.
    }
  }

  override fun onFrame(frame: VideoFrame) {
    if (detached || !encoding.compareAndSet(false, true)) return
    val now = System.currentTimeMillis()
    if (now - lastKept < every) {
      encoding.set(false)
      return
    }
    lastKept = now
    // A camera frame is usually a texture, read back here on the thread that delivers it. The copy
    // is this sink's to release once it is encoded.
    val i420 =
      try {
        frame.buffer.toI420()
      } catch (e: RuntimeException) {
        null
      }
    if (i420 == null) {
      encoding.set(false)
      return
    }
    val rotation = frame.rotation
    try {
      encoder.execute {
        try {
          val jpeg = i420.jpeg(rotation, longest, quality)
          if (jpeg != null && !detached) keep(Base64.encodeToString(jpeg, Base64.NO_WRAP), now)
        } catch (e: RuntimeException) {
          // A frame that cannot be encoded is a frame not kept; the next one due is tried as usual.
        } finally {
          i420.release()
          encoding.set(false)
        }
      }
    } catch (e: RejectedExecutionException) {
      i420.release()
      encoding.set(false)
    }
  }
}

/** The picture upright and at most [longest] on its longest side, as a JPEG of [quality]. */
private fun VideoFrame.I420Buffer.jpeg(rotation: Int, longest: Int, quality: Int): ByteArray? =
  nv21(width, height, Plane(dataY, strideY), Plane(dataU, strideU), Plane(dataV, strideV), rotation, longest)
    ?.jpeg(quality)
