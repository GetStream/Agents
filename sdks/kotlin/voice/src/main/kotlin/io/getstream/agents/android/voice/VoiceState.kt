package io.getstream.agents.android.voice

import android.content.Context
import android.os.SystemClock
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.ui.res.stringResource
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.AgentSession
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.ToolApprovalRequest
import io.getstream.agents.android.core.Turn
import io.getstream.video.android.core.Call
import java.io.IOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.webrtc.AudioTrack

/** Visualization style rendered by [VoiceIndicator]. */
@Immutable
public enum class VoiceVisual {
    /** Stream's layered audio-reactive shader orb ([VoiceGlow]). */
    Glow,

    /** Stream's audio-reactive waveform ([VoiceWave]). */
    Wave,
}

/** Interactive approval prompt shown during a voice call by [VoiceToolApprovalCard]. */
@Immutable
public data class VoiceToolApproval(
    public val id: String = "",
    public val title: String,
    public val message: String = "",
    public val reason: String? = null,
    public val allowTitle: String = "",
    public val declineTitle: String = "",
    public val isSending: Boolean = false,
    public val failed: Boolean = false,
)

/** High-level voice session phase with debounced transitions. */
@Immutable
public sealed interface CallConnectionState {
    public data object Idle : CallConnectionState
    public data object Connecting : CallConnectionState
    public data object Ready : CallConnectionState
    public data object Listening : CallConnectionState
    public data object Thinking : CallConnectionState
    public data class Working(public val skills: List<String>) : CallConnectionState
    public data object Speaking : CallConnectionState
    public data object Failed : CallConnectionState

    public val isActive: Boolean
        get() = this != Idle && this != Failed

    @Composable
    public fun statusLabel(): String = when (this) {
        Idle, Failed -> ""
        Connecting -> stringResource(R.string.stream_ai_voice_status_connecting)
        Ready -> stringResource(R.string.stream_ai_voice_status_ready)
        Listening -> stringResource(R.string.stream_ai_voice_status_listening)
        Thinking -> stringResource(R.string.stream_ai_voice_status_thinking)
        is Working -> if (skills.isEmpty()) {
            stringResource(R.string.stream_ai_voice_status_working)
        } else {
            val separator = stringResource(R.string.stream_ai_voice_list_conjunction)
            val formatted = skills.joinToString(separator) { it.replace('_', ' ') }
            stringResource(R.string.stream_ai_voice_status_working_on, formatted)
        }
        Speaking -> stringResource(R.string.stream_ai_voice_status_speaking)
    }
}

/**
 * User-facing voice trouble reported on [VoiceState.error], resolved to localized text at render
 * time via [message].
 */
@Immutable
public sealed interface VoiceTrouble {
    public data object Offline : VoiceTrouble
    public data object StartFailed : VoiceTrouble
    public data object SpeechRecognition : VoiceTrouble
    public data object Model : VoiceTrouble
    public data object VoiceSynthesis : VoiceTrouble
    public data object Agent : VoiceTrouble
    public data class Custom(public val detail: String) : VoiceTrouble

    @Composable
    public fun message(): String = when (this) {
        Offline -> stringResource(R.string.stream_ai_voice_error_offline)
        StartFailed -> stringResource(R.string.stream_ai_voice_error_start_failed)
        SpeechRecognition -> stringResource(R.string.stream_ai_voice_error_stt)
        Model -> stringResource(R.string.stream_ai_voice_error_model)
        VoiceSynthesis -> stringResource(R.string.stream_ai_voice_error_tts)
        Agent -> stringResource(R.string.stream_ai_voice_error_agent)
        is Custom -> detail.ifBlank { stringResource(R.string.stream_ai_voice_error_agent) }
    }
}

/**
 * `@Stable` state holder owning a [VoiceSession], 10ms PCM WebRTC audio metering, debounced
 * voice phase transitions, synchronized captions, the tools the agent calls, and voice tool
 * approvals.
 *
 * Designed to live inside **your own** `ViewModel` via [VoiceState.create] or
 * [VoiceState.forSession] (using `viewModelScope`), or retained automatically across configuration
 * changes via [rememberVoiceState].
 */
