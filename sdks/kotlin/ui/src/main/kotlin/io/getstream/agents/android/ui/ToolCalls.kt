@file:Suppress("MagicNumber")

package io.getstream.agents.android.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ProvidableCompositionLocal
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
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
import io.getstream.agents.android.core.Turn
import io.getstream.agents.android.core.TurnStep
import java.util.Locale
import kotlinx.coroutines.delay

/**
 * Controls whether tool call status and running durations are shown in thinking states and
 * assistant messages.
 *
 * Defaults to `true`. Set via `AgentSessionScreen(showToolCalls = false)`,
 * `MessageList(showToolCalls = false)`, or `CompositionLocalProvider(LocalShowToolCalls provides false)`.
 */
public val LocalShowToolCalls: ProvidableCompositionLocal<Boolean> = staticCompositionLocalOf { true }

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
        return "${tenths / 10}.${tenths % 10}s"
    }
    val totalSeconds = clamped / 1_000L
    val minutes = totalSeconds / 60L
    val seconds = totalSeconds % 60L
    return if (seconds < 10L) "${minutes}m 0${seconds}s" else "${minutes}m ${seconds}s"
}

private val ToolActionButtonPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp)
private val ToolCallRunningAmber = Color(0xFFF59E0B)
private val ToolCallSuccessBg = Color(0xFF16A34A).copy(alpha = 0.14f)
private val ToolCallSuccessTint = Color(0xFF15803D)

/**
 * Renders a compact list of tool calls with live-ticking running durations while in flight and
 * final elapsed durations once completed.
 *
 * Returns immediately with no UI when [showToolCalls] is `false` or [toolCalls] is empty.
 */
@Composable
public fun ToolCallsPanel(
    toolCalls: List<ToolCall>,
    modifier: Modifier = Modifier,
    showToolCalls: Boolean = LocalShowToolCalls.current,
    containerColor: Color = MaterialTheme.colorScheme.surfaceContainerLow,
    borderColor: Color = MaterialTheme.colorScheme.outlineVariant,
    onRetryAuthorization: ((ToolCall) -> Unit)? = null,
) {
    if (!showToolCalls || toolCalls.isEmpty()) return

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        toolCalls.forEach { call ->
            key(call.id) {
                ToolCallRow(
                    call = call,
                    containerColor = containerColor,
                    borderColor = borderColor,
                    onRetryAuthorization = onRetryAuthorization,
                )
            }
        }
    }
}

/**
 * Inline Material 3 approval prompt for a tool call awaiting user confirmation.
 */
@Composable
public fun ToolApprovalCard(
    approval: ToolApproval,
    onDecide: (allowed: Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = LocalStreamAIShapes.current.toolActionCard,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = border,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = approval.title.ifBlank { stringResource(R.string.stream_ai_tool_approve_title) },
                style = MaterialTheme.typography.titleSmall.copy(fontWeight = FontWeight.SemiBold),
                color = MaterialTheme.colorScheme.onSurface,
            )

            if (approval.message.isNotBlank()) {
                Text(
                    text = approval.message,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            val reason = approval.reason?.takeIf { it.isNotBlank() }
            if (reason != null) {
                Text(
                    text = reason,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            if (approval.failed) {
                Text(
                    text = stringResource(R.string.stream_ai_tool_approval_failed),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (approval.isSending) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    Spacer(Modifier.width(4.dp))
                }
                OutlinedButton(
                    onClick = { onDecide(false) },
                    enabled = !approval.isSending,
                    contentPadding = ToolActionButtonPadding,
                ) {
                    Text(approval.declineTitle.ifBlank { stringResource(R.string.stream_ai_tool_action_decline) })
                }
                Button(
                    onClick = { onDecide(true) },
                    enabled = !approval.isSending,
                    contentPadding = ToolActionButtonPadding,
                ) {
                    Text(approval.allowTitle.ifBlank { stringResource(R.string.stream_ai_tool_action_allow) })
                }
            }
        }
    }
}

/**
 * Inline Material 3 OAuth / connector authorization prompt for a tool call requiring sign-in.
 */
@Composable
public fun ToolAuthorizationCard(
    authorization: ToolAuthorization,
    onConnect: () -> Unit,
    onDecline: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val outlineColor = MaterialTheme.colorScheme.outlineVariant
    val border = remember(outlineColor) { BorderStroke(1.dp, outlineColor) }
    val resolvedTitle = when {
        authorization.title.isNotBlank() -> authorization.title
        !authorization.providerName.isNullOrBlank() ->
            stringResource(R.string.stream_ai_tool_connect_provider, authorization.providerName)
        else -> stringResource(R.string.stream_ai_tool_connect_title)
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = LocalStreamAIShapes.current.toolActionCard,
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = border,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = resolvedTitle,
                style = MaterialTheme.typography.titleSmall.copy(fontWeight = FontWeight.SemiBold),
                color = MaterialTheme.colorScheme.onSurface,
            )

            if (authorization.message.isNotBlank()) {
                Text(
                    text = authorization.message,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            if (authorization.failed) {
                Text(
                    text = stringResource(R.string.stream_ai_tool_authorization_failed),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (authorization.isSending) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = MaterialTheme.colorScheme.primary,
                    )
                    Spacer(Modifier.width(4.dp))
                }
                OutlinedButton(
                    onClick = onDecline,
                    enabled = !authorization.isSending,
                    contentPadding = ToolActionButtonPadding,
                ) {
                    Text(authorization.declineTitle.ifBlank { stringResource(R.string.stream_ai_tool_action_not_now) })
                }
                Button(
                    onClick = onConnect,
                    enabled = !authorization.isSending,
                    contentPadding = ToolActionButtonPadding,
                ) {
                    Text(authorization.connectTitle.ifBlank { stringResource(R.string.stream_ai_tool_action_connect) })
                }
            }
        }
    }
}

@Composable
private fun ToolCallRow(
    call: ToolCall,
    containerColor: Color,
    borderColor: Color,
    onRetryAuthorization: ((ToolCall) -> Unit)?,
) {
    val border = remember(borderColor) { BorderStroke(1.dp, borderColor) }
    val typography = MaterialTheme.typography
    val titleStyle = remember(typography) {
        typography.labelLarge.copy(
            fontWeight = FontWeight.Medium,
            fontSize = 13.sp,
            lineHeight = 18.sp,
        )
    }
    val detailStyle = remember(typography) {
        typography.bodySmall.copy(
            fontSize = 12.sp,
            lineHeight = 16.sp,
        )
    }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = LocalStreamAIShapes.current.toolCallCard,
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
            ToolCallStatusIndicator(status = call.status)

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(1.dp),
            ) {
                val displayTitle = call.title.ifBlank { stringResource(R.string.stream_ai_tool_running_fallback) }
                Text(
                    text = displayTitle,
                    style = titleStyle,
                    color = MaterialTheme.colorScheme.onSurface,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val detail = call.detail?.takeIf { it.isNotBlank() && it != displayTitle }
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

            if (call.authorization?.canRetry == true && onRetryAuthorization != null) {
                TextButton(
                    onClick = { onRetryAuthorization(call) },
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = stringResource(R.string.stream_ai_tool_action_try_again),
                        style = detailStyle.copy(fontWeight = FontWeight.SemiBold),
                        color = MaterialTheme.colorScheme.primary,
                    )
                }
            }

            if (call.isRunning || call.durationMs != null || call.startedAtMillis != null) {
                ToolCallDurationText(call = call)
            }
        }
    }
}

