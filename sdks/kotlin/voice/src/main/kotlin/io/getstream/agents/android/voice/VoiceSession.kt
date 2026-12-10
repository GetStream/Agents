@file:OptIn(InternalAgentsApi::class)

package io.getstream.agents.android.voice

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentTool
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.Backend
import io.getstream.agents.android.core.CameraFrames
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.InternalAgentsApi
import io.getstream.agents.android.core.SessionOptions
import io.getstream.agents.android.core.StreamAgents
import io.getstream.agents.android.core.StreamCredentials
import io.getstream.result.Result
import io.getstream.video.android.core.Call
import io.getstream.video.android.core.CameraDirection
import io.getstream.video.android.core.DeviceStatus
import io.getstream.video.android.core.StreamVideo
import io.getstream.video.android.core.StreamVideoBuilder
import io.getstream.video.android.core.logging.HttpLoggingLevel
import io.getstream.video.android.core.logging.LoggingLevel
import io.getstream.video.android.core.notifications.internal.service.DefaultCallConfigurations
import io.getstream.video.android.core.permission.android.StreamPermissionCheck
import io.getstream.video.android.core.socket.common.token.TokenProvider
import io.getstream.video.android.model.User
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

private const val KIND = "video"

/** The last client built here, so the process-wide instance can be told apart from the app's. */
@Volatile private var builtHere: StreamVideo? = null

/** High-level voice state of the agent on a [VoiceSession] call. */
public enum class VoiceAgentState {
    Idle,
    Connecting,
    Listening,
    Thinking,
    Speaking,
}

/**
 * Hands over the app's own Stream Video client, so every call is joined on it.
 *
 * Stream Video keeps one client per process, so an app with one of its own hands it over rather
 * than have another built. It is never removed here.
 */
public fun StreamAgents.use(video: StreamVideo) {
    backend.give(KIND, video)
}

/**
 * A spoken conversation: the agent on a call, and this device on the same call.
 *
 * Two things happen, in this order:
 *
 * 1. The router starts a session with voice on, which puts the agent on the session's own
 *    call, `agent:<session id>`.
 * 2. Stream's Video SDK joins that call as the user `setUser` named, and audio starts flowing.
 *
 * The transcript comes over the session socket rather than out of the call, so what is said is
 * readable even before anybody is listening to it. That is [session], the same [AgentSession] a
 * text conversation uses. The app must hold `RECORD_AUDIO`, and `CAMERA` for a camera, before
 * [join]: asking for them is a screen's job, not this.
 *
 * Always finish with [leave] or [end]. [end] closes [session]. [leave] closes it for a session
 * this device started, and for one made with [resume] lets go of it with [AgentSession.detach],
 * leaving it running for whoever else follows it; either way [session] stops following the
 * conversation, so its transcript no longer changes. One made with [of] on a chat's own session
 * leaves the call only, and the chat goes on following it. A voice session never left keeps its
 * socket open and stays a watcher on the router.
 */
