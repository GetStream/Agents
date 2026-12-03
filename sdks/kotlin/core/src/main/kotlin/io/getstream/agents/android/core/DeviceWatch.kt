package io.getstream.agents.android.core

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import kotlin.time.Duration.Companion.seconds

/**
 * How long a text session's socket is kept once the app is in the background, so a reply in
 * flight or a tool running can finish.
 *
 * Stream Chat lets its socket go as soon as the process stops, which [ProcessLifecycleOwner] says
 * 700 ms after the last activity stops, so a rotation is not a trip to the background. A
 * conversation with an agent is more often mid-reply than a chat is, so it is kept a while
 * longer, but not much: an app in the background with nothing in the foreground is soon cached,
 * and recent Android versions freeze cached apps within seconds, after which nothing reads the
 * socket and the router is better told it went.
 */
private val BACKGROUND_GRACE = 10.seconds

/**
 * How long a socket waits, once the network came back on cellular after the device was offline,
 * for Wi-Fi to take its place: on an emulator and on phones that held both, Wi-Fi followed
 * cellular three to four seconds later.
 */
private val NETWORK_SETTLE = 5.seconds

/**
 * Hands [recovery] what Android says of the default network and of the app going to the
 * background and coming back, for as long as a text session is followed, and tells [lost] when
 * it decides the socket can carry nothing more. [onCall] says whether the session is on a call,
 * which keeps its socket through the background.
 *
 * Started once and stopped once: a watch stopped before it started never starts, so nothing is
 * left registered after the session lets go of it. The app's lifecycle is observed, and the grace
 * period timed, on the main thread, which is the only one a lifecycle takes observers on.
 */
internal class DeviceWatch(
    context: Context,
    val recovery: Recovery,
    private val onCall: () -> Boolean,
    private val lost: (reason: String) -> Unit,
) {
    private val connectivity: ConnectivityManager? = context.getSystemService(ConnectivityManager::class.java)
    private val main = Handler(Looper.getMainLooper())
    private val lock = Any()
    private var started = false
    private var stopped = false
    private var watchingNetwork = false

    private val network = object : ConnectivityManager.NetworkCallback() {
        // What the network is comes next, in onCapabilitiesChanged, from Android 8 on: asked for
        // here it may be stale or missing. Before that nothing promises it comes, so the network
        // is taken as there now, and as not cellular.
        override fun onAvailable(network: Network) {
            if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) available(network, cellular = false)
        }

        // Said again whenever anything about the network changes, which for the same network
        // decides nothing.
        override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) =
            available(network, cellular = capabilities.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR))

        override fun onLost(network: Network) = act(recovery.on(Recovery.Signal.NetworkLost(network)))
    }

    private fun available(network: Network, cellular: Boolean) =
        act(recovery.on(Recovery.Signal.NetworkAvailable(network, cellular = cellular, onCall = onCall())))

    private val graceOver = Runnable { act(recovery.on(Recovery.Signal.GraceOver)) }

    private val settled = Runnable { act(recovery.on(Recovery.Signal.Settled)) }

    private val app = object : DefaultLifecycleObserver {
        override fun onStart(owner: LifecycleOwner) {
            main.removeCallbacks(graceOver)
            act(recovery.on(Recovery.Signal.Foreground))
        }

        override fun onStop(owner: LifecycleOwner) = act(recovery.on(Recovery.Signal.Background))
    }

    fun start() {
        synchronized(lock) {
            if (started || stopped) return
            started = true
            // Observing a lifecycle that is started already replays its start, which is not the app
            // coming back; one that is not says nothing until it starts or stops, so what it is
            // doing is read as it is added.
            onMain {
                if (synchronized(lock) { stopped }) return@onMain
                val lifecycle = ProcessLifecycleOwner.get().lifecycle
                lifecycle.addObserver(app)
                act(recovery.on(Recovery.Signal.Watching(lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))))
            }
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
            if (started) {
                onMain {
                    ProcessLifecycleOwner.get().lifecycle.removeObserver(app)
                    main.removeCallbacks(graceOver)
                    main.removeCallbacks(settled)
                }
            }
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

    /** Runs [block] on the main thread: now when this is it, else after what was posted before it. */
    private fun onMain(block: () -> Unit) {
        if (Looper.myLooper() == Looper.getMainLooper()) block() else main.post(block)
    }

    private fun act(decision: Recovery.Decision) {
        if (decision == Recovery.Decision.Settle) {
            main.removeCallbacks(settled)
            main.postDelayed(settled, NETWORK_SETTLE.inWholeMilliseconds)
            return
        }
        if (decision == Recovery.Decision.TimeGrace) {
            main.removeCallbacks(graceOver)
            main.postDelayed(graceOver, BACKGROUND_GRACE.inWholeMilliseconds)
            return
        }
        if (!recovery.letsGo(decision, onCall())) return
        lost(
            when {
                decision != Recovery.Decision.LetGo -> "the app has been in the background for $BACKGROUND_GRACE"
                recovery.isOffline -> "the network went away"
                else -> "the device moved to another network"
            },
        )
    }
}