@Stable
public class VoiceState internal constructor(
    public val phase: StateFlow<CallConnectionState>,
    public val isActive: StateFlow<Boolean>,
    public val isMuted: StateFlow<Boolean>,
    public val isCallJoined: StateFlow<Boolean>,
    public val caption: StateFlow<VoiceCaption?>,
    public val pendingApproval: StateFlow<VoiceToolApproval?>,
    /**
     * The tool calls of the agent's answer on the call, as the chat shows them: all of them until
     * the agent starts to talk; then only those running, waiting on the person, or failed; none
     * once the answer is done.
     */
    public val toolCalls: StateFlow<List<VoiceToolCall>>,
    public val error: StateFlow<VoiceTrouble?>,
    public val audioLevel: StateFlow<Float?>,
    private val startAction: () -> Unit,
    private val setMutedAction: (Boolean) -> Unit,
    private val hangUpAction: () -> Unit,
    private val endAction: () -> Unit,
    private val decideToolAction: (toolCallId: String, allowed: Boolean) -> Unit,
    private val closeAction: () -> Unit,
) {
    /** Starts and joins the voice call. Call after `RECORD_AUDIO` permission is granted. */
    public fun start(): Unit = startAction()

    /** Mutes or unmutes the local microphone. */
    public fun setMuted(muted: Boolean): Unit = setMutedAction(muted)

    /** Toggles the local microphone mute state. */
    public fun toggleMute(): Unit = setMutedAction(!isMuted.value)

    /** Leaves the call (and closes the session if this device started it). */
    public fun hangUp(): Unit = hangUpAction()

    /** Ends the voice session for all participants. */
    public fun end(): Unit = endAction()

    /** Answers a tool approval request raised during the voice session. */
    public fun decideTool(toolCallId: String, allowed: Boolean): Unit =
        decideToolAction(toolCallId, allowed)

    /** Releases audio meters, collectors, and leaves any active call. */
    public fun close(): Unit = closeAction()

    public companion object {
        /**
         * Creates a [VoiceState] bound to [scope] that calls [createVoiceSession] when [start]
         * is invoked (for example, once `RECORD_AUDIO` permission is granted).
         */
        public fun create(
            scope: CoroutineScope,
            createVoiceSession: suspend () -> VoiceSession,
        ): VoiceState = createInternal(
            scope = scope,
            onLeave = null,
            createVoiceSession = createVoiceSession,
        )

        /**
         * Creates a [VoiceState] that upgrades an existing [AgentSession] (such as
         * `sessionState.session` from `stream-agents-android-ui`) onto a live voice call so text
         * and voice share one conversation.
         *
         * When [start] is called, it waits for [session] to become non-null, calls
         * [AgentSession.startVoice] if not already on a call, and joins via [VoiceSession.of].
         * Leaving the call calls [AgentSession.stopVoice] while keeping the text session open.
         */
        public fun forSession(
            scope: CoroutineScope,
            session: StateFlow<AgentSession?>,
            context: Context? = null,
        ): VoiceState {
            val explicitContext = context?.applicationContext ?: context
            return createInternal(
                scope = scope,
                onLeave = {
                    val activeSession = session.value ?: return@createInternal
                    if (activeSession.conversation.value.isOnCall) {
                        runCatching { activeSession.stopVoice() }
                    }
                },
            ) {
                val activeSession = session.value ?: session.filterNotNull().first()
                // A session whose socket stopped for good cannot follow the call: the agent is not
                // put on it, and why shows as the start failing, until the chat opens another.
                activeSession.failure.value?.let { throw it }
                val resolvedContext = explicitContext ?: activeSession.backend.appContext
                    ?: throw IllegalStateException(
                        "VoiceState needs an Android Context: pass context = applicationContext " +
                            "when creating StreamAgents, or pass context to VoiceState.forSession().",
                    )
                if (activeSession.session.callId.isEmpty() || !activeSession.conversation.value.isOnCall) {
                    activeSession.startVoice()
                }
                VoiceSession.of(resolvedContext, activeSession)
            }
        }

        internal fun createInternal(
            scope: CoroutineScope,
            onLeave: (suspend () -> Unit)? = null,
            createVoiceSession: suspend () -> VoiceSession,
        ): VoiceState {
            val controller = LiveVoiceController(
                scope = scope,
                onLeave = onLeave,
                createVoiceSession = createVoiceSession,
            )
            return controller.toPublicState()
        }

        /** Creates a pure in-memory [VoiceState] for `@Preview` and Compose UI tests. */
        public fun preview(
            phase: CallConnectionState = CallConnectionState.Speaking,
            isMuted: Boolean = false,
            isCallJoined: Boolean = phase.isActive,
            caption: VoiceCaption? = if (phase == CallConnectionState.Speaking) {
                VoiceCaption("I checked your order and it arrives tomorrow.", isUser = false)
            } else {
                null
            },
            pendingApproval: VoiceToolApproval? = null,
            toolCalls: List<VoiceToolCall> = emptyList(),
            error: VoiceTrouble? = null,
            audioLevel: Float? = 0.55f,
            onStart: () -> Unit = {},
            onHangUp: () -> Unit = {},
            onDecideTool: (toolCallId: String, allowed: Boolean) -> Unit = { _, _ -> },
        ): VoiceState {
            val phaseFlow = MutableStateFlow(phase)
            val isActiveFlow = MutableStateFlow(phase.isActive)
            val isMutedFlow = MutableStateFlow(isMuted)
            val isCallJoinedFlow = MutableStateFlow(isCallJoined)
            val captionFlow = MutableStateFlow(caption)
            val pendingApprovalFlow = MutableStateFlow(pendingApproval)
            val toolCallsFlow = MutableStateFlow(toolCalls)
            val errorFlow = MutableStateFlow(error)
            val audioLevelFlow = MutableStateFlow(audioLevel)
            return VoiceState(
                phase = phaseFlow.asStateFlow(),
                isActive = isActiveFlow.asStateFlow(),
                isMuted = isMutedFlow.asStateFlow(),
                isCallJoined = isCallJoinedFlow.asStateFlow(),
                caption = captionFlow.asStateFlow(),
                pendingApproval = pendingApprovalFlow.asStateFlow(),
                toolCalls = toolCallsFlow.asStateFlow(),
                error = errorFlow.asStateFlow(),
                audioLevel = audioLevelFlow.asStateFlow(),
                startAction = {
                    phaseFlow.value = CallConnectionState.Listening
                    isActiveFlow.value = true
                    isCallJoinedFlow.value = true
                    errorFlow.value = null
                    onStart()
                },
                setMutedAction = { muted -> isMutedFlow.value = muted },
                hangUpAction = {
                    phaseFlow.value = CallConnectionState.Idle
                    isActiveFlow.value = false
                    isCallJoinedFlow.value = false
                    captionFlow.value = null
                    audioLevelFlow.value = null
                    onHangUp()
                },
                endAction = {
                    phaseFlow.value = CallConnectionState.Idle
                    isActiveFlow.value = false
                    isCallJoinedFlow.value = false
                    captionFlow.value = null
                    audioLevelFlow.value = null
                    onHangUp()
                },
                decideToolAction = onDecideTool,
                closeAction = {},
            )
        }
    }
}

