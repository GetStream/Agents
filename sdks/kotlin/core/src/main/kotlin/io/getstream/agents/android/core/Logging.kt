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
 * What [error] is written to logcat as: its type, and its message where that names nothing of the
 * network. A refusal is its status and the request id support asks for, since the router's reason
 * is its own text. A failure to reach anything, a [AgentsException.Transport] or an `IOException`
 * such as OkHttp's, or one caused by either, is its type alone: its message can name the router's
 * host and port. Anything else, such as what an `on(...)` handler or the app's `TokenProvider`
 * threw, keeps its message, which is the app's own.
 */
internal fun described(error: Throwable): String = when {
    error is AgentsException.Http -> "HTTP ${error.status}" + error.requestId?.let { ", request $it" }.orEmpty()
    error.reachedForTheNetwork() || error.message.isNullOrEmpty() -> named(error)
    else -> "${named(error)}: ${error.message}"
}

/** Whether this, or what caused it, is a failure to reach something over the network. */
private fun Throwable.reachedForTheNetwork(): Boolean =
    generateSequence(this) { it.cause.takeUnless { cause -> cause === it } }
        .take(MAX_CAUSES)
        .any { it is AgentsException.Transport || it is java.io.IOException }

/**
 * [error]'s type, or for an anonymous class, which has no name, the nearest type it extends that
 * has one. Under R8 it is whatever name the app's rules keep.
 */
private fun named(error: Throwable): String =
    generateSequence<Class<*>>(error.javaClass) { it.superclass }
        .map { it.simpleName }
        .firstOrNull { it.isNotEmpty() } ?: "an exception"

/** How far down a chain of causes is looked, which a cause that loops back would make endless. */
private const val MAX_CAUSES = 16
