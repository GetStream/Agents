@file:Suppress("MagicNumber")

package io.getstream.agents.android.compose

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.Turn
import io.getstream.agents.android.core.TurnStep
import io.getstream.chat.android.ai.compose.parts.AIToolCallPart
import java.util.Locale
import kotlinx.coroutines.delay

/**
 * Controls whether tool call status and running durations are shown in thinking states and
 * assistant messages.
 *
 * Defaults to `true`. Set via `AISessionScreen(showToolCalls = false)`,
 * `MessageList(showToolCalls = false)`, or `CompositionLocalProvider(LocalShowToolCalls provides false)`.
 */
public val LocalShowToolCalls: ProvidableCompositionLocal<Boolean> = staticCompositionLocalOf { true }

/**
 * Shares observed tool-call start timestamps (epoch millis) from [AISessionState] into
 * [AIMarkdownMessage] and [AIThinkingToolCalls] so running durations continue seamlessly when a
 * tool call moves from the thinking state into a persisted assistant message.
 */
internal val LocalToolCallStartTimes: ProvidableCompositionLocal<Map<String, Long>> =
    staticCompositionLocalOf { emptyMap() }

/** Lifecycle status of an [AIToolCallUIState] row. */
public enum class AIToolCallUIStatus {
    Running,
    AwaitingApproval,
    AwaitingAuthorization,
    Completed,
    Failed,
    Cancelled,
}

/**
 * UI model for a tool call shown during thinking or inside an assistant message, including its
 * start timestamp and/or final duration so the UI can display live running time.
 */
@Immutable
public data class AIToolCallUIState(
    public val id: String,
    public val name: String,
    public val title: String = humanizeToolName(name),
    public val status: AIToolCallUIStatus = AIToolCallUIStatus.Running,
    public val detail: String? = null,
    public val startedAtMillis: Long? = null,
    public val durationMs: Long? = null,
) {
    /** Whether the tool call is still in flight and its timer should continue ticking. */
    public val isRunning: Boolean
        get() = status == AIToolCallUIStatus.Running ||
            status == AIToolCallUIStatus.AwaitingApproval ||
            status == AIToolCallUIStatus.AwaitingAuthorization

    /** Computes the elapsed duration in milliseconds at [nowMillis]. */
    public fun elapsedMs(nowMillis: Long): Long = when {
        !isRunning && durationMs != null -> durationMs.coerceAtLeast(0L)
        startedAtMillis != null -> (nowMillis - startedAtMillis).coerceAtLeast(durationMs ?: 0L)
        else -> (durationMs ?: 0L).coerceAtLeast(0L)
    }
}

/**
 * Formats a tool call duration for display:
 * - While running: smooth tenths of a second (`"0.4s"`, `"2.7s"`, `"1m 04s"`).
 * - Once finished: `"42ms"` for sub-100ms calls, `"0.8s"` / `"2.5s"` under a minute, `"1m 04s"` above.
 */
public fun formatToolCallDuration(durationMs: Long, isRunning: Boolean = false): String {
    val clamped = durationMs.coerceAtLeast(0L)
    if (!isRunning && clamped in 1L..99L) {
        return "${clamped}ms"
    }
    if (clamped < 60_000L) {
        val tenths = clamped / 100L
        return String.format(Locale.US, "%.1fs", tenths / 10.0)
    }
    val totalSeconds = clamped / 1_000L
    val minutes = totalSeconds / 60L
    val seconds = totalSeconds % 60L
    return String.format(Locale.US, "%dm %02ds", minutes, seconds)
}

/**
 * Renders a compact list of tool calls with live-ticking running durations while in flight and
 * final elapsed durations once completed.
 *
 * Returns immediately with no UI when [showToolCalls] is `false` or [toolCalls] is empty.
 */
@Composable
public fun AIToolCallsPanel(
    toolCalls: List<AIToolCallUIState>,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
    containerColor: Color = MaterialTheme.colorScheme.surfaceContainerLow,
    borderColor: Color = MaterialTheme.colorScheme.outlineVariant,
) {
    if (!showToolCalls || toolCalls.isEmpty()) return

    val hasRunning = remember(toolCalls) { toolCalls.any { it.isRunning } }
    var nowMillis by remember { mutableLongStateOf(System.currentTimeMillis()) }

    LaunchedEffect(hasRunning) {
        if (!hasRunning) return@LaunchedEffect
        while (true) {
            nowMillis = System.currentTimeMillis()
            delay(100L)
        }
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        toolCalls.forEach { call ->
            AIToolCallRow(
                call = call,
                nowMillis = nowMillis,
                containerColor = containerColor,
                borderColor = borderColor,
            )
        }
    }
}

