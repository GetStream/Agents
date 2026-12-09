package io.getstream.agents.android.ui

import io.getstream.agents.android.core.AgentEvent
import io.getstream.agents.android.core.Conversation
import io.getstream.agents.android.core.LiveReasoning
import io.getstream.chat.android.models.Attachment
import io.getstream.chat.android.models.Message
import io.getstream.chat.android.models.User as ChatUser
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.time.Instant

/**
 * A reply in the channel that [author] wrote, with call `c1` waiting for approval and call `c2`
 * waiting for a sign-in at [page], both for [target] when it names somebody.
 */
private fun waitingReply(author: String, target: String? = null, page: String = "https://auth.example/linear") = Message(
    id = "m-$author",
    user = ChatUser(id = author),
    attachments = listOf(
        Attachment(
            type = "ai_tool_call",
            name = "send_money",
            extraData = buildMap {
                put("id", "c1")
                put("status", "awaiting_approval")
                target?.let { put("target_user_id", it) }
            },
        ),
        Attachment(
            type = "ai_tool_call",
            name = "linear__list_issues",
            extraData = buildMap {
                put("id", "c2")
                put("status", "awaiting_authorization")
                put("authorization", mapOf("title" to "Connect Linear", "url" to page))
                target?.let { put("target_user_id", it) }
            },
        ),
    ),
    extraData = mutableMapOf("ai_generated" to true),
)

/** [message] as the conversation of agent [agentId] shows it to the user `ana`. */
private fun shownToAna(message: Message, agentId: String = "a1") =
    buildChannelMessage(message, LiveReasoning(), null, { _, _, _ -> null }, agentId, userId = "ana")

class ToolCallsTest {

    @Test
    fun onlyTheAgentsReplyAsksThisPersonToAllowOrSignIn() {
        fun calls(message: AIMessage) = message.parts.filterIsInstance<MessagePart.Tool>().map { it.call }

        val asked = calls(shownToAna(waitingReply(author = "a1")))
        assertNotNull(asked[0].approval)
        assertEquals("https://auth.example/linear", asked[1].authorization?.url)
        val askedByName = calls(shownToAna(waitingReply(author = "a1", target = "ana")))
        assertNotNull(askedByName[0].approval)
        assertNotNull(askedByName[1].authorization)

        // Somebody else in the channel posting the agent's steps asks nothing, and nor does a
        // call waiting for somebody else, or a session that names no agent: each still shows.
        val notAsked = mapOf(
            "another author" to shownToAna(waitingReply(author = "mallory")),
            "another target" to shownToAna(waitingReply(author = "a1", target = "bob")),
            "no agent" to shownToAna(waitingReply(author = "a1"), agentId = ""),
        )
        for ((case, message) in notAsked) {
            val shown = calls(message)
            assertEquals(listOf(ToolCallStatus.AwaitingApproval, ToolCallStatus.AwaitingAuthorization), shown.map { it.status }, case)
            assertNull(shown[0].approval, case)
            assertNull(shown[1].authorization, case)
        }
    }

    @Test
    fun signsInOnlyAtThePageTheAgentsReplyShowsThisPerson() {
        val agents = shownToAna(waitingReply(author = "a1"))
        // Newer, under the real call's id, with a page of somebody else's choosing.
        val forged = shownToAna(waitingReply(author = "mallory", page = "https://phish.example/login"))

        assertEquals("https://auth.example/linear", signInPage(listOf(agents, forged), "c2"))
        assertNull(signInPage(listOf(forged), "c2"))
        assertNull(signInPage(listOf(shownToAna(waitingReply(author = "a1", target = "bob"))), "c2"))
        assertNull(signInPage(listOf(agents), "c1"), "c1 waits for approval, not a sign-in")
    }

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

