@file:Suppress("MagicNumber")

package io.getstream.agents.android.voice

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.Turn
import io.getstream.agents.android.core.TurnStep
import java.util.Locale
import kotlinx.coroutines.delay

/**
 * A tool call of the agent's latest answer on a voice call, shown by [VoiceToolCalls] as the
 * chat's `ToolCallsPanel` shows it.
 */
@Immutable
public data class VoiceToolCall(
    public val id: String,
    /** What the call is doing, such as "Checking the weather", or its tool's name in words. */
    public val title: String,
    public val status: AgentEvent.ToolCallState.Status,
    /** More about it, such as what failed, or null. */
    public val detail: String? = null,
    /** When it began, on this device's clock, so its timer ticks from there. */
    public val startedAtMillis: Long? = null,
    /** How long it took, once it ended, or how long it had run when last reported. */
    public val durationMs: Long? = null,
) {
    /** Whether the call is still under way, so its timer goes on. */
    public val isRunning: Boolean
        get() = !status.isFinished

    /** How long the call has run at [nowMillis]: how long it took once it ended. */
    public fun elapsedMs(nowMillis: Long): Long = when {
        !isRunning && durationMs != null -> durationMs.coerceAtLeast(0L)
        startedAtMillis != null -> (nowMillis - startedAtMillis).coerceAtLeast(durationMs ?: 0L)
        else -> (durationMs ?: 0L).coerceAtLeast(0L)
    }

    public companion object {
        /**
         * The calls of the agent's latest answer in [conversation], every turn of it since the
         * person last spoke, as the chat shows them: all of them until the agent starts to talk;
         * then only those running, waiting on the person, or failed; none once the answer is
         * done. The turns in [earlier] are left out, such as those said before a call. A call first
         * seen here is taken to have begun as long ago as it has run, on this device's clock, which
         * is kept in [startedAt]: pass the same one each time.
         */
        public fun latestAnswer(
            conversation: Conversation,
            startedAt: MutableMap<String, Long>,
            earlier: Set<String> = emptySet(),
            nowMillis: Long = System.currentTimeMillis(),
        ): List<VoiceToolCall> = voiceToolCalls(
            turns = conversation.turns,
            isAnswering = conversation.state is Conversation.State.Responding || conversation.state is Conversation.State.Working,
            earlier = earlier,
            startedAt = startedAt,
            nowMillis = nowMillis,
        )
    }
}

/**
 * The tool calls of the agent's latest answer, as the chat's rows show them: each call's status,
 * title and detail, with a timer that ticks while it runs and its duration once it ended. A few
 * rows show at once, and more scroll, so the indicator and the captions stay where they are.
 * Shows nothing for no calls.
 */
@Composable
public fun VoiceToolCalls(
    toolCalls: List<VoiceToolCall>,
    modifier: Modifier = Modifier,
    containerColor: Color = MaterialTheme.colorScheme.surfaceContainerLow,
    borderColor: Color = MaterialTheme.colorScheme.outlineVariant,
) {
    if (toolCalls.isEmpty()) return

    Column(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(max = 132.dp)
            .verticalScroll(rememberScrollState()),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        toolCalls.forEach { call ->
            key(call.id) {
                VoiceToolCallRow(call = call, containerColor = containerColor, borderColor = borderColor)
            }
        }
    }
}

/**
 * The calls of the agent's latest answer in [turns], leaving out those in [earlier], while the
 * agent is [isAnswering] or a turn of the answer is not done: all of them until the answer has
 * words, then only those not finished or failed, as [VoiceToolCall.latestAnswer].
 */
internal fun voiceToolCalls(
    turns: List<Turn>,
    isAnswering: Boolean,
    earlier: Set<String>,
    startedAt: MutableMap<String, Long>,
    nowMillis: Long,
): List<VoiceToolCall> {
    val answer = turns.filter { it.id !in earlier }.takeLastWhile { it.isAgent }
    val steps = answer.flatMap { turn -> turn.steps.filterIsInstance<TurnStep.ToolCall>() }
    for (step in steps) {
        startedAt.getOrPut(step.call.id) { nowMillis - step.call.durationMs.coerceAtLeast(0L) }
    }
    if (!isAnswering && answer.all { it.isDone }) return emptyList()
    val talking = answer.any { it.text.isNotBlank() }
    // A failure stays: it says what went wrong, and a call has no reply to show it on later.
    return steps.filter { step ->
        !talking || !step.call.status.isFinished || step.call.status == AgentEvent.ToolCallState.Status.Failed
    }
        .map { step -> step.call.toVoiceToolCall(startedAt.getValue(step.call.id)) }
}

/** The call as the chat's row titles it: by what it is doing while it runs. */
private fun AgentEvent.ToolCallState.toVoiceToolCall(startedAtMillis: Long): VoiceToolCall {
    val base = displayTitle.ifBlank { humanizeToolName(tool) }
    val active = if (!status.isFinished && progress.isNotBlank()) progress else base
    val detail = when {
        (status == AgentEvent.ToolCallState.Status.Failed || status == AgentEvent.ToolCallState.Status.Cancelled) &&
            error.isNotBlank() -> error
        !status.isFinished && progress.isNotBlank() && progress != base -> base
        else -> null
    }
    return VoiceToolCall(
        id = id,
        title = active,
        status = status,
        detail = detail,
        startedAtMillis = startedAtMillis,
        durationMs = durationMs.takeIf { it > 0L || status.isFinished },
    )
}

private val CAMEL_CASE_REGEX = Regex("([a-z0-9])([A-Z])")
private val WHITESPACE_REGEX = Regex("\\s+")

