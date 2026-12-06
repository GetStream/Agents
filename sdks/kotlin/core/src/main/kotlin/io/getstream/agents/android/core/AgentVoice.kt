package io.getstream.agents.android.core

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import io.getstream.chat.android.ai.compose.ui.component.AIVoiceAgentState
import kotlin.time.Duration
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.dropWhile
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.selects.select
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * Talking with the agent on [session], the conversation a chat shows: [talk] puts the agent on the
 * session's call and joins it from this device, and [hangUp] leaves the call and takes the agent
 * off it, so the conversation goes on in writing. What is said is written into the conversation,
 * so the chat's views show it as the transcript.
 *
 * ```kotlin
 * val voice = AgentVoice(session, context, viewModelScope)
 *
 * val onCall by voice.isOnCall.collectAsStateWithLifecycle()
 * if (onCall) {
 *     AIVoiceGlow(state = voice.agentState.collectAsStateWithLifecycle().value)
 *     Button(onClick = voice::hangUp) { Text("Hang up") }
 * } else {
 *     Button(onClick = { voice.talk() }) { Text("Talk") }
 * }
 * ```
 *
 * The call joins on the session itself, as [VoiceSession.of] does, so the session's socket goes on
 * running the tools this device offers. The agent leaving the call, as when voice stops on
 * another device, or the session ending, ends it here too. Make it where it outlives the screen,
 * such as in a `ViewModel` with its `viewModelScope`, so a rotation keeps the call: cancelling
 * [scope] hangs up.
 *
 * Asking for the microphone is the app's: [talk] needs `RECORD_AUDIO`, and `CAMERA` with the
 * camera on, and says in [failure] when it isn't granted.
 *
 * @param session The session the conversation is with. Closing it stays yours.
 * @param context Any context: the application's is kept.
 * @param scope Where the call is followed, until it is cancelled.
 */
