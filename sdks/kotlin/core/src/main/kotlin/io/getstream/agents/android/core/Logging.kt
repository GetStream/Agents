package io.getstream.agents.android.core

import android.util.Log

private const val TAG = "StreamAgents"

/**
 * Writes to logcat, at warn level, what failed while the SDK carried on. What it failed with goes
 * in as [described], never as the throwable: logcat would print its stack trace, whose causes'
 * messages are OkHttp's, and those name the router's host and port.
 */
internal fun warn(message: String) {
    Log.w(TAG, message)
}

/**
 * Writes to logcat, at info level, what the SDK did on its own that an app developer would want to
 * follow, such as a socket dropping and being opened again. Never a token, a URL or what was said.
 */
internal fun info(message: String) {
    Log.i(TAG, message)
}

/**
 * What [error] is written to logcat as: its type, with what this SDK said of it where that names
 * nothing of the network. A refusal is its status and the request id support asks for, since the
 * router's reason is its own text; a configuration error is the SDK's own sentence. Anything else
 * is its type alone, since its message, a transport failure's above all, can name the router's
 * host.
 */
internal fun described(error: Throwable): String = when (error) {
    is AgentsException.Http -> "HTTP ${error.status}" + error.requestId?.let { ", request $it" }.orEmpty()
    is AgentsException.Configuration -> "${error::class.java.simpleName}: ${error.message}"
    else -> error::class.java.simpleName
}
