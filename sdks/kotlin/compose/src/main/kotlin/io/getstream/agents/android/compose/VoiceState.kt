package io.getstream.agents.android.compose

import android.os.SystemClock
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.AgentsException
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.ToolApprovalRequest
import io.getstream.agents.android.core.Turn
import io.getstream.agents.android.core.VoiceSession
import io.getstream.video.android.core.Call
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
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

/** High-level voice session phase with debounced transitions. */
@Immutable
public sealed interface VoicePhase {
    public data object Idle : VoicePhase
    public data object Connecting : VoicePhase
    public data object Ready : VoicePhase
    public data object Listening : VoicePhase
    public data object Thinking : VoicePhase
    public data class Working(public val skills: List<String>) : VoicePhase
    public data object Speaking : VoicePhase
    public data object Failed : VoicePhase

    public fun statusLabel(): String = when (this) {
        Idle, Failed -> ""
        Connecting -> "Connecting"
        Ready -> "Ready"
        Listening -> "Listening"
        Thinking -> "Thinking"
        is Working -> if (skills.isEmpty()) {
            "Working"
        } else {
            "Working on " + skills.joinToString(" and ") { it.replace('_', ' ') }
        }
        Speaking -> "Speaking"
    }
}

/**
 * Immutable UI snapshot of a [VoiceState].
 *
 * Collect via `collectAsStateWithLifecycle()` at the screen root.
 */
@Immutable
public data class VoiceUIState(
    public val phase: VoicePhase = VoicePhase.Idle,
    public val isMuted: Boolean = false,
    public val isCallJoined: Boolean = false,
    public val caption: VoiceCaption? = null,
    public val pendingApproval: ToolApproval? = null,
    public val error: String? = null,
) {
    public val isActive: Boolean
        get() = phase != VoicePhase.Idle && phase != VoicePhase.Failed
}

/**
 * `@Stable` state holder owning a [VoiceSession], 10ms PCM WebRTC audio metering, debounced
 * voice phase transitions, synchronized captions, and voice tool approvals.
 *
 * Designed to live inside **your own** `ViewModel` via [VoiceState.create] (using
 * `viewModelScope`) or retained automatically across configuration changes via
 * [rememberVoiceState].
 */