@OptIn(ExperimentalCoroutinesApi::class)
public class AgentVoice(
    /** The session the conversation is with. */
    public val session: AgentSession,
    context: Context,
    private val scope: CoroutineScope,
) {
    private val context: Context = context.applicationContext ?: context

    /** Whether the call is on, from [talk] until it is hung up or ends. Set under [lock]. */
    private val talking = MutableStateFlow(false)
    private val current = MutableStateFlow<VoiceSession?>(null)
    private val muted = MutableStateFlow(false)

    /** Why talking couldn't start, or why the call ended under it. Its call's own failure shows otherwise. */
    private val refused = MutableStateFlow<AgentsException?>(null)

    private val lock = Any()

    /** Which call this is, so a hang-up still being sent gives up once another call starts. Set under [lock]. */
    private var generation = 0

    /** Starts and follows the call of this [generation]. Set under [lock]. */
    private var following: Job? = null

    /** Starting and stopping voice one at a time, so a stop sent late never ends a call started after it. */
    private val voiceRequests = Mutex()

    /**
     * Where hang-ups are sent. Not [scope]: a screen that goes away, and the `ViewModel` with it,
     * still has to take the agent off the call.
     */
    private val hangingUp = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** Whether the call is on: from [talk] until [hangUp], the agent leaving the call, or the session ending. */
    public val isOnCall: StateFlow<Boolean> = talking.asStateFlow()

    /** This device on the call, for the call itself or its camera, or null while there is none. */
    public val voice: StateFlow<VoiceSession?> = current.asStateFlow()

    /** Whether this device's microphone is off. A call starts as it was last set. */
    public val isMuted: StateFlow<Boolean> = muted.asStateFlow()

    /**
     * Why the call couldn't start or stopped, or null: a permission that isn't granted, voice that
     * couldn't be started, a call that couldn't be joined, or the session ending under it. Set
     * rather than thrown. Cleared by the next [talk].
     */
    public val failure: StateFlow<AgentsException?> =
        combine(refused, current.flatMapLatest { it?.failure ?: flowOf(null) }) { refused, call -> refused ?: call }
            .stateIn(scope, SharingStarted.Eagerly, null)

    /**
     * What the agent is doing, for Stream Chat's `AIVoiceGlow` or `AIVoiceWave`: idle with no call,
     * connecting until this device has joined, then listening, thinking or speaking as
     * [VoiceSession.agentState] says.
     */
    public val agentState: StateFlow<AIVoiceAgentState> =
        combine(talking, current) { talking, voice -> talking to voice }
            .flatMapLatest { (talking, voice) ->
                when {
                    !talking -> flowOf(AIVoiceAgentState.Idle)
                    voice == null -> flowOf(AIVoiceAgentState.Connecting)
                    else -> voice.agentState
                }
            }
            .stateIn(scope, SharingStarted.WhileSubscribed(), AIVoiceAgentState.Idle)

    init {
        scope.coroutineContext[Job]?.invokeOnCompletion { hangUp() }
    }

    /**
     * Puts the agent on the session's call, unless it is on it already, and joins it from this
     * device, with the microphone on unless [setMuted] turned it off. With [camera], the camera is
     * on too, on the back lens, for an agent that can see.
     *
     * It returns at once, and [isOnCall] turns true. A missing permission starts nothing, and says
     * so in [failure]; so does voice that couldn't be started, which ends the call again. A call
     * that couldn't be joined stays on, with its failure, until it is hung up. While the call is
     * on, talking again does nothing.
     */
    public fun talk(camera: Boolean = false) {
        val missing = buildList {
            add(Manifest.permission.RECORD_AUDIO to "the microphone")
            if (camera) add(Manifest.permission.CAMERA to "the camera")
        }.filter { (permission, _) -> context.checkSelfPermission(permission) != PackageManager.PERMISSION_GRANTED }
        synchronized(lock) {
            if (talking.value || !scope.isActive) return
            if (missing.isNotEmpty()) {
                refused.value = AgentsException.Configuration(
                    "talking to the agent needs ${missing.joinToString(" and ") { it.second }}, which wasn't allowed",
                )
                return
            }
            refused.value = null
            val call = ++generation
            talking.value = true
            following = scope.launch { converse(call, camera) }
        }
    }

    /** Turns this device's microphone off or on. The agent stays on the call either way. */
    public fun setMuted(muted: Boolean) {
        synchronized(lock) {
            this.muted.value = muted
            current.value?.setMuted(muted)
        }
    }

    /**
     * Leaves the call and takes the agent off it, so the conversation goes on in writing. With no
     * call on, it does nothing.
     *
     * Taking the agent off is asked until the router has heard it, so the agent does not stay on
     * the call talking to nobody: offline, or with the router busy or briefly down, it is asked
     * again, a little later each time, for as long as the app runs. Talking again on this
     * conversation gives up on it, since the agent is wanted on the call after all.
     */
    public fun hangUp() {
        val (voice, call) = synchronized(lock) {
            if (!talking.value) return
            following?.cancel()
            following = null
            talking.value = false
            (current.value to generation).also { current.value = null }
        }
        hangingUp.launch {
            voice?.leave()
            takeOffCall(call)
        }
    }

    /** Starts voice unless it is on, joins the call, and follows it until the agent leaves it. */
    private suspend fun converse(call: Int, camera: Boolean) {
        val voice = try {
            voiceRequests.withLock {
                // On the call already, as when it opened on one or voice started on another device.
                if (!session.isOnCall || session.session.callId.isEmpty()) session.startVoice()
            }
            VoiceSession.of(context, session)
        } catch (e: AgentsException) {
            end(call, because = e)
            return
        }
        synchronized(lock) {
            if (call != generation || !talking.value) return
            voice.setMuted(muted.value)
            current.value = voice
        }
        val ended = coroutineScope {
            // Followed while it joins too: the agent may leave before this device is on the call.
            launch { voice.join(camera) }
            val agentLeft = async {
                // Once it was on the call: a call joined as it started may not say so at once.
                session.conversation.dropWhile { !it.isOnCall }.first { !it.isOnCall }
                false
            }
            val sessionEnded = async {
                // A socket that dropped keeps the call, which may go on: only an ended session ends it.
                if (session.awaitStop() != null) awaitCancellation()
                true
            }
            select {
                agentLeft.onAwait { it }
                sessionEnded.onAwait { it }
            }.also { coroutineContext.cancelChildren() }
        }
        val because = if (ended) {
            voice.failure.value ?: AgentsException.Configuration("this session has ended")
        } else {
            null
        }
        end(call, because)
        voice.leave()
    }

    /** Ends the call of this [generation] from inside it, when the agent is no longer on it. */
    private fun end(call: Int, because: AgentsException?) {
        synchronized(lock) {
            if (call != generation || !talking.value) return
            following = null
            talking.value = false
            current.value = null
            refused.value = because
        }
    }

    /**
     * Stops voice until the router has heard it. Stopping voice that is already off answers as a
     * success; a 404 is a session the router no longer has, which took the agent off with it; any
     * other refusal would be answered the same again. A 429 or a 5xx, or no answer at all, is asked
     * again, a little later each time, up to 30 seconds apart.
     */
    private suspend fun takeOffCall(call: Int) {
        var wait = FIRST_WAIT
        while (true) {
            try {
                voiceRequests.withLock {
                    if (call != synchronized(lock) { generation }) return
                    session.stopVoice()
                }
                return
            } catch (e: CancellationException) {
                throw e
            } catch (e: AgentsException.Http) {
                if (e.status != 429 && e.status < 500) return
                e.retryAfterSeconds?.let { wait = maxOf(wait, minOf(it.seconds, LONGEST_WAIT)) }
            } catch (_: AgentsException.Transport) {
                // Never reached the router: asked again once it may be back.
            } catch (_: AgentsException) {
                // Nobody signed in any more, or nothing else that asking again would change.
                return
            }
            delay(wait)
            wait = minOf(wait * 2, LONGEST_WAIT)
        }
    }

    private companion object {
        val FIRST_WAIT: Duration = 1.seconds
        val LONGEST_WAIT: Duration = 30.seconds
    }
}