/**
 * Isolated leaf composable so the 100ms running timer recomposes only this single duration label,
 * never its parent [ToolCallRow], sibling rows, or [ToolCallsPanel].
 */
@Composable
private fun ToolCallDurationText(call: ToolCall) {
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
    val durationStyle = remember(typography, isRunning) {
        typography.labelMedium.copy(
            fontFamily = FontFamily.Monospace,
            fontSize = 11.5.sp,
            fontWeight = if (isRunning) FontWeight.SemiBold else FontWeight.Normal,
        )
    }
    val label = formatToolCallDuration(call.elapsedMs(nowMillis), isRunning = isRunning)

    Text(
        text = label,
        style = durationStyle,
        color = if (isRunning) {
            MaterialTheme.colorScheme.primary
        } else {
            MaterialTheme.colorScheme.onSurfaceVariant
        },
    )
}

@Composable
private fun ToolCallStatusIndicator(status: ToolCallStatus) {
    when (status) {
        ToolCallStatus.Running -> {
            val runningDescription = stringResource(R.string.stream_ai_tool_status_running)
            CircularProgressIndicator(
                modifier = Modifier
                    .size(14.dp)
                    .semantics { contentDescription = runningDescription },
                strokeWidth = 1.8.dp,
                color = MaterialTheme.colorScheme.primary,
            )
        }
        ToolCallStatus.AwaitingApproval,
        ToolCallStatus.AwaitingAuthorization,
        -> {
            val waitingDescription = stringResource(
                if (status == ToolCallStatus.AwaitingApproval) {
                    R.string.stream_ai_tool_status_awaiting_approval
                } else {
                    R.string.stream_ai_tool_status_awaiting_authorization
                },
            )
            Box(
                modifier = Modifier
                    .size(10.dp)
                    .clip(CircleShape)
                    .background(ToolCallRunningAmber)
                    .semantics { contentDescription = waitingDescription },
            )
        }
        ToolCallStatus.Completed -> {
            Box(
                modifier = Modifier
                    .size(16.dp)
                    .clip(CircleShape)
                    .background(ToolCallSuccessBg),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Rounded.Check,
                    contentDescription = stringResource(R.string.stream_ai_tool_status_completed),
                    tint = ToolCallSuccessTint,
                    modifier = Modifier.size(11.dp),
                )
            }
        }
        ToolCallStatus.Failed,
        ToolCallStatus.Cancelled,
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
                    contentDescription = stringResource(
                        if (status == ToolCallStatus.Failed) {
                            R.string.stream_ai_tool_status_failed
                        } else {
                            R.string.stream_ai_tool_status_cancelled
                        },
                    ),
                    tint = MaterialTheme.colorScheme.error,
                    modifier = Modifier.size(11.dp),
                )
            }
        }
    }
}

