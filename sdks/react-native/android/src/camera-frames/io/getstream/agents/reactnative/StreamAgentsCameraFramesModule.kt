package io.getstream.agents.reactnative

import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.modules.core.DeviceEventManagerModule
import com.oney.WebRTCModule.WebRTCModule
import io.getstream.agents.reactnative.camera.CameraFramesSink
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import org.webrtc.VideoTrack

/**
 * The `StreamAgentsCameraFrames` TurboModule: samples a local video track of the call for the
 * agent, as the Kotlin SDK's `CameraFilter` does through Stream Video's filter. Compiled only when
 * the app has Stream Video's WebRTC, whose module holds the track.
 */
class StreamAgentsCameraFramesModule(
  reactContext: ReactApplicationContext,
) : NativeStreamAgentsCameraFramesSpec(reactContext) {
  private val sinks = mutableMapOf<String, CameraFramesSink>()
  private val encoder: ExecutorService = Executors.newSingleThreadExecutor()

  override fun getName(): String = NAME

  override fun start(trackId: String, every: Double, longestSide: Double, quality: Double) {
    val webrtc = reactApplicationContext.getNativeModule(WebRTCModule::class.java) ?: return
    val track = webrtc.getTrackById(trackId) as? VideoTrack ?: return
    val sink =
      CameraFramesSink(track, every.toLong(), longestSide.toInt(), (quality * 100).toInt(), encoder) { jpeg, at ->
        emit(trackId, jpeg, at)
      }
    synchronized(sinks) { sinks.put(trackId, sink) }?.detach()
    sink.attach()
  }

  override fun stop(trackId: String) {
    synchronized(sinks) { sinks.remove(trackId) }?.detach()
  }

  override fun addListener(eventName: String) = Unit

  override fun removeListeners(count: Double) = Unit

  override fun invalidate() {
    super.invalidate()
    val all = synchronized(sinks) { sinks.values.toList().also { sinks.clear() } }
    all.forEach { it.detach() }
    encoder.shutdown()
  }

  private fun emit(trackId: String, jpeg: String, capturedAt: Long) {
    val payload =
      Arguments.createMap().apply {
        putString("trackId", trackId)
        putString("jpeg", jpeg)
        putDouble("capturedAt", capturedAt.toDouble())
      }
    reactApplicationContext
      .getJSModule(DeviceEventManagerModule.RCTDeviceEventEmitter::class.java)
      .emit(FRAME_EVENT, payload)
  }

  companion object {
    const val NAME = "StreamAgentsCameraFrames"
    private const val FRAME_EVENT = "StreamAgentsCameraFramesOnFrame"
  }
}
