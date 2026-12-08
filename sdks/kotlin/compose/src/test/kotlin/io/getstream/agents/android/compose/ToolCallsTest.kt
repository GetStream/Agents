package io.getstream.agents.android.compose

import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.Conversation
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertTrue
import kotlin.time.Instant

class ToolCallsTest {

    @Test
    fun formatsRunningAndCompletedDurations() {
        assertEquals("0.0s", formatToolCallDuration(0L, isRunning = true))
        assertEquals("0.4s", formatToolCallDuration(420L, isRunning = true))
        assertEquals("2.7s", formatToolCallDuration(2_750L, isRunning = true))
        assertEquals("1m 05s", formatToolCallDuration(65_300L, isRunning = true))

        assertEquals("45ms", formatToolCallDuration(45L, isRunning = false))
        assertEquals("0.8s", formatToolCallDuration(820L, isRunning = false))
        assertEquals("3.2s", formatToolCallDuration(3_240L, isRunning = false))
        assertEquals("2m 00s", formatToolCallDuration(120_000L, isRunning = false))
    }

    @Test
    fun computesLiveElapsedTimeWhileRunningAndFreezesWhenFinished() {
        val running = ToolCall(
            id = "tc-1",
            name = "get_weather",
            status = ToolCallStatus.Running,
            startedAtMillis = 10_000L,
        )
        assertTrue(running.isRunning)
        assertEquals(2_350L, running.elapsedMs(nowMillis = 12_350L))

        val completed = running.copy(
            status = ToolCallStatus.Completed,
            durationMs = 2_840L,
        )
        assertFalse(completed.isRunning)
        assertEquals(2_840L, completed.elapsedMs(nowMillis = 99_999L))
    }

    @Test
    fun mapsCoreToolCallStateAndHumanizesToolNames() {
        assertEquals("Check live weather", humanizeToolName("check_live_weather"))
        assertEquals("Search portfolio", humanizeToolName("searchPortfolio"))

        val startedAt = Instant.fromEpochMilliseconds(50_000L)
        val coreState = AgentEvent.ToolCallState(
            id = "call-1",
            tool = "get_weather",
            turnId = "turn-1",
            status = AgentEvent.ToolCallState.Status.InProgress,
            progress = "Fetching Amsterdam forecast",
            startedAt = startedAt,
            durationMs = 600L,
            approvedAt = null,
            rejectedAt = null,
            error = "",
            displayTitle = "Checking live weather",
        )
        val ui = coreState.toToolCall(observedStartMillis = 49_400L)
        assertEquals("Fetching Amsterdam forecast", ui.title)
        assertEquals("Checking live weather", ui.detail)
        assertEquals(ToolCallStatus.Running, ui.status)
        assertEquals(49_400L, ui.startedAtMillis)
    }

    @Test
    fun keepsCompletedToolCallsVisibleAcrossContinuationTurnsWhileStillThinking() {
        val t0 = Instant.fromEpochMilliseconds(10_000L)
        val finishedCall = AgentEvent.ToolCallState(
            id = "tc-1",
            tool = "get_weather",
            turnId = "a-1",
            status = AgentEvent.ToolCallState.Status.Success,
            progress = "",
            startedAt = t0,
            durationMs = 3_200L,
            approvedAt = null,
            rejectedAt = null,
            error = "",
            displayTitle = "Checking live weather",
        )
        val turns = listOf(
            io.getstream.agents.android.core.Turn(
                id = "u-1",
                speaker = io.getstream.agents.android.core.Turn.Speaker.Person(null),
                text = "Amsterdam",
                at = t0,
            ),
            io.getstream.agents.android.core.Turn(
                id = "a-1",
                speaker = io.getstream.agents.android.core.Turn.Speaker.Agent,
                text = "",
                at = t0,
                steps = listOf(io.getstream.agents.android.core.TurnStep.ToolCall(finishedCall, t0)),
                isDone = true,
            ),
            io.getstream.agents.android.core.Turn(
                id = "a-2",
                speaker = io.getstream.agents.android.core.Turn.Speaker.Agent,
                text = "",
                at = t0,
                isDone = false,
            ),
        )
        val starts = mutableMapOf<String, Long>()
        val active = extractActiveExchangeToolCalls(turns, isActive = true, observedStarts = starts, nowMillis = 20_000L)
        assertEquals(1, active.size)
        assertEquals("Checking live weather", active[0].title)
        assertEquals(ToolCallStatus.Completed, active[0].status)
        assertEquals(3_200L, active[0].durationMs)

        val done = extractActiveExchangeToolCalls(turns, isActive = false, observedStarts = starts, nowMillis = 25_000L)
        assertTrue(done.isEmpty())
    }

    @Test
    fun requiresUserActionDistinguishesApprovalAndAuthorizationFromPassiveCalls() {
        assertFalse(ToolCallStatus.Running.requiresUserAction)
        assertFalse(ToolCallStatus.Completed.requiresUserAction)
        assertTrue(ToolCallStatus.AwaitingApproval.requiresUserAction)
        assertTrue(ToolCallStatus.AwaitingAuthorization.requiresUserAction)
    }

    @Test
    fun computesUnifiedThinkingStatusTransitions() {
        val streamingMsg = AIMessage(
            id = "a-1",
            role = MessageRole.Assistant,
            text = "Hello",
            isGenerating = true,
        )
        assertEquals(
            ThinkingStatus.Streaming,
            computeThinkingStatus(
                messages = listOf(streamingMsg),
                inFlight = false,
                conversationState = Conversation.State.Responding,
                sendError = null,
                agentFailed = false,
                stoppedMessageId = null,
            ),
        )

        val working = assertIs<ThinkingStatus.Thinking>(
            computeThinkingStatus(
                messages = emptyList(),
                inFlight = true,
                conversationState = Conversation.State.Working(listOf("web_search")),
                sendError = null,
                agentFailed = false,
                stoppedMessageId = null,
            ),
        )
        assertEquals(listOf("web_search"), working.skills)
        assertTrue(working.isWorking)
        assertTrue(working.isBusy)

        val sendErr = assertIs<ThinkingStatus.Error>(
            computeThinkingStatus(
                messages = emptyList(),
                inFlight = false,
                conversationState = Conversation.State.Idle,
                sendError = IllegalStateException("Timeout"),
                agentFailed = false,
                stoppedMessageId = null,
            ),
        )
        assertTrue(sendErr.canRetry)
        assertEquals("Timeout", sendErr.message)

        val agentErr = assertIs<ThinkingStatus.Error>(
            computeThinkingStatus(
                messages = emptyList(),
                inFlight = false,
                conversationState = Conversation.State.Idle,
                sendError = null,
                agentFailed = true,
                stoppedMessageId = null,
            ),
        )
        assertFalse(agentErr.canRetry)
    }
}
