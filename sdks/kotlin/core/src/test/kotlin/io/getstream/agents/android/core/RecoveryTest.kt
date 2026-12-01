package io.getstream.agents.android.core

import io.getstream.agents.android.core.Recovery.Decision
import io.getstream.agents.android.core.Recovery.Signal
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.seconds
import kotlin.time.measureTime
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

/** What a text session decides from the device's signals, without a device. Waits run in real time. */
class RecoveryTest {
    private val recovery = Recovery()

    @Test
    fun `a first reading of no network is not believed`() {
        assertEquals(Decision.None, recovery.on(Signal.NetworkLost))

        assertFalse(recovery.isOffline)
        assertTrue(recovery.mayTry(), "a reading stuck on no network would stop every reconnect")
    }

    @Test
    fun `the network going lets the socket go and holds every attempt until it is back`() {
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable))
        // Another network taking the default's place is not the network coming back.
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable))

        assertEquals(Decision.LetGo, recovery.on(Signal.NetworkLost))
        assertFalse(recovery.mayTry())
        assertEquals(Decision.Wake, recovery.on(Signal.NetworkAvailable))
        assertTrue(recovery.mayTry())
    }

    @Test
    fun `an attempt held for the network is made as soon as it is back`() = runBlocking {
        recovery.on(Signal.NetworkAvailable)
        recovery.on(Signal.NetworkLost)
        val waiting = launch(start = CoroutineStart.UNDISPATCHED) { recovery.untilMayTry() }
        delay(200)
        assertTrue(waiting.isActive, "an attempt was made with the network gone")

        recovery.on(Signal.NetworkAvailable)

        withTimeout(1.seconds) { waiting.join() }
    }

    @Test
    fun `a wait between attempts is cut short when the network comes back`() = runBlocking {
        recovery.on(Signal.NetworkAvailable)
        recovery.on(Signal.NetworkLost)
        val waiting = launch(start = CoroutineStart.UNDISPATCHED) { recovery.pause(25.seconds) }
        delay(100)

        recovery.on(Signal.NetworkAvailable)

        withTimeout(1.seconds) { waiting.join() }
    }

    @Test
    fun `a wake from before a wait does not cut that wait short`() = runBlocking {
        recovery.on(Signal.NetworkAvailable)
        recovery.on(Signal.NetworkLost)
        recovery.on(Signal.NetworkAvailable)

        val took = measureTime { recovery.pause(300.milliseconds) }

        assertTrue(took >= 300.milliseconds, "a wake that came before the wait cut it to $took")
    }
}
