package io.getstream.agents.android.core

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network

/**
 * Hands [recovery] what Android says of the default network, for as long as a text session is
 * followed, and tells [lost] when it decides the socket can carry nothing more.
 *
 * Started once and stopped once: a watch stopped before it started never starts, so nothing is
 * left registered after the session lets go of it.
 */
internal class DeviceWatch(
    context: Context,
    val recovery: Recovery,
    private val lost: (reason: String) -> Unit,
) {
    private val connectivity: ConnectivityManager? = context.getSystemService(ConnectivityManager::class.java)
    private val lock = Any()
    private var started = false
    private var stopped = false
    private var watchingNetwork = false

    private val network = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = act(recovery.on(Recovery.Signal.NetworkAvailable))

        override fun onLost(network: Network) = act(recovery.on(Recovery.Signal.NetworkLost))
    }

    fun start() {
        synchronized(lock) {
            if (started || stopped) return
            started = true
            val manager = connectivity ?: return
            watchingNetwork = try {
                manager.registerDefaultNetworkCallback(network)
                true
            } catch (_: RuntimeException) {
                // An app may hold 100 callbacks at once. Past that, or without the permission, the
                // socket is followed as it is with no context: by its healthchecks alone.
                false
            }
        }
    }

    fun stop() {
        synchronized(lock) {
            if (stopped) return
            stopped = true
            if (watchingNetwork) {
                try {
                    connectivity?.unregisterNetworkCallback(network)
                } catch (_: IllegalArgumentException) {
                    // Not registered after all, which is what this wanted.
                }
                watchingNetwork = false
            }
        }
    }

    private fun act(decision: Recovery.Decision) {
        if (decision == Recovery.Decision.LetGo) lost("the network went away")
    }
}