/**
 * Thinking-state tool activity block rendered beneath the thinking indicator while the agent is
 * running tools before (or between) streamed assistant text.
 *
 * Controlled by [showToolCalls] (defaults to [LocalShowToolCalls]).
 */
@Composable
public fun AIThinkingToolCalls(
    toolCalls: List<AIToolCallUIState>,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
) {
    if (!showToolCalls || toolCalls.isEmpty()) return
    AIToolCallsPanel(
        toolCalls = toolCalls,
        modifier = modifier.padding(horizontal = 16.dp, vertical = 4.dp),
        showToolCalls = true,
    )
}

@Composable
private fun AIToolCallRow(
    call: AIToolCallUIState,
    nowMillis: Long,
    containerColor: Color,
    borderColor: Color,
) {
    val elapsed = call.elapsedMs(nowMillis)
    val durationLabel = if (call.isRunning || call.durationMs != null || call.startedAtMillis != null) {
        formatToolCallDuration(elapsed, isRunning = call.isRunning)
    } else {
        null
    }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        color = containerColor,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            ToolCallStatusIndicator(status = call.status)

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(1.dp),
            ) {
                Text(
                    text = call.title,
                    style = MaterialTheme.typography.labelLarge.copy(
                        fontWeight = FontWeight.Medium,
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                    ),
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val detail = call.detail?.takeIf { it.isNotBlank() && it != call.title }
                if (detail != null) {
                    Text(
                        text = detail,
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontSize = 12.sp,
                            lineHeight = 16.sp,
                        ),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (durationLabel != null) {
                Text(
                    text = durationLabel,
                    style = MaterialTheme.typography.labelMedium.copy(
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.5.sp,
                        fontWeight = if (call.isRunning) FontWeight.SemiBold else FontWeight.Normal,
                    ),
                    color = if (call.isRunning) {
                        MaterialTheme.colorScheme.primary
                    } else {
                        MaterialTheme.colorScheme.onSurfaceVariant
                    },
                )
            }
        }
    }
}