/** A tool's name in words: `get_live_weather` is "Get live weather", `searchDocs` "Search docs". */
private fun humanizeToolName(name: String): String =
    name.replace(CAMEL_CASE_REGEX, "$1 $2")
        .replace('_', ' ')
        .replace('-', ' ')
        .replace(WHITESPACE_REGEX, " ")
        .trim()
        .lowercase(Locale.US)
        .replaceFirstChar { it.titlecase(Locale.US) }

@Composable
private fun VoiceToolCallRow(call: VoiceToolCall, containerColor: Color, borderColor: Color) {
    val border = remember(borderColor) { BorderStroke(1.dp, borderColor) }
    val typography = MaterialTheme.typography
    val titleStyle = remember(typography) {
        typography.labelLarge.copy(fontWeight = FontWeight.Medium, fontSize = 13.sp, lineHeight = 18.sp)
    }
    val detailStyle = remember(typography) { typography.bodySmall.copy(fontSize = 12.sp, lineHeight = 16.sp) }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = LocalVoiceShapes.current.toolCallCard,
        color = containerColor,
        border = border,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VoiceToolCallStatusIndicator(status = call.status)
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
                val title = call.title.ifBlank { stringResource(R.string.stream_ai_voice_tool_running_fallback) }
                Text(
                    text = title,
                    style = titleStyle,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val detail = call.detail?.takeIf { it.isNotBlank() && it != title }
                if (detail != null) {
                    Text(
                        text = detail,
                        style = detailStyle,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (call.isRunning || call.durationMs != null || call.startedAtMillis != null) {
                VoiceToolCallDuration(call = call)
            }
        }
    }
}

/** The duration alone recomposes every 100 ms while the call runs, not its row. */
@Composable
private fun VoiceToolCallDuration(call: VoiceToolCall) {
    var nowMillis by remember(call.id) { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(call.id, call.isRunning) {
        if (!call.isRunning) return@LaunchedEffect
        while (true) {
            nowMillis = System.currentTimeMillis()
            delay(100L)
        }
    }
    val typography = MaterialTheme.typography
    val isRunning = call.isRunning
    val style = remember(typography, isRunning) {
        typography.labelMedium.copy(
            fontFamily = FontFamily.Monospace,
            fontSize = 11.5.sp,
            fontWeight = if (isRunning) FontWeight.SemiBold else FontWeight.Normal,
        )
    }
    Text(
        text = formatDuration(call.elapsedMs(nowMillis), isRunning = isRunning),
        style = style,
        color = if (isRunning) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

/** `"42ms"` for a call done in under 100 ms, `"0.4s"` under a minute and `"1m 04s"` from one, as the chat's rows read. */
private fun formatDuration(durationMs: Long, isRunning: Boolean): String {
    val clamped = durationMs.coerceAtLeast(0L)
    if (!isRunning && clamped in 1L..99L) return "${clamped}ms"
    if (clamped < 60_000L) {
        val tenths = clamped / 100L
        return "${tenths / 10}.${tenths % 10}s"
    }
    val totalSeconds = clamped / 1_000L
    val seconds = totalSeconds % 60L
    return if (seconds < 10L) "${totalSeconds / 60L}m 0${seconds}s" else "${totalSeconds / 60L}m ${seconds}s"
}

/** A status this SDK does not know reads as still running. */
@Composable
private fun VoiceToolCallStatusIndicator(status: AgentEvent.ToolCallState.Status) {
    when (status) {
        AgentEvent.ToolCallState.Status.Waiting -> {
            val waiting = stringResource(R.string.stream_ai_voice_tool_status_awaiting_approval)
            Box(
                modifier = Modifier
                    .size(10.dp)
                    .clip(CircleShape)
                    .background(ToolCallWaitingAmber)
                    .semantics { contentDescription = waiting },
            )
        }
        AgentEvent.ToolCallState.Status.Success -> VoiceToolCallBadge(
            background = ToolCallSuccessBg,
            tint = ToolCallSuccessTint,
            succeeded = true,
            description = stringResource(R.string.stream_ai_voice_tool_status_completed),
        )
        AgentEvent.ToolCallState.Status.Failed,
        AgentEvent.ToolCallState.Status.Cancelled,
        -> VoiceToolCallBadge(
            background = MaterialTheme.colorScheme.error.copy(alpha = 0.14f),
            tint = MaterialTheme.colorScheme.error,
            succeeded = false,
            description = stringResource(
                if (status == AgentEvent.ToolCallState.Status.Failed) {
                    R.string.stream_ai_voice_tool_status_failed
                } else {
                    R.string.stream_ai_voice_tool_status_cancelled
                },
            ),
        )
        else -> {
            val running = stringResource(R.string.stream_ai_voice_tool_status_running)
            CircularProgressIndicator(
                modifier = Modifier
                    .size(14.dp)
                    .semantics { contentDescription = running },
                strokeWidth = 1.8.dp,
                color = MaterialTheme.colorScheme.primary,
            )
        }
    }
}

@Composable
private fun VoiceToolCallBadge(background: Color, tint: Color, succeeded: Boolean, description: String) {
    Box(
        modifier = Modifier
            .size(16.dp)
            .clip(CircleShape)
            .background(background),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = if (succeeded) Icons.Rounded.Check else Icons.Rounded.Close,
            contentDescription = description,
            tint = tint,
            modifier = Modifier.size(11.dp),
        )
    }
}

private val ToolCallWaitingAmber = Color(0xFFF59E0B)
private val ToolCallSuccessBg = Color(0xFF16A34A).copy(alpha = 0.14f)
private val ToolCallSuccessTint = Color(0xFF15803D)
