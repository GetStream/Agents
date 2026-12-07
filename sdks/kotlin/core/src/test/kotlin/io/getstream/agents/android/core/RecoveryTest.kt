package io.getstream.agents.android.core

import io.getstream.agents.android.core.Recovery.Decision
import io.getstream.agents.android.core.Recovery.Signal
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.milliseconds
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TestTimeSource
import kotlin.time.measureTime
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

private const val WIFI = "wifi"
private const val CELLULAR = "cellular"

/**
 * What a text session decides from the device's signals, without a device. Waits run in real time;
 * how long the network has been gone is read from [time].
 */
class RecoveryTest {
    private val time = TestTimeSource()
    private val recovery = Recovery(time)

    @Test
    fun `a first reading of no network is not believed`() {
        assertEquals(Decision.None, recovery.on(Signal.NetworkLost(WIFI)))

        assertFalse(recovery.isOffline)
        assertTrue(recovery.mayTry(onCall = false), "a reading stuck on no network would stop every reconnect")
    }

    @Test
    fun `the network going lets the socket go and holds every attempt until it is back`() {
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable(WIFI)))
        // The same network said again is not the network coming back.
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable(WIFI)))

        assertEquals(Decision.LetGo, recovery.on(Signal.NetworkLost(WIFI)))
        assertFalse(recovery.mayTry(onCall = false))
        assertEquals(Decision.Wake, recovery.on(Signal.NetworkAvailable(WIFI)))
        assertTrue(recovery.mayTry(onCall = false))
    }

    @Test
    fun `cellular coming back and then wifi opens the socket once, on wifi`() {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        time += 5.seconds

        // Airplane mode off: cellular is the default first, and Wi-Fi takes its place seconds later.
        assertEquals(Decision.Settle, recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true)))
        assertFalse(recovery.mayTry(onCall = false), "the socket was opened on cellular, to be let go for wifi")
        val wifi = recovery.on(Signal.NetworkAvailable(WIFI))

        assertEquals(Decision.Wake, wifi, "wifi taking cellular's place let a socket go that was never opened")
        assertTrue(recovery.mayTry(onCall = false))
        assertEquals(Decision.None, recovery.on(Signal.Settled), "a late end of the wait woke the session again")
    }

    @Test
    fun `cellular coming back alone opens the socket once the network has settled`() {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        time += 5.seconds

        assertEquals(Decision.Settle, recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true)))
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true)))
        assertEquals(Decision.Wake, recovery.on(Signal.Settled))
        assertTrue(recovery.mayTry(onCall = false))
        // Wi-Fi coming later is a move like any other.
        assertEquals(Decision.LetGo, recovery.on(Signal.NetworkAvailable(WIFI)))
    }

    @Test
    fun `cellular after a first reading of no network is not waited on, and wifi after it is a move`() {
        // Nothing was let go of, so a socket may be open on cellular already.
        assertEquals(Decision.None, recovery.on(Signal.NetworkLost(WIFI)))
        time += 5.seconds

        val cellular = recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true))

        assertEquals(Decision.Wake, cellular, "the network was never believed gone, yet the socket waited for it to settle")
        assertTrue(recovery.mayTry(onCall = false))
        assertEquals(Decision.LetGo, recovery.on(Signal.NetworkAvailable(WIFI)), "a socket on cellular was kept after wifi took its place")
    }

    @Test
    fun `cellular coming back on a call opens the socket at once`() {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        time += 5.seconds

        val cellular = recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true, onCall = true))

        assertEquals(Decision.Wake, cellular, "a call went seconds longer without the agent's socket")
        assertTrue(recovery.mayTry(onCall = true))
        assertEquals(Decision.None, recovery.on(Signal.Settled))
    }

    @Test
    fun `wifi going and cellular taking its place within a moment opens the socket at once`() {
        recovery.on(Signal.NetworkAvailable(WIFI))

        // A handover: Wi-Fi is said to go before cellular is the default.
        assertEquals(Decision.LetGo, recovery.on(Signal.NetworkLost(WIFI)))
        time += 300.milliseconds
        val cellular = recovery.on(Signal.NetworkAvailable(CELLULAR, cellular = true))

        assertEquals(Decision.Wake, cellular, "a handover waited for the network to settle")
        assertTrue(recovery.mayTry(onCall = false))
        assertEquals(Decision.None, recovery.on(Signal.Settled))
    }

    @Test
    fun `wifi coming back opens the socket at once`() {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))

        assertEquals(Decision.Wake, recovery.on(Signal.NetworkAvailable(WIFI)))
        assertTrue(recovery.mayTry(onCall = false))
    }

    @Test
    fun `the default moving to another network lets the socket go and opens it again at once`() {
        recovery.on(Signal.NetworkAvailable(WIFI))

        // A handover says the new network is there, and often nothing of the old one going.
        val moved = recovery.on(Signal.NetworkAvailable(CELLULAR))

        assertEquals(Decision.LetGo, moved)
        assertTrue(recovery.letsGo(moved, onCall = true), "a socket on the old network was kept")
        assertFalse(recovery.isOffline)
        assertTrue(recovery.mayTry(onCall = false), "the socket was not opened again on the new network")
        // The old one going after the new one took its place is not the network going.
        assertEquals(Decision.None, recovery.on(Signal.NetworkLost(WIFI)))
        assertTrue(recovery.mayTry(onCall = false))
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable(CELLULAR)))
    }

    @Test
    fun `a first reading of a network is not a move to it`() {
        assertEquals(Decision.None, recovery.on(Signal.NetworkAvailable(CELLULAR)))
    }

    @Test
    fun `an attempt held for the network is made as soon as it is back`() = runBlocking {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        val waiting = launch(start = CoroutineStart.UNDISPATCHED) { recovery.untilMayTry { false } }
        delay(200)
        assertTrue(waiting.isActive, "an attempt was made with the network gone")

        recovery.on(Signal.NetworkAvailable(WIFI))

        withTimeout(1.seconds) { waiting.join() }
    }

    @Test
    fun `a wait between attempts is cut short when the network comes back`() = runBlocking {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        val waiting = launch(start = CoroutineStart.UNDISPATCHED) { recovery.pause(25.seconds) }
        delay(100)

        recovery.on(Signal.NetworkAvailable(WIFI))

        withTimeout(1.seconds) { waiting.join() }
    }

    @Test
    fun `a wake from before a wait does not cut that wait short`() = runBlocking {
        recovery.on(Signal.NetworkAvailable(WIFI))
        recovery.on(Signal.NetworkLost(WIFI))
        recovery.on(Signal.NetworkAvailable(WIFI))

        val took = measureTime { recovery.pause(300.milliseconds) }

        assertTrue(took >= 300.milliseconds, "a wake that came before the wait cut it to $took")
    }

    @Test
    fun `the app going to the background keeps the socket for its grace period, then lets it go`() {
        assertEquals(Decision.TimeGrace, recovery.on(Signal.Background))
        assertFalse(recovery.mayTry(onCall = false), "an attempt would be made in the background")

        val over = recovery.on(Signal.GraceOver)

        assertEquals(Decision.LetGoInBackground, over)
        assertTrue(recovery.letsGo(over, onCall = false))
    }

    @Test
    fun `a session on a call keeps its socket in the background and may open it again there`() {
        recovery.on(Signal.Background)

        assertFalse(recovery.letsGo(recovery.on(Signal.GraceOver), onCall = true))
        assertTrue(recovery.mayTry(onCall = true))
        assertFalse(recovery.letsGoOnOpening(onCall = true))
        // The network going is not the background: a call loses its socket to it too.
        assertTrue(recovery.letsGo(Decision.LetGo, onCall = true))
    }

    @Test
    fun `a grace period over after the app came back lets nothing go`() {
        recovery.on(Signal.Background)
        recovery.on(Signal.Foreground)

        assertEquals(Decision.None, recovery.on(Signal.GraceOver))
    }

    @Test
    fun `a socket that opens in the background is let go at once only once the grace period is over`() {
        recovery.on(Signal.Background)
        assertFalse(recovery.letsGoOnOpening(onCall = false), "a socket opened within the grace period was let go")

        recovery.on(Signal.GraceOver)
        assertTrue(recovery.letsGoOnOpening(onCall = false), "a socket opened with no time left was kept")

        recovery.on(Signal.Foreground)
        assertFalse(recovery.letsGoOnOpening(onCall = false))
    }

    @Test
    fun `an attempt held in the background is made as soon as the app is back`() = runBlocking {
        recovery.on(Signal.Background)
        recovery.on(Signal.GraceOver)
        val waiting = launch(start = CoroutineStart.UNDISPATCHED) { recovery.untilMayTry { false } }
        delay(200)
        assertTrue(waiting.isActive, "an attempt was made in the background")

        assertEquals(Decision.Wake, recovery.on(Signal.Foreground))

        withTimeout(1.seconds) { waiting.join() }
    }

    @Test
    fun `a session watched from the background is in the background, and let go once its grace period is over`() {
        assertEquals(Decision.TimeGrace, recovery.on(Signal.Watching(appStarted = false)))
        assertTrue(recovery.isAway)
        assertFalse(recovery.mayTry(onCall = false), "an attempt would be made in the background")
        assertFalse(recovery.letsGoOnOpening(onCall = false), "a socket opened within the grace period was let go")

        val over = recovery.on(Signal.GraceOver)

        assertEquals(Decision.LetGoInBackground, over)
        assertTrue(recovery.letsGo(over, onCall = false))
        assertTrue(recovery.letsGoOnOpening(onCall = false))
        assertEquals(Decision.Wake, recovery.on(Signal.Foreground))
    }

    @Test
    fun `a session on a call watched from the background keeps its socket`() {
        recovery.on(Signal.Watching(appStarted = false))

        assertFalse(recovery.letsGo(recovery.on(Signal.GraceOver), onCall = true))
        assertTrue(recovery.mayTry(onCall = true))
        assertFalse(recovery.letsGoOnOpening(onCall = true))
    }

    @Test
    fun `a session watched from the foreground is not away`() {
        assertEquals(Decision.None, recovery.on(Signal.Watching(appStarted = true)))

        assertFalse(recovery.isAway)
        assertEquals(Decision.None, recovery.on(Signal.GraceOver))
    }

    @Test
    fun `the app starting while it was never away wakes nothing`() {
        assertEquals(Decision.None, recovery.on(Signal.Foreground))
    }
}