internal fun resolveVoiceTargetPhase(
    agentIsAudible: Boolean,
    personSpeaking: Boolean,
    conversationState: Conversation.State,
    latestTurnIsUser: Boolean,
    awaitingVoiceForReply: Boolean,
): CallConnectionState = when {
    agentIsAudible -> CallConnectionState.Speaking
    personSpeaking || conversationState is Conversation.State.Listening -> CallConnectionState.Listening
    conversationState is Conversation.State.Working -> CallConnectionState.Working(conversationState.skills)
    conversationState is Conversation.State.Responding -> CallConnectionState.Thinking
    latestTurnIsUser -> CallConnectionState.Thinking
    awaitingVoiceForReply -> CallConnectionState.Thinking
    else -> CallConnectionState.Ready
}

internal fun filterLiveVoiceTurn(
    turns: List<Turn>,
    preExistingTurnIds: Set<String>,
): Turn? = turns.lastOrNull()?.takeUnless { it.id in preExistingTurnIds }

internal fun voiceTroubleForContext(context: String): VoiceTrouble = when (context) {
    "stt" -> VoiceTrouble.SpeechRecognition
    "llm", "sts" -> VoiceTrouble.Model
    "tts" -> VoiceTrouble.VoiceSynthesis
    else -> VoiceTrouble.Agent
}