@Stable
public class VoiceState internal constructor(
    public val uiState: StateFlow<VoiceUIState>,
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
    public fun toggleMute(): Unit = setMutedAction(!uiState.value.isMuted)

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
         * Creates an [VoiceState] bound to [scope] that calls [createVoiceSession] when [start]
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
            initialState: VoiceUIState = VoiceUIState(
                phase = VoicePhase.Speaking,
                isCallJoined = true,
                caption = VoiceCaption("I checked your order and it arrives tomorrow.", isUser = false),
            ),
            initialAudioLevel: Float? = 0.55f,
            onStart: () -> Unit = {},
            onHangUp: () -> Unit = {},
            onDecideTool: (toolCallId: String, allowed: Boolean) -> Unit = { _, _ -> },
        ): VoiceState {
            val ui = MutableStateFlow(initialState)
            val level = MutableStateFlow(initialAudioLevel)
            return VoiceState(
                uiState = ui.asStateFlow(),
                audioLevel = level.asStateFlow(),
                startAction = {
                    ui.update { it.copy(phase = VoicePhase.Listening, isCallJoined = true, error = null) }
                    onStart()
                },
                setMutedAction = { muted -> ui.update { it.copy(isMuted = muted) } },
                hangUpAction = {
                    ui.update { it.copy(phase = VoicePhase.Idle, isCallJoined = false, caption = null) }
                    level.value = null
                    onHangUp()
                },
                endAction = {
                    ui.update { it.copy(phase = VoicePhase.Idle, isCallJoined = false, caption = null) }
                    level.value = null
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
): VoicePhase = when {
    agentIsAudible -> VoicePhase.Speaking
    personSpeaking || conversationState is Conversation.State.Listening -> VoicePhase.Listening
    conversationState is Conversation.State.Working -> VoicePhase.Working(conversationState.skills)
    conversationState is Conversation.State.Responding -> VoicePhase.Thinking
    latestTurnIsUser -> VoicePhase.Thinking
    awaitingVoiceForReply -> VoicePhase.Thinking
    else -> VoicePhase.Ready
}

internal fun filterLiveVoiceTurn(
    turns: List<Turn>,
    preExistingTurnIds: Set<String>,
): Turn? = turns.lastOrNull()?.takeUnless { it.id in preExistingTurnIds }

internal fun voiceTroubleText(context: String): String = when (context) {
    "stt" -> "Couldn't hear you right now: speech recognition isn't working."
    "llm", "sts" -> "Couldn't answer right now: the AI model isn't working."
    "tts" -> "Couldn't speak right now: voice synthesis isn't working."
    else -> "Something went wrong on the agent's side."
}

@OptIn(ExperimentalCoroutinesApi::class)
private class LiveVoiceController(
    private val scope: CoroutineScope,
    private val onLeave: (suspend () -> Unit)?,
    private val createVoiceSession: suspend () -> VoiceSession,
) {
    private val ui = MutableStateFlow(VoiceUIState())
    private val audioLevel = MutableStateFlow<Float?>(null)

    @Volatile private var activeVoice: VoiceSession? = null
    private var voiceJob: Job? = null

    init {
        scope.coroutineContext[Job]?.invokeOnCompletion {
            close()
        }
    }

    fun start() {
        if (ui.value.isActive) return
        voiceJob?.cancel()
        ui.update { it.copy(phase = VoicePhase.Connecting, error = null, caption = null) }

        voiceJob = scope.launch {
            val voice = try {
                createVoiceSession()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                val message = if (isOfflineError(e)) {
                    "You're offline. Check your internet connection and tap to retry."
                } else {
                    e.message ?: "Couldn't start the voice session."
                }
                ui.update {
                    it.copy(
                        phase = VoicePhase.Failed,
                        isCallJoined = false,
                        error = message,
                    )
                }
                return@launch
            }

            activeVoice = voice

            // Observe mute state, failures, and pending tool approvals
            launch {
                combine(voice.call, voice.isMuted, voice.failure, voice.session.approvals) { call, muted, failure, approvals ->
                    Quad(call, muted, failure, approvals.firstOrNull())
                }.collect { (call, muted, failure, approvalRequest) ->
                    ui.update { current ->
                        val mappedApproval = approvalRequest?.toToolApproval(
                            existing = current.pendingApproval?.takeIf { it.id == approvalRequest.id },
                        )
                        current.copy(
                            isCallJoined = call != null,
                            isMuted = muted,
                            pendingApproval = mappedApproval,
                            error = failure?.message ?: current.error.takeIf {
                                current.phase == VoicePhase.Failed || current.error != null
                            },
                            phase = if (failure != null) VoicePhase.Failed else current.phase,
                        )
                    }
                }
            }

            // Surface agent-side STT / LLM / TTS errors while the call stays up
            launch {
                voice.session.events().collect { event ->
                    when (event.kind) {
                        AgentEvent.Kind.Error -> {
                            val message = voiceTroubleText(event.string("context"))
                            ui.update { it.copy(error = message) }
                        }
                        AgentEvent.Kind.Heard,
                        AgentEvent.Kind.Responding,
                        AgentEvent.Kind.Spoke -> {
                            ui.update { current ->
                                if (current.phase == VoicePhase.Failed) {
                                    current
                                } else {
                                    current.copy(error = null)
                                }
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
            var phase: VoicePhase = VoicePhase.Ready
            var since = SystemClock.elapsedRealtime()
            var wanted: VoicePhase = phase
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
                val settle = if (wanted == VoicePhase.Ready) READY_SETTLE_MILLIS else SETTLE_MILLIS
                if (wanted != phase && now - since >= MIN_PHASE_MILLIS && now - wantedSince >= settle) {
                    phase = wanted
                    since = now
                }

                audioLevel.value = when (phase) {
                    VoicePhase.Speaking -> agent ?: 0f
                    VoicePhase.Listening -> person ?: 0f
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

                ui.update { current ->
                    if (current.phase == VoicePhase.Failed) {
                        current
                    } else {
                        current.copy(phase = phase, caption = caption)
                    }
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
        ui.update { current ->
            val pending = current.pendingApproval?.takeIf { it.id == toolCallId } ?: return@update current
            current.copy(pendingApproval = pending.copy(isSending = true, failed = false))
        }
        scope.launch {
            try {
                session.decide(toolCallId, allowed)
            } catch (e: CancellationException) {
                throw e
            } catch (_: AgentsException) {
                ui.update { current ->
                    val pending = current.pendingApproval?.takeIf { it.id == toolCallId } ?: return@update current
                    current.copy(pendingApproval = pending.copy(isSending = false, failed = true))
                }
            }
        }
    }

    fun close() {
        leaveInternal(endForAll = false)
    }

    private fun leaveInternal(endForAll: Boolean) {
        voiceJob?.cancel()
        voiceJob = null
        val voice = activeVoice
        activeVoice = null
        audioLevel.value = null
        ui.update {
            it.copy(
                phase = VoicePhase.Idle,
                isMuted = false,
                isCallJoined = false,
                caption = null,
                pendingApproval = null,
            )
        }
        if (voice != null) {
            CoroutineScope(Dispatchers.IO).launch {
                withContext(NonCancellable) {
                    if (endForAll) voice.end() else voice.leave()
                    if (!endForAll) onLeave?.invoke()
                }
            }
        }
    }

    fun toPublicState(): VoiceState = VoiceState(
        uiState = ui.asStateFlow(),
        audioLevel = audioLevel.asStateFlow(),
        startAction = ::start,
        setMutedAction = ::setMuted,
        hangUpAction = ::hangUp,
        endAction = ::end,
        decideToolAction = ::decideTool,
        closeAction = ::close,
    )

    private data class Quad<A, B, C, D>(val a: A, val b: B, val c: C, val d: D)

    private companion object {
        const val MIN_PHASE_MILLIS = 400L
        const val SETTLE_MILLIS = 150L
        const val READY_SETTLE_MILLIS = 800L
        const val AWAIT_VOICE_MILLIS = 10_000L
    }
}

private fun ToolApprovalRequest.toToolApproval(existing: ToolApproval?): ToolApproval = ToolApproval(
    id = id,
    title = approval.title,
    message = approval.message.orEmpty(),
    reason = reason.ifEmpty { null },
    allowTitle = approval.allowTitle?.takeIf { it.isNotBlank() } ?: "Allow",
    declineTitle = approval.declineTitle?.takeIf { it.isNotBlank() } ?: "Decline",
    isSending = existing?.isSending == true,
    failed = existing?.failed == true,
)