public class VoiceSession private constructor(
    private val context: Context,
    /** The conversation: the transcript, and what the agent is doing. */
    public val session: AgentSession,
    /** How [session] came, which says what leaving does to it. */
    private val holding: Holding,
) {
    /** How a voice session holds its [AgentSession], which says what [leave] does to it. */
    private enum class Holding {
        /** [start] opened it: leaving closes it, ending the session. */
        Owned,

        /** [resume] opened a socket of its own on a session something else holds: leaving detaches it. */
        Watching,

        /** Handed over by whoever holds it, such as a chat moved onto its call: leaving leaves the call only. */
        Handed,
    }

    private val joined = MutableStateFlow<Call?>(null)
    private val muted = MutableStateFlow(false)
    private val cameraOn = MutableStateFlow(false)
    private val stoppedBy = MutableStateFlow<AgentsException?>(null)

    /** Whether this device left the call, by [leave], [end] or the session ending under it. */
    private val left = MutableStateFlow(false)

    /** What the camera showed lately, while it is on, for the agent to look at. */
    private val frames = CameraFrames()
    private var looking: CameraFilter? = null

    /**
     * Whether the call is being joined, is joined or was left. Joins and leaves arrive from any
     * thread, so it is replaced only under [lock], together with what it publishes.
     */
    @Volatile private var phase = CallPhase()
    private val lock = Any()

    /** Where [following] runs, for as long as the call is joined. */
    private val watch = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** The call being joined, whose microphone a mute reaches before it is [joined]. Set under [lock]. */
    private var pending: Call? = null

    /** Follows [session] while the call is joined, to hang up when it ends. Set under [lock]. */
    private var following: Job? = null

    /** Follows the joined call's microphone, so [isMuted] says what the call does. Set under [lock]. */
    private var hearing: Job? = null

    /**
     * What [setMuted] last asked for, until the call's microphone says so: what it said before is
     * older, and is not followed. Set under [lock].
     */
    private var mutedAsked: Boolean? = null

    /** The Stream call this device is on, once it has joined. */
    public val call: StateFlow<Call?> = joined.asStateFlow()

    /**
     * Whether this device's microphone is off. Once the call is joined it follows the call's own
     * microphone, whoever turned it on or off: [setMuted], or the call itself, as when muted by
     * somebody else on it.
     */
    public val isMuted: StateFlow<Boolean> = muted.asStateFlow()

    /** Whether this device's camera is on. */
    public val isCameraEnabled: StateFlow<Boolean> = cameraOn.asStateFlow()

    /**
     * Why joining failed, or why the session stopped under the joined call, or null. Set rather
     * than thrown, since joining runs in an effect. A session that ended normally while the call
     * was joined leaves the call and says so here; one whose socket dropped keeps the call, since
     * the agent may still be on it, and its failure shows here. What Stream Video or the device
     * failed with is an [AgentsException.Transport], with it as the cause.
     */
    public val failure: StateFlow<AgentsException?> = stoppedBy.asStateFlow()

    /**
     * What the agent is doing on the call: connecting until this device has joined, then speaking
     * or listening as the call's active speakers say, and between turns thinking while the session
     * works on a reply. Speaking comes from the call, since a reply is written before it is spoken.
     * Idle once [failure] is set or this device has left the call.
     */
    @OptIn(ExperimentalCoroutinesApi::class)
    public val agentState: StateFlow<VoiceAgentState> = combine(
        combine(failure, left) { failure, left -> failure != null || left },
        call,
        call.flatMapLatest { it?.state?.activeSpeakers ?: flowOf(emptyList()) },
        session.conversation,
    ) { over, call, speakers, conversation ->
        voiceAgentState(over, call != null, speakers.map { it.isLocal }, conversation.state)
    }.stateIn(watch, SharingStarted.WhileSubscribed(), VoiceAgentState.Connecting)

    /**
     * Joins the call from this device.
     *
     * The agent is already there: it joined when the session was created. The microphone is on,
     * unless [setMuted] turned it off before, and the call plays through the speaker; the camera
     * is off unless [camera] is true, and starts on the back lens, since what an agent is shown is
     * whatever the caller is pointing at. All of it is set before joining, so no front-facing
     * frame and no muted microphone is ever published. While the camera is on, the
     * agent can look through it: see [setCameraEnabled].
     *
     * It joins on the client handed over with [use], or else on one built from the agents' key,
     * user and token, which every voice session then shares. A client handed over and connected as
     * somebody else than the user set is refused, and so is one once no user is set, as after
     * signing out: it can only be the last user's.
     *
     * A join while one is under way, or after the call is joined, does nothing. One after [leave]
     * or [end], which are for good, joins nothing either, and says so in [failure]. Leaving while
     * it is under way wins: whatever it joined is left again. A join that failed or was cancelled
     * leaves what it joined too, and can be tried again.
     */
    public suspend fun join(camera: Boolean = false) {
        val generation = synchronized(lock) {
            val next = phase.join()
            if (next == null) {
                if (phase.step == CallPhase.Step.Leaving || phase.step == CallPhase.Step.Ended) {
                    // Not a silent no-op: a screen that left when it stopped and joins again when
                    // it starts would otherwise show nothing happening, and never why.
                    stoppedBy.value = AgentsException.Configuration(
                        "this voice session has left its call; start or attach a voice session again",
                    )
                }
                return
            }
            phase = next
            phase.generation
        }
        // The call from when Stream starts on it. Unless it became [call], because joining
        // failed, was cancelled or lost to a leave, it is left again rather than kept open with
        // its microphone on and nobody to hang it up.
        var joining: Call? = null
        var error: Exception? = null
        try {
            val video = client()
            val type = session.session.callType
            // An agent's call is a voice call that may add the back camera, so its foreground
            // service is Stream's audio-call one, which asks only for the microphone. The default
            // refuses to start without the camera permission, leaving the call with no service
            // holding it. A type the app configured itself is left as it is.
            val services = video.state.callConfigRegistry
            if (services.get(type) == DefaultCallConfigurations.default) {
                services.register(type, DefaultCallConfigurations.audioCall)
            }
            if (!phase.isCurrent(generation)) return
            val call = video.call(type, session.session.callId)
            joining = call
            call.camera.setDirection(CameraDirection.Back)
            call.camera.setEnabled(camera)
            // Muted before joining stays muted: a microphone turned on here would be published.
            // Held as pending under the lock, so a mute while it joins reaches this call at once.
            synchronized(lock) {
                pending = call
                call.microphone.setEnabled(!muted.value)
            }
            // Created rather than only joined: which of this and the agent's own join arrives
            // first is a race, and the agent creates it the same way.
            when (val result = call.join(create = true)) {
                is Result.Failure -> throw AgentsException.CallFailed(result.value.message)
                is Result.Success -> Unit
            }
            if (!phase.isCurrent(generation)) return
            // Remote audio otherwise plays out of the earpiece, and an agent you talk to
            // hands-free wants the speaker.
            call.speaker.setSpeakerPhone(true)
            synchronized(lock) {
                val on = phase.joined(generation) ?: return
                // Before the phase says joined: if starting the filter throws, the join failed,
                // and the finally below leaves the call, reports why and lets it be tried again.
                if (camera) look(call)
                // Muted or unmuted while the call was being joined, which [setMuted] could only
                // remember: under the lock, so the call joins as the last word on it said.
                call.microphone.setEnabled(!muted.value)
                phase = on
                cameraOn.value = camera
                stoppedBy.value = null
                left.value = false
                joined.value = call
                joining = null
                following = watch.launch { hangUpWhenEnded() }
                hearing = watch.launch { followMicrophone(call) }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // Stream's SDK and the host's provider throw whatever they throw; all of it is a
            // call that did not start, which is what `failure` reports.
            error = e
        } finally {
            synchronized(lock) { pending = null }
            joining?.leave()
            // A join a leave overtook reports nothing: leaving is what was asked for.
            synchronized(lock) {
                phase.failed(generation)?.let { idle ->
                    phase = idle
                    AgentsException.reporting(error)?.let { stoppedBy.value = it }
                }
            }
        }
    }

    /**
     * Turns this device's microphone off or on. The agent stays on the call either way. Before
     * the call is joined it says how to join: muted, the microphone is never turned on. While the
     * call is being joined it reaches that call at once, and the join ends as the last word on it
     * said.
     */
    public fun setMuted(muted: Boolean) {
        // Under the lock, so a leave on another thread takes the call first or after, never
        // between: a left call is not muted or unmuted.
        synchronized(lock) {
            val call = joined.value ?: pending
            // Only a change, which the microphone has yet to report, is waited for.
            val changes = call != null && mutedBy(call.microphone.status.value) != muted
            call?.microphone?.setEnabled(!muted)
            this.muted.value = muted
            mutedAsked = muted.takeIf { changes }
        }
    }

    /**
     * Turns this device's camera on or off. Re-enabling keeps the back lens.
     *
     * While it is on, the agent can look through it: its vision skill asks for what the camera
     * showed when a question was put, and [session] answers with those frames, sampled twice a
     * second from what the call publishes. Turned off, what it showed is forgotten.
     */
    public fun setCameraEnabled(enabled: Boolean) {
        // Under the lock, as in [setMuted]: a filter started on a call already left would put
        // itself back on it for good.
        synchronized(lock) {
            val call = joined.value ?: return
            if (enabled && call.camera.direction.value != CameraDirection.Back) {
                call.camera.flip()
            }
            call.camera.setEnabled(enabled)
            if (enabled) look(call) else stopLooking()
            cameraOn.value = enabled
        }
    }

    /**
     * Leaves this device's call. Closes the router session if this device started it; an
     * attached device navigating away lets go of it with [AgentSession.detach], leaving it
     * running, and its transcript stops changing here; one handed over with [of] is left as it
     * was, still followed, since whoever handed it over carries on with it. The Video client stays connected for
     * the next call, until [StreamAgents.disconnect]. After leaving, [join] does nothing: another
     * call needs another [VoiceSession].
     */
    public suspend fun leave() {
        leaveCall(holding)
    }

    /**
     * Hangs up: leaves the call and ends the agent session, whoever started it. After hanging up,
     * [join] does nothing: another call needs another [VoiceSession].
     */
    public suspend fun end() {
        leaveCall(Holding.Owned)
    }

    /** Samples the call's camera for the agent, and lets [session] answer with what it showed. */
    private fun look(call: Call) {
        if (looking != null) return
        looking = CameraFilter(call::videoFilter, frames).also { it.start() }
        session.cameraFrames = frames
    }

    private fun stopLooking() {
        looking?.stop()
        looking = null
        frames.clear()
        session.cameraFrames = null
    }

    /**
     * Waits for [session] to stop following the conversation under the joined call. Ended
     * normally, such as closed from another screen or ended by the router, the conversation is
     * over and so is the call: it is left, and [failure] says why. A socket that drops is opened
     * again, and one that stopped for good, such as when the router went down or refused it back,
     * is not proof of that, since the call may go on, so the call is kept and only the failure is
     * shown. The agent moving between the call and writing sends a
     * `left` that ends [Conversation.state] but not the session, and is not this.
     */
    private suspend fun hangUpWhenEnded() {
        val dropped = session.awaitStop()
        if (dropped != null) {
            stoppedBy.value = dropped
            return
        }
        leaveCall(
            if (holding == Holding.Handed) Holding.Handed else Holding.Watching,
            because = AgentsException.Configuration(
                "this session has ended; start or attach a voice session again",
            ),
        )
    }

    /** Keeps [isMuted] to what [call]'s microphone does, while [call] is the one joined. */
    private suspend fun followMicrophone(call: Call) {
        call.microphone.status.collect { status ->
            val off = mutedBy(status) ?: return@collect
            synchronized(lock) {
                if (joined.value !== call) return@synchronized
                val asked = mutedAsked
                if (asked != null && off != asked) return@synchronized
                mutedAsked = null
                muted.value = off
            }
        }
    }

    private suspend fun leaveCall(held: Holding, because: AgentsException? = null) {
        val call = synchronized(lock) {
            // A leave of its own is not the session ending under the call. Cancelling it from
            // inside itself is harmless: detaching lets go whether or not it is cancelled, and the
            // phase below is reached either way.
            following?.cancel()
            following = null
            // Leaving turns the call's microphone off, which is not a mute.
            hearing?.cancel()
            hearing = null
            phase = phase.leave()
            stopLooking()
            cameraOn.value = false
            because?.let { stoppedBy.value = it }
            left.value = true
            joined.value.also { joined.value = null }
        }
        try {
            call?.leave()
            // Neither throws for the router being out of reach: closing tells it as a best effort.
            when (held) {
                Holding.Owned -> session.close()
                Holding.Watching -> session.detach()
                Holding.Handed -> Unit
            }
        } finally {
            synchronized(lock) { phase = phase.left() }
        }
    }

    /**
     * The shared Video client for the agents' user.
     *
     * Stream's Video SDK keeps one client per process and refuses a second, so one the host built
     * without handing it over is used if it is signed in as the same user and refused otherwise.
     */
    private suspend fun client(): StreamVideo {
        val backend = session.backend
        val existing = StreamVideo.instanceOrNull()
        if (existing != null && existing !== builtHere) {
            if (existing.user.id != backend.user?.id) {
                throw AgentsException.Configuration(
                    "this process already has a StreamVideo, signed in as ${existing.user.id}: " +
                        "sign it in as the user setUser named and hand it over with " +
                        "agents.use(video), since Stream Video refuses a second",
                )
            }
            backend.give(KIND, existing)
        }
        val video = backend.shared(
            KIND,
            open = { build(backend, it) },
            disconnect = { StreamVideo.removeClient() },
        )
        backend.checkConnectedAs("video", video.user.id, "call")
        return video
    }

    private fun build(backend: Backend, credentials: StreamCredentials): StreamVideo {
        // The provider is what the SDK calls when the token expires, an hour in. Asking the
        // agents' token provider again is what keeps a long call from dropping.
        val holding = AtomicReference(credentials.token)
        val refresh = object : TokenProvider {
            override suspend fun loadToken(): String =
                backend.refreshedStreamToken(holding.get()).also(holding::set)
        }
        return StreamVideoBuilder(
            context = context.applicationContext,
            apiKey = credentials.apiKey,
            user = User(id = credentials.user.id, name = credentials.user.name),
            token = credentials.token,
            tokenProvider = refresh,
            // Video logs every request's URL by default, the key in its query included, in release
            // builds too. Its own log level is left as it is.
            loggingLevel = LoggingLevel(httpLoggingLevel = HttpLoggingLevel.NONE),
            permissionCheck = VoicePermissions,
        ).build().also { builtHere = it }
    }

    public companion object {
        /**
         * Starts an agent on the new session's own call, `agent:<session id>`, and prepares to
         * join it.
         */
        public suspend fun start(
            context: Context,
            agents: StreamAgents,
            options: SessionOptions = SessionOptions(),
        ): VoiceSession = VoiceSession(context, agents.voice(options), Holding.Owned)

        /**
         * Joins a call an agent is already on, without creating a session.
         *
         * [sessionId] is the id the router holds the session by. A session this caller did not
         * open is not found, since reading one is reading a conversation.
         */
        public suspend fun resume(
            context: Context,
            agents: StreamAgents,
            sessionId: String,
            tools: List<AgentTool> = emptyList(),
        ): VoiceSession = VoiceSession(context, agents.sessions.resume(sessionId, tools), Holding.Watching)

        /**
         * Joins the call of a session that already has voice on, on that session: a chat moved
         * onto its call with [AgentSession.startVoice]. There is no second socket: the chat's runs
         * its tools and holds its approvals, and is opened again after a drop as a text session's
         * is, since the conversation outlives the call. [leave] leaves the call only, and the
         * session goes on being followed; [end] closes it. Throws
         * [AgentsException.Configuration] for a session held in writing, which has no call to join.
         */
        public fun of(context: Context, session: AgentSession): VoiceSession {
            if (session.session.callId.isEmpty()) {
                throw AgentsException.Configuration(
                    "this conversation is held in writing, so there is no call to join: start voice with " +
                        "session.startVoice() first",
                )
            }
            return VoiceSession(context, session, Holding.Handed)
        }
    }
}

/**
 * What a call with an agent needs from Android: the microphone, and the camera only while it is
 * on. Stream's own check goes by what the call allows, and an agent's call allows video, so it
 * would refuse a voice call without the camera permission.
 */
private object VoicePermissions : StreamPermissionCheck {
    override fun checkAndroidPermissionsGroup(context: Context, call: Call): Pair<Boolean, Set<String>> {
        val needed = buildSet {
            add(Manifest.permission.RECORD_AUDIO)
            if (call.camera.isEnabled.value) add(Manifest.permission.CAMERA)
        }
        val missing = needed.filterTo(mutableSetOf()) {
            context.checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED
        }
        return missing.isEmpty() to missing
    }

    @Deprecated("Use checkAndroidPermissionsGroup instead")
    override fun checkAndroidPermissions(context: Context, call: Call): Boolean =
        checkAndroidPermissionsGroup(context, call).first
}

/**
 * Whether a microphone in [status] is muted, or null while it has none selected yet, which says
 * nothing either way.
 */
internal fun mutedBy(status: DeviceStatus): Boolean? = when (status) {
    DeviceStatus.Enabled -> false
    DeviceStatus.Disabled -> true
    DeviceStatus.NotSelected -> null
}

/**
 * What the agent is doing on a call: whether the call is [over] for this device, failed or left,
 * whether this device has [joined], which of the call's active [speakers] are this device (`true`)
 * or someone else, the agent, and what the session is doing. Connecting only before the first
 * join: a call left is idle.
 */
internal fun voiceAgentState(
    over: Boolean,
    joined: Boolean,
    speakers: List<Boolean>,
    state: Conversation.State,
): VoiceAgentState = when {
    over -> VoiceAgentState.Idle
    !joined -> VoiceAgentState.Connecting
    speakers.any { !it } -> VoiceAgentState.Speaking
    speakers.any { it } -> VoiceAgentState.Listening
    else -> when (state) {
        Conversation.State.Listening -> VoiceAgentState.Listening
        Conversation.State.Responding, is Conversation.State.Working -> VoiceAgentState.Thinking
        else -> VoiceAgentState.Idle
    }
}
