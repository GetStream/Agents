package io.getstream.agents.reactnative

import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import io.getstream.agents.reactnative.agent.StreamAgentsAgentController

/**
 * The `StreamAgentsAgent` TurboModule used by the agent views: this install's identifier and the
 * sign-ins of tool calls. The implementation is in [StreamAgentsAgentController].
 */
class StreamAgentsAgentModule(
  reactContext: ReactApplicationContext,
) : NativeStreamAgentsAgentSpec(reactContext) {
  private val controller = StreamAgentsAgentController(reactContext)

  override fun getName(): String = NAME

  override fun initialize() {
    super.initialize()
    controller.initialize()
  }

  override fun invalidate() {
    super.invalidate()
    controller.invalidate()
  }

  override fun installId(): String = controller.installId()

  override fun openAuthSession(url: String, callbackScheme: String, promise: Promise) =
    controller.openAuthSession(url, callbackScheme, promise)

  companion object {
    const val NAME = StreamAgentsAgentController.NAME
  }
}
