package io.getstream.agents.android.core

import kotlinx.coroutines.CancellationException

/**
 * What went wrong talking to the router, or, for a voice session, to Stream Video or the
 * device's microphone and camera.
 *
 * Cancellation is never one of these. A cancelled coroutine throws `CancellationException`,
 * which is left alone so that a screen that goes away mid-request is not reported as a failure.
 */
public sealed class AgentsException(message: String, cause: Throwable? = null) :
    Exception(message, cause) {

    /**
     * The router refused the request, or the socket's handshake. [reason] is what it said.
     *
     * [type] is the kind of failure, which decides the status (`invalid_request`, `permission`,
     * `not_found`, `rate_limited`, ...). [code] is what to branch on (`validation_failed`,
     * `not_found`, ...). Both are strings, because the router adds values. [docUrl]
     * explains the code. All three are null when the body was not the router's, such as a
     * proxy's page, and [reason] is then that body, cut short, or the status phrase.
     *
     * [requestId] is the response's `X-Request-Id`, which is what to quote to support: a 500
     * says only "something went wrong". [retryAfterSeconds] is how long the router said to wait,
     * from its `Retry-After` in whole seconds, on a request or a refused socket handshake: a 429
     * for a device that has used up its day or minted too many guests, or a 503 when spend could
     * not be checked. Null when it named no wait, or named it as a date.
     */
    public class Http(
        public val status: Int,
        public val reason: String,
        public val retryAfterSeconds: Long? = null,
        public val type: String? = null,
        public val code: String? = null,
        public val docUrl: String? = null,
        public val requestId: String? = null,
    ) : AgentsException(
        "the router answered $status: $reason" + requestId?.let { " (request $it)" }.orEmpty(),
    )

    /**
     * The request never got an answer. On a voice session it is also whatever Stream Video or the
     * device failed with, such as a microphone the person did not allow, which [cause] says.
     */
    public class Transport(cause: Throwable) :
        AgentsException("could not get through: ${cause.message}", cause)

    /** The socket ended before the session did. */
    public class SocketClosed(public val code: Int, public val reason: String) :
        AgentsException(
            if (reason.isEmpty()) "the session socket closed ($code)"
            else "the session socket closed ($code): $reason",
        )

    /** The router answered with something this SDK cannot read. */
    public class Unreadable(what: String, cause: Throwable? = null) :
        AgentsException("could not read the router's answer: $what", cause)

    /** What was asked for cannot be sent, and was refused before any request. */
    public class Configuration(message: String) : AgentsException(message)

    /** Connecting to Stream Chat failed for a reason Stream's Chat SDK gave rather than threw. */
    public class ChatFailed(reason: String) : AgentsException(reason)

    /** Joining the call failed for a reason Stream's Video SDK gave rather than threw. */
    public class CallFailed(reason: String) : AgentsException(reason)

    /**
     * A collector of [AgentSession.events] fell this many events behind. It read the ones it
     * held, in order, and its flow ended here rather than go on with a hole in it. The session
     * goes on, its tool calls answered: collecting [AgentSession.events] again reads what comes
     * next.
     */
    public class FellBehind(public val events: Int) :
        AgentsException("a collector of the session's events fell $events behind, so its flow ended; the session goes on")

    /**
     * The agent reported something going wrong in the conversation, over its socket rather than
     * in answer to a request: [Conversation.failure]. [code] is what a program branches on, such
     * as `prompt_injection` for a question the screen refused, and empty when the router named
     * none; [context] is the part of the agent that failed, such as `stt`, `llm`, `tts` or
     * `edge`, and empty when the router named none; the message is for a person, and is never
     * empty: when the agent gave no sentence it says what the report does name, such as
     * "the agent reported a failure in llm (rate_limited)", so a banner showing it is never blank.
     *
     * Compared by what it holds, so a conversation that reports the same thing is the same.
     */
    public class Reported(public val code: String, public val context: String, message: String) :
        AgentsException(message.ifEmpty { said(code, context) }) {
        override fun equals(other: Any?): Boolean =
            other is Reported && code == other.code && context == other.context && message == other.message

        override fun hashCode(): Int = listOf(code, context, message).hashCode()

        override fun toString(): String = "Reported(code=$code, context=$context, message=$message)"

        private companion object {
            fun said(code: String, context: String): String =
                "the agent reported a failure" +
                    (if (context.isEmpty()) "" else " in $context") +
                    (if (code.isEmpty()) "" else " ($code)")
        }
    }

    /**
     * A 403 whose code is `server_side_only`: what a device gets for a path or a field only a
     * backend may send. The router also answers 403 for a suspended account and an app that
     * admits no guests, which a backend would not get past either, so those are not this.
     */
    public val isServerSideOnly: Boolean
        get() = this is Http && status == 403 && code == "server_side_only"

    @InternalAgentsApi
    public companion object {
        /**
         * What to report [error] as: nothing for none or a cancellation, which is a leave or a
         * screen going away rather than a failure; itself when it is one of these; and otherwise
         * a failure to get through, which keeps it.
         */
        public fun reporting(error: Throwable?): AgentsException? = when (error) {
            null, is CancellationException -> null
            is AgentsException -> error
            else -> Transport(error)
        }
    }
}