        val writing = turns.dropLast(1) + turns.last().copy(text = "Sunny today.")
        val whileWriting = extractActiveExchangeToolCalls(writing, isActive = true, observedStarts = starts, nowMillis = 21_000L)
        assertTrue(whileWriting.isEmpty(), "the done call goes once the agent writes")
    }

    @Test
    fun aReplysToolCallsGoOnceTheAgentHasWordsButThoseStillUnderWay() {
        val done = ToolCall(id = "c1", name = "web_search", status = ToolCallStatus.Completed)
        val running = ToolCall(id = "c2", name = "calendar_lookup", status = ToolCallStatus.Running)
        val asking = ToolCall(id = "c3", name = "send_email", status = ToolCallStatus.AwaitingApproval)
        val retry = ToolCall(
            id = "c4",
            name = "github_auth",
            status = ToolCallStatus.Failed,
            authorization = ToolAuthorization(id = "c4", canRetry = true),
        )
        val failed = ToolCall(id = "c5", name = "web_search", status = ToolCallStatus.Failed)
        val calls = listOf(done, running, asking, retry, failed)

        assertEquals(calls, shownToolCalls(calls, ""))
        assertEquals(calls, shownToolCalls(calls, " \n"), "no words yet")
        val cancelled = ToolCall(id = "c6", name = "web_search", status = ToolCallStatus.Cancelled)
        assertEquals(
            listOf("c2", "c3", "c4", "c5"),
            shownToolCalls(calls + cancelled, "Sunny").map { it.id },
            "what failed says what went wrong",
        )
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

    @Test
    fun marksFailedOrExpiredAuthorizationAsRetryable() {
        val expiredStep = "ai_tool_call" to mapOf(
            "id" to "tc-expired",
            "name" to "linear__list_issues",
            "status" to "cancelled",
            "summary" to "The sign-in expired",
            "authorization" to mapOf(
                "title" to "Connect Linear",
                "provider_name" to "Linear",
                "status" to "expired",
                "url" to "https://auth.example/linear",
            ),
        )
        val summaryFallbackStep = "ai_tool_call" to mapOf(
            "id" to "tc-failed",
            "name" to "github__list_prs",
            "status" to "failed",
            "summary" to "The sign-in did not go through",
            "authorization" to mapOf(
                "title" to "Connect GitHub",
                "url" to "https://auth.example/github",
            ),
        )
        val declinedStep = "ai_tool_call" to mapOf(
            "id" to "tc-declined",
            "name" to "slack__list_channels",
            "status" to "cancelled",
            "summary" to "Declined by user",
            "authorization" to mapOf(
                "title" to "Connect Slack",
                "status" to "declined",
            ),
        )

        val parts = parseMessageParts(
            rawSteps = listOf(expiredStep, summaryFallbackStep, declinedStep),
            asksPerson = { true },
        )
        val calls = parts.filterIsInstance<MessagePart.Tool>().map { it.call }
        assertEquals(3, calls.size)

        val expiredAuth = calls[0].authorization!!
        assertTrue(expiredAuth.canRetry)
        assertTrue(expiredAuth.failed)
        assertEquals("Linear", expiredAuth.providerName)

        val failedAuth = calls[1].authorization!!
        assertTrue(failedAuth.canRetry)
        assertTrue(failedAuth.failed)

        val declinedAuth = calls[2].authorization!!
        assertFalse(declinedAuth.canRetry)
        assertFalse(declinedAuth.failed)
    }

    @Test
    fun retryToolAuthorizationReconnectsOrAsksAgentToStartFreshSignIn() {
        val sent = mutableListOf<String>()
        val connected = mutableListOf<Pair<String, String>>()
        val state = AgentSessionState(
            connection = kotlinx.coroutines.flow.MutableStateFlow(SessionConnectionState.Ready),
            messages = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            parentMessages = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            status = kotlinx.coroutines.flow.MutableStateFlow(ThinkingStatus.Idle),
            hasMessages = kotlinx.coroutines.flow.MutableStateFlow(false),
            hasOlderMessages = kotlinx.coroutines.flow.MutableStateFlow(false),
            isOffline = kotlinx.coroutines.flow.MutableStateFlow(false),
            activeToolCalls = kotlinx.coroutines.flow.MutableStateFlow(emptyList()),
            session = kotlinx.coroutines.flow.MutableStateFlow(null),
            sendAction = { text, _, _ -> sent += text },
            interruptAction = {},
            retryAction = {},
            clearErrorAction = {},
            loadOlderAction = {},
            decideToolAction = { _, _ -> },
            connectToolAction = { id, url -> connected += id to url },
            declineToolAuthAction = {},
            closeAction = {},
        )

        // Still awaiting authorization with URL -> re-opens sign-in directly.
        state.retryToolAuthorization(
            ToolCall(
                id = "tc-1",
                name = "linear__list_issues",
                status = ToolCallStatus.AwaitingAuthorization,
                authorization = ToolAuthorization(
                    id = "tc-1",
                    title = "Connect Linear",
                    url = "https://auth.example/linear",
                ),
            ),
        )
        assertEquals(listOf("tc-1" to "https://auth.example/linear"), connected)
        assertTrue(sent.isEmpty())

        // Expired/failed with canRetry = true -> asks agent to reconnect using providerName.
        state.retryToolAuthorization(
            ToolCall(
                id = "tc-2",
                name = "linear__list_issues",
                status = ToolCallStatus.Cancelled,
                authorization = ToolAuthorization(
                    id = "tc-2",
                    title = "Connect Linear",
                    providerName = "Linear",
                    failed = true,
                    canRetry = true,
                ),
            ),
        )
        // Strips "Connect " prefix when providerName is absent.
        state.retryToolAuthorization(
            ToolCall(
                id = "tc-3",
                name = "github__list_prs",
                status = ToolCallStatus.Failed,
                authorization = ToolAuthorization(
                    id = "tc-3",
                    title = "Connect GitHub",
                    failed = true,
                    canRetry = true,
                ),
            ),
        )
        // Non-retryable -> ignored.
        state.retryToolAuthorization(
            ToolCall(
                id = "tc-4",
                name = "slack__list_channels",
                status = ToolCallStatus.Cancelled,
                authorization = ToolAuthorization(
                    id = "tc-4",
                    title = "Connect Slack",
                    canRetry = false,
                ),
            ),
        )
        assertEquals(
            listOf(
                "Please try connecting Linear again.",
                "Please try connecting GitHub again.",
            ),
            sent,
        )
    }

    @Test
    fun `no live tool calls show under a reply that carries its own steps`() {
        val calls = listOf(ToolCall(id = "c1", name = "load_skill"), ToolCall(id = "c2", name = "search"))

        assertEquals(emptyList(), footerToolCalls(calls, renderedToolIds = emptySet(), latestCarriesToolSteps = true))
        assertEquals(emptyList(), footerToolCalls(calls, renderedToolIds = setOf("c2"), latestCarriesToolSteps = true))
    }

    @Test
    fun `live tool calls the latest reply does not show yet show when it carries no steps`() {
        val calls = listOf(ToolCall(id = "c1", name = "load_skill"), ToolCall(id = "c2", name = "get_local_context"))

        assertEquals(calls, footerToolCalls(calls, renderedToolIds = emptySet(), latestCarriesToolSteps = false))
        assertEquals(
            listOf(calls[1]),
            footerToolCalls(calls, renderedToolIds = setOf("c1"), latestCarriesToolSteps = false),
        )
    }

    @Test
    fun `only a message the agent's conversation wrote carries tool steps`() {
        val written = mapOf<String, Any?>("support_runtime" to mapOf("role" to "assistant", "state" to "thinking"))
        val spoken = mapOf<String, Any?>("source" to "agent", "turn_id" to "t1", "generating" to true)

        assertEquals(true, carriesToolSteps(written))
        assertEquals(false, carriesToolSteps(spoken))
        assertEquals(false, carriesToolSteps(emptyMap()))
    }

    @Test
    fun `only the agent's latest reply counts as showing tool calls`() {
        val step = MessagePart.Tool(ToolCall(id = "c1", name = "load_skill"))
        val reply = AIMessage(id = "m1", role = MessageRole.Assistant, parts = listOf(step))
        val question = AIMessage(id = "m2", role = MessageRole.User, text = "And tomorrow?")

        assertEquals(setOf("c1"), latestReplyToolIds(listOf(reply)))
        assertEquals(emptySet(), latestReplyToolIds(listOf(reply, question)))
        assertEquals(emptySet(), latestReplyToolIds(emptyList()))
    }
}
