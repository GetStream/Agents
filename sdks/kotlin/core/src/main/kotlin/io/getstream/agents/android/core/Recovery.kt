package io.getstream.agents.android.core

import kotlin.time.Duration
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Whether a text session's socket can carry anything, decided from what the device says of its
 * network: what lets the socket go, holds an attempt to open it again until one could get
 * through, and cuts a wait between two attempts short.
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
    }

    /** What the session does about a [Signal]. */
    enum class Decision {
        /** Nothing. */
        None,

        /** Lets the socket go as lost, rather than read on a connection nothing will come over. */
        LetGo,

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
        }
    }

    /** Whether an attempt to open the socket again could get through: not with the network gone. */
    fun mayTry(): Boolean = !isOffline

    /** Waits [wait], or until woken. */
    suspend fun pause(wait: Duration) {
        if (wait <= Duration.ZERO) return
        val seen = wakes.value
        withTimeoutOrNull(wait) { wakes.first { it != seen } }
    }

    /** Waits until an attempt could get through, which is at once when one could already. */
    suspend fun untilMayTry() {
        while (true) {
            val seen = wakes.value
            if (mayTry()) return
            wakes.first { it != seen }
        }
    }
}
