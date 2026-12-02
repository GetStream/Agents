package io.getstream.agents.android.core

import android.util.Log

private const val TAG = "StreamAgents"

/**
 * Writes to logcat, at warn level, what failed while the SDK carried on. The [cause] goes as the
 * throwable, so logcat prints its stack trace.
 */
internal fun warn(message: String, cause: Throwable? = null) {
    Log.w(TAG, message, cause)
}
