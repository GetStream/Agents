package io.getstream.agents.android.core

import kotlin.time.Duration
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Whether a text session's socket can carry anything, decided from what the device says of its
 * network and of the app: what lets the socket go, holds an attempt to open it again until one
 * could get through, and cuts a wait between two attempts short.
 *
 * The app going to the background keeps the socket for a grace period, so a reply in flight or a
 * tool running can finish, then lets it go, so the router hears it go rather than timing out a
 * socket a frozen app cannot read. A session on a call keeps it: the call keeps the app running,
 * and the agent still calls its tools.
 *
 * Only what Android says is not here: [DeviceWatch] hands it the signals and acts on what it
 * decides, so the decisions themselves need no device to be checked.
 */
internal class Recovery {
    /** Something the device said. */
    enum class Signal {
        /** A default network is there, the first reading of one included. */
        NetworkAvailable,

        /** The default network went, and no other took its place. */
        NetworkLost,

        /** The app went to the background: none of its activities is started any more. */
        Background,

        /** The app's grace period in the background, from its last [Background], is over. */
        GraceOver,

        /** The app came back to the foreground. */
        Foreground,
    }

    /** What the session does about a [Signal]. */
    enum class Decision {
        /** Nothing. */
        None,

        /** Lets the socket go as lost, rather than read on a connection nothing will come over. */
        LetGo,

        /** Lets the socket go, unless the session is on a call, as the app is in the background. */
        LetGoInBackground,

        /** Cuts a wait to open the socket again short: one could get through now. */
        Wake,
    }

    /** What the device last said of the network: null before it said anything. */
    private var network: Boolean? = null

    /**
     * Whether the network is gone: the reading changed from there to gone, and has not changed
     * back. A first reading of none is not believed, and neither is not knowing yet: a reading
     * stuck there would stop every attempt to open the socket again.
     */
    @Volatile var isOffline: Boolean = false
        private set

    /** Whether the app is in the background: from when it went until it is back. */
    @Volatile var isAway: Boolean = false
        private set

    /** Whether the app's grace period in the background is still running. */
    @Volatile var hasTime: Boolean = false
        private set

    /** Counts the wakes, so a wait started before one is cut short by it and one started after is not. */
    private val wakes = MutableStateFlow(0L)

    /** Takes in what the device said, and says what to do about it. */
    @Synchronized
    fun on(signal: Signal): Decision {
        val was = network
        return when (signal) {
            Signal.NetworkLost -> {
                network = false
                if (was != true) return Decision.None
                isOffline = true
                Decision.LetGo
            }
            Signal.NetworkAvailable -> {
                network = true
                isOffline = false
                if (was != false) return Decision.None
                wakes.update { it + 1 }
                Decision.Wake
            }
            Signal.Background -> {
                isAway = true
                hasTime = true
                Decision.None
            }
            Signal.GraceOver -> {
                // Late, after the app came back, or after it went again and started another.
                if (!isAway || !hasTime) return Decision.None
                hasTime = false
                Decision.LetGoInBackground
            }
            Signal.Foreground -> {
                val away = isAway
                isAway = false
                hasTime = false
                if (!away) return Decision.None
                wakes.update { it + 1 }
                Decision.Wake
            }
        }
    }

    /** Whether [decision] lets the socket go, for a session that is [onCall] or not. */
    fun letsGo(decision: Decision, onCall: Boolean): Boolean =
        decision == Decision.LetGo || (decision == Decision.LetGoInBackground && !onCall)

    /**
     * Whether a socket that just opened is let go of at once: the app went to the background while
     * it was opening, and its grace period is over, so nothing would read it.
     */
    fun letsGoOnOpening(onCall: Boolean): Boolean = isAway && !hasTime && !onCall

    /**
     * Whether an attempt to open the socket again could get through: not with the network gone,
     * nor in the background, unless a call keeps the app running.
     */
    fun mayTry(onCall: Boolean): Boolean = !isOffline && (!isAway || onCall)

    /** Waits [wait], or until woken. */
    suspend fun pause(wait: Duration) {
        if (wait <= Duration.ZERO) return
        val seen = wakes.value
        withTimeoutOrNull(wait) { wakes.first { it != seen } }
    }

    /** Waits until an attempt could get through, which is at once when one could already. */
    suspend fun untilMayTry(onCall: () -> Boolean) {
        while (true) {
            val seen = wakes.value
            if (mayTry(onCall())) return
            wakes.first { it != seen }
        }
    }
}
