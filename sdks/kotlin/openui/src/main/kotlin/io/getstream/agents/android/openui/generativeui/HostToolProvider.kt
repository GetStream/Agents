package io.getstream.agents.android.openui.generativeui

import io.getstream.agents.android.ui.AIUIHost
import io.getstream.agents.android.openui.lang.OpenUIObject
import io.getstream.agents.android.openui.lang.OpenUIValue
import io.getstream.agents.android.openui.lang.ToolProvider

/**
 * Runs the tools of `Query()` and `Mutation()` with the host's tools, on the device. A `Query` runs
 * by itself as the UI shows, so it runs only a read-only tool; a `Mutation`, from a tap, runs any of
 * the host's. A tool the host has none of, that may not run, or that fails, throws
 * `AIUIToolException`, which the query or mutation reports.
 */
internal class HostToolProvider(private val host: AIUIHost) : ToolProvider {
    override suspend fun callTool(name: String, arguments: OpenUIObject): OpenUIValue =
        callTool(name, arguments, userInitiated = false)

    override suspend fun callTool(name: String, arguments: OpenUIObject, userInitiated: Boolean): OpenUIValue =
        openUIValue(host.runTool(name, arguments.plainValue, userInitiated))
}
