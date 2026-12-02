package io.getstream.agents.android.core

import kotlin.time.Duration
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeMark
import kotlin.time.TimeSource
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withTimeoutOrNull

/**
 * How long the device may be without a network and still be moving from one to another rather
 * than offline. A Wi-Fi to cellular handover says Wi-Fi went before cellular is the default, a few
 * hundred milliseconds apart; airplane mode going off, or a real outage, leaves the device with
 * none for seconds. Back on cellular within this, the socket is opened again at once.
 */
private val HANDOVER = 1.seconds

/**
 * Whether a session's socket can carry anything, decided from what the device says of its
 * network and of the app: what lets the socket go, holds an attempt to open it again until one
 * could get through, and cuts a wait between two attempts short.
 *
 * The app going to the background keeps the socket for a grace period, so a reply in flight or a
 * tool running can finish, then lets it go, so the router hears it go rather than timing out a
 * socket a frozen app cannot read. A session on a call keeps it: the call keeps the app running,
 * and the agent still calls its tools.
 *
 * Only what Android says is not here: [DeviceWatch] hands it the signals and acts on what it
 * decides, so the decisions themselves need no device to be checked. [time] says how long the
 * network has been gone.
 */
internal class Recovery(private val time: TimeSource = TimeSource.Monotonic) {
    /** Something the device said. */
    sealed interface Signal {
        /**
         * [network] is the default network, the first reading of one included: anything that
         * tells one network from another, such as Android's `Network`. [cellular] when it is a
         * mobile network, which Wi-Fi often follows. [onCall] when the session is on a call, which
         * cannot wait for Wi-Fi without the agent's socket.
         */
        data class NetworkAvailable(val network: Any, val cellular: Boolean = false, val onCall: Boolean = false) : Signal

        /** The default network [network] went, and no other took its place. */
        data class NetworkLost(val network: Any) : Signal

        /** The app went to the background: none of its activities is started any more. */
        data object Background : Signal

        /**
         * What the app was doing when the watch began: [appStarted] when one of its activities is
         * started. One that is not, such as a process woken by a push or a worker, is in the
         * background, though it never went there while watched.
         */
        data class Watching(val appStarted: Boolean) : Signal

        /** The app's grace period in the background, from its last [Background], is over. */
        data object GraceOver : Signal

        /** The app came back to the foreground. */
        data object Foreground : Signal

        /** The wait for the network to settle, from a [Decision.Settle], is over. */
        data object Settled : Signal
    }

    /** What the session does about a [Signal]. */
    enum class Decision {
        /** Nothing. */
        None,

        /**
         * Lets the socket go as lost, rather than read on a connection nothing will come over:
         * the network went, or the default moved to another one.
         */
        LetGo,

        /** Lets the socket go, unless the session is on a call, as the app is in the background. */
        LetGoInBackground,

        /** Cuts a wait to open the socket again short: one could get through now. */
        Wake,

        /** Starts the app's grace period in the background, over in a [Signal.GraceOver]. */
        TimeGrace,

        /**
         * Waits for the network to settle, over in a [Signal.Settled], before the socket is
         * opened again: cellular coming back after the device was offline is often followed
         * seconds later by Wi-Fi.
         */
        Settle,
    }

    /** What the device last said of the network: null before it said anything. */
    private var network: Boolean? = null

    /** The default network the device last said is there, while it is. */
    private var current: Any? = null

    /** When the network went, while it is gone. */
    private var lostAt: TimeMark? = null

    /**
     * Whether the network came back on cellular and the socket waits to see if another takes its
     * place, so that it is opened once, on that one, rather than on both. Offline until then.
     */
    private var settling = false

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
            is Signal.NetworkLost -> {
                // One the default moved away from, going after another took its place.
                if (was == true && signal.network != current) return Decision.None
                network = false
                current = null
                settling = false
                if (was != true) return Decision.None
                lostAt = time.markNow()
                isOffline = true
                Decision.LetGo
            }
            is Signal.NetworkAvailable -> {
                val before = current
                val offlineFor = lostAt?.elapsedNow()
                network = true
                current = signal.network
                lostAt = null
                when {
                    // Another took the place of cellular while the socket waited, which was never
                    // opened on that one: it is opened now, on this.
                    settling -> if (signal.network == before) Decision.None else settle()
                    // Back on cellular after the socket was let go for the network going: opened
                    // on it now, the socket would be let go and opened again if Wi-Fi took its
                    // place a few seconds later. Not after a first reading of none, which let
                    // nothing go and may have a socket open on this already; nor within a moment
                    // of the loss, a handover; nor on a call, where seconds without the agent's
                    // socket are heard.
                    was == false && signal.cellular && !signal.onCall && offlineFor != null && offlineFor >= HANDOVER -> {
                        settling = true
                        Decision.Settle
                    }
                    else -> {
                        isOffline = false
                        when (was) {
                            // The default moved to another network, often with no word of the old
                            // one going: a socket on that one may never hear it went, so it is let
                            // go and opened again at once, on this one.
                            true -> if (signal.network == before) Decision.None else Decision.LetGo
                            false -> {
                                wakes.update { it + 1 }
                                Decision.Wake
                            }
                            null -> Decision.None
                        }
                    }
                }
            }
            Signal.Settled -> if (settling) settle() else Decision.None
            Signal.Background -> away()
            is Signal.Watching -> if (signal.appStarted) Decision.None else away()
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

    /** Ends the wait for the network to settle: the socket may be opened again, at once. */
    private fun settle(): Decision {
        settling = false
        isOffline = false
        wakes.update { it + 1 }
        return Decision.Wake
    }

    private fun away(): Decision {
        isAway = true
        hasTime = true
        return Decision.TimeGrace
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