@Composable
private fun ToolCallStatusIndicator(status: AIToolCallUIStatus) {
    when (status) {
        AIToolCallUIStatus.Running -> {
            CircularProgressIndicator(
                modifier = Modifier.size(14.dp),
                strokeWidth = 1.8.dp,
                color = MaterialTheme.colorScheme.primary,
            )
        }
        AIToolCallUIStatus.AwaitingApproval,
        AIToolCallUIStatus.AwaitingAuthorization,
        -> {
            Box(
                modifier = Modifier
                    .size(10.dp)
                    .clip(CircleShape)
                    .background(Color(0xFFF59E0B)),
            )
        }
        AIToolCallUIStatus.Completed -> {
            Box(
                modifier = Modifier
                    .size(16.dp)
                    .clip(CircleShape)
                    .background(Color(0xFF16A34A).copy(alpha = 0.14f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = "Completed",
                    tint = Color(0xFF15803D),
                    modifier = Modifier.size(11.dp),
                )
            }
        }
        AIToolCallUIStatus.Failed,
        AIToolCallUIStatus.Cancelled,
        -> {
            Box(
                modifier = Modifier
                    .size(16.dp)
                    .clip(CircleShape)
                    .background(MaterialTheme.colorScheme.error.copy(alpha = 0.14f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Close,
                    contentDescription = if (status == AIToolCallUIStatus.Failed) "Failed" else "Cancelled",
                    tint = MaterialTheme.colorScheme.error,
                    modifier = Modifier.size(11.dp),
                )
            }
        }
    }
}

internal fun AgentEvent.ToolCallState.toUIState(observedStartMillis: Long): AIToolCallUIState {
    val uiStatus = when (status) {
        AgentEvent.ToolCallState.Status.InProgress -> AIToolCallUIStatus.Running
        AgentEvent.ToolCallState.Status.Waiting -> AIToolCallUIStatus.AwaitingApproval
        AgentEvent.ToolCallState.Status.Success -> AIToolCallUIStatus.Completed
        AgentEvent.ToolCallState.Status.Failed -> AIToolCallUIStatus.Failed
        AgentEvent.ToolCallState.Status.Cancelled -> AIToolCallUIStatus.Cancelled
        else -> AIToolCallUIStatus.Running
    }
    val baseTitle = displayTitle.ifBlank { humanizeToolName(tool) }
    val activeTitle = if (!status.isFinished && progress.isNotBlank()) progress else baseTitle
    val detail = when {
        status == AgentEvent.ToolCallState.Status.Failed && error.isNotBlank() -> error
        status == AgentEvent.ToolCallState.Status.Cancelled && error.isNotBlank() -> error
        !status.isFinished && progress.isNotBlank() && progress != baseTitle -> baseTitle
        else -> null
    }
    val finalDuration = durationMs.takeIf { it > 0L || status.isFinished }
    return AIToolCallUIState(
        id = id,
        name = tool,
        title = activeTitle,
        status = uiStatus,
        detail = detail,
        startedAtMillis = observedStartMillis,
        durationMs = finalDuration,
    )
}

/**
 * Collects tool calls across all consecutive agent turns in the latest response (after the last
 * person turn), anchoring start times to the local device clock to avoid server/device clock skew.
 */
internal fun extractActiveExchangeToolCalls(
    turns: List<Turn>,
    isActive: Boolean,
    observedStarts: MutableMap<String, Long>,
    nowMillis: Long,
): List<AIToolCallUIState> {
    val exchangeAgentTurns = turns.takeLastWhile { it.isAgent }
    val steps = exchangeAgentTurns.flatMap { it.steps }.filterIsInstance<TurnStep.ToolCall>()
    steps.forEach { step ->
        observedStarts.putIfAbsent(
            step.call.id,
            nowMillis - step.call.durationMs.coerceAtLeast(0L),
        )
    }
    if (!isActive) return emptyList()
    return steps.map { step ->
        val startMs = observedStarts[step.call.id] ?: nowMillis
        step.call.toUIState(observedStartMillis = startMs)
    }
}

internal fun AIToolCallPart.toUIState(startedAtMillis: Long?): AIToolCallUIState {
    val uiStatus = when (status) {
        AIToolCallPart.Status.Running,
        AIToolCallPart.Status.AwaitingClient,
        -> AIToolCallUIStatus.Running
        AIToolCallPart.Status.AwaitingApproval -> AIToolCallUIStatus.AwaitingApproval
        AIToolCallPart.Status.AwaitingAuthorization -> AIToolCallUIStatus.AwaitingAuthorization
        AIToolCallPart.Status.Completed -> AIToolCallUIStatus.Completed
        AIToolCallPart.Status.Failed -> AIToolCallUIStatus.Failed
        AIToolCallPart.Status.Cancelled -> AIToolCallUIStatus.Cancelled
        else -> if (status.isFinished) AIToolCallUIStatus.Completed else AIToolCallUIStatus.Running
    }
    val title = displayTitle?.takeIf { it.isNotBlank() } ?: humanizeToolName(name)
    val detail = summary?.takeIf { it.isNotBlank() && it != title }
    return AIToolCallUIState(
        id = id,
        name = name,
        title = title,
        status = uiStatus,
        detail = detail,
        startedAtMillis = startedAtMillis,
        durationMs = durationMs?.toLong(),
    )
}

internal fun AIToolCallPart.requiresUserAction(): Boolean =
    status == AIToolCallPart.Status.AwaitingApproval ||
        status == AIToolCallPart.Status.AwaitingAuthorization

/** Turns raw tool identifiers like `get_live_weather` or `searchDocs` into readable titles. */
internal fun humanizeToolName(name: String): String {
    if (name.isBlank()) return "Running tool"
    val spaced = name
        .replace(Regex("([a-z0-9])([A-Z])"), "$1 $2")
        .replace('_', ' ')
        .replace('-', ' ')
        .replace(Regex("\\s+"), " ")
        .trim()
        .lowercase(Locale.US)
    return spaced.replaceFirstChar { it.titlecase(Locale.US) }
}
