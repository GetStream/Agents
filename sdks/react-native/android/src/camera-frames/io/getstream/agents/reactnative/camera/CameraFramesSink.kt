package io.getstream.agents.reactnative.camera

import android.util.Base64
import java.util.concurrent.ExecutorService
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.atomic.AtomicBoolean
import org.webrtc.VideoFrame
import org.webrtc.VideoSink
import org.webrtc.VideoTrack

/**
 * Reads the frames a local video track publishes and holds one every [every] milliseconds, upright
 * and at most [longest] pixels on its longest side, the newest [keep] of them. [kept] hears of each
 * with its id and the moment it counts as taken; [jpeg] encodes a held one as a JPEG of [quality]
 * (0 to 100) only when it is asked for.
 *
 * It watches the track as a renderer does rather than joining its filters, so Stream Video's own
 * filters, such as a background blur, stay as the app set them; what is sampled is what the call
 * publishes, blurred or not. A frame due while the last is still being copied is skipped rather
 * than waited for. The held pictures are only touched on [worker], and the oldest one's memory is
 * reused for the next.
 */
internal class CameraFramesSink(
  private val track: VideoTrack,
  private val every: Long,
  private val longest: Int,
  private val quality: Int,
  private val keep: Int,
  private val worker: ExecutorService,
  private val kept: (frameId: Long, capturedAt: Long) -> Unit,
) : VideoSink {
  private class Held(val id: Long, val picture: Nv21) {
    var jpeg: String? = null
  }

  private val copying = AtomicBoolean(false)
  @Volatile private var detached = false
  private var lastKept = 0L
  private var counter = 0L
  private val held = ArrayDeque<Held>()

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
    onWorker { held.clear() }
  }

  override fun onFrame(frame: VideoFrame) {
    if (detached || !copying.compareAndSet(false, true)) return
    val now = System.currentTimeMillis()
    if (now - lastKept < every) {
      copying.set(false)
      return
    }
    lastKept = now
    // A camera frame is usually a texture, read back here on the thread that delivers it. The copy
    // is this sink's to release once it is held.
    val i420 =
      try {
        frame.buffer.toI420()
      } catch (e: RuntimeException) {
        null
      }
    if (i420 == null) {
      copying.set(false)
      return
    }
    val rotation = frame.rotation
    val queued = onWorker {
      try {
        if (detached) return@onWorker
        val reused = if (held.size >= keep) held.removeFirst().picture.bytes else null
        val picture = i420.upright(rotation, longest, reused) ?: return@onWorker
        counter += 1
        held.addLast(Held(counter, picture))
        kept(counter, now)
      } catch (e: RuntimeException) {
        // A frame that cannot be copied is a frame not kept; the next one due is tried as usual.
      } finally {
        i420.release()
        copying.set(false)
      }
    }
    if (!queued) {
      i420.release()
      copying.set(false)
    }
  }

  /** The held frame [frameId] as a base64 JPEG, handed to [done], or null once it is gone. */
  fun jpeg(frameId: Long, done: (String?) -> Unit) {
    val queued = onWorker {
      val frame = held.firstOrNull { it.id == frameId }
      if (frame == null || detached) {
        done(null)
        return@onWorker
      }
      val jpeg =
        frame.jpeg
          ?: try {
            Base64.encodeToString(frame.picture.jpeg(quality), Base64.NO_WRAP).also { frame.jpeg = it }
          } catch (e: RuntimeException) {
            null
          }
      done(jpeg)
    }
    if (!queued) done(null)
  }

  /** Runs [work] on [worker]; false when the worker is shut down. */
  private fun onWorker(work: () -> Unit): Boolean =
    try {
      worker.execute(work)
      true
    } catch (e: RejectedExecutionException) {
      false
    }
}

/** The picture upright and at most [longest] on its longest side, in [reused] when it fits. */
private fun VideoFrame.I420Buffer.upright(rotation: Int, longest: Int, reused: ByteArray?): Nv21? =
  nv21(width, height, Plane(dataY, strideY), Plane(dataU, strideU), Plane(dataV, strideV), rotation, longest, reused)
