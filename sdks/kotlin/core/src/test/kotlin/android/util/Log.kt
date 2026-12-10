package android.util

import java.util.concurrent.CopyOnWriteArrayList

/**
 * Logcat as the JVM tests see it: in place of android.jar's, whose methods only throw, so that what
 * the SDK logs can be checked. Each call is kept in [logged] rather than printed.
 */
object Log {
    const val VERBOSE: Int = 2
    const val DEBUG: Int = 3
    const val INFO: Int = 4
    const val WARN: Int = 5
    const val ERROR: Int = 6
    const val ASSERT: Int = 7

    /** One call, at [priority], with what it was given. */
    data class Entry(val priority: Int, val tag: String?, val message: String?, val throwable: Throwable?)

    /** Every call so far, oldest first. */
    val logged: MutableList<Entry> = CopyOnWriteArrayList()

    /** Run on the calling thread before each call is kept, so a test can hold the thread that logs. */
    @Volatile var beforeLogged: ((Entry) -> Unit)? = null

    private fun log(priority: Int, tag: String?, message: String?, throwable: Throwable? = null): Int {
        beforeLogged?.invoke(Entry(priority, tag, message, throwable))
        logged += Entry(priority, tag, message, throwable)
        return 0
    }

    @JvmStatic fun v(tag: String?, msg: String?): Int = log(VERBOSE, tag, msg)

    @JvmStatic fun v(tag: String?, msg: String?, tr: Throwable?): Int = log(VERBOSE, tag, msg, tr)

    @JvmStatic fun d(tag: String?, msg: String?): Int = log(DEBUG, tag, msg)

    @JvmStatic fun d(tag: String?, msg: String?, tr: Throwable?): Int = log(DEBUG, tag, msg, tr)

    @JvmStatic fun i(tag: String?, msg: String?): Int = log(INFO, tag, msg)

    @JvmStatic fun i(tag: String?, msg: String?, tr: Throwable?): Int = log(INFO, tag, msg, tr)

    @JvmStatic fun w(tag: String?, msg: String?): Int = log(WARN, tag, msg)

    @JvmStatic fun w(tag: String?, msg: String?, tr: Throwable?): Int = log(WARN, tag, msg, tr)

    @JvmStatic fun w(tag: String?, tr: Throwable?): Int = log(WARN, tag, null, tr)

    @JvmStatic fun e(tag: String?, msg: String?): Int = log(ERROR, tag, msg)

    @JvmStatic fun e(tag: String?, msg: String?, tr: Throwable?): Int = log(ERROR, tag, msg, tr)

    @JvmStatic fun wtf(tag: String?, msg: String?): Int = log(ASSERT, tag, msg)

    @JvmStatic fun wtf(tag: String?, msg: String?, tr: Throwable?): Int = log(ASSERT, tag, msg, tr)

    @JvmStatic fun wtf(tag: String?, tr: Throwable?): Int = log(ASSERT, tag, null, tr)

    @JvmStatic fun println(priority: Int, tag: String?, msg: String?): Int = log(priority, tag, msg)

    @JvmStatic fun isLoggable(tag: String?, level: Int): Boolean = true

    @JvmStatic fun getStackTraceString(tr: Throwable?): String = tr?.stackTraceToString().orEmpty()
}
