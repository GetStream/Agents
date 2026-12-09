package io.getstream.agents.reactnative

import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.modules.core.DeviceEventManagerModule
import com.oney.WebRTCModule.WebRTCModule
import io.getstream.agents.reactnative.camera.CameraFramesSink
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import org.webrtc.VideoTrack

/**
 * The `StreamAgentsCameraFrames` TurboModule: samples a local video track of the call for the
 * agent. Compiled only when the app has Stream Video's WebRTC, whose module holds the track.
 */
class StreamAgentsCameraFramesModule(
  reactContext: ReactApplicationContext,
) : NativeStreamAgentsCameraFramesSpec(reactContext) {
  private val sinks = mutableMapOf<String, CameraFramesSink>()
  private val worker: ExecutorService = Executors.newSingleThreadExecutor()

  override fun getName(): String = NAME

  override fun start(trackId: String, every: Double, longestSide: Double, quality: Double, keep: Double) {
    val webrtc = reactApplicationContext.getNativeModule(WebRTCModule::class.java) ?: return
    val track = webrtc.getTrackById(trackId) as? VideoTrack ?: return
    val sink =
      CameraFramesSink(
        track,
        every.toLong(),
        longestSide.toInt(),
        (quality * 100).toInt(),
        keep.toInt(),
        worker,
      ) { frameId, at ->
        emit(trackId, frameId, at)
      }
    synchronized(sinks) { sinks.put(trackId, sink) }?.detach()
    sink.attach()
  }

  override fun stop(trackId: String) {
    synchronized(sinks) { sinks.remove(trackId) }?.detach()
  }

  override fun jpeg(trackId: String, frameId: Double, promise: Promise) {
    val sink = synchronized(sinks) { sinks[trackId] }
    if (sink == null) {
      promise.reject(GONE, "the camera track $trackId is not sampled")
      return
    }
    sink.jpeg(frameId.toLong()) { jpeg ->
      if (jpeg != null) promise.resolve(jpeg) else promise.reject(GONE, "frame $frameId is no longer held")
    }
  }

  override fun addListener(eventName: String) = Unit

  override fun removeListeners(count: Double) = Unit

  override fun invalidate() {
    super.invalidate()
    val all = synchronized(sinks) { sinks.values.toList().also { sinks.clear() } }
    all.forEach { it.detach() }
    worker.shutdown()
  }

  private fun emit(trackId: String, frameId: Long, capturedAt: Long) {
    val payload =
      Arguments.createMap().apply {
        putString("trackId", trackId)
        putDouble("frameId", frameId.toDouble())
        putDouble("capturedAt", capturedAt.toDouble())
      }
    reactApplicationContext
      .getJSModule(DeviceEventManagerModule.RCTDeviceEventEmitter::class.java)
      .emit(FRAME_EVENT, payload)
  }

  companion object {
    const val NAME = "StreamAgentsCameraFrames"
    private const val FRAME_EVENT = "StreamAgentsCameraFramesOnFrame"
    private const val GONE = "E_FRAME_GONE"
  }
}