@OptIn(ExperimentalCoroutinesApi::class)
private class LiveVoiceController(
    private val scope: CoroutineScope,
    private val onLeave: (suspend () -> Unit)?,
    private val createVoiceSession: suspend () -> VoiceSession,
) {
    private val phaseFlow = MutableStateFlow<CallConnectionState>(CallConnectionState.Idle)
    private val isActiveFlow = MutableStateFlow(false)
    private val isMutedFlow = MutableStateFlow(false)
    private val isCallJoinedFlow = MutableStateFlow(false)
    private val captionFlow = MutableStateFlow<VoiceCaption?>(null)
    private val pendingApprovalFlow = MutableStateFlow<VoiceToolApproval?>(null)
    private val toolCallsFlow = MutableStateFlow<List<VoiceToolCall>>(emptyList())
    private val errorFlow = MutableStateFlow<VoiceTrouble?>(null)
    private val audioLevel = MutableStateFlow<Float?>(null)

    @Volatile private var activeVoice: VoiceSession? = null

    /** The start under way, until it is left. */
    private var starting: Starting? = null

    /** The leave under way, which a start waits for. */
    private var leaving: Job? = null

    /** Guards [activeVoice] against a start setting it while a leave or another start takes it. */
    private val lock = Any()

    init {
        scope.coroutineContext[Job]?.invokeOnCompletion {
            close()
        }
    }

    private fun setPhase(phase: CallConnectionState) {
        phaseFlow.value = phase
        isActiveFlow.value = phase.isActive
    }

    fun start() {
        if (isActiveFlow.value) return
        // A call that failed is left before it is joined again, and a hang-up still under way is
        // waited for, so the agent is put on the call after it was taken off, not before.
        val failed = synchronized(lock) {
            starting?.job?.cancel()
            activeVoice.also { activeVoice = null }
        }
        val before = leaving
        setPhase(CallConnectionState.Connecting)
        errorFlow.value = null
        captionFlow.value = null
        toolCallsFlow.value = emptyList()

        val made = CompletableDeferred<VoiceSession?>()
        val job = scope.launch {
            if (failed != null) withContext(NonCancellable) { failed.leave() }
            before?.join()
            val voice = try {
                createVoiceSession()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                val trouble = when {
                    isVoiceOfflineError(e) -> VoiceTrouble.Offline
                    !e.message.isNullOrBlank() -> VoiceTrouble.Custom(e.message!!)
                    else -> VoiceTrouble.StartFailed
                }
                setPhase(CallConnectionState.Failed)
                isCallJoinedFlow.value = false
                errorFlow.value = trouble
                return@launch
            }
            made.complete(voice)
            // Hung up meanwhile: the leave leaves it. Checked under the lock a leave takes, so a
            // leave either cancels this first or finds the voice session in [activeVoice].
            synchronized(lock) {
                ensureActive()
                activeVoice = voice
            }

            // The tools the agent calls on the call. Those of what was said before it, in writing,
            // are the chat's.
            val earlier = voice.session.conversation.value.turns.mapTo(HashSet()) { it.id }
            launch {
                val startedAt = HashMap<String, Long>()
                voice.session.conversation.collect { conversation ->
                    toolCallsFlow.value = VoiceToolCall.latestAnswer(conversation, startedAt, earlier)
                }
            }

            // Observe mute state, failures, and pending tool approvals
            launch {
                combine(voice.call, voice.isMuted, voice.failure, voice.session.approvals) { call, muted, failure, approvals ->
                    Quad(call, muted, failure, approvals.firstOrNull())
                }.collect { (call, muted, failure, approvalRequest) ->
                    isCallJoinedFlow.value = call != null
                    isMutedFlow.value = muted
                    pendingApprovalFlow.update { current ->
                        approvalRequest?.toVoiceToolApproval(
                            existing = current?.takeIf { it.id == approvalRequest.id },
                        )
                    }
                    if (failure != null) {
                        setPhase(CallConnectionState.Failed)
                        errorFlow.value = when {
                            isVoiceOfflineError(failure) -> VoiceTrouble.Offline
                            !failure.message.isNullOrBlank() -> VoiceTrouble.Custom(failure.message!!)
                            else -> VoiceTrouble.Agent
                        }
                    }
                }
            }

            // Surface agent-side STT / LLM / TTS errors while the call stays up
            launch {
                voice.session.events().collect { event ->
                    when (event.kind) {
                        AgentEvent.Kind.Error -> {
                            errorFlow.value = voiceTroubleForContext(event.string("context"))
                        }
                        AgentEvent.Kind.Heard,
                        AgentEvent.Kind.Responding,
                        AgentEvent.Kind.Spoke -> {
                            if (phaseFlow.value != CallConnectionState.Failed) {
                                errorFlow.value = null
                            }
                        }
                        else -> Unit
                    }
                }
            }

            // Attach 10ms PCM audio meters + debounced phase & caption loop once call joins
            launch {
                voice.call.collect { call ->
                    if (call != null) {
                        runCallLoop(voice, call)
                    } else {
                        audioLevel.value = null
                    }
                }
            }

            voice.join()
        }
        // Settled however the start ends, cancelled before it ran included, so a leave never
        // waits for it forever.
        job.invokeOnCompletion { made.complete(null) }
        starting = Starting(job, made)
    }

    private suspend fun runCallLoop(voice: VoiceSession, call: Call) {
        val agentMeter = VoiceMeter(audible = 0.04f)
        val personMeter = VoiceMeter(audible = 0.02f)
        val captions = VoiceCaptionTracker()
        // Exclude turns written in text chat before this voice call started so old messages
        // neither show as live captions nor lock the phase into Thinking for AWAIT_VOICE_MILLIS.
        val preExistingTurnIds = voice.session.conversation.value.turns.mapTo(HashSet()) { it.id }

        val meterJob = scope.launch { meterAudio(call, agentMeter, personMeter) }
        try {
            var phase: CallConnectionState = CallConnectionState.Ready
            var since = SystemClock.elapsedRealtime()
            var wanted: CallConnectionState = phase
            var wantedSince = since
            var spokenTurn: String? = null
            var writtenTurn: String? = null
            var writtenAt = since
            var last = since

            while (scope.isActive && voice.call.value === call) {
                val now = SystemClock.elapsedRealtime()
                val agent = agentMeter.read()
                val person = personMeter.read()
                val conversation = voice.session.conversation.value
                val turn = filterLiveVoiceTurn(conversation.turns, preExistingTurnIds)
                if (turn?.isAgent == true && turn.id != writtenTurn) {
                    writtenTurn = turn.id
                    writtenAt = now
                }
                if (agent != null && turn?.isAgent == true) spokenTurn = turn.id

                val personSpeaking = call.state.me.value?.speaking?.value == true
                val target = resolveVoiceTargetPhase(
                    agentIsAudible = agent != null,
                    personSpeaking = personSpeaking,
                    conversationState = conversation.state,
                    latestTurnIsUser = turn != null && !turn.isAgent,
                    awaitingVoiceForReply = turn != null && turn.id != spokenTurn && now - writtenAt < AWAIT_VOICE_MILLIS,
                )

                if (target != wanted) {
                    wanted = target
                    wantedSince = now
                }
                val settle = if (wanted == CallConnectionState.Ready) READY_SETTLE_MILLIS else SETTLE_MILLIS
                if (wanted != phase && now - since >= MIN_PHASE_MILLIS && now - wantedSince >= settle) {
                    phase = wanted
                    since = now
                }

                audioLevel.value = when (phase) {
                    CallConnectionState.Speaking -> agent ?: 0f
                    CallConnectionState.Listening -> person ?: 0f
                    else -> null
                }

                val caption = captions.update(
                    turn = turn,
                    agentIsAudible = agent != null,
                    agentIsAnswering = conversation.state is Conversation.State.Responding ||
                        conversation.state is Conversation.State.Working,
                    now = now,
                    elapsed = now - last,
                )

                if (phaseFlow.value != CallConnectionState.Failed) {
                    setPhase(phase)
                    captionFlow.value = caption
                }
                last = now
                delay(33L)
            }
        } finally {
            meterJob.cancel()
        }
    }

    private suspend fun meterAudio(call: Call, agentMeter: VoiceMeter, personMeter: VoiceMeter) {
        call.audioFilter = personMeter.filter
        var metered: AudioTrack? = null
        try {
            call.state.remoteParticipants
                .flatMapLatest { participants ->
                    if (participants.isEmpty()) {
                        flowOf(null)
                    } else {
                        combine(participants.map { it.audioTrack }) { tracks ->
                            tracks.firstNotNullOfOrNull { it?.audio }
                        }
                    }
                }
                .distinctUntilChanged()
                .collect { track ->
                    metered?.let { runCatching { it.removeSink(agentMeter.sink) } }
                    track?.addSink(agentMeter.sink)
                    metered = track
                }
        } finally {
            metered?.let { runCatching { it.removeSink(agentMeter.sink) } }
            if (call.audioFilter === personMeter.filter) call.audioFilter = null
        }
    }

    fun setMuted(muted: Boolean) {
        activeVoice?.setMuted(muted)
    }

    fun hangUp() {
        leaveInternal(endForAll = false)
    }

    fun end() {
        leaveInternal(endForAll = true)
    }

    fun decideTool(toolCallId: String, allowed: Boolean) {
        val session = activeVoice?.session ?: return
        pendingApprovalFlow.update { current ->
            val pending = current?.takeIf { it.id == toolCallId } ?: return@update current
            pending.copy(isSending = true, failed = false)
        }
        scope.launch {
            try {
                session.decide(toolCallId, allowed)
            } catch (e: CancellationException) {
                throw e
            } catch (_: AgentsException) {
                pendingApprovalFlow.update { current ->
                    val pending = current?.takeIf { it.id == toolCallId } ?: return@update current
                    pending.copy(isSending = false, failed = true)
                }
            }
        }
    }

    fun close() {
        leaveInternal(endForAll = false)
    }

    private fun leaveInternal(endForAll: Boolean) {
        val (pending, joined) = synchronized(lock) {
            val pending = starting
            starting = null
            pending?.job?.cancel()
            val joined = activeVoice
            activeVoice = null
            pending to joined
        }
        audioLevel.value = null
        setPhase(CallConnectionState.Idle)
        isMutedFlow.value = false
        isCallJoinedFlow.value = false
        captionFlow.value = null
        pendingApprovalFlow.value = null
        toolCallsFlow.value = emptyList()
        if (joined == null && pending == null) return
        val before = leaving
        leaving = CoroutineScope(Dispatchers.IO).launch {
            withContext(NonCancellable) {
                before?.join()
                // A call still being joined is left once its voice session is made. One never
                // made can still have put the agent on the call.
                val voice = joined ?: pending?.voice?.await()
                if (endForAll) {
                    voice?.end()
                } else {
                    voice?.leave()
                    onLeave?.invoke()
                }
            }
        }
    }

    fun toPublicState(): VoiceState = VoiceState(
        phase = phaseFlow.asStateFlow(),
        isActive = isActiveFlow.asStateFlow(),
        isMuted = isMutedFlow.asStateFlow(),
        isCallJoined = isCallJoinedFlow.asStateFlow(),
        caption = captionFlow.asStateFlow(),
        pendingApproval = pendingApprovalFlow.asStateFlow(),
        toolCalls = toolCallsFlow.asStateFlow(),
        error = errorFlow.asStateFlow(),
        audioLevel = audioLevel.asStateFlow(),
        startAction = ::start,
        setMutedAction = ::setMuted,
        hangUpAction = ::hangUp,
        endAction = ::end,
        decideToolAction = ::decideTool,
        closeAction = ::close,
    )

    private data class Quad<A, B, C, D>(val a: A, val b: B, val c: C, val d: D)

    /** A start: its job, and the voice session it made, or null once it ended making none. */
    private class Starting(val job: Job, val voice: Deferred<VoiceSession?>)

    private companion object {
        const val MIN_PHASE_MILLIS = 400L
        const val SETTLE_MILLIS = 150L
        const val READY_SETTLE_MILLIS = 800L
        const val AWAIT_VOICE_MILLIS = 10_000L
    }
}