internal fun AgentEvent.ToolCallState.toToolCall(observedStartMillis: Long): ToolCall {
    val uiStatus = when (status) {
        AgentEvent.ToolCallState.Status.InProgress -> ToolCallStatus.Running
        AgentEvent.ToolCallState.Status.Waiting -> ToolCallStatus.AwaitingApproval
        AgentEvent.ToolCallState.Status.Success -> ToolCallStatus.Completed
        AgentEvent.ToolCallState.Status.Failed -> ToolCallStatus.Failed
        AgentEvent.ToolCallState.Status.Cancelled -> ToolCallStatus.Cancelled
        else -> ToolCallStatus.Running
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
    return ToolCall(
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
 * Once the agent starts to write, only those [shownToolCalls] keeps.
 */
internal fun extractActiveExchangeToolCalls(
    turns: List<Turn>,
    isActive: Boolean,
    observedStarts: MutableMap<String, Long>,
    nowMillis: Long,
): List<ToolCall> {
    var firstAgentIdx = turns.size
    while (firstAgentIdx > 0 && turns[firstAgentIdx - 1].isAgent) {
        firstAgentIdx--
    }
    if (firstAgentIdx == turns.size) return emptyList()

    var toolCount = 0
    for (i in firstAgentIdx until turns.size) {
        for (step in turns[i].steps) {
            if (step is TurnStep.ToolCall) {
                toolCount++
                if (step.call.id !in observedStarts) {
                    observedStarts[step.call.id] = nowMillis - step.call.durationMs.coerceAtLeast(0L)
                }
            }
        }
    }
    if (!isActive || toolCount == 0) return emptyList()

    val result = ArrayList<ToolCall>(toolCount)
    for (i in firstAgentIdx until turns.size) {
        for (step in turns[i].steps) {
            if (step is TurnStep.ToolCall) {
                val startMs = observedStarts[step.call.id] ?: nowMillis
                result += step.call.toToolCall(observedStartMillis = startMs)
            }
        }
    }
    return shownToolCalls(result, turns.subList(firstAgentIdx, turns.size).joinToString("") { it.text })
}

/**
 * The calls in [calls] that still show once the agent has said [text]: all of them while it has
 * said nothing; then only those running, waiting on the person, or failed, and a reply's sign-ins
 * the person can retry. The agent has moved on from the rest once it talks; a failure says what
 * went wrong.
 */
internal fun shownToolCalls(calls: List<ToolCall>, text: String): List<ToolCall> =
    if (text.isBlank()) {
        calls
    } else {
        calls.filter {
            !it.status.isFinished || it.status == ToolCallStatus.Failed || it.authorization?.canRetry == true
        }
    }

/** The ids of the tool calls the latest message shows, when it is the agent's reply. */
internal fun latestReplyToolIds(messages: List<AIMessage>): Set<String> {
    val latest = messages.lastOrNull()?.takeIf { it.role == MessageRole.Assistant } ?: return emptySet()
    val ids = HashSet<String>(latest.parts.size)
    for (part in latest.parts) {
        (part as? MessagePart.Tool)?.call?.id?.let { ids += it }
    }
    return ids
}

/**
 * Whether a stored message was written by the agent's conversation, which puts the steps of the
 * calls its agent config shows on the reply as they start, before the reply has any text, and
 * leaves the rest off. A reply said on a call carries no steps.
 */
internal fun carriesToolSteps(extraData: Map<String, Any?>): Boolean = extraData["support_runtime"] is Map<*, *>

/**
 * The live tool calls the conversation footer shows under the latest reply: those it does not
 * show yet.
 *
 * None when the latest stored message [carriesToolSteps]: its reply shows the calls the agent
 * config shows as they run, and the session reports every call, so the footer would show the
 * hidden ones, move them under the reply once it appears, and drop them when it is done.
 */
internal fun footerToolCalls(
    activeToolCalls: List<ToolCall>,
    renderedToolIds: Set<String>,
    latestCarriesToolSteps: Boolean,
): List<ToolCall> = when {
    latestCarriesToolSteps -> emptyList()
    renderedToolIds.isEmpty() -> activeToolCalls
    else -> activeToolCalls.filter { it.id !in renderedToolIds }
}

private val CAMEL_CASE_REGEX = Regex("([a-z0-9])([A-Z])")
private val WHITESPACE_REGEX = Regex("\\s+")

/** Turns raw tool identifiers like `get_live_weather` or `searchDocs` into readable titles. */
internal fun humanizeToolName(name: String): String {
    if (name.isBlank()) return ""
    val spaced = name
        .replace(CAMEL_CASE_REGEX, "$1 $2")
        .replace('_', ' ')
        .replace('-', ' ')
        .replace(WHITESPACE_REGEX, " ")
        .trim()
        .lowercase(Locale.US)
    return spaced.replaceFirstChar { it.titlecase(Locale.US) }
}