private fun ToolApprovalRequest.toVoiceToolApproval(existing: VoiceToolApproval?): VoiceToolApproval =
    VoiceToolApproval(
        id = id,
        title = approval.title,
        message = approval.message.orEmpty(),
        reason = reason.ifEmpty { null },
        allowTitle = approval.allowTitle?.takeIf { it.isNotBlank() }.orEmpty(),
        declineTitle = approval.declineTitle?.takeIf { it.isNotBlank() }.orEmpty(),
        isSending = existing?.isSending == true,
        failed = existing?.failed == true,
    )

private fun isVoiceOfflineError(error: Throwable?): Boolean {
    var current = error
    val visited = HashSet<Throwable>()
    while (current != null && visited.add(current)) {
        when (current) {
            is AgentsException.Transport,
            is AgentsException.SocketClosed,
            is UnknownHostException,
            is ConnectException,
            is NoRouteToHostException,
            is SocketTimeoutException,
            is SocketException,
            is IOException,
            -> return true
        }
        val msg = current.message?.lowercase().orEmpty()
        if (VOICE_OFFLINE_HINTS.any { msg.contains(it) }) return true
        current = current.cause
    }
    return false
}

private val VOICE_OFFLINE_HINTS = listOf(
    "unable to resolve host",
    "no address associated with hostname",
    "failed to connect",
    "network is unreachable",
    "software caused connection abort",
    "connection reset",
    "socket closed",
    "could not get through",
)
